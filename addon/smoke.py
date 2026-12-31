"""Run in a disposable network namespace with a synthetic Supervisor address."""

import http.client
import json
import os
import tempfile
import threading
import time
from pathlib import Path
import sys
import app


def request(path, data=None, token=None, ingress=True):
    source = ("172.30.32.2" if ingress else "127.0.0.1", 0)
    conn = http.client.HTTPConnection("127.0.0.1", server.server_port, source_address=source, timeout=10)
    try:
        conn.request(
            "GET" if data is None else "POST",
            path,
            json.dumps(data) if data is not None else None,
            {"X-Bridge-CSRF": token} if token else {},
        )
        resp = conn.getresponse()
        return resp.status, resp.read()
    finally:
        conn.close()


os.umask(0o077)
app.BINARY = sys.argv[1]
with tempfile.TemporaryDirectory() as temp:
    app.ROOT = Path(temp)
    server = app.ThreadingHTTPServer(("127.0.0.1", 0), app.Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        assert request("/", ingress=False)[0] == 403
        assert request("/state", ingress=False)[0] == 403
        assert app.TOKEN.encode() in request("/")[1]
        for path in ("/journal", "/plan", "/setup", "/history", "/rotate", "/stop", "/reset"):
            assert request(path, {"name": "wp0"})[0] == 403, path
            assert request(path, {"name": "wp0"}, "x" * 43)[0] == 403, path
            assert request(path, {"name": "wp0"}, app.TOKEN, ingress=False)[0] == 403, path
            assert request(path, "x" * 33000, app.TOKEN)[0] == 400, path
        for i in range(2):
            assert (
                request("/setup", dict(name=f"wp{i}", port=4712 + i, interface="test0", mode="discover"), app.TOKEN)[0]
                == 200
            )
        for _ in range(60):
            rows = json.loads(request("/state")[1])
            if len({r["ski"] for r in rows if r["ski"]}) == 2:
                break
            time.sleep(0.25)
        else:
            raise RuntimeError("Two SHIP identities did not start")
        print("Isolated ingress and two SHIP workers started")
        for r in rows:
            assert request("/stop", dict(name=r["name"]), app.TOKEN)[0] == 200
        assert not app.RUN
    finally:
        server.shutdown()
        for folder in list(app.RUN):
            app.stop(folder)
