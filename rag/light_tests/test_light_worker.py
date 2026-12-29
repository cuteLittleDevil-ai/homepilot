import logging
import tempfile
import unittest
from pathlib import Path
from unittest.mock import AsyncMock

from light_worker import build, search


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

    async def test_bad_embedding_stops_before_cloud(self):
        complete = AsyncMock()
        with self.assertRaisesRegex(ValueError, "invalid embedding"):
            await build(self.products, self.directory, complete, AsyncMock(return_value=[]), self.events.append)
        complete.assert_not_awaited()
        self.assertEqual(self.events[-1]["phase"], "embed")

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
