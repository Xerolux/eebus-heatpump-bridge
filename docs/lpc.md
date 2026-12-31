# LPC lab guide

The bridge implements an experimental EEBUS Limitation of Power Consumption (LPC) Controllable System for a **simulated** heat pump. It uses the Enbility SHIP/SPINE stack. Pair only with an isolated test Energy Guard. A successful write acknowledges a simulated ceiling. Never connect this test endpoint to a utility controller.

The simulator accepts whole watts only. A rejected request leaves the current ceiling and deadline in place. A SHIP disconnect invalidates the session heartbeat immediately. The original 120-second watchdog continues running from the last trusted heartbeat. Reconnection alone cannot authorize a command. The new session must supply its own heartbeat.

## Experimental automatic control of register 4108

**Off by default.** Use only with a trusted test Energy Guard, independent metering and local access to the controller. A low limit can stop the compressor for several minutes. This mode can write a real heat pump through Home Assistant. It has no certification or device-side release guarantee. Leave the sample configuration unchanged for simulation.

1. Install [IDM Heatpump 0.39.0-b1](https://github.com/Xerolux/idm-heatpump-hass/releases/tag/v0.39.0-b1) or a compatible version. Follow the [HA instructions](https://xerolux.github.io/idm-heatpump-hass/docs/configuration/#experimental-local-bridge-api). Enable both permissions separately. Restrict control to the bridge IP. Choose the one permitted limit in HA. Verify that register 4108 is free (−1 kW).
2. Create private directories with `mkdir -p -m 700 .local .local/status`. Put the two different keys in owner-only regular files (0600) outside the status directory. Keep the identity, keys and configuration private. Require direct HTTPS with a matching hostname. For a private CA, add `ca_file` beneath `experimental_4108` with its public PEM certificate. Never disable verification.
3. Start with `lpc_shadow` to validate the peer and measurements. Stop it before changing to this separate continuous configuration. Replace the sample identities, network interface, host and values. The control client does not accept a generic HA token or a technician code.

```yaml
plant_id: supervised-test
mode: lpc_control
poll_interval: 5s
idm_bridge:
  url: https://ha.example.invalid:8123
  entry_id: REPLACE_WITH_ENTRY_ID
  key_file: .local/read.key
experimental_4108:
  enabled: true
  control_key_file: .local/control.key
eebus:
  port: 4712
  interfaces: [test0]
  identity_file: .local/ship.pem
  peer_ski: "REPLACE_WITH_VERIFIED_PEER_SKI"
  lpc:
    nominal_w: 8000
    failsafe_w: 4200
    failsafe_duration: 2h
    status_dir: .local/status
```

By default only the exact whole-watt ceiling agreed by HA and `failsafe_w` is accepted (1000–20000 W and at most nominal power). In 0.0.3 set `eebus.lpc.min_w` and the HA 0.40.0 minimum to the same value to permit a range on acquisition. The maximum remains `failsafe_w`. Release before changing a held value. Heartbeat loss retains the stricter owned value until release. Zero, out-of-range wattages and positive durations below ten seconds are rejected. An inactive command releases the bridge lease. ITPCM and one-shot operation are excluded. Startup alone never writes. A fresh power observation and heartbeat are required before acquisition. HA uses a five-minute lease and verifies the register. A positive response confirms register readback only. Check actual power separately.

The bridge renews every minute with fresh observations. Losing heartbeat during a limit retains that same ceiling through the configured failsafe period, subject to HA connectivity and observations. Without fresh samples it withholds renewal. Protocol expiry and explicit peer withdrawal attempt release. Since 0.0.7 local shutdown stops renewal without sending a release. Use HA integration 0.41.1 or later for automatic lease protection across reloads. A missing renewal still invokes the HA timeout. This is not a guarantee of grid compliance. With an uncertain HA result the bridge blocks further commands until inspection and restart. A failed connection may leave the limit active. HA attempts release when renewal stops. **Verify 4108 locally** before restart, rollback or removal. To intervene stop the bridge and revoke control in HA.

In `lpc-status.json`, `simulated` and `shadow` are false. `register_4108` is `idle`, `lease_confirmed` or `unconfirmed`. A confirmed lease describes the last acknowledgement. Local changes may occur before the next renewal. Ignore stale status files. No active limit is inferred from startup, a stale sample or an uncertain transaction.

## Navigator 10 field observation

An owner-authorized direct Modbus test on one AERO ALM 6–15 on 2026-12-25 ran independently of SHIP, SPINE and this bridge. FC16 set register 4108 in kW and FC04 verified the returned value. At 4.2 kW, consumption stayed at 1.18–1.19 kW. At 1.0 kW the compressor stopped within seconds despite heat demand. A separate meter dropped from 1366 to 71 W. The original −1 kW was restored after roughly four seconds and verified repeatedly. The compressor restarted automatically about eleven minutes later.

Minimum run and standstill were each ten minutes on this plant. Heating modulation was 25–80%. Do not infer a fixed electrical minimum or use repeated limit changes to restart a stopped compressor. The second generator was inactive. Its utility lock setting does not establish whether 4108 includes it. Register 76 is an external input. The separate AC-Thor is outside this test.

A future field trial needs independent metering across all controlled loads, an active auxiliary stage, timestamped demand and compressor status, and verification of release after communication loss. Keep technician credentials out of the bridge. No physical LPC command path or compliance claim follows from this observation.

## Reproduce the exchange

On Linux with Go 1.26.12 or newer, GCC and iproute2, run the following in a disposable user and network namespace. The two peers generate temporary certificates and pin each other's SKIs. The test needs no HA credentials or LAN access.

```sh
go test -race -c -o /tmp/bridge-lpc.test ./internal/eebus
unshare -Urn sh -ec '
  ip link set lo up
  ip link add test0 type dummy
  ip addr add 192.0.2.1/24 dev test0
  ip link set test0 up
  EEBUS_TEST_INTERFACE=test0 /tmp/bridge-lpc.test -test.run "^TestLPCNetwork$" -test.v
'
```

To exercise a real 120-second heartbeat outage, set `EEBUS_LONG_TEST=1` alongside `EEBUS_TEST_INTERFACE=test0` and replace `TestLPCNetwork` with `TestHeartbeatLoss`. This checks the published status and simulated consumption before and after the watchdog, denies a command before heartbeat recovery and requires a new command after recovery.

If user namespaces are disabled, use the isolated GitHub Actions job. The fixture starts at 6,500 W, applies a 4,200 W startup cap, accepts 3,200 W for three seconds, rejects 9,000 W above its 8,000 W nominal rating, returns to baseline and tests a zero-watt limit followed by release. All values are examples.

## Run with your own test peer

Use a Linux network namespace or isolated VM. Create a private directory with `mkdir -m 700 .local`. Copy the following into `config.yaml` and replace the placeholder with your test peer's 40 hexadecimal digits.

```yaml
plant_id: lab
mode: observe_only
poll_interval: 1s
simulator:
  electrical_power_w: 6500
eebus:
  port: 4712
  interfaces: [test0]
  identity_file: .local/lab.pem
  peer_ski: "REPLACE_WITH_TEST_ENERGY_GUARD_SKI"
  lpc:
    nominal_w: 8000
    failsafe_w: 4200
    failsafe_duration: 2h
```

Run `go run ./cmd/bridge -config config.yaml` and pin the logged bridge SKI on your test peer. The interface list restricts mDNS only. The default Compose file has networking disabled. The one-shot command skips SHIP. Removing the lpc block disables this feature.

## Read the simulation from Home Assistant

Optionally create a dedicated directory with `mkdir -p -m 700 .local/status` and add `status_dir: .local/status` under `eebus.lpc`. The bridge replaces `lpc-status.json` there once per second. Mount only this directory read-only into a lab HA instance with matching file permissions. Keep configuration, keys and history outside this directory. No listener or HA token is needed.

The file contains UTC observation time, simulation flag, state, active command flag, effective ceiling, last accepted heartbeat and the current timer deadline. A null ceiling means free operation. Zero means zero watts. Startup and failsafe can cap power even when `limit_active` is false. A null heartbeat means no valid heartbeat for the current session. Treat missing data or timestamps older than five seconds as unavailable. The final snapshot can remain on disk when the bridge stops. Never use these values to control hardware.

## Compare a trial ceiling with iDM observations

Use a **test Energy Guard only**. Shadow mode acknowledges simulated limits. It cannot enforce a physical limit. Use a dedicated test identity. Keep the two clocks synchronized.

In the example above, remove the entire simulator block, set `mode: lpc_shadow`, create a private status directory, and set `status_dir: .local/status` under `eebus.lpc`. Add the following top-level block for a lab system with the [scoped iDM read API](https://github.com/Xerolux/idm-heatpump-hass/pull/749):

```yaml
idm_bridge:
  url: https://ha.example.invalid
  entry_id: REPLACE_WITH_LAB_ENTRY
  key_file: .local/idm-key
```

Use a private key file outside the status directory. The observer reopens it before each request. Replace the file atomically on rotation. There is no fallback to a previous key or to a HA token. Only numeric loopback addresses allow plain HTTP. Use a poll interval of at most 60 seconds. ITPCM and one-shot operation are disabled in shadow mode.

The status file keeps `simulated` and `shadow` true. Look at `sample_at`, `measured_w`, `comparison` and `excess_w`. A 4,090 W reading against a 3,200 W test cap yields 890 W excess. This compares one reported sample only. It cannot establish heater coverage or causality.

| Comparison | Meaning |
| --- | --- |
| unavailable | Missing, invalid, future or stale sample, or a failed API request |
| awaiting_sample | No sample newer than the limit change |
| above / within | Fresh sample above or at/below the current ceiling |
| unrestricted | No active ceiling and a valid observation |

The [isolated HA test](../lab/README.md) separately exercises the number service and a loopback Modbus TCP fixture.

## Behaviour and limits

- At startup and after restart, the simulated ceiling is the local failsafe value. Without a qualifying command the simulator enters autonomous operation after 120 seconds.
- Initial control and recovery require a heartbeat followed by a write within 60 seconds. A missing heartbeat for 120 seconds during control starts the failsafe period. In the simulator the local failsafe ceiling applies. In control mode the bridge keeps renewing the peer's last confirmed limit for that period and releases it when the period ends or control recovers. After the configured minimum (2–24 hours), autonomous operation resumes if control has not recovered. Remote changes to these settings are denied.
- A failed Home Assistant command blocks acquisition, renewal and any active limit until restart. An explicit withdrawal by the trusted peer is still sent. A failed release keeps the block, a confirmed release clears it. Check register 4108 locally in either case.
- Use complete commands with an explicit active flag and watts. An active zero means zero watts. Inactive releases the cap. A positive duration sets expiry. For indefinite operation clear any previous duration. The stack exposes omitted and zero durations identically in pending writes, and it reports a zero duration for a time period it cannot parse, so such a limit has no deadline and relies on the heartbeat watchdog alone. Partial-field writes are outside the tested profile.
- The simulator rejects fractional watts. It caps the current ITPCM slot without rewriting the advertised plan or compensating for lost energy. Timer transitions are checked every second and on incoming commands. JSON logs describe state, cap and deadline. Retention is the operator's responsibility.
- The configuration has a single trusted peer. Both test peers use Enbility. Independent controller interoperability, physical enforcement including auxiliary heaters, measurement verification, durable audit and regulatory acceptance remain open. Ordinary observation rejects LPC. The optional shadow mode below only compares samples. Only the separate control mode requests a write via Home Assistant.

See [EEBUS LPC v1.0.0, sections 2.3 and 3](https://www.eebus.org/wp-content/uploads/2023/04/EEBus_UC_TS_LimitationOfPowerConsumption_V1.0.0_public.pdf) and [the Bundesnetzagentur determination, Annex 1](https://www.bundesnetzagentur.de/DE/Beschlusskammern/1_GZ/BK6-GZ/2022/BK6-22-300/Beschluss/BK6-22-300_Beschluss_Anlage1.pdf?__blob=publicationFile&v=1).

## Mutual TLS and reporting

Set `idm_bridge.client_cert_file`, `idm_bridge.client_key_file` (0600) and optionally `idm_bridge.ca_file` for a dedicated client-certificate listener. Point the origin at its port. Use a dedicated client CA per installation. The transport reloads the pair on new connections. The Supervisor application renews its own 30-day client certificate in the last week. Rotate long-lived API keys in the integration and reconfigure the client. Never use a technician code.

A bounded X-IDM-Status header carries the local timestamp, state, heartbeat timestamp, effective ceiling and comparison with each power read. It has no write authority. The integration displays this untrusted report only with diagnostics enabled.
