package eebus

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/adapters/simulator"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	uc "github.com/enbility/eebus-go/usecases/api"
)

func TestLPCLifecycle(t *testing.T) {
	start := time.Unix(10000, 0)
	w := plant.Watts(4200)
	c := controller{cfg: LPCConfig{Nominal: 7500, Failsafe: &w, Hold: 2 * time.Hour}}
	c.fallback(initPhase, start)
	limit := uc.LoadLimit{Value: 1200, IsActive: true, Duration: 10 * time.Second}
	if c.accept(start, limit) || c.watts != 4200 {
		t.Fatal("requires heartbeat")
	}
	c.lastBeat = start
	if c.accept(start.Add(61*time.Second), limit) {
		t.Fatal("stale handshake")
	}
	c.advance(start.Add(120 * time.Second))
	if c.state != autonomous {
		t.Fatal(c.state)
	}
	now := start.Add(130 * time.Second)
	c.lastBeat = now
	if !c.accept(now, limit) || c.watts != 1200 {
		t.Fatal(c)
	}
	for _, v := range []float64{-1, 7501, math.Inf(1), math.NaN()} {
		if c.accept(now, uc.LoadLimit{Value: v, IsActive: true}) || c.watts != 1200 {
			t.Fatal("invalid limit changed state")
		}
	}
	c.advance(now.Add(10 * time.Second))
	if c.state != controlled {
		t.Fatal(c)
	}
	limit.Duration = 0
	if !c.accept(now.Add(11*time.Second), limit) {
		t.Fatal(c)
	}
	c.advance(now.Add(120 * time.Second))
	if c.state != failsafe || c.watts != w || c.accept(now.Add(121*time.Second), limit) {
		t.Fatal(c)
	}
	lost := c
	lost.advance(now.Add(120*time.Second + 2*time.Hour))
	if lost.state != autonomous {
		t.Fatal(lost)
	}
	c.lastBeat = now.Add(130 * time.Second)
	if !c.accept(c.lastBeat, uc.LoadLimit{}) || c.state != controlled {
		t.Fatal(c)
	}
	c.fallback(initPhase, c.lastBeat)
	if !c.lastBeat.IsZero() || c.watts != 4200 {
		t.Fatal(c)
	}
}

func TestLPCOverridesPlanWithoutReplacingIt(t *testing.T) {
	sim := &simulator.Simulator{Power: 5000}
	sim.SetSimulationSchedule([]plant.PowerSlot{{Start: time.Now().Add(-time.Hour), End: time.Now().Add(time.Hour), Power: 6200}})
	for _, tt := range []struct {
		cap    plant.Watts
		active bool
		want   plant.Watts
	}{{4200, true, 4200}, {7000, true, 6200}, {0, true, 0}, {0, false, 6200}} {
		sim.SetCeiling(tt.cap, tt.active)
		got, err := sim.ReadState(context.Background())
		if err != nil || got.ElectricalPower != tt.want {
			t.Fatal(tt, got, err)
		}
	}
}

func TestLPCRenewalAndStatus(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c := controller{state: controlled, lastBeat: now, cfg: LPCConfig{Nominal: 8000}}
	req := uc.LoadLimit{Value: 0, IsActive: true, Duration: time.Minute}
	if !c.accept(now, req) || !c.accept(now.Add(30*time.Second), req) {
		t.Fatal(c)
	}
	c.advance(now.Add(time.Minute))
	check := func(active bool) {
		t.Helper()
		if err := c.snapshot(now).publish(dir); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "lpc-status.json"))
		if err != nil {
			t.Fatal(err)
		}
		var status lpcStatus
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatal(err)
		}
		if !status.Simulated || status.LimitActive != active || status.Heartbeat == nil || (status.Ceiling != nil) != active || (status.Deadline != nil) != active {
			t.Fatal(string(raw))
		}
		if active && *status.Ceiling != 0 {
			t.Fatal(string(raw))
		}
	}
	check(true)
	c.advance(now.Add(90 * time.Second))
	check(false)
}

func TestRejectionPreservesFallback(t *testing.T) {
	now := time.Unix(10000, 0)
	w := plant.Watts(4200)
	for _, state := range []phase{initPhase, failsafe, autonomous} {
		c := controller{cfg: LPCConfig{Nominal: 8000, Failsafe: &w, Hold: 2 * time.Hour}}
		c.fallback(state, now)
		if state == autonomous {
			c.deadline = time.Time{}
			c.watts = 0
		}
		c.lastBeat = now
		for _, req := range []uc.LoadLimit{{Value: 9000, IsActive: true}, {Value: -1}, {Value: 0.1, IsActive: true}, {Value: math.NaN()}, {Value: math.Inf(1)}, {Duration: -1}} {
			before := c
			if c.accept(now, req) || c != before {
				t.Fatalf("rejected request changed %s: %+v", state, c)
			}
		}
		if !c.accept(now, uc.LoadLimit{IsActive: true, Value: 2500}) || c.watts != 2500 {
			t.Fatal("valid recovery blocked")
		}
	}
}

func TestDisconnectedPeerNeedsNewHeartbeat(t *testing.T) {
	now := time.Unix(10000, 0)
	w := plant.Watts(4200)
	s := lpcServer{peer: "abcdef", controller: controller{state: limited, watts: 2400, lastBeat: now, cfg: LPCConfig{Nominal: 8000, Failsafe: &w, Hold: 2 * time.Hour}}}
	s.disconnected("other")
	if s.needsHeartbeat {
		t.Fatal("other peer affected the session")
	}
	s.disconnected("ABCDEF")
	if s.snapshot(now).Heartbeat != nil || s.accept(now.Add(time.Second), uc.LoadLimit{}) || s.watts != 2400 {
		t.Fatal("old session authorized a release")
	}
	s.advance(now.Add(120 * time.Second))
	if s.state != failsafe || s.watts != 4200 {
		t.Fatal("watchdog shifted on disconnect")
	}
}
