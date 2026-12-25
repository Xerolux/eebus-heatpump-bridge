# Local installation

[Experimental LPC for isolated simulations](lpc.md) · [Security](../SECURITY.md)

## Linux preview 0.0.5

Download the [release archive and SHA256SUMS](https://github.com/Xerolux/eebus-heatpump-bridge/releases/tag/v0.0.5). Pick amd64 for x86-64 or arm64 for AArch64. Check the archive in its download directory before extracting. Substitute arm64 below as needed.

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf eebus-heatpump-bridge-0.0.5-linux-amd64.tar.gz
cd eebus-heatpump-bridge-0.0.5-linux-amd64
./bridge -config config.example.yaml -once
```

Expect one simulated 1500 W sample. The bridge runs separately from Home Assistant. No PIN or technician credentials are needed. Keep LPC on an isolated test network. The Linux packages contain the bridge and test HEMS. See the [lab notes](../lab/README.md) for the separate source-based fixture.

## Build from source

Build and start the default simulator with Docker Compose.

```sh
docker compose run --rm --build bridge -once
```

For continuous observation, run `docker compose up --build`. The default container uses a 1,500 W simulator with networking disabled.

## Run on a local network

Use Go 1.26.12 or newer. Copy `config.example.yaml` to a private writable directory, enable its `eebus` block, and start the service with `go run ./cmd/bridge -config PATH`. Use a distinct plant ID and preserve the private SHIP identity file across restarts.

The first run logs the bridge's SKI. Verify the HEMS SKI at the HEMS, configure it as `peer_ski`, and authorize the bridge's SKI on the HEMS. Restart the bridge. Enable `eebus.itpcm` to make the ITPCM negotiation available.

For observation from Home Assistant, replace the simulator block with the `home_assistant` example and supply a configured W or kW sensor and a private token file. The bridge uses the REST state endpoint. The HA mode offers a conservative baseline and uses only read requests.

### Which credential do I need?

| Source | Credential | Scope |
| --- | --- | --- |
| `simulator` | None | Default 1500 W sample |
| `home_assistant` | HA token file | Read a W or kW sensor on a regular HA installation |
| `idm_bridge` | Plant-specific key file | Compatible server only, such as the [experimental HA endpoint](https://github.com/Xerolux/idm-heatpump-hass/pull/749) in the isolated lab |

Use only the read key with this observer. Never supply the separate 4108 control key. Use IDM Heatpump 0.40.1 for the optional diagnostics and mutual TLS. Never supply the controller network PIN or a technician code. Use HTTPS on a LAN, keep token files private and select exactly one source. Only the [separate opt-in mode](lpc.md#experimental-automatic-control-of-register-4108) can issue control requests. The token itself can have broader permissions.

The simulator can optimize and execute a virtual profile when `shift_w` and `storage_quarters` are configured. The simulated storage is idealized and uses a constant baseline.

Local automated tests cover the scenario logic, simulated schedule, and read-only HA adapter. Acceptance with an independent HEMS and a real heat pump is pending.


## Supervisor application

Add this repository to the Home Assistant app store, install the bridge and open its admin panel. Start discovery with a unique name, SHIP port and LAN interface. Compare the peer SKI out of band. Stop discovery and configure observation first. Use a separate port, entry and identity for each plant. The application stores local keys under /data. Protect backups. After a restart, experimental control requires fresh approval. Read the [commissioning guide](../addon/DOCS.md).


## Experimental read-only forecast

Off by default. Early predictions can be wrong. Enable the selected sources in IDM Heatpump 0.40.1 and explicitly acknowledge the warning in the observation wizard by typing PROGNOSE. The app records a weather window every 15 minutes. It cannot issue a forecast-based setpoint or LPC command. Disable it in the plant card and revoke source sharing in HA. Plain HTTP is restricted to the exact same-host read origin http://127.0.0.1:8123 in the application. Enable rotation on both sides to replace dedicated keys after 30 days. Control rotation requires mutual TLS and an idle lease.


## Observation journal

Open the plant card to inspect the last 14 days. The local journal keeps up to 30,000 observations and protocol events per plant. Choose a day and filter by forecast, command or missing data. Forecasts never actuate. A protocol decision may be simulated. Only confirmed leases count as separate LPC commands. Renewals do not count as new acquisitions. Missing data, unrelated automation and physical power savings cannot be inferred. Times use the browser time zone. Protect app backups.
