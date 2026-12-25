# Local installation

[Experimental LPC for isolated simulations](lpc.md) · [Security](../SECURITY.md)

Build and start the default simulator with Docker Compose.

```sh
docker compose run --rm --build bridge -once
```

For continuous observation, run `docker compose up --build`. The default container uses a 1,500 W simulator with networking disabled.

## Run on a local network

Use Go 1.26.12 or newer. Copy `config.example.yaml` to a private writable directory, enable its `eebus` block, and start the service with `go run ./cmd/bridge -config PATH`. Use a distinct plant ID and preserve the private SHIP identity file across restarts.

The first run logs the bridge's SKI. Verify the HEMS SKI at the HEMS, configure it as `peer_ski`, and authorize the bridge's SKI on the HEMS. Restart the bridge. Enable `eebus.itpcm` to make the ITPCM negotiation available.

For observation from Home Assistant, replace the simulator block with the `home_assistant` example and supply a configured W or kW sensor and a private token file. The bridge uses the REST state endpoint. The HA mode offers a conservative baseline and uses only read requests.

The simulator can optimize and execute a virtual profile when `shift_w` and `storage_quarters` are configured. The simulated storage is idealized and uses a constant baseline.

Local automated tests cover the scenario logic, simulated schedule, and read-only HA adapter. Acceptance with an independent HEMS and a real heat pump is pending.
