# iDM commissioning lab

The CI job `idm-lab` tests the Go bridge with a real Home Assistant runtime and an isolated Modbus TCP responder. It uses the pinned [iDM bridge API](https://github.com/Xerolux/idm-heatpump-hass/pull/749) for reproducibility. No production config, API keys or LAN access are needed.

1. The HA fixture generates a scoped key using the options flow. A test Energy Guard connects to the bridge over SHIP, discovers the SPINE entity and submits 3,200 W.
2. Shadow mode compares the 4,090 W fixture sample with that ceiling and reports 890 W excess without writing anything. Rotating the key makes the observation unavailable until the file is replaced. The process stays up.
3. Only the pytest fixture invokes the HA number service. A real iDM transport sends FC16 to the loopback responder. The first write is acknowledged but deliberately ignored. A fresh poll of 4108 and 4122 detects the mismatch. After the write cooldown, the fixture repeats the command and verifies both the register and the simulated load.
4. Following a release, the fixture restores its previous value and checks for 4,090 W again. Separate cases cover stale observations, zero, rounding down to 100 W, stricter existing limits and conflicting manual changes.

The test helper holds its baseline in memory. It is not a production control service. Other registers and model discovery use the HA smoke-test fixtures. Both EEBUS peers use Enbility. Physical power, heater coverage, reboot behaviour and independent interoperability remain unverified.

A separate HTTPS test uses a temporary certificate trusted only by the fixture. The HA options flow issues an independent control key for loopback. The fixture checks the default denial, rejects a missing key, forwarded and browser requests, an unauthorized wattage and a replay. It verifies a single 3200 W write across a renewal, then release to −1 kW and key revocation. The observer never receives the control key. A separate automatic trial connects the test Guard to the Go bridge and verifies that a 1000 W request is denied, 3200 W reaches the Modbus responder through HA over HTTPS and both explicit release and a separate 12-second command expiry restore −1 kW.

## Reproduce

On Linux, use a disposable checkout of the HA integration at `3906ead727acbe7234c15c957bfa5344000b1d84` in `ha-lab/`. Run from the bridge root with Python 3.14, Go, GCC and iproute2. The test namespace has only loopback and a dummy multicast interface.

```sh
python3.14 -m venv ha-lab/.venv
ha-lab/.venv/bin/python -m pip install -r lab/requirements.txt
go build -o ha-lab/bridge ./cmd/bridge
go test -race -c -o ha-lab/guard.test ./internal/eebus
cp lab/limit_check.py ha-lab/
cp lab/test_lpc_idm.py ha-lab/tests_ha/
cd ha-lab
unshare -Urn sh -ec '
  ip link set lo up
  ip link add test0 type dummy
  ip addr add 192.0.2.1/24 dev test0
  ip link set test0 up
  UV_OFFLINE=1 .venv/bin/python -m pytest -q tests_ha/test_lpc_idm.py
'
```
