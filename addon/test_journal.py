"""Accelerated two-week retention and command attribution."""

import sqlite3
import tempfile
import time
import unittest
from contextlib import closing
from pathlib import Path
import journal


class Journal(unittest.TestCase):
    def test_retention_and_attribution(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            now = int(time.time())
            for day in range(16, 0, -1):
                journal.write(root, "forecast", {"info": "insufficient data", "watts": 1400}, now=now - day * 86400)
            journal.write(root, "LPC decision", [True, True, 3000], now=now - 20)
            journal.write(root, "lease confirmed", ["acquire", 3000], now=now - 10)
            journal.write(root, "lease confirmed", ["renew", 3000], now=now - 5)
            journal.write(root, "unavailable", {}, now=now)
            journal.write(root, "unknown", {}, now=now)
            rows = journal.read(root, now=now)
            self.assertEqual(len([r for r in rows if r[1] == "forecast"]), 14)
            self.assertEqual(len([r for r in rows if r[1] == "lease confirmed" and r[2][0] == "acquire"]), 1)
            self.assertEqual(rows[0][1], "unavailable")
            self.assertEqual(len(rows), 18)
            self.assertEqual(journal.read(root, now=now + journal.WINDOW + 1), [])

    def test_samples(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            now = 1_800_000_000
            for offset, watts in ((0, 1000), (5, 3000), (65, 2000)):
                journal.sample(root, watts, now=now + offset)
            self.assertEqual(journal.samples(root, now), [[now, 1000, 3000], [now + 60, 2000, 2000]])
            self.assertEqual(journal.samples(root, now + 60), [[now + 60, 2000, 2000]])
            self.assertEqual(journal.samples(root, now + 120), [])
            with closing(sqlite3.connect(root / "journal.db")) as db:
                self.assertEqual(db.execute("SELECT total,n FROM samples WHERE minute=?", (now,)).fetchone(), (4000, 2))
            for bad in (-1, 1500.5, "1500", True, None):
                with self.assertRaises(ValueError):
                    journal.sample(root, bad, now=now)
            journal.sample(root, 1500, now=now + journal.SAMPLE_WINDOW + 3600)
            self.assertEqual(journal.samples(root, now - 1), [[now + journal.SAMPLE_WINDOW + 3600, 1500, 1500]])
            journal.prune(root)
            self.assertEqual(journal.samples(root, now - 1), [[now + journal.SAMPLE_WINDOW + 3600, 1500, 1500]])
            base = now + journal.SAMPLE_WINDOW + 7200 + 30
            for i in range(1445):
                journal.sample(root, 1000 + i % 7, now=base + i * 60)
            self.assertEqual(len(journal.samples(root, 0)), 1440)

    def test_read_without_events(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            journal.sample(root, 1500, now=1_800_000_400)
            self.assertEqual(journal.read(root, now=1_800_000_400), [])
            journal.write(root, "unavailable", {}, now=1_800_000_400)
            self.assertEqual(len(journal.read(root, now=1_800_000_400)), 1)

    def test_prune_without_samples(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            journal.write(root, "unavailable", {}, now=1_800_000_000)
            journal.prune(root)
            self.assertEqual(journal.samples(root, 0), [])
