package eebus

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	uc "github.com/enbility/eebus-go/usecases/api"
)

type testWriter struct {
	ops  []string
	fail bool
}

func (w *testWriter) Command(op string, watts plant.Watts) error {
	if watts != 3200 {
		return errors.New("wrong limit")
	}
	w.ops = append(w.ops, op)
	if w.fail {
		return errors.New("unconfirmed")
	}
	return nil
}
func liveFixture(now time.Time) (*lpcServer, *testWriter, *labMeter) {
	w := new(testWriter)
	m := &labMeter{state: plant.State{ObservedAt: now, ElectricalPower: 4090}}
	shadow := &plant.Shadow{Observer: m}
	_, _ = shadow.ReadState(context.Background())
	cap := plant.Watts(3200)
	s := &lpcServer{log: slog.Default(), shadow: shadow, writer: w, controller: controller{cfg: LPCConfig{Nominal: 8000, Failsafe: &cap, Hold: 2 * time.Hour}}}
	s.fallback(initPhase, now)
	return s, w, m
}
func TestAutomaticControl(t *testing.T) {
	now := time.Now()
	s, w, m := liveFixture(now)
	req := uc.LoadLimit{Value: 3200, IsActive: true}
	if s.request(now, req) || s.status(now).Ceiling != nil {
		t.Fatal("unpaired write")
	}
	s.lastBeat = now
	for _, bad := range []uc.LoadLimit{{Value: 0, IsActive: true}, {Value: 3000, IsActive: true}, {Value: 3200, IsActive: true, Duration: time.Second}} {
		if s.request(now, bad) {
			t.Fatal(bad)
		}
	}
	if len(w.ops) != 0 || !s.request(now, req) || w.ops[0] != "acquire" {
		t.Fatal(w.ops)
	}
	status := s.status(now)
	if status.Simulated || status.Shadow || status.Physical != "lease_confirmed" {
		t.Fatal(status)
	}
	s.maintain(now.Add(60 * time.Second))
	if len(w.ops) != 2 || w.ops[1] != "renew" {
		t.Fatal(w.ops)
	}
	later := now.Add(120 * time.Second)
	m.state.ObservedAt = later
	_, _ = s.shadow.ReadState(context.Background())
	s.advance(later)
	s.maintain(later)
	if s.state != failsafe || len(w.ops) != 3 || w.ops[2] != "renew" {
		t.Fatal(w.ops)
	}
	s.update(later.Add(2 * time.Hour))
	if s.owned || w.ops[3] != "release" {
		t.Fatal(w.ops)
	}
	s.shutdown()
	if len(w.ops) != 4 {
		t.Fatal(w.ops)
	}
}

func TestAutomaticShutdownAndFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		now := time.Now()
		s, w, _ := liveFixture(now)
		s.lastBeat = now
		w.fail = fail
		req := uc.LoadLimit{Value: 3200, IsActive: true}
		if s.request(now, req) == fail {
			t.Fatal(w.ops)
		}
		if fail && (s.request(now, req) || s.status(now).Physical != "unconfirmed" || len(w.ops) != 1) {
			t.Fatal("retried uncertain command")
		}
		s.shutdown()
		if len(w.ops) != 1 {
			t.Fatal(w.ops)
		}
		if s.request(now, req) {
			t.Fatal("write after shutdown")
		}
	}
}

func TestNoStaleRenewal(t *testing.T) {
	now := time.Now()
	s, w, _ := liveFixture(now)
	s.lastBeat = now
	if !s.request(now, uc.LoadLimit{Value: 3200, IsActive: true}) {
		t.Fatal()
	}
	s.maintain(now.Add(61 * time.Second))
	s.maintain(now.Add(300 * time.Second))
	if !s.fault || len(w.ops) != 1 {
		t.Fatal(w.ops)
	}
}

func TestReleaseWhileFaulted(t *testing.T) {
	now := time.Now()
	s, w, m := liveFixture(now)
	logs := new(logBuffer)
	s.log = slog.New(slog.NewJSONHandler(logs, nil))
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
	if strings.Count(logs.text(), "fault cleared by confirmed release") != 1 {
		t.Fatal("missing release log", logs.text())
	}
	if s.status(later).Physical != "idle" {
		t.Fatal(s.status(later))
	}
}

func TestFreshAcceptsSmallClockSkew(t *testing.T) {
	now := time.Now()
	for skew, want := range map[time.Duration]bool{4 * time.Second: true, 6 * time.Second: false, -61 * time.Second: false, 5 * time.Second: true, -60 * time.Second: true} {
		shadow := &plant.Shadow{Observer: &labMeter{state: plant.State{ObservedAt: now.Add(skew), ElectricalPower: 1000}}}
		_, _ = shadow.ReadState(context.Background())
		s := &lpcServer{shadow: shadow}
		if s.fresh(now) != want {
			t.Fatalf("skew %s: fresh = %v, want %v", skew, !want, want)
		}
	}
}
