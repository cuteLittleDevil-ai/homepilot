import unittest
from unittest.mock import patch

import compare


class CompareTest(unittest.TestCase):
    def setUp(self):
        member = dict(key="1", service="switch", kind="event", code="double-click", url="https://example.org")
        self.products = [
            dict(id="1", name="开关", sku="X01", model="a.b", url="", members=[member]),
            dict(id="2", name="插座", sku="X02", model="c.d", url="", members=[]),
        ]
        self.request = dict(query="x02", topK=2, products=self.products)

    @patch("compare.cosine", return_value=([.9, .8, .7], 3))
    def test_fusion_and_distinct_products(self, _):
        result = compare.compare(self.request)
        self.assertEqual([r["doc"]["id"] for r in result["vector"]], ["1", "2"])
        best = result["hybrid"][0]
        self.assertEqual(best["doc"]["id"], "2")
        self.assertAlmostEqual(best["rrf"], 1/61 + 1/62)
        self.assertIsNone(result["hybrid"][1]["bmRank"])
        other = compare.compare(dict(self.request, query="双击", topK=1))
        self.assertEqual(result["snapshot"], other["snapshot"])
        self.assertEqual(len(other["hybrid"]), 1)
        self.assertEqual(other["hybrid"][0]["bmDoc"]["member"]["code"], "double-click")

    @patch("compare.cosine", return_value=([.1, .1, .1], 0))
    def test_no_keyword_hit(self, _):
        result = compare.compare(dict(self.request, query="ZZZZ"))
        self.assertEqual(result["vector"], result["hybrid"])
        self.assertTrue(all(r["bmRank"] is None for r in result["hybrid"]))

    @patch("compare.cosine", return_value=([.9, .8, .7], 0))
    @patch("compare.perf_counter", side_effect=[1, 2, 5, 6, 8])
    def test_timings_are_exclusive(self, clock, cosine):
        result = compare.compare(self.request, started=0)
        stages = result["stages"]
        self.assertEqual([s["name"] for s in stages],
                         ["imports", "documents", "rank", "bm25", "rrf"])
        self.assertEqual([s["ms"] for s in stages], [1000, 1000, 3000, 1000, 2000])
        self.assertEqual(result["vectorMs"], 3000)
        self.assertEqual(result["extraMs"], 3000)

    def test_price_is_not_an_embedding_input(self):
        before = list(compare.chunks(self.products))
        self.products[0]["priceFen"] = 9900
        self.assertEqual(list(compare.chunks(self.products)), before)

    def test_empty_and_invalid(self):
        for change in [dict(products=[]), dict(query=" "), dict(topK=0), dict(topK=11)]:
            with self.assertRaises(ValueError):
                compare.compare(dict(self.request, **change))

    @patch("compare.cosine", side_effect=OSError("model unavailable"))
    def test_no_silent_fallback(self, _):
        with self.assertRaises(OSError):
            compare.compare(self.request)
