import unittest
from unittest.mock import patch

from fastapi.testclient import TestClient

import service


class ServiceTest(unittest.TestCase):
    def setUp(self):
        factory = self.enterContext(patch("service.Runtime"))
        self.factory = factory
        self.runtime = factory.return_value
        self.runtime.status = {"model": "test", "bgeDeltaMB": 123.45}
        self.runtime.encode.return_value = [[1., 0.]]
        self.runtime.index.search.return_value = {"stages": []}
        self.client = self.enterContext(TestClient(service.app))
        self.client.headers["X-HomePilot"] = "admin"
        self.payload = dict(query="开关", topK=1)
        self.build = dict(versions={"1": "v"}, products=[
            dict(id="1", name="开关", sku=None, model=None, url="", members=[])])

    def test_startup_is_shared_and_excluded_from_query(self):
        self.assertTrue(self.client.get("/health").json()["ready"])
        self.assertEqual(self.client.get("/status").json(), self.runtime.status)
        for _ in range(2):
            response = self.client.post("/search", json=self.payload)
            self.assertEqual(response.status_code, 200)
            result = response.json()
            self.assertEqual(result["startup"], self.runtime.status)
            self.assertNotIn("model", [s["name"] for s in result["stages"]])
        self.assertEqual(self.client.post("/embed", json={"texts": ["开关"]}).json()["vectors"], [[1., 0.]])
        self.factory.assert_called_once()
        self.assertEqual(self.runtime.index.search.call_count, 2)

    def test_invalid_inputs_do_not_sync(self):
        for change in [dict(products=[]), dict(query=" "), dict(topK=11), dict(products=[{}])]:
            self.assertEqual(self.client.post("/search", json=dict(self.payload, **change)).status_code, 422)
        self.assertEqual(self.client.post("/embed", json={"texts": [" "]}).status_code, 422)
        self.assertEqual(self.client.post("/search", json=self.payload,
                                          headers={"Origin": "http://other.test"}).status_code, 403)
        self.runtime.index.search.assert_not_called()

    def test_failed_query_releases_slot(self):
        self.runtime.index.search.side_effect = [OSError("internal failure"), {"stages": []}]
        response = self.client.post("/search", json=self.payload)
        self.assertEqual(response.status_code, 503)
        self.assertNotIn("internal failure", response.text)
        self.assertEqual(self.client.post("/search", json=self.payload).status_code, 200)

    def test_release_routing(self):
        for value in [-1, "2", True]:
            self.assertEqual(self.client.post("/search", json=dict(self.payload, release=value)).status_code, 422)
        with patch("service.vector_index.HybridIndex") as factory:
            index = factory.return_value
            index.active = None
            index.build.return_value = {"count": 1}
            index.search.return_value = {"stages": []}
            self.assertEqual(self.client.get("/index?release=2").json()["release"], 2)
            for path, body in [("/index", self.build), ("/search", self.payload)]:
                response = self.client.post(path, json=dict(body, release=2))
                self.assertEqual(response.json()["release"], 2)
            self.assertEqual([call.args[-1] for call in factory.call_args_list], [2, 2, 2])
            self.runtime.index.build.assert_not_called()
            self.runtime.index.search.assert_not_called()

    def test_build_is_explicit(self):
        self.runtime.index.build.return_value = {"count": 1}
        self.assertEqual(self.client.post("/index", json=self.build).status_code, 200)
        self.runtime.index.build.assert_called_once_with(self.build["products"], {"1": "v"})
        self.assertEqual(self.client.post("/index", json=dict(self.build, products=[])).status_code, 422)
        self.runtime.index.search.assert_not_called()

    def test_status_does_not_expose_evidence(self):
        self.runtime.index.active = None
        self.assertEqual(self.client.get("/index").json(), {"index": None, "busy": False})
        self.runtime.index.active = {"stats": {"count": 3}, "versions": {"private": "data"}}
        self.assertEqual(self.client.get("/index").json(), {"index": {"count": 3}, "busy": False})

    def test_details_require_source_and_pass_through_build_and_sync(self):
        page = dict(text="感知静态人体存在", url="https://example.org/1",
                    position=1, imageHash="b" * 64)
        product = dict(self.build["products"][0], family="人在传感器", shopDigest="a" * 64, details=[page])
        for invalid in [dict(product, family=""), dict(product, shopDigest="bad"),
                        dict(product, details=[dict(page, url="file:///bad")]),
                        dict(product, details=[dict(page, position=0)])]:
            self.assertEqual(self.client.post("/index", json=dict(self.build, products=[invalid])).status_code, 422)
        self.runtime.index.build.assert_not_called()
        self.runtime.index.build.return_value = {}
        self.runtime.index.sync.return_value = {"snapshot": "new"}
        versions = {"1": "v", "unchanged": "old"}
        self.runtime.index.active = {"versions": versions}
        body = dict(self.build, products=[product])
        self.assertEqual(self.client.post("/index", json=body).status_code, 200)
        self.runtime.index.build.assert_called_once_with([product], self.build["versions"])
        response = self.client.post("/sync", json=dict(body, batches=["1"]))
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json()["versions"], versions)
        self.assertEqual(response.json()["snapshot"], "new")
        self.runtime.index.sync.assert_called_once_with(["1"], [product], self.build["versions"])
