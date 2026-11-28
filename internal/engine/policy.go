package engine

import (
	"fmt"
	"reflect"
	"strings"
)

// HumanCost holds the minute estimates the metrics use. They are estimates
// and every surface that shows them says so.
type HumanCost struct {
	ByDarkness [5]float64 `json:"by_darkness"` // minutes a human spends per shipped change at each darkness level
	Audit      float64    `json:"audit"`       // a post-hoc audit of a sampled Dusk change
	Andon      float64    `json:"andon"`       // resolving a pulled andon
	Changes    float64    `json:"changes"`     // one human change request
	Baseline   float64    `json:"baseline"`    // a fully human-reviewed change, the counterfactual
}

// Policy is the factory's tunable rules. Every field is read by a pure function.
type Policy struct {
	MaxDarkness      int       `json:"max_darkness" yaml:"max_darkness"`
	TwoKey           bool      `json:"two_key" yaml:"two_key"`
	MaxRework        int       `json:"max_rework" yaml:"max_rework"`
	FreshEyesAfter   int       `json:"fresh_eyes_after" yaml:"fresh_eyes_after"`
	MaxHandoffs      int       `json:"max_handoffs" yaml:"max_handoffs"`
	OfferMinutes     float64   `json:"offer_minutes" yaml:"offer_minutes"`
	LeaseMinutes     float64   `json:"lease_minutes" yaml:"lease_minutes"`
	StuckMultiplier  float64   `json:"stuck_multiplier" yaml:"stuck_multiplier"`
	HoldoutThreshold float64   `json:"holdout_threshold" yaml:"holdout_threshold"`
	MinScenarios     int       `json:"min_scenarios" yaml:"min_scenarios"`
	MaxDiffLines     int       `json:"max_diff_lines" yaml:"max_diff_lines"`
	DarkDiffLines    int       `json:"dark_diff_lines" yaml:"dark_diff_lines"`
	SoakHours        float64   `json:"soak_hours" yaml:"soak_hours"`
	PromoteAfter     []int     `json:"promote_after" yaml:"promote_after"`
	AuditRate        float64   `json:"audit_rate" yaml:"audit_rate"`
	BreakerWindow    int       `json:"breaker_window" yaml:"breaker_window"`
	BreakerFailures  int       `json:"breaker_failures" yaml:"breaker_failures"`
	BreakerCooldownH float64   `json:"breaker_cooldown_hours" yaml:"breaker_cooldown_hours"`
	ExploreBonus     float64   `json:"explore_bonus" yaml:"explore_bonus"`
	HumanSLAHours    float64   `json:"human_sla_hours" yaml:"human_sla_hours"`
	Cost             HumanCost `json:"human_cost" yaml:"human_cost"`
}

// DefaultPolicy is used for any field a config leaves out.
func DefaultPolicy() Policy {
	return Policy{
		MaxDarkness:      4,
		TwoKey:           true,
		MaxRework:        3,
		FreshEyesAfter:   2,
		MaxHandoffs:      3,
		OfferMinutes:     30,
		LeaseMinutes:     45,
		StuckMultiplier:  3,
		HoldoutThreshold: 0.9,
		MinScenarios:     3,
		MaxDiffLines:     900,
		DarkDiffLines:    350,
		SoakHours:        12,
		PromoteAfter:     []int{1, 2, 3, 4},
		AuditRate:        0.25,
		BreakerWindow:    6,
		BreakerFailures:  4,
		BreakerCooldownH: 6,
		ExploreBonus:     1.0,
		HumanSLAHours:    4,
		Cost: HumanCost{
			ByDarkness: [5]float64{20, 8, 2, 0, 0},
			Audit:      5, Andon: 20, Changes: 10, Baseline: 20,
		},
	}
}

// Validate reports the first out-of-range field, so a bad edit is refused
// instead of silently producing a strange factory.
func (p Policy) Validate() error {
	switch {
	case p.MaxDarkness < 0 || p.MaxDarkness > MaxLevel:
		return fmt.Errorf("max_darkness must be 0..4")
	case p.MaxRework < 1 || p.MaxRework > 20:
		return fmt.Errorf("max_rework must be 1..20")
	case p.FreshEyesAfter < 1 || p.FreshEyesAfter > 20:
		return fmt.Errorf("fresh_eyes_after must be 1..20")
	case p.MaxHandoffs < 1 || p.MaxHandoffs > 20:
		return fmt.Errorf("max_handoffs must be 1..20")
	case p.OfferMinutes <= 0 || p.LeaseMinutes <= 0:
		return fmt.Errorf("offer_minutes and lease_minutes must be positive")
	case p.StuckMultiplier < 1:
		return fmt.Errorf("stuck_multiplier must be at least 1")
	case p.HoldoutThreshold < 0 || p.HoldoutThreshold > 1:
		return fmt.Errorf("holdout_threshold must be 0..1")
	case p.MinScenarios < 1:
		return fmt.Errorf("min_scenarios must be at least 1")
	case p.DarkDiffLines < 1 || p.MaxDiffLines < p.DarkDiffLines:
		return fmt.Errorf("need 1 <= dark_diff_lines <= max_diff_lines")
	case p.SoakHours < 0:
		return fmt.Errorf("soak_hours must not be negative")
	case len(p.PromoteAfter) != MaxLevel:
		return fmt.Errorf("promote_after needs %d entries", MaxLevel)
	case p.AuditRate < 0 || p.AuditRate > 1:
		return fmt.Errorf("audit_rate must be 0..1")
	case p.BreakerWindow < 1 || p.BreakerFailures < 1 || p.BreakerFailures > p.BreakerWindow:
		return fmt.Errorf("need 1 <= breaker_failures <= breaker_window")
	case p.BreakerCooldownH < 0 || p.HumanSLAHours <= 0:
		return fmt.Errorf("breaker_cooldown_hours >= 0 and human_sla_hours > 0")
	}
	for i, n := range p.PromoteAfter {
		if n < 1 {
			return fmt.Errorf("promote_after[%d] must be at least 1", i)
		}
	}
	return nil
}

// PolicyField describes one editable field for generated forms.
type PolicyField struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Help  string  `json:"help"`
	Type  string  `json:"type"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Step  float64 `json:"step"`
	Group string  `json:"group"`
}

// PolicyFields is the editable surface of the policy, in display order.
var PolicyFields = []PolicyField{
	{"max_darkness", "Master light switch", "The darkest any change may ship. 0 turns every light on.", "int", 0, 4, 1, "Lights"},
	{"two_key", "Two-key inspection", "The inspector must run on a different model vendor than the builder.", "bool", 0, 1, 1, "Gates"},
	{"holdout_threshold", "Holdout satisfaction", "Share of hidden scenarios an inspection must pass.", "float", 0, 1, 0.01, "Gates"},
	{"min_scenarios", "Minimum scenarios", "Fewest holdout scenarios an inspection may run.", "int", 1, 50, 1, "Gates"},
	{"dark_diff_lines", "Dark diff size", "Changes larger than this lose one level of darkness.", "int", 1, 5000, 10, "Gates"},
	{"max_diff_lines", "Maximum diff size", "Changes larger than this are sent back to be split.", "int", 1, 20000, 10, "Gates"},
	{"max_rework", "Rework budget", "Failed inspections before the andon is pulled.", "int", 1, 20, 1, "Andon"},
	{"fresh_eyes_after", "Fresh eyes after", "Rework loops after which a different builder takes over.", "int", 1, 20, 1, "Andon"},
	{"max_handoffs", "Dropped leases", "Leases an order may lose before the andon is pulled.", "int", 1, 20, 1, "Andon"},
	{"stuck_multiplier", "Stuck multiplier", "Building longer than this many times the estimate is re-dispatched.", "float", 1, 20, 0.5, "Andon"},
	{"human_sla_hours", "Human wait limit", "Hours a change may wait for a human before it escalates.", "float", 0.25, 72, 0.25, "Andon"},
	{"offer_minutes", "Offer window", "Minutes a dispatched order waits for its agent to claim it.", "float", 1, 600, 1, "Leases"},
	{"lease_minutes", "Lease length", "Minutes a claim lasts without a heartbeat.", "float", 1, 600, 1, "Leases"},
	{"soak_hours", "Soak window", "Hours a shipped change must survive before trust is credited.", "float", 0, 240, 0.5, "Trust"},
	{"audit_rate", "Audit sample", "Share of Dusk changes sampled for a later human audit.", "float", 0, 1, 0.05, "Trust"},
	{"explore_bonus", "Trust-building bonus", "Dispatch bonus that routes safe work to agents still earning trust.", "float", 0, 5, 0.1, "Trust"},
	{"breaker_window", "Breaker window", "Recent outcomes the circuit breaker looks at.", "int", 1, 50, 1, "Breaker"},
	{"breaker_failures", "Breaker trips at", "Failures in the window that bench an agent.", "int", 1, 50, 1, "Breaker"},
	{"breaker_cooldown_hours", "Bench time", "Hours a tripped agent sits out.", "float", 0, 168, 0.5, "Breaker"},
}

// ApplyPatch sets editable fields by JSON key. Unknown or non-editable keys are refused.
func (p Policy) ApplyPatch(patch map[string]any) (Policy, error) {
	editable := map[string]PolicyField{}
	for _, f := range PolicyFields {
		editable[f.Key] = f
	}
	v := reflect.ValueOf(&p).Elem()
	t := v.Type()
	byKey := map[string]int{}
	for i := 0; i < t.NumField(); i++ {
		byKey[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = i
	}
	for k, raw := range patch {
		f, ok := editable[k]
		if !ok {
			return p, fmt.Errorf("%q is not an editable policy field", k)
		}
		fv := v.Field(byKey[k])
		switch f.Type {
		case "bool":
			b, ok := raw.(bool)
			if !ok {
				return p, fmt.Errorf("%s must be true or false", k)
			}
			fv.SetBool(b)
		case "int", "float":
			n, ok := toFloat(raw)
			if !ok {
				return p, fmt.Errorf("%s must be a number", k)
			}
			if n < f.Min || n > f.Max {
				return p, fmt.Errorf("%s must be between %g and %g", k, f.Min, f.Max)
			}
			if f.Type == "int" {
				if n != float64(int64(n)) {
					return p, fmt.Errorf("%s must be a whole number", k)
				}
				fv.SetInt(int64(n))
			} else {
				fv.SetFloat(n)
			}
		}
	}
	return p, p.Validate()
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
