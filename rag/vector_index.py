"""Rebuildable local Qdrant index. Evidence stays in the current SQL snapshot."""
from contextlib import closing
from hashlib import file_digest, sha256
from uuid import NAMESPACE_URL, uuid5

from qdrant_client import QdrantClient, models

COLLECTION = "homepilot_bge_512"


def fingerprint(path):
    # Bump the prefix if preprocessing or pooling changes.
    digest = sha256(b"cls-normalized-max512-v1")
    for file in sorted(path.iterdir()):
        if file.suffix in (".safetensors", ".json", ".txt"):
            digest.update(file.name.encode())
            with file.open("rb") as stream:
                digest.update(file_digest(stream, "sha256").digest())
    return digest.hexdigest()


def search(directory, revision, texts, query, encode):
    # Identical inputs share one vector, even across products or source URL changes.
    ids = [str(uuid5(NAMESPACE_URL, revision + ":" + text)) for text in texts]
    unique = dict(zip(ids, texts))
    with closing(QdrantClient(path=str(directory))) as db:
        if not db.collection_exists(COLLECTION):
            db.create_collection(COLLECTION, vectors_config=models.VectorParams(
                size=512, distance=models.Distance.COSINE))

        stored = set()
        offset = None
        while True:
            points, offset = db.scroll(COLLECTION, limit=256, offset=offset,
                                       with_payload=False, with_vectors=False)
            stored.update(p.id for p in points)
            if offset is None:
                break

        missing = [key for key in unique if key not in stored]
        for start in range(0, len(missing), 32):
            batch = missing[start:start+32]
            vectors = encode([unique[key] for key in batch])
            db.upsert(COLLECTION, points=[
                models.PointStruct(id=key, vector=v)
                for key, v in zip(batch, vectors, strict=True)
            ], wait=True)

        # Only derived points in this dedicated cache are eligible for eviction.
        obsolete = stored.difference(unique)
        if obsolete:
            db.delete(COLLECTION, points_selector=models.PointIdsList(points=list(obsolete)), wait=True)

        hits = db.query_points(COLLECTION, query=encode([query])[0], limit=len(unique),
                               with_payload=False, with_vectors=False).points
        scores = {hit.id: hit.score for hit in hits}
        if scores.keys() != unique.keys():
            raise RuntimeError("incomplete Qdrant results")
        return [scores[key] for key in ids], len(missing)
