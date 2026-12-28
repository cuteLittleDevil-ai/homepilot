import unittest
from unittest.mock import Mock, patch

import compare


class CompareTest(unittest.TestCase):
    def test_explicit_capabilities(self):
        self.assertCountEqual(compare.requested_capabilities("双击、用电量、DOUBLE-CLICK"),
                              ["double-click", "power-consumption"])
        self.assertEqual(compare.requested_capabilities("xiaomi.switch.pro3"), [])
        self.assertEqual(compare.requested_capabilities("unknown-double-click"), [])

    def setUp(self):
        member = dict(key="1", service="switch", kind="event", code="double-click", url="https://example.org")
        self.products = [
            dict(id="1", name="开关", sku="X01", model="a.b", url="", members=[member]),
            dict(id="2", name="插座", sku="X02", model="c.d", url="", members=[]),
        ]
        self.request = dict(query="x02", topK=2, products=self.products)

    def test_fusion_and_distinct_products(self):
        cosine = Mock(return_value=([.9, .8, .7], 3))
        result = compare.compare(self.request, cosine)
        self.assertEqual([r["doc"]["id"] for r in result["vector"]], ["1", "2"])
        best = result["hybrid"][0]
        self.assertEqual(best["doc"]["id"], "2")
        self.assertAlmostEqual(best["rrf"], 1/61 + 1/62)
        self.assertIsNone(result["hybrid"][1]["bmRank"])
        other = compare.compare(dict(self.request, query="双击", topK=1), cosine)
        self.assertEqual(result["snapshot"], other["snapshot"])
        self.assertEqual(len(other["hybrid"]), 1)
        self.assertEqual(other["hybrid"][0]["bmDoc"]["member"]["code"], "double-click")

    def test_no_keyword_hit(self):
        cosine = Mock(return_value=([.1, .1, .1], 0))
        result = compare.compare(dict(self.request, query="ZZZZ"), cosine)
        self.assertEqual(result["vector"], result["hybrid"])
        self.assertTrue(all(r["bmRank"] is None for r in result["hybrid"]))

    @patch("compare.perf_counter", side_effect=[1, 2, 5, 6, 8])
    def test_timings_are_exclusive(self, clock):
        cosine = Mock(return_value=([.9, .8, .7], 0))
        result = compare.compare(self.request, cosine)
        stages = result["stages"]
        self.assertEqual([s["name"] for s in stages],
                         ["documents", "rank", "bm25", "rrf"])
        self.assertEqual([s["ms"] for s in stages], [1000, 3000, 1000, 2000])
        self.assertEqual(result["vectorMs"], 3000)
        self.assertEqual(result["extraMs"], 3000)

    def test_price_is_not_an_embedding_input(self):
        before = list(compare.chunks(self.products))
        self.products[0]["priceFen"] = 9900
        self.assertEqual(list(compare.chunks(self.products)), before)

    def test_empty_and_invalid(self):
        for change in [dict(products=[]), dict(query=" "), dict(topK=0), dict(topK=11)]:
            with self.assertRaises(ValueError):
                compare.compare(dict(self.request, **change), Mock())

    def test_no_silent_fallback(self):
        cosine = Mock(side_effect=OSError("model unavailable"))
        with self.assertRaises(OSError):
            compare.compare(self.request, cosine)

    def test_family_details_keep_source_and_cover_long_images(self):
        text = "静" * 319 + "静态人体存在" + "动" * 310
        page = dict(text=text, position=8, imageHash="b" * 64, url="https://example.org/8")
        product = dict(self.products[0], family="开关系列", shopDigest="a" * 64,
                       details=[dict(text="系列卖点", url="https://example.org/product"),
                                page, page, dict(page, text="  ")])
        docs = list(compare.chunks([product]))
        self.assertEqual(len(docs), 6)
        self.assertIn("member", docs[-1])
        self.assertNotIn("member", docs[1])
        self.assertNotIn("position", docs[1]["detail"])
        self.assertEqual([d["detail"]["offset"] for d in docs[2:5]], [0, 280, 560])
        self.assertIn("静态人体存在", docs[3]["text"])
        self.assertTrue(docs[4]["text"].endswith(text[560:]))
        self.assertEqual(docs[2]["detail"]["url"], page["url"])
        self.assertEqual(docs[2]["detail"]["shopDigest"], product["shopDigest"])
        self.assertEqual(docs[2]["detail"]["position"], 8)
