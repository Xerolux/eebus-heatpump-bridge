## 0.0.8 · 2026-12-25 · Bridge dashboard

- See the latest power reading, connection, permissions and local trend in the mobile dashboard. Separate simulation, requests and confirmed changes in the journal.
- Find pairing and maintenance in dedicated sections. Show commissioning fields according to mode. This UI update does not enable control or change limits.

## 0.0.7 · 2026-12-25 · Preserve active leases

- Local shutdown stops renewals without sending an early release. Existing protocol withdrawal and timeout behavior remain in place. Use IDM Heatpump 0.41.1 or newer for reload protection.
- Explain commissioning modes in the app and clarify that local reads need no SHIP peer. The app remains experimental and defaults to discovery.

## 0.0.6 · 2026-12-25 · Native forecast handoff

- Stop forecasting in the Supervisor app even if previously enabled. Export older observations from the journal before the 14-day window expires. Keep key renewal and protocol handling independent.
- Enable the experimental read-only optimizer separately in IDM Heatpump 0.41.0. Revoke legacy forecast sharing there. No automatic transfer or control.

## 0.0.5 · 2026-12-25 · Observation journal

- Review 14 days of local weather windows, readings, missing inputs and reasons by day and hour. Separate simulated decisions from confirmed LPC commands and renewals. No forecast actuation. Existing consent stays unchanged.
- Import the limited earlier history where available. Missing readings are never reconstructed.

## 0.0.4 · 2026-12-25 · Experimental read-only forecast

- Keep forecasts disabled by default. Explicit consent in both products is required. Predictions may be incorrect. Only log estimates, never change setpoints. Support same-host read-only use without pairing.
- Renew opt-in scoped credentials after 30 days. Require mutual TLS for control credentials. Pause during active leases. Use IDM Heatpump 0.40.1.

## 0.0.3

First Supervisor preview. Start with discovery and observation. Experimental control requires separate permission and local verification after release.
