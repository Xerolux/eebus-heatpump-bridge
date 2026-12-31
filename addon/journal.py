"""Private, bounded observation journal. A weather window is never a command."""

import json
import sqlite3
import time
from contextlib import closing

WINDOW = 14 * 86400
KINDS = (
    "forecast",
    "unavailable",
    "lease confirmed",
    "LPC decision",
    "Bridge error • check locally",
    "Control stopped • inspect 4108",
    "Live forecast disabled",
    "Stopped • verify release locally",
)


SAMPLE_WINDOW = 86400
_SAMPLES = "CREATE TABLE IF NOT EXISTS samples (minute INTEGER PRIMARY KEY, lo INTEGER, hi INTEGER, total INTEGER, n INTEGER)"
_EVENTS = "CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY, ts INTEGER, kind TEXT, payload TEXT)"


def write(folder, kind, data, *, now=None):
    if kind not in KINDS:
        return
    now = int(time.time() if now is None else now)
    payload = json.dumps(data, allow_nan=False)
    if len(payload) > 4096:
        raise ValueError
    with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db, db:
        db.execute(_EVENTS)
        db.execute("INSERT INTO events(ts,kind,payload) VALUES(?,?,?)", (now, kind, payload))
        db.execute("DELETE FROM events WHERE ts < ? OR id <= (SELECT max(id) - 30000 FROM events)", (now - WINDOW,))


def prune(folder):
    if (folder / "journal.db").exists():
        with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db, db:
            db.execute(_SAMPLES)
            db.execute(_EVENTS)
            db.execute("DELETE FROM samples WHERE minute < ?", (int(time.time()) - SAMPLE_WINDOW,))
            db.execute("DELETE FROM events WHERE ts < ?", (int(time.time()) - WINDOW,))


def read(folder, *, now=None):
    if not (folder / "journal.db").exists():
        return []
    now = int(time.time() if now is None else now)
    with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db:
        return [
            [ts, kind, json.loads(payload)]
            for ts, kind, payload in db.execute(
                "SELECT ts,kind,payload FROM events WHERE ts BETWEEN ? AND ? ORDER BY ts DESC,id DESC",
                (now - WINDOW, now),
            )
        ]


def sample(folder, watts, *, now=None):
    """Aggregate readings into one-minute buckets. Gaps stay missing, never zero."""
    if type(watts) is not int or watts < 0:
        raise ValueError
    now = int(time.time() if now is None else now)
    minute = now - now % 60
    with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db, db:
        db.execute(_SAMPLES)
        db.execute(
            "INSERT INTO samples VALUES(?,?,?,?,1) ON CONFLICT(minute) DO UPDATE SET "
            "lo=min(lo,excluded.lo), hi=max(hi,excluded.hi), total=total+excluded.total, n=n+1",
            (minute, watts, watts, watts),
        )
        if minute % 3600 == 0:
            db.execute("DELETE FROM samples WHERE minute < ?", (now - SAMPLE_WINDOW,))


def samples(folder, since):
    if not (folder / "journal.db").exists():
        return []
    with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db:
        db.execute(_SAMPLES)
        return [
            list(row)
            for row in db.execute("SELECT minute,lo,hi FROM samples WHERE minute >= ? ORDER BY minute", (since - since % 60,))
        ]
