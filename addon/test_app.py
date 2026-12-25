"""Exercise private storage, consent gates and advisory calculations without hardware."""

import json
import os
import secrets
import ssl
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import app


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


if __name__ == "__main__":
    unittest.main()
