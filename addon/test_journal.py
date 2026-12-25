"""Accelerated two-week retention and command attribution."""

import tempfile
import time
import unittest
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
