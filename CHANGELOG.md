# Changelog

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

## 0.0.3 · 2026-12-25 · Supervisor preview

- Add an admin ingress panel with discovery, multiple isolated plant identities, explicit peer selection, local command history and manual scenario comparisons.
- Check scoped credentials over HTTPS before starting the app worker. Support client certificates, rotating app client keys and optional HA reporting.
- Allow a bounded ceiling per acquisition with IDM Heatpump 0.40.0. Keep exact limits by default. Release before selecting a different ceiling. Re-authorize control after an app restart.
- Lab preview only. No utility controller, real auxiliary heater or physical outage qualification. Stop and verify register 4108 locally before rollback.

## 0.0.2 · 2026-12-25 · Experimental control preview

- Keep observation as the default. Add separate consent for automatic LPC via Home Assistant 0.39.0-b1 of the IDM integration and register 4108. A low limit can stop the compressor.
- Support verified HTTPS, separate read and control keys, a fixed approved wattage and session-bound renewal. Verify release locally before rollback.
- Preserve startup and fallback ceilings after invalid commands. Require a fresh heartbeat after disconnect. Test the actual 120-second outage, shadow operation and automatic control with a simulated Navigator.
- Physical coverage of auxiliary heaters and independent controller interoperability remain open.

## 0.0.1 · 2026-12-25 · Laboratory preview

- Start in observation mode with a 1500 W simulator. Read real measurements through the optional Home Assistant or compatible iDM adapter. Keep credentials in local files.
- Pair a test peer over SHIP, exchange SPINE messages and negotiate ITPCM plans with the bundled test HEMS.
- Exercise LPC ceilings, expiry, heartbeat loss, failsafe and recovery in a simulator. Compare trial limits with fresh iDM observations and inspect the timestamped status.
- Check command readback and release against an isolated Home Assistant and Modbus fixture. A separate [controller field observation](docs/lpc.md#navigator-10-field-observation) records compressor stop and restart.
- Linux amd64 and arm64 archives include example configuration, documentation and license. Independent peer interoperability, physical LPC enforcement including auxiliary loads and regulatory acceptance remain open. No real heat pump writes are enabled.
