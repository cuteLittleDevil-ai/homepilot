"""Private, unpublished state for one exact LightRAG change plan."""
import hashlib
import json
import shutil
import tempfile
from pathlib import Path


def latest(folder):
    return max((int(p.name) for p in folder.glob("[0-9]*")
                if p.name.isdecimal() and p.is_dir() and not p.is_symlink()), default=0)


class Checkpoint:
    def __init__(self, folder, position):
        self.folder = folder
        self.position = position
        self.responses = folder / "responses"
        self.responses.mkdir(exist_ok=True)

    def response(self, model, messages):
        raw = json.dumps([model, messages], sort_keys=True).encode()
        return self.responses / hashlib.sha256(raw).hexdigest()

    def save(self, directory, doc_id, removing):
        # The SDK can return success even after a flush error. Verify the
        # persisted document before making this step visible to the next run.
        docs = json.loads((directory / "kv_store_doc_status.json").read_text())
        if (doc_id in docs if removing else docs.get(doc_id, {}).get("status") != "processed"):
            raise RuntimeError("checkpoint document not persisted")
        previous = self.folder / str(self.position)
        with tempfile.TemporaryDirectory(dir=self.folder) as tmp:
            graph = Path(tmp) / "graph"
            shutil.copytree(directory, graph)
            graph.rename(self.folder / str(self.position + 1))
        if self.position:
            shutil.rmtree(previous, ignore_errors=True)
        self.position += 1
