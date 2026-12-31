"""Default-off, stale inputs, scope separation and durable rotation."""

import hashlib
import json
import os
import secrets
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
import app
import live


class Live(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        change = patch.object(app, "ROOT", self.root)
        change.start()
        self.addCleanup(change.stop)
        self.cfg = {"url": live.LOCAL, "entry_id": "lab"}
        self.setup = dict(
            name="lab", mode="idm_read", port=4712, origin=live.LOCAL, entry="lab", read=secrets.token_urlsafe(32)
        )

    @patch.object(app, "launch")
    @patch.object(app, "preflight")
    @patch.object(app, "rotate")
    def test_explicit(self, *mocks):
        for changes in (
            dict(live="on"),
            dict(mode="lpc_control", live="on", ack="PROGNOSE"),
            dict(origin="http://example.org"),
        ):
            with self.assertRaises((ValueError, KeyError)):
                app.configure({**self.setup, **changes})
        app.configure(self.setup)
        folder = self.root / "lab"
        self.assertEqual(json.loads((folder / "features.json").read_text()), dict(forecast=False, rotation=False))
        self.assertNotIn("experimental_4108", json.loads((folder / "config.json").read_text()))
        app.stop(folder, True)
        with self.assertRaises(ValueError):
            app.configure(dict(self.setup, live="on", ack="PROGNOSE", rotation="on"))
        app.configure(dict(self.setup, rotation="on"))
        self.assertEqual(json.loads((folder / "features.json").read_text()), dict(forecast=False, rotation=True))

    def test_scope_and_expiry(self):
        if os.name == "nt":
            self.skipTest("requires POSIX private file permissions")
        key = secrets.token_urlsafe(32)
        with self.assertRaises(ValueError):
            live.call(self.cfg, "limit", key, control=True)
        with self.assertRaises(ValueError):
            live.call(self.cfg, "forecast", key, digest="invalid")
        path = self.root / "read.key"
        path.write_text(key)
        with patch.object(live, "call", side_effect=TimeoutError):
            self.assertFalse(live.renew_key(self.root, self.cfg))
            with self.assertRaises(TimeoutError):
                live.renew_key(self.root, self.cfg, force=True)
        self.assertEqual(path.read_text(), key)
        candidate = (self.root / "read.pending").read_text()
        with patch.object(live, "call", side_effect=[ValueError(401), {"electrical_power_w": 1100}]) as check:
            self.assertTrue(live.renew_key(self.root, self.cfg))
            self.assertEqual(check.call_args_list[0].kwargs["digest"], hashlib.sha256(candidate.encode()).hexdigest())
            self.assertEqual(check.call_args_list[1].args[1], "power")
        self.assertEqual(path.read_text(), candidate)
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)


    def test_no_forecast_calls(self):
        for endpoint in ("forecast", "prices"):
            with self.assertRaises(ValueError):
                live.call(self.cfg, endpoint, "unused")
