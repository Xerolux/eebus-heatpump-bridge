# Local installation

[Experimental LPC for isolated simulations](lpc.md) · [Security](../SECURITY.md)

## Home Assistant app preview

[Open the five screenshots](https://xerolux.github.io/eebus-heatpump-bridge/#bilder) or view the [setup form](../site/screenshots/setup.png), [phone layout](../site/screenshots/mobile.png) and [event history](../site/screenshots/journal.png). All values are illustrative. In the local read-only example below, the app needs no SHIP peer and cannot set a power limit.

![Local read-only mode showing the power curve in dark mode](../site/screenshots/local.png)

## Linux preview 0.0.8

Download the [release archive and SHA256SUMS](https://github.com/Xerolux/eebus-heatpump-bridge/releases/tag/v0.0.8). Pick amd64 for x86-64 or arm64 for AArch64. Check the archive in its download directory before extracting. Substitute arm64 below as needed.

```sh
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf eebus-heatpump-bridge-0.0.8-linux-amd64.tar.gz
cd eebus-heatpump-bridge-0.0.8-linux-amd64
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


## Forecast handoff

The app stops all forecast calculations on upgrade. Export prior observations from the 14-day journal before expiry. Treat the JSON file as private. Enable observation separately in IDM Heatpump 0.41.1 and revoke legacy forecast access. See the [migration guide](https://xerolux.github.io/idm-heatpump-hass/docs/configuration/#idm-predictive-advisor). Key renewal and LPC are independent.

## Reading the dashboard

The plant card shows measured electrical power, timestamp, connection and permissions. Local reading needs no SHIP peer. A test ceiling in shadow mode is simulated. The power graph keeps up to ten minutes of samples only in the open browser. Open the pairing and maintenance sections for identities and administrative actions. A stopped plant and an unreadable status require a local check.

## Observation journal

Open the plant card to inspect the last 14 days. The local journal keeps up to 30,000 observations and protocol events per plant. Choose a day and filter by forecast, command or missing data. Forecasts never actuate. A protocol decision may be simulated. Only confirmed leases count as separate LPC commands. Renewals do not count as new acquisitions. Missing data, unrelated automation and physical power savings cannot be inferred. Times use the browser time zone. Protect app backups.
