"""Rebuildable local Qdrant index. Go verifies returned evidence against PostgreSQL."""
from collections import Counter
import json
import math
from time import perf_counter
from hashlib import file_digest, sha256
from uuid import NAMESPACE_URL, uuid5

from qdrant_client import QdrantClient, models

import compare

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


def search(db: QdrantClient, revision, texts, query, encode, mark=lambda _: None):
    # Identical inputs share one vector, even across products or source URL changes.
    ids = [str(uuid5(NAMESPACE_URL, revision + ":" + text)) for text in texts]
    unique = dict(zip(ids, texts))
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
    mark("scan")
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

    mark("sync")
    query_vector = encode([query])[0]
    mark("query")
    hits = db.query_points(COLLECTION, query=query_vector, limit=len(unique),
                           search_params=models.SearchParams(exact=True),
                           with_payload=False, with_vectors=False).points
    mark("search")
    scores = {hit.id: hit.score for hit in hits}
    if scores.keys() != unique.keys():
        raise RuntimeError("incomplete Qdrant results")
    return [scores[key] for key in ids], len(missing)


# The original search() above remains the exact reference for offline comparisons.
INDEX = "homepilot_hybrid_v1"
CANDIDATES = 50


class IndexUnavailable(Exception):
    pass


class HybridIndex:
    def __init__(self, db, revision, encode, release=0):
        self.collection = f"{INDEX}_release_{release}" if release else INDEX
        self.db, self.revision, self.encode = db, revision, encode
        self.active = None
        if db.collection_exists(self.collection):
            records = db.retrieve(self.collection, ids=[0], with_payload=True)
            if records and records[0].payload["revision"] == revision:
                self.active = records[0].payload

    def build(self, products, versions):
        docs = list(compare.chunks(products))
        if not docs or len(versions) != len(products):
            raise ValueError("invalid snapshot")
        return self.publish(docs, versions)

    def sync(self, batches, products, versions):
        if not self.active:
            raise IndexUnavailable
        changed = set(batches)
        if not versions.keys() <= changed or {p["id"] for p in products} != versions.keys():
            raise ValueError("invalid delta")
        current = self.active.get("versions")
        if current is not None and all(current.get(k) == versions.get(k) for k in changed):
            return dict(self.active["stats"], encoded=0)
        docs = []
        vectors = {}
        merged = dict(versions)
        for point in self.current_points():
            payload = point.payload
            doc = payload["doc"]
            vectors[doc["text"]] = point.vector["dense"]
            if doc["id"] not in changed:
                docs.append((payload["position"], doc))
                merged[doc["id"]] = payload["version"]
        ordered = [doc for _, doc in sorted(docs)]
        ordered.extend(compare.chunks(products))
        ordered.sort(key=lambda doc: doc["id"])
        return self.publish(ordered, merged, vectors)

    def publish(self, docs, versions, vectors=None):
        snapshot = sha256(json.dumps(docs, sort_keys=True).encode()).hexdigest()
        generation = sha256((self.revision + snapshot + json.dumps(versions, sort_keys=True)).encode()).hexdigest()
        if (self.active and self.active["generation"] == generation
                and "versions" in self.active
                and self.db.count(self.collection, count_filter=self.generation_filter()).count == len(docs)):
            return dict(self.active["stats"], encoded=0)

        if not self.db.collection_exists(self.collection):
            self.db.create_collection(self.collection, vectors_config={
                "dense": models.VectorParams(size=512, distance=models.Distance.COSINE)},
                sparse_vectors_config={"bm25": models.SparseVectorParams()})

        texts = list(dict.fromkeys(d["text"] for d in docs))
        if vectors is None:
            vectors = self.cached_vectors(texts)
        missing = [t for t in texts if t not in vectors]
        for start in range(0, len(missing), 32):
            batch = missing[start:start+32]
            vectors.update(zip(batch, self.encode(batch), strict=True))

        counts = [Counter(compare.terms(d["text"])) for d in docs]
        avg = sum(c.total() for c in counts) / max(1, len(docs)) or 1
        freq = Counter(t for c in counts for t in c)
        vocab = {t: i for i, t in enumerate(sorted(freq))}
        idf = {t: math.log1p((len(docs)-n+0.5)/(n+0.5)) for t, n in freq.items()}
        points = []
        for i, (doc, c) in enumerate(zip(docs, counts, strict=True)):
            norm = 1.2 * (0.25 + 0.75 * c.total() / avg)
            vector = {"dense": vectors[doc["text"]]}
            if c:
                vector["bm25"] = models.SparseVector(
                    indices=[vocab[t] for t in c],
                    values=[idf[t] * n * 2.2 / (n + norm) for t, n in c.items()])
            points.append(models.PointStruct(
                id=str(uuid5(NAMESPACE_URL, generation + ":" + str(i))), vector=vector,
                payload=dict(product=doc["id"], generation=generation, position=i,
                             version=versions[doc["id"]], doc=doc)))
            if len(points) == 128 or i == len(docs)-1:
                self.db.upsert(self.collection, points=points, wait=True)
                points = []

        # Publish only after every batch is durable. Readers pin one generation.
        stats = dict(snapshot=snapshot, count=len(versions), chunks=len(docs),
                     vectors=len(texts), model=compare.MODEL)
        manifest = dict(revision=self.revision, generation=generation, vocab=vocab, stats=stats, versions=versions)
        self.db.upsert(self.collection, points=[models.PointStruct(id=0, vector={}, payload=manifest)], wait=True)
        previous = self.active
        self.active = manifest
        if previous and previous["generation"] != generation:
            # Only retire the derived points of the previously published snapshot.
            self.db.delete(self.collection, points_selector=models.FilterSelector(
                filter=self.generation_filter(previous)), wait=True)
        return dict(stats, encoded=len(missing))

    def current_points(self, *, require_complete=True):
        offset = None
        total = 0
        while True:
            points, offset = self.db.scroll(
                self.collection, scroll_filter=self.generation_filter(), offset=offset,
                limit=128, with_vectors=["dense"], with_payload=True)
            total += len(points)
            yield from points
            if offset is None:
                break
        if require_complete and total != self.active["stats"]["chunks"]:
            raise IndexUnavailable

    def cached_vectors(self, texts):
        result = {}
        if self.active:
            for point in self.current_points(require_complete=False):
                result[point.payload["doc"]["text"]] = point.vector["dense"]
        elif self.db.collection_exists(COLLECTION):
            ids = {str(uuid5(NAMESPACE_URL, self.revision + ":" + t)): t for t in texts}
            keys = list(ids)
            for start in range(0, len(keys), 128):
                for point in self.db.retrieve(COLLECTION, ids=keys[start:start+128], with_vectors=True):
                    result[ids[point.id]] = point.vector
        return result

    def generation_filter(self, manifest=None):
        return models.Filter(must_not=[models.HasIdCondition(has_id=[0])], must=[models.FieldCondition(
            key="generation", match=models.MatchValue(value=(manifest or self.active)["generation"]))])

    def ranked(self, using, query):
        groups = self.db.query_points_groups(
            self.collection, group_by="product", group_size=1, limit=CANDIDATES, using=using,
            query=query, query_filter=self.generation_filter(), with_vectors=False,
            with_payload=True).groups
        hits = sorted((g.hits[0] for g in groups), key=lambda h: (-h.score, h.payload["position"]))
        return {h.payload["product"]: (i, h) for i, h in enumerate(hits, 1)}

    def search(self, query, k):
        if not self.active or not self.active["stats"]["count"]:
            raise IndexUnavailable
        start = perf_counter()
        vector = self.encode(["为这个句子生成表示以用于检索相关文章：" + query])[0]
        encoded = perf_counter()
        dense = self.ranked("dense", vector)
        if len(dense) < min(k, self.active["stats"]["count"]):
            raise IndexUnavailable
        middle = perf_counter()
        vocab = self.active["vocab"]
        indices = sorted({vocab[t] for t in compare.terms(query) if t in vocab})
        sparse = self.ranked("bm25", models.SparseVector(
            indices=indices, values=[1.] * len(indices))) if indices else {}
        lexical = perf_counter()
        rows = []
        for key in dict.fromkeys([*dense, *sparse]):
            vr, v = dense.get(key, (None, None))
            br, b = sparse.get(key, (None, None))
            payload = (v or b).payload
            rows.append(dict(doc=payload["doc"], version=payload["version"],
                             vectorRank=vr, similarity=v.score if v else None,
                             bmRank=br, bmScore=b.score if b else None,
                             bmDoc=b.payload["doc"] if b and v and b.id != v.id else None,
                             rrf=sum(1/(60+r) for r in (vr, br) if r)))
        hybrid = sorted(rows, key=lambda row: -row["rrf"])[:k]
        end = perf_counter()
        times = [start, encoded, middle, lexical, end]
        stages = [dict(name=name, ms=1000*(b-a)) for name, a, b in
                  zip(["query", "search", "bm25", "rrf"], times, times[1:])]
        return dict(self.active["stats"], encoded=0, stages=stages, vector=rows[:min(k, len(dense))],
                    hybrid=hybrid, capabilities=compare.requested_capabilities(query),
                    vectorMs=round(1000*(middle-start), 2),
                    extraMs=round(1000*(end-middle), 2))
