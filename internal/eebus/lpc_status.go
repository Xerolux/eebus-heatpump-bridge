package eebus

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

// A nil ceiling means unrestricted. Zero is an enforceable simulated ceiling.
type lpcStatus struct {
	Physical    string       `json:"register_4108,omitempty"`
	Shadow      bool         `json:"shadow"`
	SampleAt    *time.Time   `json:"sample_at,omitempty"`
	Measured    *plant.Watts `json:"measured_w,omitempty"`
	Comparison  string       `json:"comparison,omitempty"`
	Excess      *plant.Watts `json:"excess_w,omitempty"`
	At          time.Time    `json:"observed_at"`
	Simulated   bool         `json:"simulated"`
	State       phase        `json:"state"`
	LimitActive bool         `json:"limit_active"`
	Ceiling     *plant.Watts `json:"effective_cap_w"`
	Heartbeat   *time.Time   `json:"last_heartbeat"`
	Deadline    *time.Time   `json:"deadline"`
}

func (c controller) snapshot(now time.Time) lpcStatus {
	out := lpcStatus{At: now.UTC(), Simulated: true, State: c.state, LimitActive: c.state == limited}
	if out.LimitActive || c.state == failsafe || c.state == initPhase {
		out.Ceiling = &c.watts
	}
	if !c.lastBeat.IsZero() && !c.needsHeartbeat {
		beat := c.lastBeat.UTC()
		out.Heartbeat = &beat
	}
	if !c.deadline.IsZero() {
		deadline := c.deadline.UTC()
		out.Deadline = &deadline
	}
	return out
}

// Write beside the target so readers never see a partially encoded snapshot.
func (v lpcStatus) publish(dir string) error {
	file, err := os.CreateTemp(dir, ".lpc-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(v), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "lpc-status.json"))
}

// A reading taken before the current command cannot verify its effect.
func (s *lpcServer) status(now time.Time) lpcStatus {
	out := s.snapshot(now)
	if s.shadow == nil {
		return out
	}
	out.Shadow = s.writer == nil
	if s.writer != nil {
		out.Simulated = false
		switch {
		case s.fault:
			out.Physical = "unconfirmed"
		case s.owned:
			out.Physical = "lease_confirmed"
			held := s.held
			out.Ceiling = &held
		default:
			out.Physical = "idle"
		}
		if !s.owned || s.fault {
			out.Ceiling = nil
			out.LimitActive = false
		}
	}
	out.Comparison = "unavailable"
	sample := s.shadow.Latest()
	if sample.ObservedAt.IsZero() || now.Sub(sample.ObservedAt) > time.Minute || sample.ObservedAt.After(now) || sample.ElectricalPower < 0 {
		return out
	}
	out.SampleAt = &sample.ObservedAt
	out.Measured = &sample.ElectricalPower
	switch {
	case s.fault:
		return out
	case out.Ceiling == nil:
		out.Comparison = "unrestricted"
	case !sample.ObservedAt.After(s.changed):
		out.Comparison = "awaiting_sample"
	default:
		excess := max(0, sample.ElectricalPower-*out.Ceiling)
		out.Excess = &excess
		out.Comparison = "within"
		if excess > 0 {
			out.Comparison = "above"
		}
	}
	return out
}
