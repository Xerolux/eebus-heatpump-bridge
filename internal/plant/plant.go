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
