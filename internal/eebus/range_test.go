package eebus

import (
	"context"
	"testing"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	uc "github.com/enbility/eebus-go/usecases/api"
)

type rangeWriter struct{ values []plant.Watts }

func (w *rangeWriter) Command(_ string, v plant.Watts) error {
	w.values = append(w.values, v)
	return nil
}

func TestEightHoursVariableLease(t *testing.T) {
	start := time.Now()
	s, _, meter := liveFixture(start)
	w := new(rangeWriter)
	s.cfg.Minimum = 2400
	s.writer = w
	s.lastBeat = start
	request := func(value float64) bool { return s.request(start, uc.LoadLimit{Value: value, IsActive: true}) }
	if request(2399) || request(3201) || !request(2500) || request(2600) {
		t.Fatal("range or ownership")
	}
	for minute := 1; minute <= 480; minute++ {
		now := start.Add(time.Duration(minute) * time.Minute)
		meter.state.ObservedAt = now
		_, _ = s.shadow.ReadState(context.Background())
		if minute <= 478 {
			s.lastBeat = now
		}
		s.advance(now)
		s.maintain(now)
	}
	if s.state != failsafe || len(w.values) != 481 || *s.status(start.Add(8 * time.Hour)).Ceiling != 2500 {
		t.Fatal("failsafe")
	}
	s.shutdown()
	for _, v := range w.values {
		if v != 2500 {
			t.Fatal(v)
		}
	}
}
