import importlib.util
import io
import json
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("bridge", Path(__file__).with_name("browser-crm-report.py"))
bridge = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bridge)

def check(job="a"*24, status="completed"):
    return {"request_id": job, "action": "scenario", "status": status,
            "host": "private.example.org", "detail": "test-private-page"}

class Reply(io.BytesIO):
    status = 201

class FakeOpener:
    def __init__(self):
        self.requests = []
    def open(self, request, timeout):
        self.requests.append(request)
        return Reply(b'{"data":{"id":42}}')

class BridgeTest(unittest.TestCase):
    def test_payload_omits_website_data(self):
        p = bridge.build_payload({"version": 2, "action": "multi_site_qa", "checks": [check(),check("b"*24,"failed")]})
        self.assertEqual(p["priority"], "high")
        self.assertIn("2 executed site checks, 1 failed", p["description"])
        self.assertNotIn("private", json.dumps(p))
    def test_duplicate_and_nonterminal_rejected(self):
        for checks in ([check(),check()], [check(status="running")], []):
            with self.assertRaises(ValueError):
                bridge.build_payload({"version": 2,"action":"multi_site_qa","checks":checks})
    def test_submit_wiring(self):
        opener = FakeOpener()
        p = bridge.build_payload(check())
        self.assertEqual(bridge.submit_payload(p,7,31,"nbdir_fake-test-only",opener),42)
        r, = opener.requests
        self.assertEqual(r.full_url,"https://os.nabuxai.com/api/os/v1/projects/31/tasks")
        self.assertEqual(r.get_method(),"POST")
        self.assertEqual(r.get_header("X-business-id"),"7")
        self.assertEqual(r.get_header("Authorization"),"Bearer nbdir_fake-test-only")
        self.assertEqual(json.loads(r.data),p)
    def test_bad_token_never_sends(self):
        opener = FakeOpener()
        with self.assertRaises(ValueError):
            bridge.submit_payload(bridge.build_payload(check()),7,31,"bad-token",opener)
        self.assertEqual(opener.requests,[])
    def test_no_redirect(self):
        self.assertIsNone(bridge.NoRedirect().redirect_request(None,None,302,"Found",{},"https://other.example"))
if __name__ == "__main__":
    unittest.main()
