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
	if !c.lastBeat.IsZero() {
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
