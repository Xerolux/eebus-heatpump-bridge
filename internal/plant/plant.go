package plant

import (
	"context"
	"time"
)

type Watts int64

type Capabilities struct {
	ReportsElectricalPower bool
}

type State struct {
	ObservedAt      time.Time
	ElectricalPower Watts
}

// MaxObservationAge bounds a usable power reading. MaxObservationSkew tolerates
// a Home Assistant clock that runs a few seconds ahead.
const (
	MaxObservationAge  = time.Minute
	MaxObservationSkew = 5 * time.Second
)

type Observer interface {
	Capabilities(context.Context) (Capabilities, error)
	ReadState(context.Context) (State, error)
}

// PowerSlot is the simulator's scheduled consumption over [Start, End).
type PowerSlot struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Power Watts     `json:"power_w"`
}
