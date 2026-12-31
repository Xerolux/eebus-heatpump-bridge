"""Exercise private storage, consent gates and advisory calculations without hardware."""

import json
import os
import secrets
import sqlite3
import ssl
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import patch

import app
import journal


class Lab(unittest.TestCase):
    def setUp(self):
        old = os.umask(0o077)
        self.addCleanup(os.umask, old)
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = patch.object(app, "ROOT", Path(temp.name))
        root.start()
        self.addCleanup(root.stop)
        self.fields = dict(name="lab", port=4712, mode="discover")

    @patch.object(app, "launch")
    @patch.object(app, "preflight")
    def test_isolation(self, preflight, launch):
        if os.name == "nt":
            self.skipTest("requires POSIX private file permissions")
        app.configure(self.fields)
        folder = app.directory("lab")
        self.assertNotIn("experimental_4108", json.loads((folder / "config.json").read_text()))
        with self.assertRaises(ValueError):
            app.configure(dict(self.fields, name="other"))
        app.configure(dict(self.fields, name="other", port=4713))
        self.assertEqual(len(app.overview()), 2)
        with self.assertRaises(ValueError):
            app.directory("../bad")
        app.stop(folder, True)
        data = dict(
            self.fields,
            mode="lpc_control",
            origin="https://ha.example.org",
            entry="test",
            min=2500,
            max=3200,
            nominal=8000,
            peer="b" * 40,
            read=secrets.token_urlsafe(32),
            control=secrets.token_urlsafe(32),
            mtls=True,
        )
        for override in (
            {},
            {"consent": "4108", "min": 3500},
            {"consent": "4108", "control": data["read"]},
            {"consent": "4108", "origin": "http://ha.example.org"},
        ):
            with self.assertRaises(ValueError):
                app.configure({**data, **override})
        app.configure(dict(data, consent="4108"))
        self.assertEqual((folder / "read.key").stat().st_mode & 0o777, 0o600)
        self.assertEqual(launch.call_count, 3)
        for k in ("read", "control"):
            self.assertNotIn(data[k], json.dumps(app.overview()))
        app.stop(folder, True)
        self.assertFalse((folder / "control.key").exists())

    @patch.object(app.http.client, "HTTPSConnection")
    def test_preflight(self, connect):
        args = dict(
            origin="https://ha.example.org",
            entry="test",
            min=0,
            max=3200,
            mode="lpc_control",
            read="read",
            control="control",
        )
        conn = connect.return_value
        reply = conn.getresponse.return_value
        reply.status = 200
        ready = dict(limit_w=3200, release_pending=False, lease_protocol=1)
        for changes in ({}, {"release_pending": True}, {"owned_limit_w": 3100}, {"limit_w": 4200}):
            reply.read.side_effect = [json.dumps(dict(electrical_power_w=2000)), json.dumps({**ready, **changes})]
            if changes:
                with self.assertRaises(ValueError):
                    app.preflight(app.ROOT, args)
            else:
                app.preflight(app.ROOT, args)
        self.assertTrue(all(call.args[0] == "GET" for call in conn.request.call_args_list))

    def test_rotation(self):
        folder = app.ROOT
        app.rotate(folder)
        pem = folder / "identity.pem"
        initial = pem.read_bytes()
        app.rotate(folder)
        self.assertEqual(initial, pem.read_bytes())
        pem.unlink()
        app.rotate(folder)
        self.assertNotEqual(initial, pem.read_bytes())
        ssl.create_default_context().load_cert_chain(pem)
        app.openssl(folder, "verify", "-purpose", "sslclient", "-CAfile", "client-ca.pem", "identity.pem")

    def test_advice(self):
        values = dict(
            minimum=10,
            elapsed=10,
            demand=2,
            buffer=5,
            pump=2000,
            bivalent=1000,
            cap=2500,
            pvnow=3000,
            pvlater=1000,
            basenow=0,
            baselater=0,
            batterynow=0,
            batterylater=1000,
            thornow=0,
            thorlater=0,
            pricenow=30,
            pricelater=20,
            outside=5,
            frost=0,
        )
        for changes, text in [
            ({}, "Vorwärmen"),
            ({"limited": True}, "LPC"),
            ({"thornow": 2000}, "Später"),
            ({"elapsed": 1}, "9 min"),
            ({"defrost": True}, "Abtauung"),
            ({"outside": -1}, "Wärmebedarf"),
            ({"dhw": True}, "Wärmebedarf"),
        ]:
            self.assertIn(text, app.plan({**values, **changes}))
        with self.assertRaises(ValueError):
            app.plan(dict(values, priceNow=10, pvnow="NaN"))


class Gates(unittest.TestCase):
    """Every POST path is gated by source address, token and field types."""

    @classmethod
    def setUpClass(cls):
        import threading
        from http.server import ThreadingHTTPServer

        old = os.umask(0o077)
        cls.addClassCleanup(os.umask, old)
        temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(temp.cleanup)
        change = patch.object(app, "ROOT", Path(temp.name))
        change.start()
        cls.addClassCleanup(change.stop)
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), app.Handler)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.addClassCleanup(cls.server.server_close)
        cls.addClassCleanup(cls.server.shutdown)

    def request(self, path, data=None, token=None, ingress=True):
        import http.client

        body = None if data is None else data if isinstance(data, bytes) else json.dumps(data)
        with patch.object(app, "INGRESS", "127.0.0.1" if ingress else "192.0.2.9"):
            conn = http.client.HTTPConnection("127.0.0.1", self.server.server_port, timeout=10)
            try:
                conn.request("GET" if body is None else "POST", path, body, {"X-Bridge-CSRF": token} if token else {})
                response = conn.getresponse()
                return response.status, response.read()
            finally:
                conn.close()

    def test_source_and_token_gates(self):
        self.assertEqual(app.INGRESS, "172.30.32.2")
        self.assertEqual(self.request("/", ingress=False)[0], 403)
        self.assertEqual(self.request("/state", ingress=False)[0], 403)
        self.assertIn(app.TOKEN.encode(), self.request("/")[1])
        for path in ("/journal", "/plan", "/setup", "/history", "/rotate", "/stop", "/reset"):
            self.assertEqual(self.request(path, {"name": "lab"})[0], 403, path)
            self.assertEqual(self.request(path, {"name": "lab"}, "x" * 43)[0], 403, path)
            self.assertEqual(self.request(path, {"name": "lab"}, app.TOKEN, ingress=False)[0], 403, path)
        (app.ROOT / "gone").mkdir()
        self.assertEqual(self.request("/reset", {"name": "gone"}, app.TOKEN)[0], 200)
        self.assertEqual(self.request("/reset", {"name": "lab"}, app.TOKEN)[0], 400)  # no such plant: the event write fails, nothing is created

    def test_field_types(self):
        status, _ = self.request("/journal", ["lab"], app.TOKEN)
        self.assertEqual(status, 400)
        self.assertEqual(self.request("/journal", {"name": ["lab"]}, app.TOKEN)[0], 400)
        for bad in ({"ca": []}, {"ca": None}, {"origin": 1}, {"peer": ["a" * 40]}, {"max": 3200.5}, {"max": True}, {"port": "4712 "}):
            fields = dict(name="badtypes", port=4712, mode="lpc_shadow", origin="https://ha.example.org", entry="t", peer="a" * 40,
                          read="r" * 43, min=0, max=3200, nominal=8000, ca="", consent="", control="", interface="")
            with patch.object(app, "preflight"), self.assertRaises(ValueError):
                app.configure({**fields, **bad})

    def test_constant_time_comparison(self):
        import hmac
        import inspect

        self.assertIn("compare_digest", inspect.getsource(app.Handler.do_POST))

    def test_history(self):
        folder = app.ROOT / "hist"
        folder.mkdir()
        now = int(time.time())
        journal.sample(folder, 1000, now=now - 120)
        journal.sample(folder, 2000, now=now - 60)
        self.assertEqual(self.request("/history", {"name": "hist", "since": now - 3600}, app.TOKEN)[0], 200)
        self.assertEqual(json.loads(self.request("/history", {"name": "hist", "since": now - 3600}, app.TOKEN)[1]),
                         {"samples": [[now - 120 - (now - 120) % 60, 1000, 1000], [now - 60 - (now - 60) % 60, 2000, 2000]]})
        cutoff = now - 60 - (now - 60) % 60
        self.assertEqual(json.loads(self.request("/history", {"name": "hist", "since": cutoff}, app.TOKEN)[1])["samples"],
                         [[cutoff, 2000, 2000]])
        self.assertEqual(json.loads(self.request("/history", {"name": "absent", "since": now - 60}, app.TOKEN)[1]), {"samples": []})
        lean = app.ROOT / "lean"
        lean.mkdir()
        journal.write(lean, "unavailable", {}, now=int(time.time()))
        status, body = self.request("/history", {"name": "lean", "since": now - 60}, app.TOKEN)
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body), {"samples": []})
        for since in (now + 3600, now - 90000, True, "yesterday", None):
            self.assertEqual(self.request("/history", {"name": "hist", "since": since}, app.TOKEN)[0], 400)
        self.assertEqual(self.request("/history", {"name": "../x", "since": now}, app.TOKEN)[0], 400)

    def test_history_at_retention_boundary(self):
        folder = app.ROOT / "edge"
        folder.mkdir()
        base = 1_800_000_360
        journal.sample(folder, 1000, now=base - 86400)
        with patch.object(app.time, "time", return_value=base + 0.9):
            status, body = self.request("/history", {"name": "edge", "since": base - 86400}, app.TOKEN)
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body), {"samples": [[base - 86400, 1000, 1000]]})

    def test_history_errors(self):
        folder = app.ROOT / "err"
        folder.mkdir()
        now = int(time.time())
        self.assertEqual(self.request("/history", {"name": "err", "since": 1.5}, app.TOKEN)[0], 400)
        with patch.object(journal, "samples", side_effect=sqlite3.Error("locked")):
            self.assertEqual(self.request("/history", {"name": "err", "since": now - 60}, app.TOKEN)[0], 503)


class Types(unittest.TestCase):
    def test_helpers(self):
        self.assertEqual(app.text({"a": "x"}, "a"), "x")
        self.assertEqual(app.number({"n": "4712"}, "n"), 4712)
        self.assertEqual(app.number({"n": 5}, "n"), 5)
        self.assertEqual(app.text({}, "a", "d"), "d")
        for data, key in (({"a": 1}, "a"), ({}, "a"), ({"a": None}, "a")):
            with self.assertRaises(ValueError):
                app.text(data, key)
        for value in (True, 1.5, "4712 ", "-1", "١٢٣", "123456"):
            with self.assertRaises(ValueError):
                app.number({"n": value}, "n")
        with self.assertRaises(ValueError): app.number({}, "n")
        with self.assertRaises(ValueError):
            app.text({"a": 1}, "a", "d")


class Store(unittest.TestCase):
    """Invalid readings never latch journal_fault; storage faults do."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = patch.object(app, "ROOT", Path(temp.name))
        root.start()
        self.addCleanup(root.stop)
        self.folder = app.ROOT
        app.RUN[self.folder] = {}
        self.addCleanup(app.RUN.pop, self.folder, None)

    def test_store(self):
        app.store(self.folder, None)
        self.assertNotIn("journal_fault", app.RUN[self.folder])
        self.assertEqual(journal.samples(self.folder, 0), [])
        with patch.object(app.time, "time", return_value=1_800_000_005):
            app.store(self.folder, 1500)
        self.assertEqual(journal.samples(self.folder, 0), [[1_800_000_000, 1500, 1500]])
        self.assertNotIn("journal_fault", app.RUN[self.folder])
        with patch.object(app.journal, "sample", side_effect=OSError):
            app.store(self.folder, 1500)
        self.assertTrue(app.RUN[self.folder]["journal_fault"])


if __name__ == "__main__":
    unittest.main()
