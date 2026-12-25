"""Read-only weather assessment and independent scoped key replacement."""

import hashlib
import http.client
import json
import math
import os
import secrets
import ssl
import time
import threading
from datetime import datetime
from urllib.parse import urlsplit

LOCAL = "http://127.0.0.1:8123"
INTERVAL = 30 * 86400


def connection(origin, context):
    if origin == LOCAL:
        return http.client.HTTPConnection("127.0.0.1", 8123, timeout=12)
    url = urlsplit(origin)
    if url.scheme != "https" or not url.hostname:
        raise ValueError
    return http.client.HTTPSConnection(url.hostname, url.port or 443, context=context, timeout=12)


def call(cfg, endpoint, key, *, control=False, digest=None):
    if endpoint not in ("forecast", "prices", "rotate", "power", "limit") or (digest is not None) != (
        endpoint == "rotate"
    ):
        raise ValueError
    if control and (cfg["url"] == LOCAL or not cfg.get("client_cert_file") or endpoint not in ("rotate", "limit")):
        raise ValueError
    context = ssl.create_default_context(cafile=cfg.get("ca_file"))
    if cfg.get("client_cert_file"):
        context.load_cert_chain(cfg["client_cert_file"], cfg["client_key_file"])
    conn = connection(cfg["url"], context)
    headers = {"X-IDM-Control-Key" if control else "X-IDM-Bridge-Key": key}
    if digest:
        headers["X-IDM-Next-Digest"] = digest
    try:
        conn.request(
            "POST" if digest else "GET", f"/api/idm_heatpump/bridge/v1/{cfg['entry_id']}/{endpoint}", headers=headers
        )
        response = conn.getresponse()
        if response.status != 200:
            raise ValueError(response.status)
        data = json.loads(response.read(32769))
        if not isinstance(data, dict):
            raise ValueError
        return data
    finally:
        conn.close()


_ROTATION_LOCK = threading.Lock()


def renew_key(folder, cfg, control=False, force=False):
    with _ROTATION_LOCK:
        return _renew_key(folder, cfg, control, force)


def _renew_key(folder, cfg, control, force):
    if cfg["url"] != LOCAL and not cfg.get("client_cert_file"):
        raise ValueError
    path = folder / ("control.key" if control else "read.key")
    pending = path.with_suffix(".pending")
    if not pending.exists() and not force and time.time() - path.stat().st_mtime < INTERVAL:
        return False
    old = path.read_text().strip()
    if not pending.exists():
        with os.fdopen(os.open(pending, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as file:
            file.write(secrets.token_urlsafe(32))
            file.flush()
            os.fsync(file.fileno())
    new = pending.read_text().strip()
    if len(new) != 43 or new == old:
        raise ValueError
    try:
        result = call(cfg, "rotate", old, control=control, digest=hashlib.sha256(new.encode()).hexdigest())
        if result.get("rotated") is not True:
            raise ValueError
    except ValueError as exc:
        # The previous acknowledgement may have been lost. Only promote a verified candidate.
        if exc.args != (401,):
            raise
        call(cfg, "limit" if control else "power", new, control=control)
    pending.replace(path)
    return True


def assess(data, prices=None):
    """Rank the next 24 hours by temperature, cloud cover and optional tariff."""
    readings = data["readings"]
    costs = {}
    for row in (prices or {}).get("hourly_prices", []):
        price = float(row["price"])
        if math.isfinite(price):
            costs[int(datetime.fromisoformat(row["start"]).timestamp() // 3600)] = price
    windows = []
    for row in data["hours"]:
        at = datetime.fromisoformat(row["time"])
        temp = float(row["temp"])
        cloud = float(row["cloud"])
        if (
            not at.tzinfo
            or not 0 <= at.timestamp() - time.time() <= 86400
            or not (-80 <= temp <= 60 and 0 <= cloud <= 100)
        ):
            continue
        windows.append((at, temp, cloud, costs.get(int(at.timestamp() // 3600))))
    if len(windows) < 3:
        raise ValueError
    tariff = all(item[3] is not None for item in windows)

    def score(item):
        at, temp, cloud, cost = item
        return temp - (cloud / 12 if 8 <= at.hour < 17 else 9) - (cost * 50 if tariff else 0)

    at, temp, cloud, cost = max(windows, key=score)
    missing = sorted(
        {"pv", "export", "soc", "heater", "thor", "battery", "runtime", "dhw_gap", "fault"} - readings.keys()
    )
    if data["lease"] is not None or data["pending"]:
        note = "LPC aktiv oder Freigabe offen"
    elif readings.get("fault") is True:
        note = "Störung gemeldet"
    elif missing:
        note = "Daten unvollständig · keine Empfehlung"
    elif readings["heater"] > 0 or readings["thor"] > 0 or readings["battery"] > 0:
        note = "Zusatzverbrauch oder Batterieentladung"
    elif readings["dhw_gap"] <= 0:
        note = "Warmwasser-Soll erreicht"
    elif min(readings["export"], readings["pv"]) < 2000 or readings["soc"] < 50:
        note = "Kein ausreichender Überschuss oder Batteriepuffer"
    else:
        note = "Überschuss vorhanden · Bedarf und Sperren separat prüfen"
    return dict(
        observed=int(time.time()),
        window=at.isoformat(),
        temperature=temp,
        cloud=cloud,
        price=cost if tariff else None,
        missing=missing,
        info=note,
        samples=len(windows),
        readings=readings,
    )


def forecast(folder, cfg):
    key = (folder / "read.key").read_text().strip()
    data = call(cfg, "forecast", key)
    try:
        prices = call(cfg, "prices", key)
    except (ValueError, OSError, http.client.HTTPException):
        prices = None
    return assess(data, prices)
