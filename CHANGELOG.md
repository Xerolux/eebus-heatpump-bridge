# Changelog

## 0.0.1 · 2026-12-25 · Laboratory preview

- Start in observation mode with a 1500 W simulator. Read real measurements through the optional Home Assistant or compatible iDM adapter. Keep credentials in local files.
- Pair a test peer over SHIP, exchange SPINE messages and negotiate ITPCM plans with the bundled test HEMS.
- Exercise LPC ceilings, expiry, heartbeat loss, failsafe and recovery in a simulator. Compare trial limits with fresh iDM observations and inspect the timestamped status.
- Check command readback and release against an isolated Home Assistant and Modbus fixture. A separate [controller field observation](docs/lpc.md#navigator-10-field-observation) records compressor stop and restart.
- Linux amd64 and arm64 archives include example configuration, documentation and license. Independent peer interoperability, physical LPC enforcement including auxiliary loads and regulatory acceptance remain open. No real heat pump writes are enabled.
