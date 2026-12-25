package eebus

import (
	"errors"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/Xerolux/eebus-heatpump-bridge/internal/adapters/simulator"
	"github.com/Xerolux/eebus-heatpump-bridge/internal/plant"
	"github.com/enbility/eebus-go/api"
	"github.com/enbility/eebus-go/service"
	uc "github.com/enbility/eebus-go/usecases/api"
	"github.com/enbility/eebus-go/usecases/cs/lpc"
	spine "github.com/enbility/spine-go/api"
	"github.com/enbility/spine-go/model"
)

type LPCConfig struct {
	Nominal  plant.Watts   `yaml:"nominal_w"`
	Failsafe *plant.Watts  `yaml:"failsafe_w"`
	Hold     time.Duration `yaml:"failsafe_duration"`
}

type phase string

const (
	initPhase  phase = "init"
	limited    phase = "limited"
	controlled phase = "unlimited/controlled"
	failsafe   phase = "failsafe"
	autonomous phase = "unlimited/autonomous"
)

type controller struct {
	cfg                LPCConfig
	state              phase
	lastBeat, deadline time.Time
	watts              plant.Watts
}

func (c *controller) fallback(state phase, now time.Time) {
	c.state, c.watts = state, *c.cfg.Failsafe
	c.lastBeat = time.Time{}
	c.deadline = now.Add(c.cfg.Hold)
	if state == initPhase {
		c.deadline = now.Add(120 * time.Second)
	}
}

func (c *controller) advance(now time.Time) {
	if (c.state == limited || c.state == controlled) && now.Sub(c.lastBeat) >= 120*time.Second {
		c.fallback(failsafe, c.lastBeat.Add(120*time.Second))
	}
	if !c.deadline.IsZero() && !now.Before(c.deadline) {
		if c.state == limited {
			c.state = controlled
		} else {
			c.state = autonomous
		}
		c.deadline, c.watts = time.Time{}, 0
	}
}

func (c *controller) accept(now time.Time, req uc.LoadLimit) bool {
	c.advance(now)
	recovery := c.state != limited && c.state != controlled
	if recovery && (c.lastBeat.IsZero() || now.Sub(c.lastBeat) > time.Minute) {
		return false
	}
	if math.IsNaN(req.Value) || req.Value < 0 || req.Value > float64(c.cfg.Nominal) || req.Duration < 0 {
		if recovery {
			c.state, c.deadline, c.watts = controlled, time.Time{}, 0
		}
		return false
	}
	c.state, c.deadline, c.watts = controlled, time.Time{}, 0
	if req.IsActive {
		c.state, c.watts = limited, plant.Watts(req.Value)
		if req.Duration > 0 {
			c.deadline = now.Add(req.Duration)
		}
	}
	return true
}

type lpcServer struct {
	mu sync.Mutex
	controller
	peer     string
	endpoint *lpc.LPC
	sim      *simulator.Simulator
	log      *slog.Logger
}

func installLPC(node *service.Service, cfg Config, source plant.Observer, log *slog.Logger) (*lpcServer, error) {
	sim, ok := source.(*simulator.Simulator)
	if !ok || sim == nil {
		return nil, errors.New("LPC is restricted to the simulator")
	}
	s := &lpcServer{controller: controller{cfg: *cfg.LPC}, peer: strings.ToLower(cfg.PeerSKI), sim: sim, log: log}
	for _, entity := range node.LocalDevice().Entities() {
		if entity.EntityType() != model.EntityTypeTypeHeatPumpAppliance {
			continue
		}
		s.endpoint = lpc.NewLPC(entity, s.event)
		if err := node.AddUseCase(s.endpoint); err != nil {
			return nil, err
		}
		if err := errors.Join(s.endpoint.SetConsumptionNominalMax(float64(s.cfg.Nominal)),
			s.endpoint.SetFailsafeConsumptionActivePowerLimit(float64(*s.cfg.Failsafe), false),
			s.endpoint.SetFailsafeDurationMinimum(s.cfg.Hold, false),
			s.endpoint.SetConsumptionLimit(uc.LoadLimit{IsChangeable: true})); err != nil {
			return nil, err
		}
		s.fallback(initPhase, time.Now())
		s.apply()
		return s, nil
	}
	return nil, errors.New("missing heat pump entity for LPC")
}

func (s *lpcServer) apply() {
	active := s.state == limited || s.state == initPhase || s.state == failsafe
	s.sim.SetCeiling(s.watts, active)
	s.log.Info("LPC simulation", "state", s.state, "cap_active", active, "cap_w", s.watts, "deadline", s.deadline)
}

func (s *lpcServer) update(now time.Time) {
	old := s.state
	s.advance(now)
	if old == s.state {
		return
	}
	s.apply()
	if old == limited {
		if err := s.endpoint.SetConsumptionLimit(uc.LoadLimit{IsChangeable: true}); err != nil {
			s.log.Error("clear expired LPC limit", "error", err)
		}
	}
}

func (s *lpcServer) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.update(time.Now())
}

func (s *lpcServer) event(ski string, _ spine.DeviceRemoteInterface, entity spine.EntityRemoteInterface, event api.EventType) {
	if event != lpc.DataUpdateHeartbeat && event != lpc.LimitWriteApprovalRequired && event != lpc.ConfigurationWriteApprovalRequired {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.update(now)
	trusted := strings.EqualFold(ski, s.peer) && entity != nil && s.endpoint.IsCompatibleEntityType(entity)
	switch event {
	case lpc.DataUpdateHeartbeat:
		if trusted {
			s.lastBeat = now
		}
	case lpc.ConfigurationWriteApprovalRequired:
		for id := range s.endpoint.PendingDeviceConfigurations() {
			s.endpoint.ApproveOrDenyDeviceConfiguration(id, false, "local failsafe settings are fixed")
		}
	case lpc.LimitWriteApprovalRequired:
		pending := s.endpoint.PendingConsumptionLimits()
		for id, req := range pending {
			ok := trusted && len(pending) == 1 && s.accept(now, req)
			reason := ""
			if !ok {
				reason = "invalid LPC request or missing heartbeat"
				s.log.Warn("LPC rejected", "counter", id, "reason", reason)
			}
			s.endpoint.ApproveOrDenyConsumptionLimit(id, ok, reason)
			s.apply()
		}
	}
}
