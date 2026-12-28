from contextlib import closing
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from qdrant_client import QdrantClient

import vector_index


class VectorIndexTest(unittest.TestCase):
    def setUp(self):
        Path(".tmp").mkdir(exist_ok=True)
        directory = TemporaryDirectory(dir=".tmp")
        self.addCleanup(directory.cleanup)
        self.path = directory.name
        self.inputs = []

    def encode(self, texts):
        self.inputs.extend(texts)
        return [([1., 0.] if t in ("开关", "问题") else [0., 1.]) + [0.] * 510 for t in texts]

    def search(self, texts, revision="v1"):
        self.inputs.clear()
        with closing(QdrantClient(path=self.path)) as db:
            return vector_index.search(db, revision, texts, "问题", self.encode)

    def test_reopen_deduplicate_and_reorder(self):
        scores, new = self.search(["灯", "开关", "灯"])
        self.assertEqual((scores, new), ([0., 1., 0.], 2))
        self.assertEqual(self.inputs, ["灯", "开关", "问题"])
        self.assertEqual(self.search(["开关", "灯"]), ([1., 0.], 0))
        self.assertEqual(self.inputs, ["问题"])

    def test_search_timing_order_on_cached_query(self):
        self.search(["开关"])
        marks = []
        with closing(QdrantClient(path=self.path)) as db:
            vector_index.search(db, "v1", ["开关"], "问题", self.encode, marks.append)
        self.assertEqual(marks, ["scan", "sync", "query", "search"])

    def test_changed_text_and_model(self):
        self.search(["开关", "灯"])
        self.assertEqual(self.search(["插座", "灯"]), ([0., 0.], 1))
        self.assertEqual(self.inputs, ["插座", "问题"])
        with closing(QdrantClient(path=self.path)) as db:
            self.assertEqual(db.count(vector_index.COLLECTION).count, 2)
        self.assertEqual(self.search(["插座", "灯"], "v2")[1], 2)

    def test_failed_sync_does_not_return_stale_scores(self):
        self.search(["开关"])
        def fail(_):
            raise OSError("encoder failed")
        with closing(QdrantClient(path=self.path)) as db, self.assertRaises(OSError):
            vector_index.search(db, "v1", ["灯"], "问题", fail)
        self.assertEqual(self.search(["开关"]), ([1.], 0))
        self.assertEqual(self.search(["灯"]), ([0.], 1))

    def test_model_fingerprint_tracks_tokenizer_and_weights(self):
        path = Path(self.path)
        weights = path / "model.safetensors"
        weights.write_bytes(b"a")
        first = vector_index.fingerprint(path)
        weights.write_bytes(b"b")
        second = vector_index.fingerprint(path)
        self.assertNotEqual(first, second)
        (path / "tokenizer.json").write_text("{}")
        self.assertNotEqual(second, vector_index.fingerprint(path))
