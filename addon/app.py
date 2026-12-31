"""Private Supervisor ingress dashboard. No Home Assistant token required."""

import json
import live
import journal
import sqlite3
import http.client
import hmac
import ssl
import os
import re
import secrets
import signal
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit
from planner import plan

BINARY = "/bridge"
ROOT = Path("/data/plants")
TOKEN = secrets.token_urlsafe(32)
INGRESS = "172.30.32.2"
LOCK = threading.RLock()
RUN = {}
UI = Path(__file__).with_name("index.html")
SKI = r"[0-9a-f]{40}"


def save(path, data):
    tmp = path.with_suffix(".writing")
    tmp.write_text(data, encoding="utf8")
    tmp.replace(path)


def openssl(folder, *args):
    subprocess.run(
        ["openssl", *args],
        cwd=folder,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        timeout=10,
        check=True,
    )


def rotate(folder):
    # The dedicated issuer never leaves private app storage.
    if not (folder / "client-ca.pem").exists():
        openssl(
            folder,
            "req",
            "-new",
            "-x509",
            "-newkey",
            "ec",
            "-pkeyopt",
            "ec_paramgen_curve:prime256v1",
            "-nodes",
            "-days",
            "1825",
            "-subj",
            "/CN=EEBUS-local-issuer",
            "-addext",
            "basicConstraints=critical,CA:TRUE",
            "-keyout",
            "issuer.key",
            "-out",
            "client-ca.pem",
        )
    if (folder / "identity.pem").exists():
        try:
            openssl(folder, "x509", "-checkend", "604800", "-noout", "-in", "identity.pem")
            return
        except subprocess.CalledProcessError:
            pass
    openssl(
        folder,
        "req",
        "-new",
        "-newkey",
        "ec",
        "-pkeyopt",
        "ec_paramgen_curve:prime256v1",
        "-nodes",
        "-subj",
        "/CN=EEBUS-client",
        "-keyout",
        "next.key",
        "-out",
        "client.csr",
    )
    save(folder / "usage", "extendedKeyUsage=clientAuth\nbasicConstraints=critical,CA:FALSE\n")
    openssl(
        folder,
        "x509",
        "-req",
        "-in",
        "client.csr",
        "-CA",
        "client-ca.pem",
        "-CAkey",
        "issuer.key",
        "-CAcreateserial",
        "-days",
        "30",
        "-extfile",
        "usage",
        "-out",
        "next.crt",
    )
    save(folder / "identity.pem", (folder / "next.crt").read_text() + (folder / "next.key").read_text())
    (folder / "next.key").unlink()


_MISSING = object()


def text(data, key, default=_MISSING):
    value = data.get(key, _MISSING)
    if value is _MISSING:
        if default is _MISSING:
            raise ValueError
        return default
    if not isinstance(value, str):
        raise ValueError
    return value


def number(data, key, digits=5):
    value = data.get(key)
    if isinstance(value, bool) or not isinstance(value, (int, str)) or not re.fullmatch(r"[0-9]{1,%d}" % digits, str(value)):
        raise ValueError
    return int(value)


def directory(name):
    if not re.fullmatch(r"[a-z][a-z0-9_-]{0,23}", name):
        raise ValueError
    return ROOT / name


def preflight(folder, data):
    ca = text(data, "ca", "").strip()
    ctx = ssl.create_default_context(cadata=ca or None)
    if data.get("mtls"):
        ctx.load_cert_chain(folder / "identity.pem")

    def check(endpoint, header, key):
        conn = live.connection(text(data, "origin"), ctx)
        try:
            conn.request("GET", f"/api/idm_heatpump/bridge/v1/{text(data, 'entry')}/{endpoint}", headers={header: key})
            response = conn.getresponse()
            if response.status != 200:
                raise ValueError
            row = json.loads(response.read(4097))
            if not isinstance(row, dict):
                raise ValueError
            return row
        finally:
            conn.close()

    reading = check("power", "X-IDM-Bridge-Key", text(data, "read")).get("electrical_power_w")
    if type(reading) is not int or reading < 0:
        raise ValueError
    if data["mode"] == "lpc_control":
        challenge = check("limit", "X-IDM-Control-Key", text(data, "control"))
        high = number(data, "max")
        low = number(data, "min") or high
        if (
            challenge.get("limit_w") != high
            or challenge.get("min_limit_w", high) != low
            or challenge.get("release_pending") is not False
            or challenge.get("owned_limit_w") is not None
            or challenge.get("lease_protocol") != 1
        ):
            raise ValueError


def configure(data):
    folder = directory(text(data, "name"))
    port = number(data, "port")
    if not 1024 <= port <= 65535 or port == 8099:
        raise ValueError
    for other in ROOT.glob("*/config.json"):
        cfg = json.loads(other.read_text())
        if other.parent != folder and (
            cfg["eebus"]["port"] == port
            or (data.get("entry") and cfg.get("idm_bridge", {}).get("entry_id") == data["entry"])
        ):
            raise ValueError
    bus = {"port": port, "identity_file": str(folder / "ship.pem")}
    if interface := text(data, "interface", ""):
        if not re.fullmatch(r"[a-zA-Z0-9._-]{1,15}", interface):
            raise ValueError
        bus["interfaces"] = [interface]
    config = {"plant_id": folder.name, "mode": "observe_only", "poll_interval": "5s", "eebus": bus}
    files = {}
    local = data["mode"] == "idm_read"
    features = {"forecast": False, "rotation": data.get("rotation") == "on"}
    if data.get("live") == "on":
        raise ValueError
    if features["rotation"] and (data["mode"] == "discover" or (text(data, "origin") != live.LOCAL and not data.get("mtls"))):
        raise ValueError
    if data["mode"] == "discover":
        config["simulator"] = {"electrical_power_w": 0}
    else:
        mode = data["mode"]
        if mode not in ("idm_read", "lpc_shadow", "lpc_control"):
            raise ValueError
        url = urlsplit(text(data, "origin"))
        if (
            (url.scheme != "https" and not (local and text(data, "origin") == live.LOCAL and not data.get("mtls")))
            or not url.hostname
            or url.username is not None
            or url.query
            or url.fragment
            or url.path not in ("", "/")
        ):
            raise ValueError
        if not re.fullmatch("[a-zA-Z0-9_-]{1,80}", text(data, "entry")) or (
            not local and not re.fullmatch(SKI, text(data, "peer"))
        ):
            raise ValueError
        if not re.fullmatch("[a-zA-Z0-9_-]{43}", text(data, "read")):
            raise ValueError
        if not local:
            limit, minimum, nominal = (number(data, "max"), number(data, "min"), number(data, "nominal"))
            if not 1000 <= limit <= min(20000, nominal) or (minimum and not 1000 <= minimum <= limit):
                raise ValueError
            bus.update(
                peer_ski=text(data, "peer"),
                lpc=dict(
                    status_dir=str(folder / "status"),
                    nominal_w=nominal,
                    min_w=minimum,
                    failsafe_w=limit,
                    failsafe_duration="2h",
                ),
            )
            config["mode"] = mode
        ha = config["idm_bridge"] = dict(url=data["origin"], entry_id=text(data, "entry"), key_file=str(folder / "read.key"))
        files["read.key"] = text(data, "read")
        if text(data, "ca", "").strip():
            if "PRIVATE" in text(data, "ca") or not text(data, "ca").strip().startswith("-----BEGIN CERTIFICATE-----"):
                raise ValueError
            files["server-ca.pem"] = text(data, "ca").strip() + "\n"
            ha["ca_file"] = str(folder / "server-ca.pem")
        if data.get("mtls"):
            if not (folder / "client-ca.pem").exists():
                raise ValueError
            ha.update(client_cert_file=str(folder / "identity.pem"), client_key_file=str(folder / "identity.pem"))
        if mode == "lpc_control":
            if (
                text(data, "consent") != "4108"
                or not re.fullmatch("[a-zA-Z0-9_-]{43}", text(data, "control"))
                or text(data, "control") == text(data, "read")
            ):
                raise ValueError
            files["control.key"] = data["control"]
            config["experimental_4108"] = dict(enabled=True, control_key_file=str(folder / "control.key"))
    if folder in RUN or (folder / "config.json").exists():
        raise ValueError
    folder.mkdir(exist_ok=True)
    (folder / "status").mkdir(exist_ok=True)
    rotate(folder)
    if files:
        preflight(folder, data)
    for name, value in files.items():
        save(folder / name, value)
    save(folder / "features.json", json.dumps(features))
    save(folder / "config.json", json.dumps(config))
    launch(folder)


def history(folder):
    path = folder / "events.json"
    return json.loads(path.read_text()) if path.exists() else []


EVENT_LOCK = threading.Lock()


def record(folder, kind, data):
    try:
        journal.write(folder, kind, data)
    except (OSError, ValueError, sqlite3.Error):
        if folder in RUN:
            RUN[folder]["journal_fault"] = True


def store(folder, watts):
    if type(watts) is not int or watts < 0:
        return
    try:
        journal.sample(folder, watts, now=int(time.time()))
    except (OSError, sqlite3.Error):
        if folder in RUN:
            RUN[folder]["journal_fault"] = True


def event(folder, msg, detail=""):
    record(folder, msg, detail)
    with EVENT_LOCK:
        save(folder / "events.json", json.dumps((history(folder) + [[int(time.time()), msg, detail]])[-200:]))


def worker(folder, state):
    backoff = 2
    while not state["stop"].is_set():
        child = subprocess.Popen(
            [BINARY, "-config", str(folder / "config.json")],
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
            errors="replace",
        )
        state["child"] = child
        if state["stop"].is_set():
            child.terminate()
        for line in child.stdout:
            try:
                row = json.loads(line)
            except ValueError:
                continue
            msg = row.get("msg", "")
            peer = str(row.get("peer_ski", "")).lower()
            if msg == "ship started":
                state["ski"] = row.get("ski")
                backoff = 2
            elif msg == "ship peer discovered" and re.fullmatch(SKI, peer):
                if len(state["peers"]) < 64:
                    state["peers"][peer] = time.time()
            elif msg in ("ship connected", "ship disconnected"):
                state["connected"] = msg == "ship connected"
                event(folder, msg, peer[:40])
            elif msg == "LPC decision":
                event(folder, msg, [row.get("accepted"), row.get("active"), row.get("watts")])
            elif msg == "lease confirmed":
                event(folder, msg, [row.get("operation"), row.get("watts")])
            elif msg == "LPC state":
                event(folder, msg, [row.get("state"), row.get("cap_w")])
            elif msg == "plant observation":
                state["last"] = int(time.time())
                state["watts"] = row.get("electrical_power_w")
                store(folder, state["watts"])
            elif row.get("level") == "ERROR":
                event(folder, "Bridge error • check locally")
        child.wait()
        state["connected"] = False
        if state["stop"].is_set():
            break
        if state["mode"] == "lpc_control":
            event(folder, "Control stopped • inspect 4108")
            break
        if state["stop"].wait(backoff):
            break
        backoff = min(120, backoff * 2)


def maintain(folder, state, config, features):
    ha = config["idm_bridge"]
    for _ in range(10):
        if state.get("last") or state["stop"].wait(0.5):
            break
    next_key = 0
    while not state["stop"].is_set():
        now = time.monotonic()
        if features.get("rotation") is True and now >= next_key:
            next_key = now + 3600
            for control in [False, True] if config["mode"] == "lpc_control" else [False]:
                try:
                    if live.renew_key(folder, ha, control):
                        event(folder, "Control key renewed" if control else "Read key renewed")
                except (ValueError, OSError, http.client.HTTPException):
                    event(folder, "Key renewal deferred • inspect permission and lease")
        state["stop"].wait(30)


def launch(folder):
    mode = json.loads((folder / "config.json").read_text())["mode"]
    state = RUN[folder] = dict(mode=mode, stop=threading.Event(), peers={}, connected=False)
    state["thread"] = threading.Thread(target=worker, args=(folder, state), daemon=True)
    state["thread"].start()
    config = json.loads((folder / "config.json").read_text())
    path = folder / "features.json"
    features = json.loads(path.read_text()) if path.exists() else {}
    features["forecast"] = False
    state["features"] = features
    state["source"] = "idm_bridge" in config
    if state["source"] and any(features.values()):
        state["task"] = threading.Thread(target=maintain, args=(folder, state, config, features), daemon=True)
        state["task"].start()


def stop(folder, forget=False):
    state = RUN.get(folder)
    if state:
        state["stop"].set()
        child = state.get("child")
        if child and child.poll() is None:
            child.terminate()
        state["thread"].join(timeout=12)
        if state["thread"].is_alive():
            raise ValueError
        if "task" in state:
            state["task"].join(timeout=32)
            if state["task"].is_alive():
                raise ValueError
        RUN.pop(folder)
    if forget:
        for path in (
            "config.json",
            "features.json",
            "read.pending",
            "control.pending",
            "read.key",
            "control.key",
            "status/lpc-status.json",
        ):
            (folder / path).unlink(missing_ok=True)
        event(folder, "Stopped • verify release locally")


def overview():
    out = []
    for folder in sorted(ROOT.iterdir()):
        if not folder.is_dir():
            continue
        state = RUN.get(folder, {})
        file = folder / "status/lpc-status.json"
        status = (
            json.loads(file.read_text()) if file.exists() and time.time() - file.stat().st_mtime < 10 and state else {}
        )
        ca = folder / "client-ca.pem"
        out.append(
            dict(
                name=folder.name,
                mode=state.get("mode", "off"),
                connected=state.get("connected", False),
                running=bool(state and state["thread"].is_alive()),
                last=state.get("last"),
                source=state.get("source", False),
                watts=state.get("watts") if state.get("source") and time.time() - state.get("last", 0) < 30 else None,
                features=state.get("features", {}),
                journal_fault=state.get("journal_fault", False),
                ski=state.get("ski"),
                peers=[k for k, t in state.get("peers", {}).copy().items() if time.time() - t < 300],
                ca=ca.read_text() if ca.exists() else "",
                status=status,
                history=history(folder)[::-1],
            )
        )
    return out


class Handler(BaseHTTPRequestHandler):
    timeout = 8

    def log_message(self, *args):
        pass

    def send(self, data, content="application/json"):
        self.send_response(200)
        self.send_header("Content-Type", content + "; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header(
            "Content-Security-Policy",
            "default-src 'self'; style-src 'unsafe-inline'; script-src 'nonce-"
            + TOKEN
            + "'; base-uri 'none'; form-action 'none'",
        )
        self.end_headers()
        self.wfile.write(data.encode())

    def do_GET(self):
        if self.client_address[0] != INGRESS:
            return self.send_error(403)
        if self.path == "/state":
            with LOCK:
                return self.send(json.dumps(overview()))
        if self.path.split("?")[0] != "/":
            return self.send_error(404)
        self.send(UI.read_text().replace("__TOKEN__", TOKEN), "text/html")

    def deny(self):
        # Drain a small body first: closing a socket with unread data resets the
        # connection, and the client would never see the 403.
        try:
            n = int(self.headers.get("Content-Length", "0"))
        except ValueError:
            n = -1
        # Only the proxy needs a clean 403; other sources may see a reset.
        if self.client_address[0] == INGRESS and 0 < n <= 32768:
            self.rfile.read(n)
        self.send_error(403)

    def do_POST(self):
        if self.client_address[0] != INGRESS or not hmac.compare_digest(self.headers.get("X-Bridge-CSRF", "").encode(), TOKEN.encode()):
            return self.deny()
        try:
            n = int(self.headers["Content-Length"])
            if not 0 < n <= 32768:
                raise ValueError
            data = json.loads(self.rfile.read(n))
            if not isinstance(data, dict):
                raise ValueError
            with LOCK:
                if self.path == "/journal":
                    try:
                        return self.send(json.dumps(journal.read(directory(text(data, "name")))))
                    except (OSError, sqlite3.Error):
                        return self.send_error(503)
                if self.path == "/history":
                    since = number(data, "since", 12)
                    now = int(time.time())
                    if not 0 <= now - since <= journal.SAMPLE_WINDOW:
                        raise ValueError
                    try:
                        return self.send(json.dumps(dict(samples=journal.samples(directory(text(data, "name")), since))))
                    except (OSError, sqlite3.Error):
                        return self.send_error(503)
                if self.path == "/plan":
                    return self.send(json.dumps(plan(data)))
                if self.path == "/setup":
                    configure(data)
                elif self.path == "/rotate":
                    folder = directory(text(data, "name"))
                    state = RUN[folder]
                    if state["mode"] != "observe_only" or not state["source"] or not state["features"].get("rotation"):
                        raise ValueError
                    live.renew_key(folder, json.loads((folder / "config.json").read_text())["idm_bridge"], force=True)
                    event(folder, "Read key renewed")
                elif self.path == "/stop":
                    stop(directory(text(data, "name")), True)
                elif self.path == "/reset":
                    folder = directory(text(data, "name"))
                    if folder in RUN or (folder / "config.json").exists():
                        raise ValueError
                    (folder / "ship.pem").unlink(missing_ok=True)
                    event(folder, "SHIP identity removed")
                else:
                    return self.send_error(404)
            self.send("true")
        except (ValueError, TypeError, KeyError, OSError, http.client.HTTPException, subprocess.SubprocessError):
            self.send_error(400)


def renew():
    while True:
        time.sleep(3600)
        with LOCK:
            for db in ROOT.glob("*/journal.db"):
                try:
                    journal.prune(db.parent)
                except (OSError, sqlite3.Error):
                    continue
            for folder in RUN:
                try:
                    rotate(folder)
                except (OSError, subprocess.SubprocessError):
                    event(folder, "Certificate renewal failed")


def main():
    os.umask(0o077)
    ROOT.mkdir(exist_ok=True)
    http = ThreadingHTTPServer(("0.0.0.0", 8099), Handler)
    for old in ROOT.glob("*/events.json"):
        folder = old.parent
        if not (folder / "journal.db").exists():
            for ts, kind, detail in history(folder):
                try:
                    if kind == "Live forecast":
                        journal.write(
                            folder, "forecast", {"window": detail[0], "info": detail[1], "legacy": True}, now=ts
                        )
                    elif kind == "Live forecast unavailable":
                        journal.write(folder, "unavailable", {}, now=ts)
                    else:
                        journal.write(folder, kind, detail, now=ts)
                except (ValueError, IndexError, OSError, sqlite3.Error):
                    continue
    for config in ROOT.glob("*/config.json"):
        if json.loads(config.read_text())["mode"] == "lpc_control":
            stop(config.parent, True)
        else:
            launch(config.parent)
    threading.Thread(target=renew, daemon=True).start()
    signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=http.shutdown).start())
    try:
        http.serve_forever()
    finally:
        with LOCK:
            for folder in list(RUN):
                stop(folder)


if __name__ == "__main__":
    main()
