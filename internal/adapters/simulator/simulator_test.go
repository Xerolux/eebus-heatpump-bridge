package simulator

import (
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
)

func TestScheduleReturnsToBaselineAfterExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sim := &Simulator{Power: 1500}
	sim.SetSimulationSchedule([]plant.PowerSlot{
		{Start: now, End: now.Add(15 * time.Minute), Power: 1750},
		{Start: now.Add(15 * time.Minute), End: now.Add(30 * time.Minute), Power: 1250},
	})
	for _, tc := range []struct {
		offset time.Duration
		power  plant.Watts
	}{
		{-time.Second, 1500},
		{0, 1750},
		{15 * time.Minute, 1250},
		{30 * time.Minute, 1500},
	} {
		if got := sim.powerAt(now.Add(tc.offset)); got != tc.power {
			t.Fatalf("power at %s = %d, want %d", tc.offset, got, tc.power)
		}
	}
}
