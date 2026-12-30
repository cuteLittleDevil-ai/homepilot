"""Read-only LightRAG change preview. No SDK initialization or cloud access."""
import hashlib
import json
from pathlib import Path
import re
import sys

from compare import chunks
from light_checkpoint import latest

ROOT = Path(".rag/light")
SIZE, OVERLAP = 460, 40


def content(product):
    return "\n".join(doc["text"] for doc in chunks([product]))


def plan(products, versions, root=ROOT, mode="incremental"):
    if not versions or len(products) != len(versions) or {p["id"] for p in products} != versions.keys():
        return {"message": "没有可用的商品快照。"}
    # Match vector_index.publish, including the order of evidence within each product.
    docs = list(chunks(products))
    snapshot = hashlib.sha256(json.dumps(docs, sort_keys=True).encode()).hexdigest()
    target = root / snapshot
    texts = {p["id"]: content(p) for p in products}
    counts = {key: len(range(0, len(text), SIZE - OVERLAP)) for key, text in texts.items()}
    published = all(p.get("published") for p in products)
    best = None
    for manifest in sorted(root.glob("*/versions.json")):
        directory = manifest.parent
        if not re.fullmatch("[0-9a-f]{64}", directory.name) or directory.is_symlink():
            continue
        try:
            old = json.loads(manifest.read_text())
            if not isinstance(old, dict) or not old or not all(isinstance(v, str) for v in old.values()):
                continue
            if directory != target and (mode == "full" or not old.keys() & versions.keys()):
                continue
            statuses = json.loads((directory / "kv_store_doc_status.json").read_text())
            if not isinstance(statuses, dict) or old.keys() != statuses.keys() or not all(
                    isinstance(s, dict) and s.get("status") == "processed" for s in statuses.values()):
                continue
            if not all((directory / file).is_file() for file in (
                    "graph_chunk_entity_relation.graphml", "kv_store_full_docs.json",
                    "kv_store_text_chunks.json", "kv_store_llm_response_cache.json",
                    "vdb_chunks.json", "vdb_entities.json", "vdb_relationships.json")):
                continue
            stored = json.loads((directory / "kv_store_full_docs.json").read_text())
            if not isinstance(stored, dict) or stored.keys() != old.keys():
                continue
            # LightRAG receives only the document id, path and text. A release
            # can reuse that exact input even when collection metadata differs.
            same = {key for key in versions.keys() & old.keys()
                    if (published or old[key] == versions[key])
                    and isinstance(stored[key], dict)
                    and stored[key].get("file_path") == key and stored[key].get("content") == texts[key]}
            if directory == target:
                if old == versions and len(same) == len(versions):
                    return {"message": "当前快照已有完整图谱，无需更新。"}
                continue
            score = (sum(counts[key] for key in same), len(same), -len(old))
            if same and (not best or score > best[0]):
                best = score, directory, old, statuses, same
        except (ValueError, OSError):
            continue
    if target.exists():
        return {"message": "目标目录已有其他版本或未完成任务，增量更新不会覆盖已有资料。"}
    if not best:
        if not published or mode not in ("auto", "full"):
            return {"message": "没有可复用的完整图谱。请先完成一次全量构建。"}
        signature = hashlib.sha256(json.dumps(["full", snapshot, versions], sort_keys=True).encode()).hexdigest()
        return dict(full=True, base="", snapshot=snapshot, signature=signature, reused=0,
                    total=len(products), estimate=sum(counts.values()), fullEstimate=sum(counts.values()),
                    removed=0, removals=0, inserted=0, changes=[
                        dict(id=p["id"], name=p["name"], kind="全量", chunks=counts[p["id"]]) for p in products])
    _, directory, old, statuses, same = best
    reused = len(same)
    changes = []
    for p in products:
        key = p["id"]
        if key in same:
            continue
        count = counts[key]
        changes.append(dict(id=key, name=p["name"], kind="更新" if key in old else "新增", chunks=count))
    for key in sorted(old.keys() - versions.keys()):
        title = statuses[key].get("content_summary", "").split("\n")[0]
        changes.append(dict(id=key, name=title or key, kind="移除", chunks=0))
    identity = [directory.name, old, snapshot, versions]
    if published:
        identity.append(sorted(same))
    signature = json.dumps(identity, sort_keys=True)
    key = hashlib.sha256(signature.encode()).hexdigest()
    folder = root / (".resume-" + key)
    position = latest(folder)
    removals = sum(item["kind"] != "新增" for item in changes)
    inserted = max(0, position - removals)
    if inserted > len(products) - reused:
        return {"message": "增量断点无效，请检查本地快照。"}
    writes = [item for item in changes if item["kind"] != "移除"]
    remaining = sum(item["chunks"] for item in writes[inserted:])
    return dict(base=directory.name, snapshot=snapshot, reused=reused, total=len(products),
                changes=changes, estimate=remaining, fullEstimate=sum(counts.values()), checkpoint=key, removals=removals,
                signature=hashlib.sha256(f"{key}:{position}".encode()).hexdigest(),
                removed=min(position, removals), inserted=inserted)


if __name__ == "__main__":
    request = json.load(sys.stdin)
    print(json.dumps(plan(request["products"], request["versions"], mode=request.get("mode", "incremental"))))
