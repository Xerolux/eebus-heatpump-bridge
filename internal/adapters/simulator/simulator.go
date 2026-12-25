package simulator

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

type Simulator struct {
	Power           plant.Watts
	ShiftWatts      plant.Watts
	StorageQuarters int

	mu       sync.RWMutex
	schedule []plant.PowerSlot
}

var _ plant.Observer = (*Simulator)(nil)

func (s *Simulator) Capabilities(ctx context.Context) (plant.Capabilities, error) {
	return plant.Capabilities{ReportsElectricalPower: true}, ctx.Err()
}

func (s *Simulator) ReadState(ctx context.Context) (plant.State, error) {
	if err := ctx.Err(); err != nil {
		return plant.State{}, err
	}
	now := time.Now().UTC()
	return plant.State{ObservedAt: now, ElectricalPower: s.powerAt(now)}, nil
}

func (s *Simulator) powerAt(now time.Time) plant.Watts {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, slot := range s.schedule {
		if !now.Before(slot.Start) && now.Before(slot.End) {
			return slot.Power
		}
	}
	return s.Power
}

func (s *Simulator) SimulationFlex() (baseline, shift plant.Watts, capacity int) {
	return s.Power, s.ShiftWatts, s.StorageQuarters
}

func (s *Simulator) SetSimulationSchedule(slots []plant.PowerSlot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schedule = slices.Clone(slots)
}
