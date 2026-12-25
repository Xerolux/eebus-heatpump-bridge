package eebus

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	uc "github.com/enbility/eebus-go/usecases/api"
)

// TestLabGuard only runs with the isolated HA fixture in lab/. The fixture
// serves a simulated Modbus device for shadow and opt-in automatic control.
func TestLabGuard(t *testing.T) {
	dir := os.Getenv("IDM_LAB_DIR")
	if dir == "" {
		t.Skip("requires the isolated Home Assistant lab")
	}
	guard := filepath.Join(dir, "guard.pem")
	peer := testSKI(t, filepath.Join(dir, "bridge.pem"), "lab")
	ski := testSKI(t, guard, "guard")
	if err := os.WriteFile(filepath.Join(dir, "peer"), []byte(ski), 0600); err != nil {
		t.Fatal(err)
	}
	send, update, _ := startGuard(t, guard, peer, []string{"test0"})
	if os.Getenv("IDM_AUTOMATIC") == "1" {
		send(uc.LoadLimit{Value: 1000, IsActive: true}, false)
	}
	send(uc.LoadLimit{Value: 3200, IsActive: true, Duration: 45 * time.Second}, true)
	update()
	wait := func(name string) {
		t.Helper()
		until := time.Now().Add(25 * time.Second)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("timeout waiting for %s", name)
	}
	wait("verified")
	send(uc.LoadLimit{IsActive: false, DeleteDuration: true}, true)
	update()
	wait("released")
	if os.Getenv("IDM_AUTOMATIC") == "1" {
		send(uc.LoadLimit{Value: 3200, IsActive: true, Duration: 12 * time.Second}, true)
		wait("expired")
	}
}

func TestSimulatorDoesNotPublishShadowMeasurements(t *testing.T) {
	s := lpcServer{}
	s.state = limited
	s.watts = 0
	raw, err := json.Marshal(s.status(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	var v lpcStatus
	if err = json.Unmarshal(raw, &v); err != nil || v.Shadow || v.Measured != nil || v.Ceiling == nil || *v.Ceiling != 0 {
		t.Fatal(string(raw))
	}
}

type labMeter struct {
	plant.Observer
	state plant.State
	err   error
}

func (m *labMeter) ReadState(context.Context) (plant.State, error) { return m.state, m.err }

func TestShadowFreshness(t *testing.T) {
	now := time.Now()
	m := &labMeter{}
	source := &plant.Shadow{Observer: m}
	s := lpcServer{controller: controller{state: limited, watts: 3200}, shadow: source, changed: now.Add(-3 * time.Second)}
	check := func(w plant.Watts, age time.Duration, want string) {
		t.Helper()
		m.state = plant.State{ObservedAt: now.Add(-age), ElectricalPower: w}
		_, _ = source.ReadState(context.Background())
		v := s.status(now)
		if !v.Simulated || !v.Shadow || v.Comparison != want {
			t.Fatal(v)
		}
		if want == "above" && (v.Excess == nil || *v.Excess != 890) {
			t.Fatal(v)
		}
		if want == "unavailable" && (v.Measured != nil || v.Excess != nil) {
			t.Fatal(v)
		}
	}
	check(4090, 10*time.Second, "awaiting_sample")
	check(4090, time.Second, "above")
	check(3200, time.Second, "within")
	check(0, time.Second, "within")
	check(0, 61*time.Second, "unavailable")
	check(0, -time.Second, "unavailable")
	check(4090, time.Second, "above")
	m.err = errors.New("key revoked")
	check(4090, time.Second, "unavailable")
	m.err = nil
	s.state = controlled
	check(4090, time.Second, "unrestricted")
}
