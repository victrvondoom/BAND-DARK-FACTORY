// Package engine holds every deterministic rule BAND applies. Nothing here
// performs I/O, reads a clock or draws a random number: it takes facts and a
// `now` and returns decisions. The swarm proposes; the ledger decides.
package engine

import "fmt"

// State is a work order's position on the factory line.
type State string

const (
	Queued        State = "QUEUED"
	Planned       State = "PLANNED"
	Dispatched    State = "DISPATCHED"
	Building      State = "BUILDING"
	Inspecting    State = "INSPECTING"
	AwaitingHuman State = "AWAITING_HUMAN"
	Cleared       State = "CLEARED"
	Shipped       State = "SHIPPED"
	Recorded      State = "RECORDED"
	Andon         State = "ANDON"
	Regressed     State = "REGRESSED"
	Cancelled     State = "CANCELLED"
)

// AllStates lists every state in line order.
var AllStates = []State{Queued, Planned, Dispatched, Building, Inspecting, AwaitingHuman,
	Cleared, Shipped, Recorded, Andon, Regressed, Cancelled}

var transitions = map[State][]State{
	Queued:        {Planned, Andon, Cancelled},
	Planned:       {Planned, Dispatched, Andon, Cancelled},
	Dispatched:    {Building, Planned, Andon, Cancelled},
	Building:      {Inspecting, Building, Planned, Andon, Cancelled},
	Inspecting:    {Building, Planned, AwaitingHuman, Cleared, Inspecting, Andon, Cancelled},
	AwaitingHuman: {Cleared, Building, Andon, Cancelled},
	Cleared:       {Shipped, Andon, Cancelled},
	Shipped:       {Recorded, Regressed},
	Recorded:      {Regressed},
	Andon:         {Planned, Queued, Cancelled},
	Regressed:     {},
	Cancelled:     {},
}

// CanTransition reports whether the lifecycle allows moving from one state to another.
func CanTransition(from, to State) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Valid reports whether s is a known state.
func (s State) Valid() bool { _, ok := transitions[s]; return ok }

// Terminal reports whether no further move is possible.
func (s State) Terminal() bool { return len(transitions[s]) == 0 }

// Open reports whether the order still counts as work in progress on the floor.
func (s State) Open() bool {
	switch s {
	case Shipped, Recorded, Regressed, Cancelled:
		return false
	}
	return true
}

// Leased reports whether an agent holds a lease on the order in this state.
func (s State) Leased() bool {
	return s == Dispatched || s == Building || s == Inspecting
}

// Station maps a state to the station it sits at on the line. ANDON stays at
// the station where the line was stopped, so callers pass the halted-from state.
func StationOf(s State, haltedFrom State) Station {
	switch s {
	case Queued:
		return StIntake
	case Planned:
		return StPlan
	case Dispatched:
		return StDispatch
	case Building:
		return StBuild
	case Inspecting:
		return StInspect
	case AwaitingHuman, Cleared:
		return StGate
	case Shipped:
		return StShip
	case Andon:
		if haltedFrom != "" && haltedFrom != Andon {
			return StationOf(haltedFrom, "")
		}
		return StIntake
	}
	return StDone
}

// Station is a column on the factory floor.
type Station string

const (
	StIntake   Station = "intake"
	StPlan     Station = "plan"
	StDispatch Station = "dispatch"
	StBuild    Station = "build"
	StInspect  Station = "inspect"
	StGate     Station = "gate"
	StShip     Station = "ship"
	StDone     Station = "done"
)

// Stations lists the line in order.
var Stations = []Station{StIntake, StPlan, StDispatch, StBuild, StInspect, StGate, StShip, StDone}

// TransitionError is returned when a caller asks for a move the lifecycle forbids.
type TransitionError struct {
	Order    int
	From, To State
}

func (e *TransitionError) Error() string {
	return fmt.Sprintf("WO-%d cannot move from %s to %s", e.Order, e.From, e.To)
}

// Kind is the type of change a work order asks for.
type Kind string

// Kinds lists the known kinds with the risk points each adds at the gate.
var Kinds = map[Kind]int{
	"feature": 0, "bugfix": 0, "refactor": 0, "docs": 0, "test": 0, "chore": 0,
	"migration": 1, "security": 1,
}

// ValidKind reports whether k is known.
func ValidKind(k Kind) bool { _, ok := Kinds[k]; return ok }

// Role is what an agent does in the band.
type Role string

const (
	RoleArchitect Role = "architect"
	RoleBuilder   Role = "builder"
	RoleInspector Role = "inspector"
)
