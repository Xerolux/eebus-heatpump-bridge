## 0.0.10 · 2026-12-31 · Visible power line

- Pin the Supervisor app build to release tag `v0.0.10`.
- Fix the 14-day view on a plant that has power readings but no journal event yet. It answered with an error instead of an empty list.
- Draw a line over the power band on the card and in the daily chart. With one reading per minute, or a steady load, the band between minimum and maximum had no height and the chart looked empty.
- One caption line for the chart instead of two that ran into each other.

## 0.0.9 · 2026-12-31 · Audit fixes and dashboard history

- Allow a confirmed release while automatic control is faulted. An acquisition, a renewal and any active limit stay blocked until restart. A withdrawal by the trusted peer is now sent to Home Assistant; a failed release keeps the fault, a confirmed one clears it. This changes the behaviour documented for 0.0.3 to 0.0.8.
- Close the unsolicited incentive window after one accepted table. Publish the plan before committing a table, so a failed publication no longer leaves a table the peer believes was discarded.
- Accept five seconds of clock skew before control, matching the observer.
- Pin the Supervisor app build to release tag `v0.0.8` instead of an unattached commit. The app had shipped a bridge that still sent an early release on local stop, contrary to 0.0.7. The pin now points to `v0.0.9`.
- Compare the CSRF token in constant time, reject mistyped fields with 400 instead of a broken handler, and assert every ingress gate in the smoke test.
- Keep a 24-hour one-minute power history per plant in the journal and serve it through `/history` behind the existing ingress gates. Show it as a band with a 1 h / 24 h switch, draw the daily limit over it in the 14-day view, keep a sticky warning while a measurement, heartbeat or register state is missing, and export the journal as JSON or CSV.
- Skip private permission tests on Windows. Heartbeat loss in control mode still keeps the peer's stricter limit; `docs/lpc.md` now says so.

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
