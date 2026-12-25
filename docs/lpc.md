# LPC lab guide

The bridge implements an experimental EEBUS Limitation of Power Consumption (LPC) Controllable System for a **simulated** heat pump. It uses the Enbility SHIP/SPINE stack. Pair only with an isolated test Energy Guard. A successful write acknowledges a simulated ceiling. Never connect this test endpoint to a utility controller.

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

## Behaviour and limits

- At startup and after restart, the simulated ceiling is the local failsafe value. Without a qualifying command the simulator enters autonomous operation after 120 seconds.
- Initial control and recovery require a heartbeat followed by a write within 60 seconds. A missing heartbeat for 120 seconds during control activates the local failsafe ceiling. After the configured minimum (2–24 hours), autonomous operation resumes if control has not recovered. Remote changes to these settings are denied.
- Use complete commands with an explicit active flag and watts. An active zero means zero watts. Inactive releases the cap. A positive duration sets expiry. For indefinite operation clear any previous duration. The stack exposes omitted and zero durations identically in pending writes. Partial-field writes are outside the tested profile.
- The simulator rounds fractional watts down. It caps the current ITPCM slot without rewriting the advertised plan or compensating for lost energy. Timer transitions are checked every second and on incoming commands. JSON logs describe state, cap and deadline. Retention is the operator's responsibility.
- The configuration has a single trusted peer. Both test peers use Enbility. Independent controller interoperability, physical enforcement including auxiliary heaters, measurement verification, durable audit and regulatory acceptance remain open. HA and iDM observers reject LPC configuration. No Modbus commands are sent.

See [EEBUS LPC v1.0.0, sections 2.3 and 3](https://www.eebus.org/wp-content/uploads/2023/04/EEBus_UC_TS_LimitationOfPowerConsumption_V1.0.0_public.pdf) and [the Bundesnetzagentur determination, Annex 1](https://www.bundesnetzagentur.de/DE/Beschlusskammern/1_GZ/BK6-GZ/2022/BK6-22-300/Beschluss/BK6-22-300_Beschluss_Anlage1.pdf?__blob=publicationFile&v=1).
