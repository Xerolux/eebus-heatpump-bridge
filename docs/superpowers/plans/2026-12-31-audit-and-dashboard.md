# Audit Fixes and Dashboard History Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the nine verified audit findings and add four display functions (persistent history, power-versus-limit chart, warning bar, journal export) to the Supervisor app, released as 0.0.9.

**Architecture:** The Go bridge gets one deliberate behaviour change (release while faulted) plus four bounded fixes. The add-on gets constant-time CSRF comparison, strict field typing, a `samples` table in the existing `journal.db`, a `/history` endpoint, and four rendering functions in `index.html`. All UI values keep going through `textContent` and the DOM API.

**Tech Stack:** Go 1.26.12, enbility eebus-go v0.8.0 / spine-go v0.8.0, Python 3.14 standard library (`http.server`, `sqlite3`, `hmac`), vanilla browser JavaScript, Git.

## Global Constraints

- Spec: `docs/superpowers/specs/2026-12-31-audit-and-dashboard-design.md`. Every task implements a numbered section of it.
- No new control path, no new network connection, no change to limits or consent.
- No value from the server, the journal or the URL reaches `innerHTML`. Only static constants and strings built from numbers that passed `Number.isFinite` may.
- The CSP in `app.py` stays unchanged.
- Every POST path keeps its three gates: ingress source `172.30.32.2`, CSRF token, body limit of 32 KiB.
- Branch `audit-and-dashboard`, local commits only, no push.
- Line endings: the repository stores LF. Do not introduce CRLF.
- Verify with `go test -race ./...`, `go vet ./...` and `python3 -m unittest discover -s addon`. On Windows the four permission tests must skip (Tasks 3 and 9), not fail.
- Version strings become 0.0.9 in `addon/config.yaml`, `addon/index.html`, `README.md`, `addon/DOCS.md`, `CHANGELOG.md` and `addon/CHANGELOG.md` (Task 16).
- Message and label texts are German, matching the existing UI. Log lines and code comments are English, matching the existing code.

---

### Task 1: Release while faulted (Go)

Spec section 3.1. Today `request()` rejects every request when `s.fault` is set, including the peer's explicit withdrawal.

**Files:**
- Modify: `internal/eebus/control.go:15-62`
- Test: `internal/eebus/control_test.go`

**Interfaces:**
- Produces: `(*lpcServer).request(now time.Time, req uc.LoadLimit) bool` with the new fault rule. Consumed by `lpc.go` `event()` (unchanged caller).

- [ ] **Step 1: Write the failing test**

Append to `internal/eebus/control_test.go`:

```go
func TestReleaseWhileFaulted(t *testing.T) {
	now := time.Now()
	s, w, m := liveFixture(now)
	s.lastBeat = now
	if !s.request(now, uc.LoadLimit{Value: 3200, IsActive: true}) {
		t.Fatal(w.ops)
	}
	// A failed renewal blocks the bridge.
	w.fail = true
	later := now.Add(61 * time.Second)
	m.state.ObservedAt = later
	_, _ = s.shadow.ReadState(context.Background())
	s.maintain(later)
	if !s.fault || s.status(later).Physical != "unconfirmed" {
		t.Fatal("renewal failure did not block the bridge")
	}
	// An active write stays rejected while faulted.
	if s.request(later, uc.LoadLimit{Value: 3200, IsActive: true}) || len(w.ops) != 2 {
		t.Fatal("active write while faulted", w.ops)
	}
	// A withdrawal whose command fails keeps the fault and the limit.
	if s.request(later, uc.LoadLimit{}) || !s.fault || !s.owned || len(w.ops) != 3 {
		t.Fatal("failed release changed the state", w.ops)
	}
	// A confirmed withdrawal clears the fault.
	w.fail = false
	if !s.request(later, uc.LoadLimit{}) || s.fault || s.owned || len(w.ops) != 4 || w.ops[3] != "release" {
		t.Fatal("confirmed release did not clear the fault", w.ops)
	}
	if s.status(later).Physical != "idle" {
		t.Fatal(s.status(later))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/eebus -run '^TestReleaseWhileFaulted$' -count=1`
Expected: FAIL with `failed release changed the state` (the request was rejected, so `len(w.ops)` is still 2).

- [ ] **Step 3: Write the implementation**

In `internal/eebus/control.go`, replace the `if s.writer != nil { ... }` block inside `request` so that the fault check lets a withdrawal through:

```go
	if s.writer != nil {
		if s.fault {
			// A withdrawal is the safe direction even after a failed command.
			if req.IsActive || !s.owned {
				return false
			}
		} else if s.owned && !now.Before(s.validUntil) {
			return false
		}
		if req.IsActive {
			minW := s.cfg.Minimum
			if minW == 0 {
				minW = *s.cfg.Failsafe
			}
			if next.watts < minW || next.watts > *s.cfg.Failsafe || (s.owned && next.watts != s.held) || (req.Duration > 0 && req.Duration < 10*time.Second) || !s.fresh(now) {
				return false
			}
			op := "acquire"
			if s.owned {
				op = "renew"
			}
			s.held = next.watts
			if !s.command(op, now) {
				return false
			}
		} else if s.owned && !s.command("release", now) {
			return false
		}
	}
```

In `command`, after the line `s.log.Info("lease confirmed", "operation", op, "watts", s.held)` add:

```go
	if op == "release" && s.fault {
		s.fault = false
		s.log.Info("fault cleared by confirmed release")
	}
```

- [ ] **Step 4: Run the control tests**

Run: `go test -race ./internal/eebus -run 'TestAutomatic|TestReleaseWhileFaulted|TestNoStaleRenewal' -count=1`
Expected: PASS. `TestAutomaticShutdownAndFailure` still passes because its `fail` branch never owns a limit.

- [ ] **Step 5: Commit**

```bash
git add internal/eebus/control.go internal/eebus/control_test.go
git commit -m "Allow a confirmed release while automatic control is faulted"
```

---

### Task 2: Accept small clock skew in fresh() (Go)

Spec section 3.2. `observer.go:150` accepts a sample up to 5 s in the future; `fresh()` accepted none.

**Files:**
- Modify: `internal/eebus/control.go:8-11`
- Test: `internal/eebus/control_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/eebus/control_test.go`:

```go
func TestFreshAcceptsSmallClockSkew(t *testing.T) {
	now := time.Now()
	for skew, want := range map[time.Duration]bool{4 * time.Second: true, 6 * time.Second: false, -61 * time.Second: false} {
		shadow := &plant.Shadow{Observer: &labMeter{state: plant.State{ObservedAt: now.Add(skew), ElectricalPower: 1000}}}
		_, _ = shadow.ReadState(context.Background())
		s := &lpcServer{shadow: shadow}
		if s.fresh(now) != want {
			t.Fatalf("skew %s: fresh = %v, want %v", skew, !want, want)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/eebus -run '^TestFreshAcceptsSmallClockSkew$' -count=1`
Expected: FAIL with `skew 4s: fresh = false, want true`.

- [ ] **Step 3: Write the implementation**

Replace `fresh` in `internal/eebus/control.go`:

```go
func (s *lpcServer) fresh(now time.Time) bool {
	sample := s.shadow.Latest()
	// Match the observer: a Home Assistant clock a few seconds ahead is not a stale sample.
	age := now.Sub(sample.ObservedAt)
	if age < 0 {
		age = 0
	}
	return sample.ElectricalPower >= 0 && !sample.ObservedAt.IsZero() &&
		!sample.ObservedAt.After(now.Add(5*time.Second)) && age <= time.Minute
}
```

- [ ] **Step 4: Run the eebus tests**

Run: `go test -race ./internal/eebus -run 'TestFresh|TestShadowFreshness|TestAutomatic' -count=1`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/eebus/control.go internal/eebus/control_test.go
git commit -m "Accept five seconds of clock skew before control"
```

---

### Task 3: Skip POSIX permission tests on Windows (Go, F9)

**Files:**
- Modify: `internal/eebus/node_test.go:37-40`, `internal/eebus/plan_history_test.go:17-19`

- [ ] **Step 1: Add the skips**

In `internal/eebus/node_test.go`, add `"runtime"` to the import block and change `TestIdentityPersists`:

```go
func TestIdentityPersists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX private key permissions")
	}
	path := filepath.Join(t.TempDir(), "identity.pem")
```

In `internal/eebus/plan_history_test.go`, add `"runtime"` to the import block and start `TestPlanRecorderAppendsAcrossRestart` with:

```go
func TestPlanRecorderAppendsAcrossRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX private file permissions")
	}
	path := filepath.Join(t.TempDir(), "plans.jsonl")
```

- [ ] **Step 2: Run on Windows**

Run: `go test ./internal/eebus -run 'TestIdentityPersists|TestPlanRecorderAppendsAcrossRestart' -count=1 -v`
Expected on Windows: two lines containing `SKIP: requires POSIX`. On Linux: PASS. `gofmt -l internal/` prints nothing.

- [ ] **Step 3: Commit**

```bash
git add internal/eebus/node_test.go internal/eebus/plan_history_test.go
git commit -m "Skip private permission tests where POSIX bits do not exist"
```

---

### Task 4: Shut the node down on start errors (Go, F5)

Spec section 3.3. After `node.Setup()` succeeds, nine `return nil, err` paths leave mDNS and the port bound.

**Files:**
- Modify: `internal/eebus/node.go:104-157`
- Test: `internal/eebus/node_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/eebus/node_test.go`. The `peer_ski` check fails after `Setup()` has bound the port, so the port must be free again afterwards.

```go
func TestStartErrorReleasesPort(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	own := testSKI(t, filepath.Join(dir, "bridge.pem"), "test-bridge")
	cfg := Config{Port: port, IdentityFile: filepath.Join(dir, "bridge.pem"), PeerSKI: own}
	if _, err := Start(cfg, "test-bridge", slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Fatal("a bridge must not trust its own SKI")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("port %d still bound after a failed start: %v", port, err)
	}
	listener.Close()
}
```

Add `"io"` and `"strconv"` to the import block of `node_test.go`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/eebus -run '^TestStartErrorReleasesPort$' -count=1`
Expected: FAIL with `port ... still bound after a failed start`. If it fails because `node.Setup()` itself cannot bind on the current platform, stop and report it; do not change the test.

- [ ] **Step 3: Write the implementation**

In `node.go`, directly after

```go
	if err := node.Setup(); err != nil {
		return nil, err
	}
```

insert:

```go
	// Release mDNS and the bound port whenever a later step fails.
	ok := false
	defer func() {
		if !ok {
			node.Shutdown()
		}
	}()
```

Replace the two successful returns so that the deferred shutdown only runs on an error path. Change

```go
	if committed == nil && control == nil {
		return node.Shutdown, nil
	}
```

to

```go
	if committed == nil && control == nil {
		ok = true
		return node.Shutdown, nil
	}
```

Then replace everything from `done, stopped := make(chan struct{}), make(chan struct{})` down to the end of `startNode` with:

```go
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if committed != nil {
					committed.tick()
				}
				if control != nil {
					control.tick()
				}
			}
		}
	}()
	stop := func() {
		close(done)
		<-stopped
		if control != nil {
			control.shutdown()
		}
		node.Shutdown()
	}
	ok = true
	return stop, nil
}
```

- [ ] **Step 4: Run tests and vet**

Run: `go test -race ./internal/eebus -run 'TestStartErrorReleasesPort|TestIdentityPersists' -count=1 && go vet ./... && gofmt -l internal/`
Expected: PASS, no vet output, no gofmt output.

- [ ] **Step 5: Commit**

```bash
git add internal/eebus/node.go internal/eebus/node_test.go
git commit -m "Shut the SHIP node down when a later start step fails"
```

---

### Task 5: Close the unsolicited write window (Go, F2)

Spec section 3.4. `CloseUnsolicited()` has no caller outside tests.

**Files:**
- Modify: `internal/eebus/itpcm_server.go:164-221`
- Test: `internal/eebus/itpcm_server_test.go:136-150`

- [ ] **Step 1: Extend the existing test with the assertion**

In `internal/eebus/itpcm_server_test.go`, after the block

```go
	if recordedPlans != 1 {
		t.Fatalf("recorded %d plans, want 1", recordedPlans)
	}
```

insert:

```go
	if s.negotiation.Status(now).TableWritable {
		t.Fatal("unsolicited write window stayed open after an accepted table")
	}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/eebus -run '^TestCommittedServerNegotiates' -count=1`
Expected: FAIL with `unsolicited write window stayed open after an accepted table`.

- [ ] **Step 3: Write the implementation**

In `write()` in `itpcm_server.go`, directly after

```go
	if _, err := s.negotiation.AcceptTable(s.now()); err != nil {
		return err
	}
```

insert:

```go
	// An unsolicited table is accepted once; the next cycle reopens the window.
	s.negotiation.CloseUnsolicited()
```

- [ ] **Step 4: Run the ITPCM tests**

Run: `go test -race ./internal/eebus ./internal/itpcm -run 'TestCommitted|TestITPCM|TestNegotiat' -count=1`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/eebus/itpcm_server.go internal/eebus/itpcm_server_test.go
git commit -m "Close the unsolicited incentive window after one accepted table"
```

---

### Task 6: Publish the plan before committing the table (Go, F3)

Spec section 3.5. A failed plan publication left the table committed while reporting the write as rejected.

**Files:**
- Modify: `internal/eebus/itpcm_server.go` (`write`)
- Test: `internal/eebus/itpcm_server_test.go`

**Interfaces:**
- Consumes: `spineapi.FeatureLocalInterface.UpdateData(function model.FunctionType, data any, filterPartial *model.FilterType, filterDelete *model.FilterType) *model.ErrorType`.

- [ ] **Step 1: Write the failing test**

Append to `internal/eebus/itpcm_server_test.go`:

```go
type failingSeries struct{ spineapi.FeatureLocalInterface }

func (failingSeries) UpdateData(model.FunctionType, any, *model.FilterType, *model.FilterType) *model.ErrorType {
	return model.NewErrorType(model.ErrorNumberTypeCommandRejected, "plan unavailable")
}

func TestCommittedServerKeepsStateWhenPlanPublicationFails(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	device := spine.NewDeviceLocal("Test", "Bridge", "1", "test", "d:_n:Test_Bridge-2", model.DeviceTypeTypeGeneric, model.NetworkManagementFeatureSetTypeSmart)
	entity := spine.NewEntityLocal(device, model.EntityTypeTypeHeatPumpAppliance, []model.AddressEntityType{1}, time.Second)
	s, err := addCommittedServer(entity, "test-ski", itpcm.Options{RequestTimeout: time.Minute, UnsolicitedDelay: time.Second},
		fixedObservation{plant.State{ObservedAt: now, ElectricalPower: 1500}})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	write := func(cmd model.CmdType) *model.ErrorType {
		return s.HandleMessage(&spineapi.Message{
			Cmd: cmd, CmdClassifier: model.CmdClassifierTypeWrite,
			DeviceRemote: testPeer{ski: "test-ski", sender: &testSender{}}, FeatureRemote: testCEMFeature{},
			RequestHeader: &model.HeaderType{AckRequest: util.Ptr(true)},
		})
	}
	if err := write(validDescription()); err != nil {
		t.Fatal(err)
	}
	if err := s.negotiation.Request(now); err != nil {
		t.Fatal(err)
	}
	working := s.series
	s.series = failingSeries{working}
	if err := write(validTable()); err == nil {
		t.Fatal("a write with an unpublished plan was acknowledged")
	}
	if len(s.table.IncentiveSlot) != 0 || s.negotiation.Status(now).Phase != itpcm.AwaitingTable {
		t.Fatal("table was committed although its plan was not published")
	}
	s.series = working
	if err := write(validTable()); err != nil {
		t.Fatalf("retry after a publication failure was rejected: %v", err)
	}
	if len(s.table.IncentiveSlot) != 1 || s.negotiation.Status(now).TableWritable {
		t.Fatal("retry did not commit the table or left the window open")
	}
}

func validDescription() model.CmdType {
	return model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableDescriptionData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableDescriptionData: &model.IncentiveTableDescriptionDataType{IncentiveTableDescription: []model.IncentiveTableDescriptionType{{
			TariffDescription: &model.TariffDescriptionDataType{TariffId: util.Ptr(model.TariffIdType(1))},
			Tier: []model.IncentiveTableDescriptionTierType{{
				TierDescription:     &model.TierDescriptionDataType{TierId: util.Ptr(model.TierIdType(1)), TierType: util.Ptr(model.TierTypeType("dynamicCost"))},
				BoundaryDescription: []model.TierBoundaryDescriptionDataType{{BoundaryId: util.Ptr(model.TierBoundaryIdType(1)), BoundaryType: util.Ptr(model.TierBoundaryTypeType("powerBoundary")), BoundaryUnit: util.Ptr(model.UnitOfMeasurementTypeW)}},
				IncentiveDescription: []model.IncentiveDescriptionDataType{{IncentiveId: util.Ptr(model.IncentiveIdType(1)), IncentiveType: util.Ptr(model.IncentiveTypeType("absoluteCost")), Currency: util.Ptr(model.CurrencyType("EUR")), Unit: util.Ptr(model.UnitOfMeasurementTypeWh)}},
			}},
		}}},
	}
}

func validTable() model.CmdType {
	slot := sampleSlot(1, -3)
	return model.CmdType{
		Function: util.Ptr(model.FunctionTypeIncentiveTableData),
		Filter:   []model.FilterType{*model.NewFilterTypePartial()},
		IncentiveTableData: &model.IncentiveTableDataType{IncentiveTable: []model.IncentiveTableType{{
			Tariff: &model.TariffDataType{TariffId: util.Ptr(model.TariffIdType(1))},
			IncentiveSlot: []model.IncentiveTableIncentiveSlotType{slot},
		}}},
	}
}
```

`sampleSlot` from `itpcm_partial_test.go` provides a complete slot from 2026-01-01 to 2026-01-02, which satisfies the 24-hour rule for `now` = 2026-01-01.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/eebus -run '^TestCommittedServerKeepsState' -count=1`
Expected: FAIL with `table was committed although its plan was not published`.

- [ ] **Step 3: Write the implementation**

Replace the tail of `write()` from `if _, err := s.negotiation.AcceptTable(s.now()); err != nil {` to the end of the function with:

```go
	if plan != nil {
		if planErr := s.series.UpdateData(model.FunctionTypeTimeSeriesListData, plan, nil, nil); planErr != nil {
			return errors.New(planErr.String())
		}
	}
	if _, err := s.negotiation.AcceptTable(s.now()); err != nil {
		return err
	}
	// An unsolicited table is accepted once; the next cycle reopens the window.
	s.negotiation.CloseUnsolicited()
	s.table = table
	s.publishDescription(s.now(), true)
	_ = s.UpdateData(model.FunctionTypeIncentiveTableData, &model.IncentiveTableDataType{
		IncentiveTable: []model.IncentiveTableType{table},
	}, nil, nil)
	if plan != nil {
		_ = s.negotiation.FinishPlan(s.now(), true)
		slots := powerSlots(plan.TimeSeriesData[0].TimeSeriesSlot)
		if simulation, ok := s.observer.(interface{ SetSimulationSchedule([]plant.PowerSlot) }); ok {
			simulation.SetSimulationSchedule(slots)
		}
		if s.recordPlan != nil {
			s.recordPlan(s.now(), slots)
		}
	}
	return nil
```

- [ ] **Step 4: Run the ITPCM tests**

Run: `go test -race ./... && go vet ./...`
Expected: PASS in every package on Linux. On Windows the only non-pass lines are the three SKIP lines from Tasks 3 and 9 (the Python one is not part of Go).

- [ ] **Step 5: Commit**

```bash
git add internal/eebus/itpcm_server.go internal/eebus/itpcm_server_test.go
git commit -m "Publish the plan before committing an incentive table"
```

---

### Task 7: Constant-time CSRF check and strict field typing (Python, F6, F7)

**Files:**
- Modify: `addon/app.py` (imports, `directory`, `preflight`, `configure`, `do_POST`)
- Test: `addon/test_app.py`

**Interfaces:**
- Produces: `text(data, key) -> str`, `number(data, key, digits=5) -> int`. Both raise `ValueError` on a missing or wrongly typed field. Consumed by Tasks 8 and 11.

- [ ] **Step 1: Write the failing test**

Add a test class at the end of `addon/test_app.py`, before `if __name__ == "__main__":`:

```python
class Gates(unittest.TestCase):
    """Every POST path is gated by source address, token and field types."""

    @classmethod
    def setUpClass(cls):
        import threading
        from http.server import ThreadingHTTPServer

        old = os.umask(0o077)
        cls.addClassCleanup(os.umask, old)
        temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(temp.cleanup)
        change = patch.object(app, "ROOT", Path(temp.name))
        change.start()
        cls.addClassCleanup(change.stop)
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), app.Handler)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.addClassCleanup(cls.server.server_close)
        cls.addClassCleanup(cls.server.shutdown)

    def request(self, path, data=None, token=None, ingress=True):
        import http.client

        source = ("172.30.32.2" if ingress else "127.0.0.1", 0)
        conn = http.client.HTTPConnection("127.0.0.1", self.server.server_port, source_address=source, timeout=10)
        body = None if data is None else data if isinstance(data, bytes) else json.dumps(data)
        try:
            conn.request("GET" if body is None else "POST", path, body, {"X-Bridge-CSRF": token} if token else {})
            response = conn.getresponse()
            return response.status, response.read()
        finally:
            conn.close()

    def test_source_and_token_gates(self):
        self.assertEqual(self.request("/", ingress=False)[0], 403)
        self.assertEqual(self.request("/state", ingress=False)[0], 403)
        self.assertIn(app.TOKEN.encode(), self.request("/")[1])
        for path in ("/journal", "/plan", "/setup", "/history", "/rotate", "/stop", "/reset"):
            self.assertEqual(self.request(path, {"name": "lab"})[0], 403, path)
            self.assertEqual(self.request(path, {"name": "lab"}, "x" * 43)[0], 403, path)
            self.assertEqual(self.request(path, {"name": "lab"}, app.TOKEN, ingress=False)[0], 403, path)
        self.assertEqual(self.request("/reset", {"name": "lab"}, app.TOKEN)[0], 200)

    def test_field_types(self):
        status, _ = self.request("/journal", ["lab"], app.TOKEN)
        self.assertEqual(status, 400)
        self.assertEqual(self.request("/journal", {"name": ["lab"]}, app.TOKEN)[0], 400)
        self.assertEqual(self.request("/history", {"name": "lab", "since": "now"}, app.TOKEN)[0], 400)
        for bad in ({"ca": []}, {"ca": None}, {"origin": 1}, {"peer": ["a" * 40]}, {"max": 3200.5}, {"max": True}, {"port": "4712 "}):
            fields = dict(name="badtypes", port=4712, mode="lpc_shadow", origin="https://ha.example.org", entry="t", peer="a" * 40,
                          read="r" * 43, min=0, max=3200, nominal=8000, ca="", consent="", control="", interface="")
            with patch.object(app, "preflight"), self.assertRaises(ValueError):
                app.configure({**fields, **bad})

    def test_constant_time_comparison(self):
        import hmac
        import inspect

        self.assertIn("compare_digest", inspect.getsource(app.Handler.do_POST))


class Types(unittest.TestCase):
    def test_helpers(self):
        self.assertEqual(app.text({"a": "x"}, "a"), "x")
        self.assertEqual(app.number({"n": "4712"}, "n"), 4712)
        self.assertEqual(app.number({"n": 5}, "n"), 5)
        for data, key in (({"a": 1}, "a"), ({}, "a"), ({"a": None}, "a")):
            with self.assertRaises(ValueError):
                app.text(data, key)
        for value in (True, 1.5, "4712 ", "-1", "١٢٣", "123456"):
            with self.assertRaises(ValueError):
                app.number({"n": value}, "n")
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `python -I -m unittest test_app.Gates test_app.Types -v` from the `addon` directory.
Expected: errors for missing `app.text` / `app.number`; `test_field_types` fails because `{"ca": []}` raises `AttributeError`.

- [ ] **Step 3: Write the implementation**

In `addon/app.py` add `hmac` to the imports (alphabetically after `http.client` is wrong; place it between `http.client` and `ssl` as `import hmac`) and add two helpers above `directory`:

```python
def text(data, key):
    value = data.get(key)
    if not isinstance(value, str):
        raise ValueError
    return value


def number(data, key, digits=5):
    value = data.get(key)
    if isinstance(value, bool) or not isinstance(value, (int, str)) or not re.fullmatch(r"[0-9]{1,%d}" % digits, str(value)):
        raise ValueError
    return int(value)
```

Apply these replacements in `addon/app.py`:

1. `def directory(name):` stays; its callers change. Replace every `directory(data["name"])` with `directory(text(data, "name"))` (in `configure`, `/rotate`, `/stop`, `/reset` and `/journal`).
2. In `preflight`: `ca = data.get("ca", "").strip()` becomes `ca = text(data, "ca").strip()`; `data["origin"]` becomes `text(data, "origin")`; `data["entry"]` becomes `text(data, "entry")`; `data["read"]` becomes `text(data, "read")`; `data["control"]` becomes `text(data, "control")`; `high = int(data["max"])` becomes `high = number(data, "max")`; `low = int(data["min"]) or high` becomes `low = number(data, "min") or high`.
3. In `configure`: `port = int(data["port"])` becomes `port = number(data, "port")`; `if interface := data.get("interface", ""):` becomes `if interface := text(data, "interface"):`; `urlsplit(data["origin"])` becomes `urlsplit(text(data, "origin"))`; `data["origin"]` in the three `live.LOCAL` comparisons becomes `text(data, "origin")`; `data["entry"]` becomes `text(data, "entry")`; `data["peer"]` becomes `text(data, "peer")`; `data["read"]` becomes `text(data, "read")`; `map(int, (data["max"], data["min"], data["nominal"]))` becomes `(number(data, "max"), number(data, "min"), number(data, "nominal"))`; `data.get("ca", "").strip()` (three occurrences) becomes `text(data, "ca").strip()` and `data["ca"].strip()` becomes `text(data, "ca").strip()`; `data.get("consent") != "4108"` becomes `text(data, "consent") != "4108"`; `data["control"]` (two occurrences) becomes `text(data, "control")`.
4. In `do_POST`: replace `self.headers.get("X-Bridge-CSRF") != TOKEN` with `not hmac.compare_digest(self.headers.get("X-Bridge-CSRF", "").encode(), TOKEN.encode())`, and directly after `data = json.loads(self.rfile.read(n))` add:

```python
            if not isinstance(data, dict):
                raise ValueError
```

The HTML form sends `max`, `min` and `nominal` as strings and `port` as a string; `number` accepts both.

- [ ] **Step 4: Run the Python tests**

Run: `python -I -m unittest discover -s addon`
Expected: on Linux all tests pass. On Windows `test_isolation` and `test_scope_and_expiry` still fail until Task 9; the new tests pass.

- [ ] **Step 5: Commit**

```bash
git add addon/app.py addon/test_app.py
git commit -m "Compare the CSRF token in constant time and reject mistyped fields"
```

---

### Task 8: Strengthen the smoke test (Python, F8)

**Files:**
- Modify: `addon/smoke.py:37-39`

- [ ] **Step 1: Extend the assertions**

Replace the first three assertions in `addon/smoke.py`:

```python
        assert request("/state", ingress=False)[0] == 403
        assert request("/setup", {})[0] == 403
        assert app.TOKEN.encode() in request("/")[1]
```

with:

```python
        assert request("/", ingress=False)[0] == 403
        assert request("/state", ingress=False)[0] == 403
        assert app.TOKEN.encode() in request("/")[1]
        for path in ("/journal", "/plan", "/setup", "/history", "/rotate", "/stop", "/reset"):
            assert request(path, {"name": "wp0"})[0] == 403, path
            assert request(path, {"name": "wp0"}, "x" * 43)[0] == 403, path
            assert request(path, {"name": "wp0"}, app.TOKEN, ingress=False)[0] == 403, path
```

- [ ] **Step 2: Run it**

The smoke test needs a Linux network namespace and a built bridge. Run on Linux:

```bash
go build -o /tmp/bridge ./cmd/bridge
sudo unshare -n bash -eu -c 'ip link set lo up; ip link add test0 type dummy; ip addr add 192.0.2.1/24 dev test0; ip link set test0 up; ip addr add 172.30.32.2/32 dev lo; exec python3 addon/smoke.py /tmp/bridge'
```

Expected: `Isolated ingress and two SHIP workers started`, exit code 0. If no Linux environment is available, state that this step was not run; CI runs it on every push.

- [ ] **Step 3: Commit**

```bash
git add addon/smoke.py
git commit -m "Assert every ingress gate in the smoke test"
```

---

### Task 9: Skip POSIX permission tests on Windows and note the non-root recommendation (Python, F9)

**Files:**
- Modify: `addon/test_app.py:28`, `addon/test_live.py:48`
- Modify: `SECURITY.md`

- [ ] **Step 1: Add the skips**

In `addon/test_app.py`, `test_isolation` starts with `@patch.object(app, "launch")`. Directly above the decorators insert a new method is wrong; instead add at the start of the method body:

```python
    @patch.object(app, "launch")
    @patch.object(app, "preflight")
    def test_isolation(self, preflight, launch):
        if os.name == "nt":
            self.skipTest("requires POSIX private file permissions")
        app.configure(self.fields)
```

In `addon/test_live.py`, start `test_scope_and_expiry` with:

```python
    def test_scope_and_expiry(self):
        if os.name == "nt":
            self.skipTest("requires POSIX private file permissions")
        key = secrets.token_urlsafe(32)
```

and add `import os` to its imports.

- [ ] **Step 2: Run on Windows**

Run: `python -I -m unittest discover -s addon`
Expected on Windows: `OK (skipped=2)`. On Linux: all pass, no skip.

- [ ] **Step 3: Add the recommendation**

Append to `SECURITY.md`:

```markdown

Run the Supervisor app as a non-root user where the Supervisor supports it. The app and its bridge child currently run as root. Before changing `addon/config.yaml`, check on a Supervisor that `/data` is writable and that `openssl` can create the client identity under the chosen UID.
```

- [ ] **Step 4: Commit**

```bash
git add addon/test_app.py addon/test_live.py SECURITY.md
git commit -m "Skip file permission tests on Windows and record the non-root gap"
```

---

### Task 10: Store power samples (Python, spec section 6)

**Files:**
- Modify: `addon/journal.py`
- Modify: `addon/app.py` (`worker`)
- Test: `addon/test_journal.py`

**Interfaces:**
- Produces: `journal.SAMPLE_WINDOW = 86400`; `journal.sample(folder, watts, *, now=None)`; `journal.samples(folder, since) -> list[[minute, lo, hi]]` oldest first; `app.store(folder, watts)`. Consumed by Task 11 (endpoint) and Task 12 (UI).

- [ ] **Step 1: Write the failing tests**

Append to `addon/test_journal.py` inside the `Journal` class:

```python
    def test_samples(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            now = 1_800_000_000
            for offset, watts in ((0, 1000), (5, 3000), (65, 2000)):
                journal.sample(root, watts, now=now + offset)
            self.assertEqual(journal.samples(root, now), [[now, 1000, 3000], [now + 60, 2000, 2000]])
            self.assertEqual(journal.samples(root, now + 60), [[now + 60, 2000, 2000]])
            self.assertEqual(journal.samples(root, now + 120), [])
            for bad in (-1, 1500.5, "1500", True, None):
                with self.assertRaises(ValueError):
                    journal.sample(root, bad, now=now)
            journal.sample(root, 1500, now=now + journal.SAMPLE_WINDOW + 120)
            self.assertEqual(journal.samples(root, now - 1), [[now + journal.SAMPLE_WINDOW + 120, 1500, 1500]])
            journal.prune(root)
            self.assertEqual(journal.samples(root, now - 1), [[now + journal.SAMPLE_WINDOW + 120, 1500, 1500]])

    def test_prune_without_samples(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            journal.write(root, "unavailable", {}, now=1_800_000_000)
            journal.prune(root)
            self.assertEqual(journal.samples(root, 0), [])
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `python -I -m unittest test_journal -v` from `addon`.
Expected: errors `module 'journal' has no attribute 'SAMPLE_WINDOW'`.

- [ ] **Step 3: Write the implementation**

In `addon/journal.py` add above `def write`:

```python
SAMPLE_WINDOW = 86400
_SAMPLES = "CREATE TABLE IF NOT EXISTS samples (minute INTEGER PRIMARY KEY, lo INTEGER, hi INTEGER, total INTEGER, n INTEGER)"
```

and add at the end of the file:

```python
def sample(folder, watts, *, now=None):
    """Aggregate readings into one-minute buckets. Gaps stay missing, never zero."""
    if type(watts) is not int or watts < 0:
        raise ValueError
    now = int(time.time() if now is None else now)
    minute = now - now % 60
    with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db, db:
        db.execute(_SAMPLES)
        db.execute(
            "INSERT INTO samples VALUES(?,?,?,?,1) ON CONFLICT(minute) DO UPDATE SET "
            "lo=min(lo,excluded.lo), hi=max(hi,excluded.hi), total=total+excluded.total, n=n+1",
            (minute, watts, watts, watts),
        )
        if minute % 3600 == 0:
            db.execute("DELETE FROM samples WHERE minute < ?", (now - SAMPLE_WINDOW,))


def samples(folder, since):
    if not (folder / "journal.db").exists():
        return []
    with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db:
        return [
            list(row)
            for row in db.execute("SELECT minute,lo,hi FROM samples WHERE minute >= ? ORDER BY minute", (since - since % 60,))
        ]
```

Change `prune` to:

```python
def prune(folder):
    if (folder / "journal.db").exists():
        with closing(sqlite3.connect(folder / "journal.db", timeout=2)) as db, db:
            db.execute(_SAMPLES)
            db.execute("DELETE FROM samples WHERE minute < ?", (int(time.time()) - SAMPLE_WINDOW,))
            db.execute("DELETE FROM events WHERE ts < ?", (int(time.time()) - WINDOW,))
```

In `addon/app.py` add below `record`:

```python
def store(folder, watts):
    try:
        journal.sample(folder, watts, now=int(time.time()))
    except (OSError, ValueError, sqlite3.Error):
        if folder in RUN:
            RUN[folder]["journal_fault"] = True
```

and in `worker`, replace

```python
            elif msg == "plant observation":
                state["last"] = int(time.time())
                state["watts"] = row.get("electrical_power_w")
```

with

```python
            elif msg == "plant observation":
                state["last"] = int(time.time())
                state["watts"] = row.get("electrical_power_w")
                store(folder, state["watts"])
```

- [ ] **Step 4: Run the Python tests**

Run: `python -I -m unittest discover -s addon`
Expected: OK.

- [ ] **Step 5: Commit**

```bash
git add addon/journal.py addon/app.py addon/test_journal.py
git commit -m "Keep a bounded one-minute power history per plant"
```

---

### Task 11: Add the /history endpoint (Python, spec section 6)

**Files:**
- Modify: `addon/app.py` (`do_POST`)
- Test: `addon/test_app.py` (`Gates`)

- [ ] **Step 1: Write the failing test**

Add to the `Gates` class in `addon/test_app.py`:

```python
    def test_history(self):
        folder = app.ROOT / "hist"
        folder.mkdir()
        now = int(time.time())
        journal.sample(folder, 1000, now=now - 120)
        journal.sample(folder, 2000, now=now - 60)
        self.assertEqual(self.request("/history", {"name": "hist", "since": now - 3600}, app.TOKEN)[0], 200)
        self.assertEqual(json.loads(self.request("/history", {"name": "hist", "since": now - 3600}, app.TOKEN)[1]),
                         {"samples": [[now - 120 - (now - 120) % 60, 1000, 1000], [now - 60 - (now - 60) % 60, 2000, 2000]]})
        self.assertEqual(json.loads(self.request("/history", {"name": "hist", "since": now - 90}, app.TOKEN)[1])["samples"],
                         [[now - 60 - (now - 60) % 60, 2000, 2000]])
        self.assertEqual(json.loads(self.request("/history", {"name": "absent", "since": now - 60}, app.TOKEN)[1]), {"samples": []})
        for since in (now + 1, now - 90000, True, "yesterday", None):
            self.assertEqual(self.request("/history", {"name": "hist", "since": since}, app.TOKEN)[0], 400)
        self.assertEqual(self.request("/history", {"name": "../x", "since": now}, app.TOKEN)[0], 400)
```

Add `import journal` and `import time` to the imports of `test_app.py`.

- [ ] **Step 2: Run test to verify it fails**

Run: `python -I -m unittest test_app.Gates.test_history -v` from `addon`.
Expected: FAIL with `404 != 200`.

- [ ] **Step 3: Write the implementation**

In `do_POST` in `addon/app.py`, directly below the `/journal` branch, add:

```python
                if self.path == "/history":
                    since = number(data, "since", 12)
                    if not 0 <= time.time() - since <= journal.SAMPLE_WINDOW:
                        raise ValueError
                    return self.send(json.dumps(dict(samples=journal.samples(directory(text(data, "name")), since))))
```

- [ ] **Step 4: Run the Python tests**

Run: `python -I -m unittest discover -s addon`
Expected: OK.

- [ ] **Step 5: Commit**

```bash
git add addon/app.py addon/test_app.py
git commit -m "Serve the bounded power history behind the existing gates"
```

---

### Task 12: Persistent history chart with range switch (UI, spec section 7.1)

**Files:**
- Modify: `addon/index.html` (script: `plot`, `update`; style: none needed)

**Interfaces:**
- Consumes: `POST /history` → `{samples: [[minute, lo, hi], ...]}` (Task 11).
- Produces: `store` (Map name → samples) and `ranges` (Map name → seconds) read by Task 13.

- [ ] **Step 1: Rename the existing plot and add the history loader**

In `addon/index.html`, rename the existing `function plot(el,row){` to `function livePlot(el,row){`.

Add directly above it:

Add directly above it:

```js
const store=new Map(),ranges=new Map()
const X=(t,start,end)=>(3+594*(t*1000-start)/(end-start)).toFixed(1),Y=(v,top)=>(80-70*v/top).toFixed(1)
async function loadHistory(name){try{const r=await post('history',{name,since:Math.floor(Date.now()/1000)-86400});if(Array.isArray(r?.samples))store.set(name,r.samples.filter(p=>Number.isFinite(p[0])&&Number.isFinite(p[1])&&Number.isFinite(p[2])))}catch(e){}}
function historyPlot(box,s,start,end){
 const top=Math.max(1,...s.map(p=>p[2]))*1.1
 let d='',upper=[],lower=[],prev
 const close=()=>{if(upper.length>1)d+='M'+upper.join('L')+'L'+lower.reverse().join('L')+'Z';upper=[];lower=[]}
 for(const p of s){
  if(prev&&p[0]-prev>90)close()
  upper.push(X(p[0],start,end)+','+Y(p[2],top));lower.push(X(p[0],start,end)+','+Y(p[1],top));prev=p[0]}
 close()
 const svg=document.createElementNS('http://www.w3.org/2000/svg','svg')
 svg.setAttribute('class','graph');svg.setAttribute('viewBox','0 0 600 90');svg.setAttribute('preserveAspectRatio','none');svg.setAttribute('aria-hidden','true')
 svg.innerHTML='<path d="M0 10H600M0 45H600M0 80H600" stroke="var(--line)" stroke-dasharray="4 5"/><path d="'+d+'" fill="#19a695" fill-opacity=".28"/>'
 box.append(svg)
 add(box,'small','Band aus Minimum und Maximum je Minute · Lücke = kein Messwert')
 add(box,'small',watts(Math.min(...s.map(p=>p[1])))+' bis '+watts(Math.max(...s.map(p=>p[2]))))
}
function plot(el,row){
 const span=(ranges.get(row.name)||3600)*1000,end=Math.floor(Date.now()/1000)*1000,start=end-span
 const s=(store.get(row.name)||[]).filter(p=>p[0]*1000>=start&&p[0]*1000<=end)
 if(s.length<2)return livePlot(el,row)
 const box=add(el,'div','','box');add(box,'h2','Stromaufnahme')
 add(box,'small',span==3600000?'Letzte Stunde aus dem Journal':'Letzte 24 Stunden aus dem Journal')
 historyPlot(box,s,start,end)
 const rowButtons=add(box,'div','','actions')
 for(const [label,seconds] of [['1 Stunde',3600],['24 Stunden',86400]]){
  const b=add(rowButtons,'button',label,'soft');b.type='button';b.disabled=(ranges.get(row.name)||3600)==seconds
  b.onclick=()=>{if(seconds==3600)ranges.delete(row.name);else ranges.set(row.name,seconds);update()}}
}
```

`d` contains only output of `X` and `Y`, both derived from numbers that passed `Number.isFinite`. `draw` keeps calling `plot(a,row)`.

- [ ] **Step 2: Load history before drawing**

In `update`, replace

```js
 const rows=await r.json()
```

with

```js
 const rows=await r.json()
 await Promise.all(rows.map(row=>row.source?loadHistory(row.name):Promise.resolve()))
```

- [ ] **Step 3: Check syntax and run the app manually**

Run: `node -e "new Function(require('fs').readFileSync('addon/index.html','utf8').split('<script nonce=')[1].split('>').slice(1).join('>').split('</script>')[0])"`
Expected: no output.

Start a local instance following the Task 15 checklist and confirm: a plant with at least two minutes of readings shows a filled band with the caption `Letzte Stunde aus dem Journal`; clicking `24 Stunden` widens the range and disables that button; a plant without samples shows the previous line chart.

- [ ] **Step 4: Commit**

```bash
git add addon/index.html
git commit -m "Show a persistent power band from the journal with a range switch"
```

---

### Task 13: Power and limit chart in the journal dialog (UI, spec section 7.2)

**Files:**
- Modify: `addon/index.html` (`review`)

**Interfaces:**
- Consumes: `store` (Task 12). Produces: `limitSteps(events, start)`.

- [ ] **Step 1: Switch the day selector to epoch values**

In `review`, replace

```js
 const day=t=>new Date(t*1000).toLocaleDateString('de-DE',{weekday:'short',day:'2-digit',month:'2-digit',year:'numeric'})
 const days=[...new Set(events.map(r=>day(r[0])))]
 for(const d of days)daySelect.add(new Option(d,d))
```

with

```js
 const day=t=>new Date(t*1000).toLocaleDateString('de-DE',{weekday:'short',day:'2-digit',month:'2-digit',year:'numeric'})
 const startOf=t=>{const x=new Date(t*1000);x.setHours(0,0,0,0);return Math.floor(x.getTime()/1000)}
 const days=new Map()
 for(const r of events)if(!days.has(day(r[0])))days.set(day(r[0]),startOf(r[0]))
 for(const [label,start] of [...days].sort((a,b)=>b[1]-a[1]))daySelect.add(new Option(label,String(start)))
```

and in `render` replace the two uses of `day(r[0])==daySelect.value` and the hour bucket with:

```js
 const start=Number(daySelect.value),entries=events.filter(r=>startOf(r[0])==start),calculated=entries.filter(r=>r[1]=='forecast')
```

and

```js
  const bucket=entries.filter(r=>filter.value=='forecast'?r[1]=='forecast':r[1]=='lease confirmed'||r[1]=='LPC decision').filter(r=>Math.floor((r[0]-start)/3600)==h)
```

- [ ] **Step 2: Add the limit steps and the chart**

Add above `function review(events,name){`:

```js
let current=null
function limitSteps(events,start){
 const changes=events.filter(r=>['lease confirmed','LPC state'].includes(r[1])).sort((a,b)=>a[0]-b[0])
 const value=(kind,d)=>kind=='lease confirmed'?(d[0]=='release'?null:d[1]):d[1]
 let cap=null
 for(const [ts,kind,d] of changes){
  if(ts>=start)break
  const next=value(kind,d)
  cap=Number.isFinite(next)?next:null}
 const steps=[[start,cap]]
 for(const [ts,kind,d] of changes){
  if(ts<start)continue
  if(ts>=start+86400)break
  const next=value(kind,d),nextCap=Number.isFinite(next)?next:null
  if(nextCap!==cap){cap=nextCap;steps.push([ts,cap])}}
 return steps
}
function dayChart(list,events,start){
 const steps=limitSteps(events,start),power=(store.get(current)||[]).filter(p=>p[0]>=start&&p[0]<start+86400&&Number.isFinite(p[0])&&Number.isFinite(p[1])&&Number.isFinite(p[2]))
 const top=Math.max(1,...power.map(p=>p[2]),...steps.map(s=>s[1]||0))*1.1
 const x=t=>(3+594*(t-start)/86400).toFixed(1),y=v=>(80-70*v/top).toFixed(1)
 let band='',upper=[],lower=[],prev
 const close=()=>{if(upper.length>1)band+='M'+upper.join('L')+'L'+lower.reverse().join('L')+'Z';upper=[];lower=[]}
 for(const p of power){
  if(prev&&p[0]-prev>90)close()
  upper.push(x(p[0])+','+y(p[2]));lower.push(x(p[0])+','+y(p[1]));prev=p[0]}
 close()
 let line=''
 for(const [ts,cap] of steps)line+=(line?'L':'M')+x(ts)+','+(cap==null?90:y(cap))
 if(steps.length&&steps.at(-1)[0]<start+86400){const last=steps.at(-1)[1];line+='L'+x(start+86400)+','+(last==null?90:y(last))}
 const svg=document.createElementNS('http://www.w3.org/2000/svg','svg')
 svg.setAttribute('class','graph');svg.setAttribute('viewBox','0 0 600 90');svg.setAttribute('preserveAspectRatio','none');svg.setAttribute('aria-hidden','true')
 svg.innerHTML='<path d="M0 10H600M0 45H600M0 80H600" stroke="var(--line)" stroke-dasharray="4 5"/><path d="'+band+'" fill="#19a695" fill-opacity=".28"/><path d="'+line+'" stroke="#d99b37" stroke-width="2" fill="none"/>'
 list.append(svg)
 const capped=steps.some(s=>s[1]!=null)
 const capAt=t=>{let c=null;for(const [ts,v] of steps){if(ts>t)break;c=v}return c}
 let above=0,within=0
 for(const p of power){const c=capAt(p[0]);if(c==null)continue;if(p[2]>c)above++;else within++}
 list.append(node('p',!capped?'Keine Grenze an diesem Tag.':!power.length?'Gelbe Linie: Grenze laut Journal. Für diesen Tag liegen keine Leistungsminuten vor.':above+' Minuten über der Grenze · '+within+' im Rahmen · gelbe Linie: Grenze'))
}
let current=null
function limitSteps(events,start){
 const changes=events.filter(r=>['lease confirmed','LPC state'].includes(r[1])).sort((a,b)=>a[0]-b[0])
 const value=(kind,d)=>kind=='lease confirmed'?(d[0]=='release'?null:d[1]):d[1]
 let cap=null
 for(const [ts,kind,d] of changes){
  if(ts>=start)break
  const next=value(kind,d)
  cap=Number.isFinite(next)?next:null}
 const steps=[[start,cap]]
 for(const [ts,kind,d] of changes){
  if(ts<start)continue
  if(ts>=start+86400)break
  const next=value(kind,d),nextCap=Number.isFinite(next)?next:null
  if(nextCap!==cap){cap=nextCap;steps.push([ts,cap])}}
 return steps
}
function dayChart(list,events,start){
 const steps=limitSteps(events,start),power=(store.get(current)||[]).filter(p=>p[0]>=start&&p[0]<start+86400&&Number.isFinite(p[0])&&Number.isFinite(p[1])&&Number.isFinite(p[2]))
 const top=Math.max(1,...power.map(p=>p[2]),...steps.map(s=>s[1]||0))*1.1
 const x=t=>(3+594*(t-start)/86400).toFixed(1),y=v=>(80-70*v/top).toFixed(1)
 let band='',upper=[],lower=[],prev
 const close=()=>{if(upper.length>1)band+='M'+upper.join('L')+'L'+lower.reverse().join('L')+'Z';upper=[];lower=[]}
 for(const p of power){
  if(prev&&p[0]-prev>90)close()
  upper.push(x(p[0])+','+y(p[2]));lower.push(x(p[0])+','+y(p[1]));prev=p[0]}
 close()
 let line=''
 for(const [ts,cap] of steps)line+=(line?'L':'M')+x(ts)+','+(cap==null?90:y(cap))
 if(steps.length&&steps.at(-1)[0]<start+86400){const last=steps.at(-1)[1];line+='L'+x(start+86400)+','+(last==null?90:y(last))}
 const svg=document.createElementNS('http://www.w3.org/2000/svg','svg')
 svg.setAttribute('class','graph');svg.setAttribute('viewBox','0 0 600 90');svg.setAttribute('preserveAspectRatio','none');svg.setAttribute('aria-hidden','true')
 svg.innerHTML='<path d="M0 10H600M0 45H600M0 80H600" stroke="var(--line)" stroke-dasharray="4 5"/><path d="'+band+'" fill="#19a695" fill-opacity=".28"/><path d="'+line+'" stroke="#d99b37" stroke-width="2" fill="none"/>'
 list.append(svg)
 const capped=steps.some(s=>s[1]!=null)
 const capAt=t=>{let c=null;for(const [ts,v] of steps){if(ts>t)break;c=v}return c}
 let above=0,within=0
 for(const p of power){const c=capAt(p[0]);if(c==null)continue;if(p[2]>c)above++;else within++}
 list.append(node('p',!capped?'Keine Grenze an diesem Tag.':!power.length?'Gelb: Grenze laut Journal. Für diesen Tag liegen keine Leistungsminuten vor.':above+' Minuten über der Grenze · '+within+' im Rahmen · gelbe Linie: Grenze'))
}
```

In `review`, set the name at the top: directly after `function review(events,name){` insert `current=name`. In `render`, directly after `list.append(bars,node('p','Ortszeit des Browsers · …'))` (the existing paragraph that explains the hour bars) insert:

```js
 if(filter.value=='command')dayChart(list,events,start)
```

`band` and `line` contain only output of `x` and `y`, derived from numbers that passed `Number.isFinite` or integer epoch values.

- [ ] **Step 3: Check syntax and verify manually**

Run the syntax command from Task 12. Then in the running app: open `14 Tage ansehen`, choose `LPC und Bestätigungen`; the yellow step line follows the `lease confirmed` events of the day; a day without any limit event reads `Keine Grenze an diesem Tag.`; a day older than 24 h shows the limit without a band and the note about missing minutes.

- [ ] **Step 4: Commit**

```bash
git add addon/index.html
git commit -m "Draw the daily limit over the power band in the journal"
```

---

### Task 14: Warning bar (UI, spec section 7.3)

**Files:**
- Modify: `addon/index.html` (`draw`, style rule for `#notice`)

- [ ] **Step 1: Add the style**

Replace

```css
#notice{position:sticky;top:6px;z-index:1;margin-bottom:10px}
```

with

```css
#notice,article>.alert{position:sticky;top:6px;z-index:1;margin-bottom:10px}article>.alert{margin:0 0 10px;font-weight:650}
```

- [ ] **Step 2: Add the bar to the card**

In `draw`, directly after the line that computes `unsafe`, insert:

```js
 const alerts=[]
 if(active&&row.source&&row.running&&!fresh&&row.last)alerts.push('Messung fehlt · seit '+when(row.last))
 if(lpc&&row.running&&(!s.last_heartbeat||!(Date.now()-Date.parse(s.last_heartbeat)<60000)))alerts.push(s.last_heartbeat?'Heartbeat fehlt · seit '+when(Date.parse(s.last_heartbeat)/1000):'Heartbeat fehlt')
 if(unsafe)alerts.unshift('Register 4108 unklar · am Regler prüfen')
```

and directly after `const top=add(a,'div','','top')` … no: insert the bar before `top` so it is the first child of the article. Replace

```js
 const top=add(a,'div','','top')
 add(top,'b',row.name)
```

with

```js
 if(alerts.length){const bar=add(a,'aside','', 'alert');bar.setAttribute('role','status');add(bar,'b',alerts[0])}
 const top=add(a,'div','','top')
 add(top,'b',row.name)
```

`aside` already has the caution colours from the stylesheet.

- [ ] **Step 3: Check syntax and verify manually**

Run the syntax command. In the app: stop the iDM integration so readings go stale → after 30 s the bar `Messung fehlt · seit HH:MM` appears at the top of the card and stays while scrolling the card; in `lpc_shadow` without a connected partner the bar reads `Heartbeat fehlt`; in `lpc_control` with the bridge process stopped it reads `Register 4108 unklar · am Regler prüfen`. A healthy plant shows no bar.

- [ ] **Step 4: Commit**

```bash
git add addon/index.html
git commit -m "Keep a sticky warning on the plant card while a signal is missing"
```

---

### Task 15: Journal export as JSON and CSV (UI, spec section 7.4)

**Files:**
- Modify: `addon/index.html` (`review`)

- [ ] **Step 1: Add the export helpers and buttons**

Add above `let current=null` (from Task 13):

```js
function download(text,name,type){const link=document.createElement('a');link.href=URL.createObjectURL(new Blob([text],{type}));link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(link.href),1000)}
const cell=v=>{let s=String(v??'');if(/^[=+\-@]/.test(s))s="'"+s;return '"'+s.replaceAll('"','""')+'"'}
function exportJournal(events,name,csv){
 const date=new Date().toISOString().slice(0,10),rows=[...events].sort((a,b)=>a[0]-b[0])
 if(!csv)return download(JSON.stringify(rows),'idm-journal-'+name+'-'+date+'.json','application/json')
 download('timestamp_utc,kind,payload\n'+rows.map(([t,k,d])=>[new Date(t*1000).toISOString(),k,JSON.stringify(d)].map(cell).join(',')).join('\n'),'idm-journal-'+name+'-'+date+'.csv','text/csv')
}
```

In `review`, replace

```js
 const exp=node('button','Alte Prognosen exportieren')
 const history=events.filter(r=>['forecast','unavailable'].includes(r[1])).sort((a,b)=>a[0]-b[0])
 exp.disabled=!history.length
 exp.onclick=()=>{
	 const link=document.createElement('a')
	 link.href=URL.createObjectURL(new Blob([JSON.stringify(history)],{type:'application/json'}))
	 link.download='idm-forecast.json'
	 link.click()
	 setTimeout(()=>URL.revokeObjectURL(link.href),1000)
 }
 if(history.length){const legacy=node('details','');legacy.append(node('summary','Alte Wetterdaten'),exp);box.append(legacy)}
```

with

```js
 const history=events.filter(r=>['forecast','unavailable'].includes(r[1])).sort((a,b)=>a[0]-b[0])
 const exports=node('details','');exports.append(node('summary','Journal exportieren'),node('p','Die Datei enthält private Messwerte und Geräteereignisse. Sicher aufbewahren.'))
 const json=node('button','Als JSON exportieren'),csv=node('button','Als CSV exportieren')
 json.onclick=()=>exportJournal(events,name,false);csv.onclick=()=>exportJournal(events,name,true)
 exports.append(json,' ',csv)
 if(history.length){const exp=node('button','Alte Prognosen exportieren');exp.onclick=()=>download(JSON.stringify(history),'idm-forecast.json','application/json');exports.append(exp)}
 box.append(exports)
```

- [ ] **Step 2: Check syntax and verify manually**

Run the syntax command. In the app: both downloads open; the JSON is an array sorted by time; the CSV has the header row, every field quoted, and a `kind` starting with `=` would appear as `'=…`. Confirm the old forecast export is still offered when forecast entries exist.

- [ ] **Step 3: Commit**

```bash
git add addon/index.html
git commit -m "Export the fourteen-day journal as JSON and CSV"
```

---

### Task 16: Add-on build pin, version 0.0.9 and documentation

Spec sections 4, 9; F1.

**Files:**
- Modify: `addon/Dockerfile:4`
- Modify: `addon/config.yaml:2`, `addon/index.html:57`, `README.md:59-69`, `addon/DOCS.md:1`, `CHANGELOG.md`, `addon/CHANGELOG.md`
- Modify: `docs/lpc.md`, `docs/protocol-mapping.md`, `docs/superpowers/specs/2026-12-31-audit-and-dashboard-design.md`

- [ ] **Step 1: Pin the add-on build to a durable tag**

`v0.0.8` resolves to `92595982ccc48c1ff68fed7c5a67e9dae0ddacd5` on `main` and already carries the 0.0.7 shutdown behaviour. Replace line 4 of `addon/Dockerfile` with:

```dockerfile
# Supervisor builds only this subdirectory. Fetch the reviewed bridge source by release tag.
RUN git init -q && git fetch --depth=1 https://github.com/Xerolux/eebus-heatpump-bridge.git refs/tags/v0.0.8 && git checkout --detach FETCH_HEAD && test "$(git rev-parse HEAD)" = 92595982ccc48c1ff68fed7c5a67e9dae0ddacd5
```

Verify: `git rev-parse 'v0.0.8^{commit}'` prints `92595982ccc48c1ff68fed7c5a67e9dae0ddacd5`.

- [ ] **Step 2: Bump the version strings**

Replace `0.0.8` with `0.0.9` in `addon/config.yaml` line 2, in the `<small>` tag of `addon/index.html`, in `README.md` lines 59, 61, 67, 68 (the release link, the tarball name and the directory name; the link target exists only once the tag is pushed, which is outside this work), and in the title line of `addon/DOCS.md`.

- [ ] **Step 3: Write the changelogs**

Insert at the top of `CHANGELOG.md`:

```markdown
## 0.0.9 · 2026-12-31 · Audit fixes and dashboard history

- Allow a confirmed release while automatic control is faulted. An acquisition, a renewal and any active limit stay blocked until restart. A withdrawal by the trusted peer is now sent to Home Assistant; a failed release keeps the fault, a confirmed one clears it. This changes the behaviour documented for 0.0.3 to 0.0.8.
- Close the unsolicited incentive window after one accepted table. Publish the plan before committing a table, so a failed publication no longer leaves a table the peer believes was discarded.
- Accept five seconds of clock skew before control, matching the observer. Shut the SHIP node down when a later start step fails.
- Pin the Supervisor app build to release tag `v0.0.8` instead of an unattached commit. The app had shipped a bridge that still sent an early release on local stop, contrary to 0.0.7. Update the pin to `v0.0.9` in a follow-up commit once the tag exists.
- Compare the CSRF token in constant time, reject mistyped fields with 400 instead of a broken handler, and assert every ingress gate in the smoke test.
- Keep a 24-hour one-minute power history per plant in the journal. Show it as a band with a 1 h / 24 h switch, draw the daily limit over it in the 14-day view, keep a sticky warning while a measurement, heartbeat or register state is missing, and export the journal as JSON or CSV.
- Skip private permission tests on Windows. Heartbeat loss in control mode still keeps the peer's stricter limit; `docs/lpc.md` now says so.
```

Insert the same entry at the top of `addon/CHANGELOG.md` below its title.

- [ ] **Step 4: Correct the documentation**

In `docs/lpc.md`, replace the sentence

```markdown
A missing heartbeat for 120 seconds during control activates the local failsafe ceiling.
```

with

```markdown
A missing heartbeat for 120 seconds during control starts the failsafe period. In the simulator the local failsafe ceiling applies. In control mode the bridge keeps renewing the peer's last confirmed limit for that period and releases it when the period ends or control recovers.
```

and add a bullet to the list in that section:

```markdown
- A failed Home Assistant command blocks acquisition, renewal and any active limit until restart. An explicit withdrawal by the trusted peer is still sent. A failed release keeps the block, a confirmed release clears it. Check register 4108 locally in either case.
```

In `docs/lpc.md`, in the bullet that starts with `Use complete commands with an explicit active flag and watts`, replace the sentence

```markdown
The stack exposes omitted and zero durations identically in pending writes.
```

with

```markdown
The stack exposes omitted and zero durations identically in pending writes, and it reports a zero duration for a time period it cannot parse, so such a limit has no deadline and relies on the heartbeat watchdog alone.
```

In `docs/protocol-mapping.md`, append to the end of the bullet that starts with `internal/eebus/itpcm_server.go` the sentence:

```markdown
A time period the stack cannot parse reaches the server as a zero duration and is outside the tested profile.
```

In the spec, replace in section 4 the sentence beginning `This cannot be completed in one commit` and the two-step list with:

```markdown
The tag `v0.0.8` already resolves to a regular commit on `main` that carries the 0.0.7 shutdown behaviour, so the add-on is pinned to `refs/tags/v0.0.8` in this change. The pin moves to `v0.0.9` in a follow-up commit once that tag exists, because the pinned hash must name the commit that carries the line itself.
```

- [ ] **Step 5: Run everything and commit**

Run: `go test -race ./... && go vet ./... && python -I -m unittest discover -s addon` and the syntax command from Task 12.
Expected: Go PASS (three SKIP lines on Windows), Python OK (two skips on Windows), no syntax output.

```bash
git add addon/Dockerfile addon/config.yaml addon/index.html README.md addon/DOCS.md CHANGELOG.md addon/CHANGELOG.md docs/lpc.md docs/protocol-mapping.md docs/superpowers/specs/2026-12-31-audit-and-dashboard-design.md
git commit -m "Release 0.0.9 with a durable add-on build pin"
```

---

### Task 17: Final verification

- [ ] **Step 1: Full suites**

Run: `go test -race ./... ; go vet ./... ; python -I -m unittest discover -s addon`
Expected: all green. Record the exact counts of PASS, FAIL and SKIP.

- [ ] **Step 2: No CRLF in the diff**

Run: `git diff --stat main..HEAD` and `git ls-files --eol $(git diff --name-only main..HEAD)`
Expected: every line ends with `i/lf`.

- [ ] **Step 3: Manual dashboard check**

Start a local instance: `cd addon && python -I -c "import app,sys; app.BINARY=sys.argv[1]; app.main()" /path/to/bridge` with a built bridge, on Linux or in Docker, with one plant in `discover` and one in `idm_read`. Work through the checks in Tasks 12 to 15 and record each result.

- [ ] **Step 4: Report**

Report: what was verified by test, what was verified manually, and what could not be verified on this machine (POSIX permissions, the smoke test without a Linux network namespace, Supervisor behaviour of the add-on image). Do not push.
