package plant

import (
	"context"
	"sync"
)

// Shadow keeps the last successful observation independently of simulated limits.
// A failed poll invalidates the sample immediately.
type Shadow struct {
	Observer
	mu     sync.RWMutex
	latest State
}

func (s *Shadow) ReadState(ctx context.Context) (State, error) {
	v, err := s.Observer.ReadState(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.latest = State{}
	} else {
		s.latest = v
	}
	return v, err
}

func (s *Shadow) Latest() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.latest
}

// LimitWriter authorizes only the preselected HA ceiling on register 4108.
type LimitWriter interface {
	Command(operation string, watts Watts) error
}

type Controlled struct {
	*Shadow
	Writer LimitWriter
}
