"""Run as an additional tests_ha fixture in an isolated Linux network namespace."""

import asyncio
import json
import os
import struct
from datetime import UTC, datetime
from pathlib import Path

import pytest
from aiohttp import web
from custom_components.idm_heatpump.modbus_client import IdmModbusConnectionClient
from homeassistant.auth import auth_manager_from_config
from homeassistant.config_entries import ConfigEntryState
from homeassistant.helpers import entity_registry as er
from homeassistant.setup import async_setup_component
from limit_check import LimitCheck


class Navigator:
    """Loopback Modbus TCP fixture for the two registers under test."""

    def __init__(self):
        self.limit = -1.0
        self.writes = []
        self.reads = []
        self.ignore = False

    async def serve(self, reader, writer):
        try:
            while True:
                tid, protocol, length, unit = struct.unpack(
                    ">HHHB", await reader.readexactly(7)
                )
                assert protocol == 0 and unit == 1
                packet = await reader.readexactly(length - 1)
                fc, address, count = struct.unpack(">BHH", packet[:5])
                assert count == 2 and address in (4108, 4122)
                if fc == 16:
                    assert address == 4108 and packet[5] == 4
                    value = round(
                        struct.unpack(
                            "<f", struct.pack("<HH", *struct.unpack(">HH", packet[6:]))
                        )[0],
                        3,
                    )
                    self.writes.append(value)
                    if not self.ignore:
                        self.limit = value
                    response = packet[:5]
                else:
                    assert fc in (3, 4)
                    self.reads.append(address)
                    power = 4.09 if self.limit < 0 else min(4.09, self.limit)
                    value = power if address == 4122 else self.limit
                    words = struct.unpack("<HH", struct.pack("<f", value))
                    response = struct.pack(">BBHH", fc, 4, *words)
                writer.write(
                    struct.pack(">HHHB", tid, 0, len(response) + 1, unit) + response
                )
                await writer.drain()
        except asyncio.IncompleteReadError:
            pass
        finally:
            writer.close()
            await writer.wait_closed()


@pytest.mark.parametrize("automatic", [False, True])
async def test_lpc_roundtrip(
    smoke_hass, smoke_entry, patched_client, fake_client, tmp_path, automatic
):
    h, e = smoke_hass, smoke_entry
    assert e.entry_id == "idm_smoke_entry" and e.data["host"] == "192.0.2.1"
    h.auth = await auth_manager_from_config(h, [], [])
    assert await async_setup_component(
        h, "http", {"http": {"server_host": ["127.0.0.1"], "ip_ban_enabled": False}}
    )
    nav = Navigator()
    server = await asyncio.start_server(nav.serve, "127.0.0.1", 0)
    client = IdmModbusConnectionClient(
        "127.0.0.1", port=server.sockets[0].getsockname()[1]
    )

    async def read(registers):
        return {
            r.name: await client.read_register(r)
            if r.name in ("power_limit_hp", "power_consumption_hp")
            else 20.0
            for r in registers
        }

    fake_client.read_batch.side_effect = read
    fake_client.read_register.side_effect = client.read_register
    fake_client.write_register.side_effect = client.write_register
    fake_client.simulate_write.side_effect = client.simulate_write
    runner = web.AppRunner(h.http.app)
    processes = []
    secrets = tmp_path / "private"
    secrets.mkdir(mode=0o700)
    keyfile = secrets / "key"
    status = tmp_path / "lpc-status.json"

    async def rotate():
        mgr = h.config_entries.options
        menu = await mgr.async_init(e.entry_id)
        form = await mgr.async_configure(
            menu["flow_id"], {"next_step_id": "bridge_api"}
        )
        key = form["description_placeholders"]["bridge_key"]
        await mgr.async_configure(form["flow_id"], {"enable": True})
        await h.async_block_till_done()
        return key

    def install(key):
        new = tmp_path / "next-key"
        new.write_text(key)
        new.chmod(0o600)
        new.replace(keyfile)

    async def wait_for(predicate, seconds=15):
        async with asyncio.timeout(seconds):
            while not predicate():
                for proc in processes:
                    assert proc.returncode is None, (
                        f"process exited with {proc.returncode}"
                    )
                await asyncio.sleep(0.1)

    def report():
        return json.loads(status.read_text()) if status.exists() else {}

    try:
        await h.config_entries.async_add(e)
        await h.async_block_till_done()
        assert e.state is ConfigEntryState.LOADED
        registry = er.async_get(h)
        entity = next(
            item
            for item in er.async_entries_for_config_entry(registry, e.entry_id)
            if item.entity_id.startswith("number.")
            and item.unique_id.endswith("_power_limit_hp")
        )
        registry.async_update_entity(entity.entity_id, disabled_by=None)
        await h.config_entries.async_reload(e.entry_id)
        await h.async_block_till_done()
        install(await rotate())
        tls = None
        if automatic:
            tls, _ = await asyncio.to_thread(lab_tls, tmp_path)
            mgr = h.config_entries.options
            menu = await mgr.async_init(e.entry_id)
            form = await mgr.async_configure(menu["flow_id"], {"next_step_id": "bridge_control"})
            control_file = secrets / "control"
            control_file.write_text(form["description_placeholders"]["control_key"])
            control_file.chmod(0o600)
            await mgr.async_configure(form["flow_id"], {"enable": True, "client_ip": "127.0.0.1", "limit_w": 3200})
            await h.async_block_till_done()
        await runner.setup()
        site = web.TCPSite(runner, "127.0.0.1", 0, ssl_context=tls)
        await site.start()
        folder = Path.cwd()
        guard = await asyncio.create_subprocess_exec(
            folder / "guard.test",
            "-test.run=^TestLabGuard$",
            "-test.v",
            env={**os.environ, "IDM_LAB_DIR": str(tmp_path), "IDM_AUTOMATIC": str(int(automatic))},
        )
        processes.append(guard)
        peer = tmp_path / "peer"
        await wait_for(lambda: peer.exists() and peer.stat().st_size == 40)
        config = tmp_path / "lab.json"
        config.write_text(
            json.dumps(
                {
                    "plant_id": "lab",
                    "mode": "lpc_shadow",
                    "poll_interval": "500ms",
                    "idm_bridge": {
                        "url": f"http://127.0.0.1:{runner.addresses[0][1]}",
                        "key_file": str(keyfile),
                        "entry_id": e.entry_id,
                    },
                    "eebus": {
                        "port": 4712,
                        "identity_file": str(tmp_path / "bridge.pem"),
                        "interfaces": ["test0"],
                        "peer_ski": peer.read_text(),
                        "lpc": {
                            "nominal_w": 8000,
                            "failsafe_w": 4200,
                            "failsafe_duration": "2h",
                            "status_dir": str(tmp_path),
                        },
                    },
                }
            )
        )
        if automatic:
            options = json.loads(config.read_text())
            options.update(mode="lpc_control", poll_interval="1s", experimental_4108={
                "enabled": True, "control_key_file": str(control_file), "ca_file": str(tmp_path / "ca.pem")
            })
            options["idm_bridge"]["url"] = options["idm_bridge"]["url"].replace("http:", "https:")
            options["eebus"]["lpc"]["failsafe_w"] = 3200
            config.write_text(json.dumps(options))
        processes.append(
            await asyncio.create_subprocess_exec(folder / "bridge", "-config", config)
        )
        await wait_for(lambda: report().get("limit_active"), 30)
        coord = e.runtime_data.coordinator
        await coord.async_refresh()
        if automatic:
            await wait_for(lambda: report().get("comparison") == "within")
            assert report()["register_4108"] == "lease_confirmed"
            assert not report()["simulated"] and not report()["shadow"]
            assert nav.writes == [3.2] and nav.limit == 3.2
            await asyncio.sleep(5.2)
            (tmp_path / "verified").touch()
            await wait_for(lambda: report().get("register_4108") == "idle")
            assert nav.writes == [3.2, -1.0] and nav.limit == -1.0
            await asyncio.sleep(5.2)
            (tmp_path / "released").touch()
            await wait_for(lambda: nav.limit == 3.2)
            await wait_for(lambda: nav.limit == -1.0, 20)
            assert nav.writes == [3.2, -1.0, 3.2, -1.0]
            (tmp_path / "expired").touch()
            assert await asyncio.wait_for(guard.wait(), 6) == 0
            return
        await wait_for(lambda: report().get("comparison") == "above")
        sample = report()
        assert sample["shadow"] and sample["simulated"] and sample["excess_w"] == 890
        assert nav.writes == []
        replacement = await rotate()
        await wait_for(lambda: report().get("comparison") == "unavailable")
        install(replacement)
        await wait_for(lambda: report().get("comparison") == "above")

        async def set_limit(kw):
            await h.services.async_call(
                "number",
                "set_value",
                {"entity_id": entity.entity_id, "value": kw},
                blocking=True,
            )
            nav.reads.clear()
            await coord.async_refresh()
            assert 4108 in nav.reads and 4122 in nav.reads
            return round(coord.data["power_limit_hp"], 3)

        # Only the test fixture drives HA, never the observing bridge.
        policy = LimitCheck()

        def requested():
            return policy.request(
                report(), coord.data["power_limit_hp"], datetime.now(UTC)
            )

        target = requested()
        assert target == 3.2 and nav.limit == -1
        nav.ignore = True
        assert not policy.confirm(target, await set_limit(target))
        assert report()["comparison"] == "above"
        nav.ignore = False
        await asyncio.sleep(5.2)
        assert requested() == target
        assert policy.confirm(target, await set_limit(target))
        await wait_for(lambda: report().get("comparison") == "within")
        assert report()["measured_w"] == 3200
        (tmp_path / "verified").touch()
        await wait_for(lambda: report().get("comparison") == "unrestricted")
        await asyncio.sleep(5.2)
        assert nav.limit == target
        release = requested()
        assert release == -1
        assert policy.confirm(release, await set_limit(release))
        assert policy.owned is None
        await wait_for(lambda: report().get("measured_w") == 4090)
        assert nav.writes == [3.2, 3.2, -1]
        (tmp_path / "released").touch()
        assert await asyncio.wait_for(guard.wait(), 6) == 0
    finally:
        for proc in processes:
            if proc.returncode is None:
                proc.terminate()
                await proc.wait()
        keyfile.unlink(missing_ok=True)
        await runner.cleanup()
        await h.config_entries.async_unload(e.entry_id)
        await h.async_block_till_done()
        await client.disconnect()
        server.close()
        await server.wait_closed()


def test_safe_readback_policy():
    now = datetime.now(UTC)
    status = {
        "shadow": True,
        "simulated": True,
        "observed_at": now.isoformat(),
        "state": "limited",
        "limit_active": True,
        "deadline": None,
        "comparison": "above",
        "effective_cap_w": 3299,
    }
    release = dict(
        status,
        state="unlimited/controlled",
        limit_active=False,
        effective_cap_w=None,
        comparison="unrestricted",
    )
    policy = LimitCheck()
    for bad in [None, True, -2, float("nan"), float("inf"), 50.1, 1.23]:
        with pytest.raises(ValueError):
            policy.request(status, bad, now)
    for change in (
        {"comparison": "unavailable"},
        {"deadline": now.isoformat()},
        {"shadow": False},
        {"observed_at": "2020-01-01T00:00:00+00:00"},
    ):
        with pytest.raises(ValueError):
            policy.request(status | change, 4.0, now)
    assert policy.request(status, 2.1, now) is None
    assert policy.request(release, 2.1, now) is None
    assert policy.request(status, 4.0, now) == 3.2
    assert policy.confirm(3.2, 3.20000005)
    assert policy.request(status, 3.2, now) is None
    assert policy.request(release, 3.2, now) == 4.0
    assert policy.confirm(4.0, 4.0)
    assert policy.request(dict(status, effective_cap_w=0), -1, now) == 0
    assert policy.confirm(0, 0)
    with pytest.raises(ValueError, match="manual"):
        policy.request(release, 2.7, now)
    with pytest.raises(ValueError, match="manual"):
        policy.request(release, 0, now)


def lab_tls(tmp_path):
    """Trust only a short-lived loopback certificate for this test."""
    import ipaddress
    import ssl
    from datetime import timedelta

    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import ec

    key = ec.generate_private_key(ec.SECP256R1())
    name = x509.Name([x509.NameAttribute(x509.NameOID.COMMON_NAME, "localhost")])
    now = datetime.now(UTC)
    cert = (
        x509.CertificateBuilder()
        .subject_name(name)
        .issuer_name(name)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - timedelta(minutes=1))
        .not_valid_after(now + timedelta(minutes=10))
        .add_extension(
            x509.SubjectAlternativeName([x509.IPAddress(ipaddress.ip_address("127.0.0.1"))]),
            False,
        )
        .sign(key, hashes.SHA256())
    )
    pem = tmp_path / "temporary.pem"
    pem.write_bytes(
        cert.public_bytes(serialization.Encoding.PEM)
        + key.private_bytes(
            serialization.Encoding.PEM,
            serialization.PrivateFormat.PKCS8,
            serialization.NoEncryption(),
        )
    )
    server = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    server.load_cert_chain(pem)
    client = ssl.create_default_context(cafile=str(pem))
    (tmp_path / "ca.pem").write_bytes(cert.public_bytes(serialization.Encoding.PEM))
    pem.unlink()
    return server, client


async def test_https_control(smoke_hass, smoke_entry, patched_client, fake_client, tmp_path):
    """Exercise the opt-in HA view, never a production controller or LPC actuator."""
    from aiohttp import ClientSession, ClientConnectorCertificateError

    h, e = smoke_hass, smoke_entry
    assert e.entry_id == "idm_smoke_entry" and e.data["host"] == "192.0.2.1"
    h.auth = await auth_manager_from_config(h, [], [])
    assert await async_setup_component(h, "http", {"http": {"server_host": ["127.0.0.1"], "ip_ban_enabled": False}})
    tls, trust = await asyncio.to_thread(lab_tls, tmp_path)
    nav = Navigator()
    server = await asyncio.start_server(nav.serve, "127.0.0.1", 0)
    client = IdmModbusConnectionClient("127.0.0.1", port=server.sockets[0].getsockname()[1])
    fake_client.read_register.side_effect = client.read_register
    fake_client.write_register.side_effect = client.write_register
    fake_client.simulate_write.side_effect = client.simulate_write
    runner = web.AppRunner(h.http.app)

    async def configure(enabled):
        mgr = h.config_entries.options
        menu = await mgr.async_init(e.entry_id)
        form = await mgr.async_configure(menu["flow_id"], {"next_step_id": "bridge_control"})
        key = form["description_placeholders"]["control_key"]
        await mgr.async_configure(
            form["flow_id"],
            {
                "enable": enabled,
                "client_ip": "127.0.0.1",
                "limit_w": 3200,
            },
        )
        await h.async_block_till_done()
        return key

    try:
        await h.config_entries.async_add(e)
        await h.async_block_till_done()
        assert e.state is ConfigEntryState.LOADED
        await runner.setup()
        site = web.TCPSite(runner, "127.0.0.1", 0, ssl_context=tls)
        await site.start()
        url = f"https://127.0.0.1:{runner.addresses[0][1]}/api/idm_heatpump/bridge/v1/{e.entry_id}/limit"
        async with ClientSession() as session:
            with pytest.raises(ClientConnectorCertificateError):
                await session.get(url)

            async def call(method, headers, expected):
                async with session.request(method, url, headers=headers, ssl=trust) as r:
                    assert r.status == expected
                    if expected == 200:
                        return await r.json()

            await call("GET", {}, 404)
            auth = {"X-IDM-Control-Key": await configure(True)}
            await call("GET", {}, 401)
            await call("GET", {**auth, "X-Forwarded-For": "127.0.0.1"}, 400)
            await call("GET", {**auth, "Origin": "https://example.org"}, 403)

            async def command(value):
                challenge = await call("GET", auth, 200)
                return {**auth, "X-IDM-Nonce": challenge["nonce"], "X-IDM-Limit-W": value}

            await call("POST", await command("1000"), 400)
            assert not nav.writes
            headers = await command("3200")
            await call("POST", headers, 200)
            await call("POST", headers, 409)
            await call("POST", await command("3200"), 200)
            assert nav.writes == [3.2] and nav.limit == 3.2
            await asyncio.sleep(5.2)
            await call("POST", await command("release"), 200)
            assert nav.writes == [3.2, -1.0] and nav.limit == -1.0
            await configure(False)
            await call("GET", auth, 404)
    finally:
        await runner.cleanup()
        await h.config_entries.async_unload(e.entry_id)
        await h.async_block_till_done()
        await client.disconnect()
        server.close()
        await server.wait_closed()
