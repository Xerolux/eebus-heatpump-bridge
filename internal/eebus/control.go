package eebus

import (
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	uc "github.com/enbility/eebus-go/usecases/api"
)

func (s *lpcServer) fresh(now time.Time) bool {
	sample := s.shadow.Latest()
	// Match the observer: a Home Assistant clock a few seconds ahead is not a stale sample.
	age := now.Sub(sample.ObservedAt)
	if age < 0 {
		age = 0
	}
	return sample.ElectricalPower >= 0 && !sample.ObservedAt.IsZero() &&
		!sample.ObservedAt.After(now.Add(plant.MaxObservationSkew)) && age <= plant.MaxObservationAge
}

// Serialize HA transactions with the SPINE decision. Commit the candidate
// only after a successful HA readback. An ambiguous result needs inspection.
func (s *lpcServer) request(now time.Time, req uc.LoadLimit) bool {
	if s.closing {
		return false
	}
	next := s.controller
	if !next.accept(now, req) {
		return false
	}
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
	s.controller = next
	return true
}

func (s *lpcServer) command(op string, now time.Time) bool {
	if err := s.writer.Command(op, s.held); err != nil {
		s.fault = true
		s.log.Error("automatic control blocked; verify register 4108 locally", "operation", op)
		return false
	}
	s.log.Info("lease confirmed", "operation", op, "watts", s.held)
	if op == "release" && s.fault {
		s.fault = false
		s.log.Info("fault cleared by confirmed release")
	}
	s.owned = op != "release"
	s.validUntil = now.Add(5 * time.Minute)
	s.renewAt = now.Add(time.Minute)
	return true
}

func (s *lpcServer) maintain(now time.Time) {
	if s.writer == nil || s.closing || s.fault || !s.owned || now.Before(s.renewAt) {
		return
	}
	if !now.Before(s.validUntil) {
		s.fault = true
		s.log.Error("HA lease expired without confirmation; inspect 4108 locally")
		return
	}
	if !s.fresh(now) {
		s.log.Error("observation missing; withholding lease renewal")
		s.renewAt = now.Add(10 * time.Second)
		return
	}
	s.command("renew", now)
}

func (s *lpcServer) shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	// A local stop is not a withdrawal from the peer. Keep the remaining
	// HA lease intact and let its existing timeout handle lost renewal.
}
