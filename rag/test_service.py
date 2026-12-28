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
        self.runtime.cosine.return_value = ([.9], 0)
        self.client = self.enterContext(TestClient(service.app))
        self.client.headers["X-HomePilot"] = "admin"
        self.payload = dict(query="开关", topK=1, products=[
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
        self.assertEqual(self.runtime.cosine.call_count, 2)

    def test_invalid_inputs_do_not_sync(self):
        for change in [dict(products=[]), dict(query=" "), dict(topK=11), dict(products=[{}])]:
            self.assertEqual(self.client.post("/search", json=dict(self.payload, **change)).status_code, 422)
        self.assertEqual(self.client.post("/embed", json={"texts": [" "]}).status_code, 422)
        self.assertEqual(self.client.post("/search", json=self.payload,
                                          headers={"Origin": "http://other.test"}).status_code, 403)
        self.runtime.cosine.assert_not_called()

    def test_failed_query_releases_slot(self):
        self.runtime.cosine.side_effect = [OSError("internal failure"), ([.9], 0)]
        response = self.client.post("/search", json=self.payload)
        self.assertEqual(response.status_code, 503)
        self.assertNotIn("internal failure", response.text)
        self.assertEqual(self.client.post("/search", json=self.payload).status_code, 200)
