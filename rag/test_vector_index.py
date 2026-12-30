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


class HybridTest(unittest.TestCase):
    def setUp(self):
        self.db = QdrantClient(":memory:")
        self.addCleanup(self.db.close)
        self.calls = []
        self.products = [dict(id=str(i), name=t, sku=None, model=None, url="", members=[])
                         for i, t in enumerate(["智能开关", "智能插座", "智能开关"])]
        self.versions = {p["id"]: "v" for p in self.products}
        self.index = vector_index.HybridIndex(self.db, "r", self.encode)

    def encode(self, texts):
        self.calls.extend(texts)
        return [[1., float("插座" in t)] + [0.] * 510 for t in texts]

    def test_release_isolation(self):
        preview = self.index.build(self.products, self.versions)
        first = vector_index.HybridIndex(self.db, "r", self.encode, 1)
        with self.assertRaises(vector_index.IndexUnavailable):
            first.search("开关", 1)
        published = [dict(p, published=True) for p in self.products]
        one = first.build(published, self.versions)
        self.assertNotEqual(preview["snapshot"], one["snapshot"])
        second = vector_index.HybridIndex(self.db, "r", self.encode, 2)
        second.build(published[:1], {"0": "v2"})
        for release, count in [(0, 3), (1, 3), (2, 1)]:
            result = vector_index.HybridIndex(self.db, "r", self.encode, release).search("开关", 3)
            for method in ("vector", "hybrid"):
                self.assertEqual(len(result[method]), count)
                for hit in result[method]:
                    self.assertEqual(bool(hit["doc"].get("published")), bool(release))
                    self.assertEqual(hit["version"], "v2" if release == 2 else "v")

    def test_reopen_and_query_only(self):
        with self.assertRaises(vector_index.IndexUnavailable):
            self.index.search("智能", 1)
        self.assertEqual(self.index.build(self.products, self.versions)["encoded"], 2)
        self.index = vector_index.HybridIndex(self.db, "r", self.encode)
        self.assertEqual(self.index.build(self.products, self.versions)["encoded"], 0)
        self.calls.clear()
        result = self.index.search("智能开关 开关", 10)
        self.assertEqual(len(self.calls), 1)
        self.assertEqual(len(result["vector"]), 3)
        import compare
        scores = compare.bm25("智能开关 开关", list(compare.chunks(self.products)))
        for row in result["hybrid"]:
            self.assertAlmostEqual(scores[int(row["doc"]["id"])], row["bmScore"], places=5)
        result = self.index.search("unknown", 3)
        self.assertEqual(result["vector"], result["hybrid"])
        with self.assertRaises(vector_index.IndexUnavailable):
            vector_index.HybridIndex(self.db, "new", self.encode).search("智能", 1)

    def test_rebuild_reuses_and_isolates_generations(self):
        self.index.build(self.products, self.versions)
        self.products[0]["name"] = "灯"
        self.index.encode = lambda _: self.fail("broken encoder")
        with self.assertRaises(AssertionError):
            self.index.build(self.products, self.versions)
        self.index.encode = self.encode
        self.assertEqual(self.index.search("开关", 1)["vector"][0]["doc"]["name"], "智能开关")
        self.assertEqual(self.index.build(self.products[:2], {"0": "w", "1": "v"})["encoded"], 1)
        rows = self.index.search("开关", 3)["hybrid"]
        self.assertEqual([h["doc"]["id"] for h in rows], ["0", "1"])
        self.assertTrue(all(h["bmRank"] is None for h in rows))

    def test_delta_retry_and_revoke(self):
        self.index.build(self.products[:1], {"0": "v"})
        self.calls.clear()
        delta = (["1"], self.products[1:2], {"1": "w"})
        result = self.index.sync(*delta)
        self.assertEqual(self.calls, ["智能插座"])
        self.assertEqual(self.index.sync(*delta)["encoded"], 0)
        self.assertEqual(result["snapshot"], self.index.build(self.products[:2], {"0": "v", "1": "w"})["snapshot"])
        self.assertEqual(self.index.sync(["0"], [], {})["count"], 1)
        self.assertEqual(self.index.search("开关", 3)["vector"][0]["doc"]["id"], "1")
        self.assertEqual(self.index.sync(["1"], [], {})["count"], 0)
        with self.assertRaises(vector_index.IndexUnavailable):
            self.index.search("插座", 3)
        self.assertEqual(self.index.sync(*delta)["count"], 1)
        with self.assertRaises(ValueError):
            self.index.sync(["0"], [], {"1": "bad"})

    def test_family_ocr_search_and_revocation(self):
        p = dict(self.products[0], family="开关", shopDigest="a" * 64, details=[
            dict(text="单零火兼容", position=7, imageHash="b" * 64, url="https://example.org/7")])
        self.index.build(self.products, self.versions)
        delta = self.index.sync(["0"], [p], {"0": "new"})
        self.assertEqual(delta["chunks"], 4)
        hit = self.index.search("单零火兼容", 3)["hybrid"][0]
        self.assertEqual(hit["doc"]["id"], "0")
        self.assertEqual((hit["bmDoc"] or hit["doc"])["detail"]["position"], 7)
        self.index.sync(["0"], [], {})
        self.assertTrue(all(r["bmRank"] is None for r in self.index.search("单零火兼容", 3)["hybrid"]))
