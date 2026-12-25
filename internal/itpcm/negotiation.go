// Package itpcm models the Energy Consumer's ITPCM negotiation independently of SPINE.
package itpcm

import (
	"errors"
	"time"
)

type Options struct {
	RequestTimeout   time.Duration
	UnsolicitedDelay time.Duration
}

func (o Options) Validate() error {
	if o.RequestTimeout <= 0 || o.UnsolicitedDelay < 0 {
		return errors.New("ITPCM requires a positive request timeout and a non-negative unsolicited delay")
	}
	if o.RequestTimeout%time.Second != 0 || o.UnsolicitedDelay%time.Second != 0 {
		return errors.New("ITPCM timers must use whole seconds")
	}
	return nil
}

type Phase uint8

const (
	Idle Phase = iota
	AwaitingTable
	CalculatingPlan
	AcceptingUnsolicited
	Autonomous
)

type Status struct {
	Phase            Phase
	TableWritable    bool
	UpdateRequired   bool
	RequestDeadline  time.Time
	UnsolicitedAfter time.Time
}

// Negotiation is driven by a single caller with an explicit clock.
// AcceptTable must only be called after complete validation of the candidate table.
type Negotiation struct {
	options Options
	status  Status
}

func NewNegotiation(options Options) (*Negotiation, error) {
	if err := options.Validate(); err != nil {
		return nil, err
	}
	return &Negotiation{options: options}, nil
}

func (n *Negotiation) Status(now time.Time) Status {
	if n.status.Phase == AwaitingTable && !now.Before(n.status.RequestDeadline) {
		n.finish(Autonomous, n.status.RequestDeadline)
	}
	return n.status
}

// Request opens a solicited write window (ITPCM § 2.4.2).
func (n *Negotiation) Request(now time.Time) error {
	status := n.Status(now)
	if status.Phase == AwaitingTable || status.Phase == CalculatingPlan {
		return errors.New("committed negotiation already active")
	}
	n.status = Status{
		Phase: AwaitingTable, TableWritable: true, UpdateRequired: true,
		RequestDeadline: now.Add(n.options.RequestTimeout),
	}
	return nil
}

// OpenUnsolicited enables scenario 4 after the scenario 2 holdoff (§ 2.4.4).
func (n *Negotiation) OpenUnsolicited(now time.Time) error {
	status := n.Status(now)
	if status.Phase == AwaitingTable || status.Phase == CalculatingPlan ||
		now.Before(status.UnsolicitedAfter) {
		return errors.New("unsolicited updates are blocked")
	}
	n.status.Phase = AcceptingUnsolicited
	n.status.TableWritable = true
	return nil
}

// AcceptTable returns whether the accepted table requires a new committed plan.
// An unsolicited table leaves the current plan alone.
func (n *Negotiation) AcceptTable(now time.Time) (bool, error) {
	switch n.Status(now).Phase {
	case AwaitingTable:
		n.status = Status{Phase: CalculatingPlan}
		return true, nil
	case AcceptingUnsolicited:
		return false, nil
	default:
		return false, errors.New("incentive table write window is closed")
	}
}

func (n *Negotiation) CloseUnsolicited() {
	if n.status.Phase == AcceptingUnsolicited {
		n.status.Phase = Idle
		n.status.TableWritable = false
	}
}

// FinishPlan closes a solicited negotiation. Its holdoff starts after calculation.
func (n *Negotiation) FinishPlan(now time.Time, published bool) error {
	if n.status.Phase != CalculatingPlan {
		return errors.New("no committed plan calculation is active")
	}
	if published {
		n.finish(Idle, now)
	} else {
		n.finish(Autonomous, now)
	}
	return nil
}

func (n *Negotiation) finish(phase Phase, now time.Time) {
	n.status = Status{Phase: phase, UnsolicitedAfter: now.Add(n.options.UnsolicitedDelay)}
}

// Reset closes open windows when the counterpart loses its subscription.
func (n *Negotiation) Reset() {
	n.status = Status{UnsolicitedAfter: n.status.UnsolicitedAfter}
}
