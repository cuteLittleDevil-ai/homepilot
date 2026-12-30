import json
import logging
import tempfile
import unittest
from pathlib import Path
from unittest.mock import AsyncMock, patch

import httpx
from light_checkpoint import Checkpoint

from light_worker import build, incremental, plan, search


class LightBuildTest(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        Path(".tmp").mkdir(exist_ok=True)
        temp = tempfile.TemporaryDirectory(dir=".tmp")
        self.addCleanup(temp.cleanup)
        self.directory = Path(temp.name)
        self.products = [dict(id="switch", name="开关", sku="双击", model="demo", members=[], url=""),
                         dict(id="sensor", name="传感器", sku="感应", model="two", members=[], url="")]
        self.events = []
        self.addCleanup(logging.disable, logging.root.manager.disable)
        logging.disable(logging.CRITICAL)

    async def test_build_and_reuse(self):
        async def encode(texts):
            return [[0.1] * 512 for _ in texts]

        complete = AsyncMock(return_value=(
            "entity<|#|>开关<|#|>product<|#|>智能开关\n"
            "entity<|#|>双击<|#|>event<|#|>双击动作\n"
            "relation<|#|>开关<|#|>双击<|#|>能力<|#|>开关支持双击\n<|COMPLETE|>"))
        for calls in (2, 0):
            await build(self.products, self.directory, complete, encode, self.events.append)
            last = self.events[-1]
            self.assertEqual(last["vectors"] > 0, calls > 0)
            self.assertEqual(last, dict(phase="complete", done=2, calls=calls, nodes=2, edges=1,
                                        reused=0 if calls else 2, vectors=last["vectors"]))
        self.assertEqual(complete.await_count, 2)
        rows = await search(self.directory, "开关双击", 1, encode)
        self.assertEqual(len(rows), 1)
        self.assertIn(rows[0]["id"], {"switch", "sensor"})
        self.assertTrue(rows[0]["text"])
        self.assertEqual(rows[0]["edges"][0]["keywords"], "能力")
        self.assertEqual(complete.await_count, 2)

    async def test_release_reuses_only_identical_source_text(self):
        root = self.directory
        source = root / ("a" * 64)
        products = [dict(p, published=True) for p in self.products]
        versions = {p["id"]: "released" for p in products}
        full = plan(products, versions, root, mode="auto")
        self.assertTrue(full["full"])
        self.assertEqual(full["estimate"], 2)
        self.assertIn("message", plan(products, versions, root))

        async def encode(texts):
            return [[0.1] * 512 for _ in texts]

        complete = AsyncMock(return_value="entity<|#|>设备<|#|>product<|#|>家电\n<|COMPLETE|>")
        await build(self.products, source, complete, encode, self.events.append)
        (source / "versions.json").write_text(json.dumps({k: "preview" for k in versions}))
        changed = [dict(products[0], model="changed"), products[1]]
        delta = plan(changed, versions, root, mode="auto")
        self.assertEqual((delta["reused"], delta["estimate"], delta["fullEstimate"]), (1, 1, 2))
        self.assertEqual(delta["changes"][0]["id"], "switch")
        self.assertNotEqual(delta["signature"], plan(changed, versions, root, mode="full")["signature"])
        same = plan(products, versions, root, mode="auto")
        self.assertEqual(same["changes"], [])
        offline = AsyncMock(side_effect=AssertionError("unexpected paid call"))
        await incremental(dict(same, products=products, versions=versions), offline, encode, self.events.append, root)
        offline.assert_not_awaited()
        self.assertEqual(json.loads((root / same["snapshot"] / "versions.json").read_text()), versions)
        self.assertIn("已有完整图谱", plan(products, versions, root, mode="auto")["message"])

    async def test_bad_embedding_stops_before_cloud(self):
        complete = AsyncMock()
        with self.assertRaisesRegex(ValueError, "invalid embedding"):
            await build(self.products, self.directory, complete, AsyncMock(return_value=[]), self.events.append)
        complete.assert_not_awaited()
        self.assertEqual(self.events[-1]["phase"], "embed")

    async def test_resume_eleventh_product(self):
        root = self.directory
        source = root / ("b" * 64)
        products = [dict(self.products[0], id=str(i), name=f"设备{i}") for i in range(12)]
        versions = {p["id"]: "v1" for p in products}

        async def encode(texts):
            return [[0.1] * 512 for _ in texts]

        async def extract(messages):
            name = messages[-1]["content"].split("设备")[-1].split()[0]
            return f"entity<|#|>商品{name}<|#|>product<|#|>功能描述\n<|COMPLETE|>"

        await build(products[:1], source, extract, encode, self.events.append)
        (source / "versions.json").write_text(json.dumps({"0": "v1"}))
        request = dict(plan(products, versions, root), products=products, versions=versions)
        offline = AsyncMock(side_effect=httpx.ConnectError("offline"))
        with self.assertRaises(RuntimeError):
            await incremental(request, offline, encode, self.events.append, root)
        self.assertEqual(offline.await_count, 3)
        self.assertEqual(self.events[-1]["retries"], 2)
        original = Checkpoint.save

        def interrupt(cp, directory, doc_id, removing):
            if doc_id == "11":
                raise OSError("interrupted before checkpoint")
            original(cp, directory, doc_id, removing)

        with patch.object(Checkpoint, "save", interrupt), self.assertRaises(OSError):
            await incremental(request, extract, encode, self.events.append, root)
        resume = plan(products, versions, root)
        self.assertEqual((resume["inserted"], resume["estimate"]), (10, 1))
        self.assertEqual(plan(products, dict(versions, **{"11": "v2"}), root)["inserted"], 0)
        self.events.clear()
        cloud = AsyncMock(side_effect=AssertionError("duplicate request"))
        await incremental(request, cloud, encode, self.events.append, root)
        cloud.assert_not_called()
        self.assertEqual([e["current"]["name"] for e in self.events if e["phase"] == "insert"],
                         ["设备11 · 双击"])
        self.assertEqual(self.events[-1]["cached"], 1)
        self.assertEqual(self.events[-1]["done"], 12)
        self.assertFalse(list(root.glob(".resume-*")))

    async def test_incremental_isolates_updates_and_removals(self):
        root = self.directory
        source = root / ("a" * 64)
        old = self.products + [dict(self.products[0], id="retired", name="已撤销")]
        versions = {row["id"]: "v1" for row in old}

        async def encode(texts):
            return [[0.1] * 512 for _ in texts]

        async def extract(messages):
            text = messages[-1]["content"]
            name = next(word for word in ("已撤销", "新版", "新增款", "传感器", "开关") if word in text)
            return (f"entity<|#|>{name}<|#|>product<|#|>{name}商品\n"
                    "entity<|#|>家庭<|#|>location<|#|>家庭场景\n"
                    f"relation<|#|>{name}<|#|>家庭<|#|>使用<|#|>{name}用于家庭\n<|COMPLETE|>")

        self.assertIn("message", plan(old, versions, root))
        await build(old, source, extract, encode, self.events.append)
        (source / "versions.json").write_text(json.dumps(versions))
        original = {p.name: p.read_bytes() for p in source.iterdir() if p.is_file()}
        products = [dict(old[0], name="新版"), old[1], dict(old[0], id="new", name="新增款")]
        current = {"switch": "v2", "sensor": "v1", "new": "v1"}
        preview = plan(products, current, root)
        self.assertEqual(preview["reused"], 1)
        self.assertEqual([x["kind"] for x in preview["changes"]], ["更新", "新增", "移除"])
        request = dict(preview, products=products, versions=current)
        target = root / preview["snapshot"]
        with self.assertRaises(ValueError):
            await incremental(dict(request, base="bad"), extract, encode, self.events.append, root)
        def stop_after_first(event):
            if event.get("removed") == 1 and event["phase"] == "remove" and "current" not in event:
                raise InterruptedError("stop after first removal")

        with self.assertRaises(InterruptedError):
            await incremental(request, extract, encode, stop_after_first, root)
        self.assertEqual(plan(products, current, root)["removed"], 1)
        with self.assertRaises(RuntimeError):
            await incremental(request, AsyncMock(return_value=""), encode, self.events.append, root)
        self.assertFalse(target.exists())
        self.assertTrue(any(e.get("failure") == "DeepSeek ValueError" for e in self.events))
        self.assertEqual([e["current"]["name"] for e in self.events
                          if e["phase"] == "remove" and "current" in e], [preview["changes"][2]["name"]])
        self.assertEqual(plan(products, current, root)["removed"], 2)
        self.events.clear()
        await incremental(request, extract, encode, self.events.append, root)
        active = [e["current"] for e in self.events if "current" in e]
        self.assertEqual([e["current"]["operation"] for e in self.events
                          if e["phase"] in ("remove", "insert") and "current" in e],
                         ["insert", "insert"])
        self.assertTrue(any(item["extract"] and "新版" in item["name"] for item in active))
        self.assertEqual(self.events[-1]["removed"], 2)
        self.assertTrue(all("current" not in e for e in self.events if e["phase"] in ("save", "complete")))
        self.assertEqual(self.events[-1]["reused"], 1)
        self.assertEqual(self.events[-1]["calls"], 2)
        self.assertEqual(json.loads((target / "versions.json").read_text()), current)
        graph = (target / "graph_chunk_entity_relation.graphml").read_text()
        self.assertNotIn("已撤销", graph)
        self.assertNotIn('id="开关"', graph)
        self.assertIn("新版", graph)
        self.assertIn("传感器", graph)
        self.assertIn("无需更新", plan(products, current, root)["message"])
        self.assertEqual(original, {p.name: p.read_bytes() for p in source.iterdir() if p.is_file()})

    async def test_empty_completion_cannot_finish(self):
        with self.assertRaises(RuntimeError):
            await build(self.products, self.directory, AsyncMock(return_value=""),
                        AsyncMock(return_value=[[0.1] * 512]), self.events.append)
        self.assertFalse(any(e["phase"] == "complete" for e in self.events))

    async def test_ten_product_breakdown(self):
        products = [dict(self.products[0], id=str(i), name=f"开关{i}") for i in range(10)]

        async def encode(texts):
            return [[0.1] * 512 for _ in texts]

        async def complete(messages):
            if messages[0]["role"] != "system":
                return "智能开关具备双击功能"
            return (f"entity<|#|>开关<|#|>product<|#|>智能开关{len(self.events)}\n"
                    "entity<|#|>双击<|#|>event<|#|>双击动作\n"
                    "relation<|#|>开关<|#|>双击<|#|>能力<|#|>开关支持双击\n<|COMPLETE|>")

        for cached in (False, True):
            await build(products, self.directory, complete, encode, self.events.append, trial=True)
            end = self.events[-1]
            self.assertEqual(end["done"], 10)
            self.assertEqual(len(end["details"]), 10)
            self.assertTrue(all(d["chunks"] == 1 and d["reused"] == cached for d in end["details"]))
            self.assertEqual(sum(d["extract"] for d in end["details"]), 0 if cached else 10)
            self.assertEqual(sum(d["extract"] + d["summary"] for d in end["details"]), end["calls"])
            if not cached:
                self.assertGreater(end["calls"], 10)
