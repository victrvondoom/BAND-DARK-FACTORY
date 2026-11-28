package engine

import (
	"fmt"
	"time"
)

// Action is what the factory clock decides to do with one order on a tick.
type Action string

const (
	ActNone      Action = ""
	ActRequeue   Action = "requeue"   // lease lost: send back to be dispatched again
	ActAndon     Action = "andon"     // stop the line for this order: a human must look
	ActRecord    Action = "record"    // soak survived: credit trust
	ActEscalate  Action = "escalate"  // waited too long for a human
	ActReinspect Action = "reinspect" // inspector lease lost: find another inspector
)

// OrderClock is the time-related facts the clock rules read.
type OrderClock struct {
	State          State
	EnteredAt      time.Time
	LeaseExpiresAt time.Time
	StartedAt      time.Time // first entered BUILDING this round
	ShippedAt      time.Time
	EstHours       float64
	Handoffs       int
	Escalated      bool
}

// Tick is the outcome of the clock rules for one order.
type Tick struct {
	Action Action `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// CheckClock applies, in this order: lost leases, stuck builds, the human
// wait limit and the soak window. The first rule that fires wins, so the
// reason a human sees is always the same for the same facts.
func CheckClock(o OrderClock, p Policy, now time.Time) Tick {
	if o.State.Leased() && !o.LeaseExpiresAt.IsZero() && !now.Before(o.LeaseExpiresAt) {
		if o.Handoffs+1 >= p.MaxHandoffs {
			return Tick{ActAndon, fmt.Sprintf("lost %d leases", o.Handoffs+1)}
		}
		if o.State == Inspecting {
			return Tick{ActReinspect, "inspector lease expired"}
		}
		return Tick{ActRequeue, "lease expired"}
	}
	if o.State == Building && !o.StartedAt.IsZero() && o.EstHours > 0 {
		if now.Sub(o.StartedAt).Hours() > p.StuckMultiplier*o.EstHours {
			if o.Handoffs+1 >= p.MaxHandoffs {
				return Tick{ActAndon, "stuck again after re-dispatch"}
			}
			return Tick{ActRequeue, fmt.Sprintf("building for over %.1f× the estimate", p.StuckMultiplier)}
		}
	}
	if o.State == AwaitingHuman && !o.Escalated && now.Sub(o.EnteredAt).Hours() >= p.HumanSLAHours {
		return Tick{ActEscalate, fmt.Sprintf("waiting for a human for over %g h", p.HumanSLAHours)}
	}
	if o.State == Shipped && !o.ShippedAt.IsZero() && now.Sub(o.ShippedAt).Hours() >= p.SoakHours {
		return Tick{ActRecord, fmt.Sprintf("survived the %g h soak", p.SoakHours)}
	}
	return Tick{}
}

// AfterInspectionFail decides where a failed order goes: back to its
// builder, or to the andon once the rework budget is spent.
func AfterInspectionFail(rework int, p Policy) (State, string) {
	if rework >= p.MaxRework {
		return Andon, fmt.Sprintf("rework budget spent (%d failed loops)", rework)
	}
	return Building, fmt.Sprintf("rework %d of %d", rework, p.MaxRework)
}

// NeedsFreshEyes reports whether the next rework loop should go to a different builder.
func NeedsFreshEyes(rework int, p Policy) bool { return rework >= p.FreshEyesAfter }

// OutcomeKind classifies a recorded result for an agent.
type OutcomeKind string

const (
	OutClean      OutcomeKind = "clean"
	OutDelivered  OutcomeKind = "delivered"
	OutRework     OutcomeKind = "rework"
	OutAbandoned  OutcomeKind = "abandoned"
	OutRegression OutcomeKind = "regression"
	OutAndon      OutcomeKind = "andon"
	OutInspected  OutcomeKind = "inspected"
	OutEscape     OutcomeKind = "escape" // an inspector passed a change that later regressed
)

// Failure reports whether the outcome counts against the circuit breaker.
func (k OutcomeKind) Failure() bool {
	switch k {
	case OutRework, OutAbandoned, OutRegression, OutAndon, OutEscape:
		return true
	}
	return false
}

// Breaker trips when too many of an agent's recent outcomes are failures.
// outcomes must be oldest first.
func Breaker(outcomes []OutcomeKind, p Policy) (trip bool, failures int) {
	start := max(0, len(outcomes)-p.BreakerWindow)
	for _, k := range outcomes[start:] {
		if k.Failure() {
			failures++
		}
	}
	return failures >= p.BreakerFailures, failures
}

// BenchUntil is when a tripped agent may work again.
func BenchUntil(p Policy, now time.Time) time.Time {
	return now.Add(time.Duration(p.BreakerCooldownH * float64(time.Hour)))
}
