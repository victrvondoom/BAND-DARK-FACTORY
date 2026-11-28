package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

// MaxLevel is the top of both the trust and the darkness scale.
const MaxLevel = 4

// DarknessNames are the oversight levels, from every light on to lights-out.
var DarknessNames = [5]string{"Floodlit", "Lit", "Dim", "Dusk", "Dark"}

// DarknessHelp says what a human does at each level.
var DarknessHelp = [5]string{
	"A human reviews the change and approves it.",
	"A human reads the summary and approves it.",
	"A human gives a one-tap spot check.",
	"No human before shipping; a deterministic sample is audited later.",
	"Lights-out: automated gates alone ship the change.",
}

// TrustNames are an agent's standing in one zone.
var TrustNames = [5]string{"Unproven", "Supervised", "Trusted", "Autonomous", "Lights-out"}

// TrustHelp explains each trust level.
var TrustHelp = [5]string{
	"No recorded deliveries in this zone yet.",
	"Has delivered here; every change is fully reviewed.",
	"Clean deliveries here; changes need a human approval.",
	"Proven here; changes ship without a human, sampled for audit.",
	"Proven over many soaked deliveries; may ship lights-out.",
}

// RequiresHuman reports whether a change at this darkness waits for a person.
func RequiresHuman(darkness int) bool { return darkness <= 2 }

// ZoneFacts is what the oversight rule knows about one touched zone.
type ZoneFacts struct {
	ID      string
	Ceiling int // the darkest this zone may ever go
	Risk    int // base risk points for touching it
	Trust   int // the builder's trust here
}

// ChangeFacts describes the change being cleared.
type ChangeFacts struct {
	Order        int
	Kind         Kind
	LinesChanged int
	OutOfPlan    int  // touched paths inside known zones but not in the plan
	Inspection   bool // passed a holdout inspection
	Rework       int  // failed loops before this one
}

// RiskFactor is one reason the change loses darkness.
type RiskFactor struct {
	Factor string `json:"factor"`
	Points int    `json:"points"`
}

// Explain is the full arithmetic behind a darkness decision.
type Explain struct {
	Trust         int          `json:"trust"`
	TrustZone     string       `json:"trust_zone"`
	Ceiling       int          `json:"ceiling"`
	CeilingZone   string       `json:"ceiling_zone"`
	Master        int          `json:"master"`
	Risk          int          `json:"risk"`
	RiskFactors   []RiskFactor `json:"risk_factors"`
	Darkness      int          `json:"darkness"`
	RequiresHuman bool         `json:"requires_human"`
	Audit         bool         `json:"audit"`
	Formula       string       `json:"formula"`
}

// Oversight computes how dark a cleared change may ship:
//
//	darkness = clamp(min(trust in every zone, ceiling of every zone, master) − risk, 0, 4)
//
// Zones are visited in sorted order so ties always name the same zone.
func Oversight(zones []ZoneFacts, c ChangeFacts, p Policy) Explain {
	e := Explain{Trust: MaxLevel, Ceiling: MaxLevel, Master: clampLevel(p.MaxDarkness), RiskFactors: []RiskFactor{}}
	zs := append([]ZoneFacts(nil), zones...)
	sort.Slice(zs, func(i, j int) bool { return zs[i].ID < zs[j].ID })
	if len(zs) == 0 {
		// A change no zone claims has no evidence behind it: every light on.
		e.Trust, e.Ceiling, e.TrustZone, e.CeilingZone = 0, 0, "unzoned", "unzoned"
	}
	maxZoneRisk := 0
	for i, z := range zs {
		if i == 0 || z.Trust < e.Trust {
			e.Trust, e.TrustZone = clampLevel(z.Trust), z.ID
		}
		if i == 0 || z.Ceiling < e.Ceiling {
			e.Ceiling, e.CeilingZone = clampLevel(z.Ceiling), z.ID
		}
		if z.Risk > maxZoneRisk {
			maxZoneRisk = z.Risk
		}
	}
	add := func(f string, n int) {
		if n > 0 {
			e.RiskFactors = append(e.RiskFactors, RiskFactor{f, n})
			e.Risk += n
		}
	}
	add("zone risk", maxZoneRisk)
	add(string(c.Kind)+" change", Kinds[c.Kind])
	if c.LinesChanged > p.DarkDiffLines {
		add(fmt.Sprintf("diff over %d lines", p.DarkDiffLines), 1)
	}
	if c.OutOfPlan > 0 {
		add(fmt.Sprintf("%d path(s) outside the plan", c.OutOfPlan), 1)
	}
	if c.Rework >= 2 {
		add(fmt.Sprintf("%d rework loops", c.Rework), 1)
	}
	if len(zs) > 1 {
		add(fmt.Sprintf("spans %d zones", len(zs)), 1)
	}
	base := min(e.Trust, e.Ceiling, e.Master)
	e.Darkness = clampLevel(base - e.Risk)
	e.RequiresHuman = RequiresHuman(e.Darkness)
	e.Audit = e.Darkness == 3 && AuditSampled(c.Order, p.AuditRate)
	e.Formula = fmt.Sprintf("min(trust %d in %s, ceiling %d in %s, master %d) − risk %d = %d (%s)",
		e.Trust, e.TrustZone, e.Ceiling, e.CeilingZone, e.Master, e.Risk, e.Darkness, DarknessNames[e.Darkness])
	return e
}

// AuditSampled picks Dusk changes for a later audit. It hashes the order
// number so the same order is always sampled the same way, and no agent can
// predict or steer it by timing.
func AuditSampled(order int, rate float64) bool {
	if rate <= 0 {
		return false
	}
	if rate >= 1 {
		return true
	}
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(order))
	h := sha256.Sum256(append([]byte("band-audit:"), b[:]...))
	u := binary.BigEndian.Uint64(h[:8])
	return float64(u)/float64(^uint64(0)) < rate
}

func clampLevel(n int) int {
	if n < 0 {
		return 0
	}
	if n > MaxLevel {
		return MaxLevel
	}
	return n
}

// Achievable is the darkest a zone can go right now if its best active
// builder takes the next change, before any per-change risk.
func Achievable(ceiling, master int, trusts []int) int {
	best := 0
	for _, t := range trusts {
		best = max(best, t)
	}
	return clampLevel(min(ceiling, master, best))
}

// MatchZones maps paths onto zones with glob prefixes ("api/", "services/pay*").
// The ledger, not the agent, decides which zones a change touches.
func MatchZones(paths []string, zonePaths map[string][]string) (zones []string, unmatched []string) {
	seen := map[string]bool{}
	ids := make([]string, 0, len(zonePaths))
	for id := range zonePaths {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, raw := range paths {
		p := NormPath(raw)
		if p == "" {
			continue
		}
		hit := false
		for _, id := range ids {
			for _, pat := range zonePaths[id] {
				if matchGlob(NormPath(pat), p) {
					hit = true
					if !seen[id] {
						seen[id] = true
						zones = append(zones, id)
					}
				}
			}
		}
		if !hit {
			unmatched = append(unmatched, p)
		}
	}
	sort.Strings(zones)
	return zones, unmatched
}

// NormPath turns a user path into a clean forward-slash relative path.
func NormPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	return strings.TrimPrefix(p, "/")
}

// matchGlob supports a trailing "*" wildcard and directory prefixes ending in "/".
func matchGlob(pat, p string) bool {
	switch {
	case pat == "" || pat == "*" || pat == "**":
		return pat != ""
	case strings.HasSuffix(pat, "/**"):
		return strings.HasPrefix(p, strings.TrimSuffix(pat, "**"))
	case strings.HasSuffix(pat, "*"):
		return strings.HasPrefix(p, strings.TrimSuffix(pat, "*"))
	case strings.HasSuffix(pat, "/"):
		return strings.HasPrefix(p, pat)
	}
	return p == pat || strings.HasPrefix(p, pat+"/")
}
