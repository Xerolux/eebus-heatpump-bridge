# Design: Audit fixes and dashboard history (0.0.9)

**Status:** approved by the maintainer on 2026-12-31
**Branch:** `audit-and-dashboard`
**Scope:** verified findings of a read-only audit of `main` at `7a0a682`, plus four display functions for the Supervisor app. No new control path, no new network connection, no change to limits or consent.

## 1. Goals and non-goals

Goals:

- Close the verified audit findings without altering safety semantics, except for the one behaviour the maintainer chose to change (section 3.1).
- Make the shipped add-on follow a durable Git reference.
- Give the dashboard a persistent power history, a power-versus-limit view, a persistent warning bar and a journal export.

Non-goals:

- Interoperability testing with an independent HEMS, plant-specific thermal models, execution semantics (ADR M2/M6+).
- Running the add-on as a non-root user. This is recorded as a recommendation in `SECURITY.md` because it cannot be verified without a Supervisor.
- Any behavioural test harness for `index.html`. The UI keeps its current level of automated coverage (syntax check in CI) and is verified manually.

## 2. Audit result

Every finding below was reproduced in the source. One reviewer claim was refuted and is listed at the end.

| ID | Severity | Location | Finding |
| --- | --- | --- | --- |
| F1 | high | `addon/Dockerfile:4` | The add-on builds the Go bridge from commit `c647a0e`, which is on no branch. That commit still sends an early `release` in `shutdown()`, which `main` removed in 0.0.7. The add-on therefore contradicts README and CHANGELOG, and the build depends on a commit GitHub may garbage-collect. |
| F2 | medium | `internal/eebus/itpcm_server.go:107-109` | `CloseUnsolicited()` has no caller outside tests. The unsolicited write window stays open indefinitely. |
| F3 | medium | `internal/eebus/itpcm_server.go:196-209` | The table is committed and published before the plan is published. If the plan fails, the write is reported as rejected while the table stays. |
| F4 | low | `internal/eebus/control.go:10`, `observer.go:150` | `fresh()` accepts no clock skew; the observer accepts 5 s into the future. |
| F6 | low | `addon/app.py:457` | CSRF token compared with `!=`. |
| F7 | low | `addon/app.py:124,225` | Non-string fields raise `AttributeError`, which is not caught. The handler thread dies. |
| F8 | low | `addon/smoke.py` | Asserts less than its name claims. `GET /` with a non-ingress source and a wrong token are untested. |
| F9 | low | Go and Python tests | Permission tests fail on Windows instead of skipping. |

Deliberate, documented behaviour that stays unchanged:

- **Heartbeat loss keeps the peer's stricter limit.** `maintain()` renews `s.held` in the `failsafe` state. Only `docs/lpc.md:129` is corrected so that it describes control mode accurately.
- **HA call under `s.mu`** in `lpc.go` and `control.go`. Bounded to 3 s. Deadlines are minima, so the effect is a delay of a few seconds. Not restructured.
- **Duration parsing in eebus-go.** The library reports `Duration == 0` for an unparseable period. Recorded in `docs/protocol-mapping.md` as outside the tested profile.

Refuted: "error paths after `Setup()` leak the node". In eebus-go v0.8.0 `Setup()` does not bind the port or start mDNS; that happens in `Start()`, which is the last step. `Shutdown()` is a no-op while `isRunning` is false, so a deferred shutdown on those paths would be dead code.

Refuted: "duplicate success Result". `spine-go/device_local.go:467-475` acknowledges Call, Reply and Notify only. The bridge's own `ResultSuccess` for writes is required and stays.

## 3. Go changes

### 3.1 Release while faulted (behaviour change, maintainer decision)

In `internal/eebus/control.go`, `request()` today returns `false` for every request when `s.fault` is set, including an explicit withdrawal by the peer.

New rules:

- A faulted bridge still rejects acquisition, renewal and any active limit.
- A faulted bridge attempts a `release` when all of these hold: the request is trusted (SKI comparison and entity type check in `event()` are unchanged and run first), `req.IsActive` is false, and `s.owned` is true.
- If the release command fails, `fault` stays set and nothing else changes.
- If the release command succeeds, `s.owned` is false and the bridge is in a known state without its own limit. `fault` is cleared and one `Info` line is written: `fault cleared by confirmed release`.
- `maintain()` remains blocked while faulted.

`docs/lpc.md` is updated to state this. `TestAutomaticShutdownAndFailure` is adapted. New tests cover: release accepted while faulted, release failing while faulted, active request still rejected while faulted.

### 3.2 Clock skew

`fresh()` accepts a sample up to 5 s in the future, matching `observer.go`. Age is computed as `now − observed`, clamped at zero, and must not exceed one minute. `observed` must not be later than `now + 5 s`.

### 3.4 Close the unsolicited window

In `itpcm_server.go`, `write()` calls `s.negotiation.CloseUnsolicited()` after a table has been accepted in the `AcceptingUnsolicited` phase. The window then stays closed until the next cycle opens it.

### 3.5 Publish the plan before committing the table

In `write()`, for a solicited write the plan is published to the time series first. If that fails, nothing is stored and the error is returned. Only after a successful publication are the table committed, the description published and `FinishPlan` called. An unsolicited write (no plan requested) is unchanged apart from 3.4.

## 4. Add-on build (F1)

`addon/Dockerfile` fetches by `refs/tags/vX.Y.Z` instead of a bare commit and keeps the hash check. Tags are durable references.

The tag `v0.0.8` already resolves to a regular commit on `main` that carries the 0.0.7 shutdown behaviour, so the add-on is pinned to `refs/tags/v0.0.8` in this change. The pin moves to `v0.0.9` in a follow-up commit once that tag exists, because the pinned hash must name the commit that carries the line itself.

Until step 2 is done, the add-on still builds the old bridge. This is stated in `CHANGELOG.md` under 0.0.9. No tag is pushed as part of this work.

## 5. Python server and tests

- **F6:** `hmac.compare_digest` on the UTF-8 bytes of the header and the token, with a missing header treated as an empty string.
- **F7:** After `json.loads`, `data` must be a `dict`, otherwise `ValueError`. A helper returns a required string field and raises `ValueError` for any non-string. It is used for `name`, `mode`, `origin`, `entry`, `peer`, `read`, `control`, `consent`, `ca`, `interface`. Numeric fields (`port`, `max`, `min`, `nominal`) must be strings or integers; booleans and floats are rejected.
- **F8:** `smoke.py` additionally asserts: `GET /` from the non-ingress source returns 403; each POST path with a wrong token returns 403; a valid token from the non-ingress source returns 403.
- **F9:** `test_app.test_isolation` and `test_live.test_scope_and_expiry` skip with a message when `os.name == "nt"`. The Go tests `TestIdentityPersists` and `TestPlanRecorderAppendsAcrossRestart` skip on `runtime.GOOS == "windows"` the same way `limit_test.go` already does.
- **SECURITY.md** gains one sentence recommending a non-root user for the add-on, with the note that `/data` ownership and `openssl` must be checked on a Supervisor first.

## 6. Power history storage

In `addon/journal.py`:

- Table `samples`: `minute INTEGER PRIMARY KEY, lo INTEGER, hi INTEGER, total INTEGER, n INTEGER`. `minute` is the UTC epoch minute.
- `sample(folder, watts, now)` upserts the current minute: `lo = min`, `hi = max`, `total += watts`, `n += 1`. A non-integer or negative reading raises `ValueError` and is not stored.
- Retention is 24 hours. Rows older than 24 h are deleted in `sample()` at most once per hour per call site and in `prune()`. Maximum size is 1 440 rows per plant.
- `samples(folder, since)` returns `[minute, lo, hi]` for minutes at or after `since`, oldest first. Minutes without a reading are absent and are never reported as 0 W.

In `app.py`, the worker calls `sample()` for every `plant observation` line. A failure sets `journal_fault` through the existing `record()` path and does not stop the worker.

New endpoint `POST /history` with body `{"name": "...", "since": <epoch seconds>}`. It is behind the same gates as every POST path: ingress source, CSRF token, body limit, `directory()` validation. It returns `{"samples": [[minute, lo, hi], ...]}`. `since` must be an integer within the last 24 h; anything else yields 400. The response is at most 1 440 entries, about 30 KB.

## 7. Dashboard

All rendering continues to use `textContent` and the DOM API. No value reaches `innerHTML`. The CSP is unchanged.

### 7.1 Persistent history

The card requests `/history` for the last 24 h once per poll cycle. The power chart shows a band from `lo` to `hi` with a range switch of 1 h and 24 h; 1 h is the default. If the plant has no samples yet, the existing ten-minute browser buffer is used. The caption names the source: `24 Stunden aus dem Journal` or `bis zu 10 Minuten seit dem Öffnen`.

### 7.2 Power and limit over time

In the 14-day dialog, a chart for the selected day shows the power band and the limit as a step line. The limit comes from the `lease confirmed` and `LPC state` events of that day and earlier; the last known value before the day starts is carried in. Without any limit event the legend reads `Keine Grenze`. Legend: `über der Grenze`, `im Rahmen`, `ohne Grenze`. The chart uses the browser's local time like the existing hour bars. A gap in samples is a gap, not 0 W.

### 7.3 Warning bar

A sticky bar at the top of the card is shown when any of these holds:

| Condition | Source of the duration |
| --- | --- |
| Measurement older than 30 s while the plant is running and has a source | `last` |
| LPC mode and no heartbeat, or heartbeat older than 60 s | `status.last_heartbeat` |
| Control mode with `unsafe` (register 4108 unclear, process not running) | none; the bar shows the hint without a time |

Text form: `Messung fehlt · seit 14:03`, `Heartbeat fehlt · seit 14:02`, `Register 4108 unklar · am Regler prüfen`. If several hold, the 4108 hint comes first. The bar is an `aside` with `role="status"` inside the card and is not removed by the re-render while the condition holds. The existing pill in the card header stays.

### 7.4 Journal export

Two buttons in the 14-day dialog: `Als JSON exportieren` and `Als CSV exportieren`. Both use the already loaded `/journal` response for the selected plant; no new endpoint. The CSV has the columns `timestamp_utc` (ISO 8601, UTC), `kind`, `payload` (JSON). Fields are quoted, quotes are doubled, and a leading `=`, `+`, `-` or `@` in text is prefixed with a `'` to prevent formula execution in spreadsheet programs. The file name is `idm-journal-<plant>-<date>.json` or `.csv`. A note above the buttons says the file contains private measurements. The existing export of old forecasts (`Alte Prognosen exportieren`) stays unchanged next to them; `README.md` refers to it.

## 8. Verification

Go:

- `go test -race ./...` and `go vet ./...` pass on Linux. On Windows the two permission tests skip.
- New tests: release while faulted (accepted, failed, active still rejected), clock skew at +4 s and +6 s, unsolicited window closed after an accepted write, plan publication failure leaves no table behind.
- Existing tests that assert the old fault behaviour are adapted, not deleted.

Python:

- `python3 -m unittest discover -s addon` passes on Linux. On Windows the two permission tests skip.
- New tests: `sample()` upsert and bounds, retention, `samples()` ordering and the `since` bound, non-dict body, non-string field, non-string `ca`, `/history` gates and validation, constant-time comparison used (by inspecting the source for `compare_digest`).
- `smoke.py` with the added assertions runs in CI's isolated network.

Dashboard: manual check in a browser against a local add-on instance with a plant in `discover` and in `idm_read` mode: chart with and without samples, range switch, limit line, warning bar in each of its three states, both exports opened and checked for correct quoting. The CI syntax check for `index.html` stays.

Not verifiable here: POSIX file permissions on Windows. The permission assertions are confirmed only by CI or a Linux checkout.

## 9. Delivery

- Branch `audit-and-dashboard`, local commits, no push.
- Version 0.0.9 in `addon/config.yaml`, `README.md`, `CHANGELOG.md` and the header of `index.html`.
- `CHANGELOG.md` entry for 0.0.9 lists the behaviour change from 3.1 explicitly and names the open second release step from section 4.
- `docs/lpc.md:129` is corrected for control mode, and the release-while-faulted rule is added.
- `docs/protocol-mapping.md` records the duration-parsing limit.
