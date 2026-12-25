package eebus

import (
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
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
	Minimum   plant.Watts   `yaml:"min_w"`
	StatusDir string        `yaml:"status_dir"`
	Nominal   plant.Watts   `yaml:"nominal_w"`
	Failsafe  *plant.Watts  `yaml:"failsafe_w"`
	Hold      time.Duration `yaml:"failsafe_duration"`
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
	needsHeartbeat     bool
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
	if c.needsHeartbeat || c.lastBeat.IsZero() || now.Before(c.lastBeat) || (recovery && now.Sub(c.lastBeat) > time.Minute) {
		return false
	}
	// A rejected request must never release the startup or fallback ceiling.
	if math.IsNaN(req.Value) || req.Value < 0 || req.Value > float64(c.cfg.Nominal) || math.Trunc(req.Value) != req.Value || req.Duration < 0 {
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
	held                  plant.Watts
	writer                plant.LimitWriter
	owned, fault, closing bool
	renewAt, validUntil   time.Time
	mu                    sync.Mutex
	controller
	peer     string
	endpoint *lpc.LPC
	sim      *simulator.Simulator
	shadow   *plant.Shadow
	changed  time.Time
	log      *slog.Logger
}

func installLPC(node *service.Service, cfg Config, source plant.Observer, log *slog.Logger) (*lpcServer, error) {
	sim, _ := source.(*simulator.Simulator)
	shadow, _ := source.(*plant.Shadow)
	var writer plant.LimitWriter
	if live, ok := source.(*plant.Controlled); ok {
		shadow, writer = live.Shadow, live.Writer
		if shadow == nil || writer == nil {
			return nil, errors.New("missing control client")
		}
	}
	if sim == nil && shadow == nil {
		return nil, errors.New("LPC requires simulator or explicit shadow observation")
	}
	if dir := cfg.LPC.StatusDir; dir != "" {
		target := filepath.Join(dir, "lpc-status.json")
		if info, err := os.Lstat(target); err == nil {
			if !info.Mode().IsRegular() {
				return nil, errors.New("LPC status target must be a regular file")
			}
			paths := []string{cfg.IdentityFile}
			if cfg.ITPCM != nil {
				paths = append(paths, cfg.ITPCM.PlanHistoryFile)
			}
			for _, path := range paths {
				if other, err := os.Stat(path); err == nil && os.SameFile(info, other) {
					return nil, errors.New("LPC status path conflicts with identity or plan history")
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	s := &lpcServer{writer: writer, controller: controller{cfg: *cfg.LPC}, peer: strings.ToLower(cfg.PeerSKI), sim: sim, shadow: shadow, log: log}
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
		if s.cfg.StatusDir != "" {
			if err := s.status(time.Now()).publish(s.cfg.StatusDir); err != nil {
				return nil, err
			}
		}
		s.apply()
		return s, nil
	}
	return nil, errors.New("missing heat pump entity for LPC")
}

func (s *lpcServer) apply() {
	active := s.snapshot(time.Now()).Ceiling != nil
	s.changed = time.Now()
	if s.sim != nil {
		s.sim.SetCeiling(s.watts, active)
	}
	if s.writer != nil {
		active = s.owned && !s.fault
	}
	s.log.Info("LPC state", "control", s.writer != nil, "lease_confirmed", s.owned && !s.fault, "shadow", s.shadow != nil && s.writer == nil, "state", s.state, "cap_active", active, "cap_w", s.watts, "deadline", s.deadline)
}

func (s *lpcServer) update(now time.Time) {
	old := s.state
	s.advance(now)
	if old == s.state {
		return
	}
	if s.writer != nil && !s.fault && s.owned && s.state != failsafe {
		s.command("release", now)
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
	now := time.Now()
	s.update(now)
	s.maintain(now)
	report := s.status(now)
	s.mu.Unlock()
	if s.cfg.StatusDir != "" {
		if err := report.publish(s.cfg.StatusDir); err != nil {
			s.log.Error("LPC status unavailable", "error", err)
		}
	}
}

// Keep the last beat for the existing watchdog deadline, but never let
// another SHIP session authorize a write with that beat.
func (s *lpcServer) disconnected(ski string) {
	if !strings.EqualFold(ski, s.peer) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.needsHeartbeat = true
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
			s.needsHeartbeat = false
		}
	case lpc.ConfigurationWriteApprovalRequired:
		for id := range s.endpoint.PendingDeviceConfigurations() {
			s.endpoint.ApproveOrDenyDeviceConfiguration(id, false, "local failsafe settings are fixed")
		}
	case lpc.LimitWriteApprovalRequired:
		pending := s.endpoint.PendingConsumptionLimits()
		for id, req := range pending {
			before := s.state
			ok := trusted && len(pending) == 1 && s.request(now, req)
			reason := ""
			if !ok {
				reason = "invalid LPC request, missing heartbeat or control unavailable"
				s.log.Warn("LPC rejected", "counter", id, "reason", reason)
			}
			s.log.Info("LPC decision", "accepted", ok, "active", req.IsActive, "watts", req.Value)
			s.endpoint.ApproveOrDenyConsumptionLimit(id, ok, reason)
			if ok || s.state != before {
				s.apply()
			}
		}
	}
}
