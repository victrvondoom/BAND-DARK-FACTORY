package engine

import (
	"fmt"
	"math"
	"sort"
)

// AgentFacts is what dispatch knows about one band member.
type AgentFacts struct {
	ID       string
	Vendor   string
	Roles    []Role
	Benched  bool
	WIP      int
	WIPLimit int
	FPY      float64        // rolling first-pass yield, 0..1 (0.5 when unknown)
	Trust    map[string]int // zone -> level
}

// HasRole reports whether the agent plays r.
func (a AgentFacts) HasRole(r Role) bool {
	for _, x := range a.Roles {
		if x == r {
			return true
		}
	}
	return false
}

// Job is the order being dispatched.
type Job struct {
	Order         int
	Zones         []string
	Ceilings      map[string]int // zone -> ceiling
	ZoneRisk      map[string]int
	Urgent        bool
	PastBuilders  []string // builders that already worked this order
	Rework        int
	BuilderID     string // for inspector dispatch
	BuilderVendor string
}

// Candidate is one agent's line in the "why" table.
type Candidate struct {
	Agent       string         `json:"agent"`
	Vendor      string         `json:"vendor"`
	Eligible    bool           `json:"eligible"`
	Reason      string         `json:"reason"`
	Score       float64        `json:"score"`
	Fit         float64        `json:"fit"`
	Explore     float64        `json:"explore"`
	Reliability float64        `json:"reliability"`
	Load        float64        `json:"load"`
	Trust       map[string]int `json:"trust"`
}

// Decision is the outcome of a dispatch.
type Decision struct {
	Role       Role        `json:"role"`
	Picked     string      `json:"picked"`
	Candidates []Candidate `json:"candidates"`
	Summary    string      `json:"summary"`
}

func r2(f float64) float64 { return math.Round(f*100) / 100 }

// DispatchBuilder picks the builder for a planned order. Hard filters run in a
// fixed order so the same facts always give the same reason; then the score is
//
//	fit (avg trust in touched zones, ×2 when urgent) + explore + reliability − load
//
// where explore routes low-risk work to agents still earning trust there.
func DispatchBuilder(agents []AgentFacts, j Job, p Policy) Decision {
	d := Decision{Role: RoleBuilder, Candidates: []Candidate{}}
	for _, a := range sortAgents(agents) {
		if !a.HasRole(RoleBuilder) {
			continue
		}
		c := Candidate{Agent: a.ID, Vendor: a.Vendor, Trust: trustIn(a, j.Zones)}
		switch {
		case a.Benched:
			c.Reason = "benched"
		case a.WIP >= a.WIPLimit:
			c.Reason = "at_capacity"
		case j.Rework >= p.FreshEyesAfter && contains(j.PastBuilders, a.ID):
			c.Reason = "fresh_eyes"
		default:
			c.Eligible = true
		}
		if c.Eligible {
			var sum float64
			explore := 0.0
			for _, z := range j.Zones {
				t := a.Trust[z]
				sum += float64(t)
				// A trust-building rep: the zone is low risk, the agent has
				// headroom below the ceiling, and the work is not urgent.
				if !j.Urgent && j.ZoneRisk[z] == 0 && t < j.Ceilings[z] && t < 3 {
					explore += p.ExploreBonus * (1 - float64(t)/3)
				}
			}
			n := float64(max(len(j.Zones), 1))
			c.Fit = r2(sum / n)
			if j.Urgent {
				c.Fit = r2(c.Fit * 2)
			}
			c.Explore = r2(explore / n)
			c.Reliability = r2(a.FPY)
			c.Load = r2(float64(a.WIP) / float64(max(a.WIPLimit, 1)))
			c.Score = r2(c.Fit + c.Explore + c.Reliability - c.Load)
		}
		d.Candidates = append(d.Candidates, c)
	}
	d.Picked = pickTop(d.Candidates)
	d.Summary = summarize(d, j.Order)
	return d
}

// DispatchInspector picks the inspector for a submitted order. The two-key
// rule refuses an inspector from the builder's vendor: correlated model
// failures are the dark factory's most dangerous kind.
func DispatchInspector(agents []AgentFacts, j Job, p Policy) Decision {
	d := Decision{Role: RoleInspector, Candidates: []Candidate{}}
	for _, a := range sortAgents(agents) {
		if !a.HasRole(RoleInspector) {
			continue
		}
		c := Candidate{Agent: a.ID, Vendor: a.Vendor, Trust: trustIn(a, j.Zones)}
		switch {
		case a.ID == j.BuilderID:
			c.Reason = "conflict"
		case a.Benched:
			c.Reason = "benched"
		case a.WIP >= a.WIPLimit:
			c.Reason = "at_capacity"
		case p.TwoKey && a.Vendor == j.BuilderVendor:
			c.Reason = "same_vendor"
		default:
			c.Eligible = true
		}
		if c.Eligible {
			var sum float64
			for _, z := range j.Zones {
				sum += float64(a.Trust[z])
			}
			c.Fit = r2(sum / float64(max(len(j.Zones), 1)) / 2)
			c.Reliability = r2(a.FPY)
			c.Load = r2(float64(a.WIP) / float64(max(a.WIPLimit, 1)))
			c.Score = r2(c.Fit + c.Reliability - c.Load)
		}
		d.Candidates = append(d.Candidates, c)
	}
	d.Picked = pickTop(d.Candidates)
	d.Summary = summarize(d, j.Order)
	return d
}

func pickTop(cs []Candidate) string {
	best := -1
	for i, c := range cs {
		if !c.Eligible {
			continue
		}
		// Ties go to the alphabetically first agent (candidates are sorted).
		if best < 0 || c.Score > cs[best].Score {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return cs[best].Agent
}

func summarize(d Decision, order int) string {
	if d.Picked == "" {
		reasons := map[string]int{}
		for _, c := range d.Candidates {
			reasons[c.Reason]++
		}
		if len(d.Candidates) == 0 {
			return fmt.Sprintf("WO-%d waits: no agent plays %s", order, d.Role)
		}
		return fmt.Sprintf("WO-%d waits: no eligible %s (%s)", order, d.Role, reasonList(reasons))
	}
	for _, c := range d.Candidates {
		if c.Agent == d.Picked {
			return fmt.Sprintf("WO-%d → %s as %s: score %.2f = fit %.2f + explore %.2f + reliability %.2f − load %.2f",
				order, d.Picked, d.Role, c.Score, c.Fit, c.Explore, c.Reliability, c.Load)
		}
	}
	return ""
}

func reasonList(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%d %s", m[k], k)
	}
	return out
}

func sortAgents(a []AgentFacts) []AgentFacts {
	s := append([]AgentFacts(nil), a...)
	sort.Slice(s, func(i, j int) bool { return s[i].ID < s[j].ID })
	return s
}

func trustIn(a AgentFacts, zones []string) map[string]int {
	m := map[string]int{}
	for _, z := range zones {
		m[z] = a.Trust[z]
	}
	return m
}

func contains(s []string, x string) bool {
	for _, v := range s {
		if v == x {
			return true
		}
	}
	return false
}
