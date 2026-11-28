package engine

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func TestTransitions(t *testing.T) {
	if !CanTransition(Inspecting, AwaitingHuman) || !CanTransition(Andon, Planned) {
		t.Fatal("expected legal moves")
	}
	for _, bad := range [][2]State{{Queued, Shipped}, {Shipped, Building}, {Cancelled, Planned}, {Regressed, Recorded}, {Building, Cleared}} {
		if CanTransition(bad[0], bad[1]) {
			t.Fatalf("%s → %s must be illegal", bad[0], bad[1])
		}
	}
	for _, s := range AllStates {
		if !s.Valid() {
			t.Fatalf("%s not valid", s)
		}
		if s.Terminal() && s.Open() {
			t.Fatalf("%s is terminal but open", s)
		}
	}
	if StationOf(Andon, Building) != StBuild || StationOf(Cleared, "") != StGate {
		t.Fatal("station mapping")
	}
}

func TestOversightFormula(t *testing.T) {
	p := DefaultPolicy()
	zones := []ZoneFacts{{ID: "api", Ceiling: 4, Trust: 3}, {ID: "docs", Ceiling: 4, Trust: 4}}
	e := Oversight(zones[:1], ChangeFacts{Order: 1, Kind: "feature", LinesChanged: 40}, p)
	if e.Darkness != 3 || e.RequiresHuman {
		t.Fatalf("want Dusk without human, got %+v", e)
	}
	// migration + spans two zones = 2 risk points.
	e = Oversight(zones, ChangeFacts{Order: 2, Kind: "migration", LinesChanged: 40}, p)
	if e.Risk != 2 || e.Darkness != 1 || e.TrustZone != "api" {
		t.Fatalf("got %+v", e)
	}
	if !strings.Contains(e.Formula, "= 1 (Lit)") {
		t.Fatalf("formula %q", e.Formula)
	}
	// The master switch turns every light on.
	p.MaxDarkness = 0
	if Oversight(zones[:1], ChangeFacts{Order: 3, Kind: "docs"}, p).Darkness != 0 {
		t.Fatal("master switch ignored")
	}
	// Unzoned work has no evidence: floodlit.
	if Oversight(nil, ChangeFacts{Order: 4, Kind: "docs"}, DefaultPolicy()).Darkness != 0 {
		t.Fatal("unzoned must be floodlit")
	}
}

// Property: darkness never exceeds any touched zone's ceiling, the builder's
// trust in any touched zone, or the master switch, and never leaves 0..4.
func TestOversightNeverExceedsEvidence(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	kinds := []Kind{"feature", "migration", "docs", "security"}
	for i := 0; i < 20000; i++ {
		p := DefaultPolicy()
		p.MaxDarkness = r.IntN(5)
		var zs []ZoneFacts
		for j := 0; j < 1+r.IntN(3); j++ {
			zs = append(zs, ZoneFacts{ID: string(rune('a' + j)), Ceiling: r.IntN(7) - 1, Trust: r.IntN(7) - 1, Risk: r.IntN(3)})
		}
		e := Oversight(zs, ChangeFacts{Order: i, Kind: kinds[r.IntN(4)], LinesChanged: r.IntN(2000), OutOfPlan: r.IntN(2), Rework: r.IntN(4)}, p)
		if e.Darkness < 0 || e.Darkness > 4 || e.Darkness > p.MaxDarkness {
			t.Fatalf("out of range: %+v", e)
		}
		for _, z := range zs {
			if e.Darkness > max(z.Ceiling, 0) || e.Darkness > max(z.Trust, 0) {
				t.Fatalf("darkness %d exceeds zone %+v", e.Darkness, z)
			}
		}
		if e.RequiresHuman != (e.Darkness <= 2) || (e.Audit && e.Darkness != 3) {
			t.Fatalf("human/audit flags wrong: %+v", e)
		}
	}
}

func TestAuditSampleDeterministicAndNearRate(t *testing.T) {
	hits := 0
	for i := 1; i <= 10000; i++ {
		a := AuditSampled(i, 0.25)
		if a != AuditSampled(i, 0.25) {
			t.Fatal("not deterministic")
		}
		if a {
			hits++
		}
	}
	if hits < 2300 || hits > 2700 {
		t.Fatalf("sample rate off: %d/10000", hits)
	}
}

func TestMatchZones(t *testing.T) {
	zp := map[string][]string{"api": {"services/api/"}, "pay": {"services/pay*"}, "docs": {"docs/**", "README.md"}}
	z, un := MatchZones([]string{"./services/api/orders.go", "services/payments/charge.go", "docs/a/b.md", "README.md", "infra/x.tf"}, zp)
	if strings.Join(z, ",") != "api,docs,pay" || len(un) != 1 || un[0] != "infra/x.tf" {
		t.Fatalf("got %v %v", z, un)
	}
}

func TestTrustLadder(t *testing.T) {
	p := DefaultPolicy() // promote after 1,2,3,4
	tr := map[string]Trust{}
	var levels []int
	for i := 0; i < 10; i++ {
		OnRecord(tr, []string{"api"}, true, p)
		levels = append(levels, tr["api"].Level)
	}
	// 1 clean → 1; +2 → 2; +3 → 3; +4 → 4.
	want := []int{1, 1, 2, 2, 2, 3, 3, 3, 3, 4}
	for i := range want {
		if levels[i] != want[i] {
			t.Fatalf("step %d: got %v want %v", i, levels, want)
		}
	}
	OnRecord(tr, []string{"api"}, false, p)
	if tr["api"].Level != 4 || tr["api"].Deliveries != 11 {
		t.Fatal("unclean delivery must not move level")
	}
	ch := OnRegression(tr, []string{"api"})
	if tr["api"].Level != 2 || len(ch) != 1 || tr["api"].Regressions != 1 {
		t.Fatalf("regression: %+v", tr["api"])
	}
	OnAndon(tr, []string{"api"}, "secret")
	OnAndon(tr, []string{"api"}, "secret")
	OnAndon(tr, []string{"api"}, "secret")
	if tr["api"].Level != 0 {
		t.Fatal("level must floor at 0")
	}
}

func agents() []AgentFacts {
	return []AgentFacts{
		{ID: "oboe", Vendor: "anthropic", Roles: []Role{RoleBuilder}, WIPLimit: 2, FPY: 0.9, Trust: map[string]int{"api": 3}},
		{ID: "cello", Vendor: "openai", Roles: []Role{RoleBuilder, RoleInspector}, WIPLimit: 1, FPY: 0.8, Trust: map[string]int{"api": 1}},
		{ID: "kora", Vendor: "anthropic", Roles: []Role{RoleInspector}, WIPLimit: 2, FPY: 0.7},
		{ID: "tabla", Vendor: "google", Roles: []Role{RoleBuilder}, Benched: true, WIPLimit: 1, Trust: map[string]int{"api": 4}},
	}
}

func TestDispatchBuilder(t *testing.T) {
	p := DefaultPolicy()
	j := Job{Order: 7, Zones: []string{"api"}, Ceilings: map[string]int{"api": 4}, ZoneRisk: map[string]int{"api": 0}}
	d := DispatchBuilder(agents(), j, p)
	// oboe: fit 3 + explore 0 + 0.9 = 3.9. cello: fit 1 + explore 0.67 + 0.8 = 2.47.
	if d.Picked != "oboe" {
		t.Fatalf("picked %s: %s", d.Picked, d.Summary)
	}
	reasons := map[string]string{}
	for _, c := range d.Candidates {
		reasons[c.Agent] = c.Reason
	}
	if reasons["tabla"] != "benched" {
		t.Fatalf("tabla reason %q", reasons["tabla"])
	}
	// Fresh eyes: after 2 rework loops oboe is excluded.
	j.Rework, j.PastBuilders = 2, []string{"oboe"}
	if d := DispatchBuilder(agents(), j, p); d.Picked != "cello" {
		t.Fatalf("fresh eyes: picked %s", d.Picked)
	}
}

func TestDispatchInspectorTwoKey(t *testing.T) {
	p := DefaultPolicy()
	j := Job{Order: 7, Zones: []string{"api"}, BuilderID: "oboe", BuilderVendor: "anthropic"}
	d := DispatchInspector(agents(), j, p)
	if d.Picked != "cello" {
		t.Fatalf("picked %s", d.Picked)
	}
	for _, c := range d.Candidates {
		if c.Agent == "kora" && c.Reason != "same_vendor" {
			t.Fatalf("kora %q", c.Reason)
		}
	}
	// Builder cello can never inspect itself.
	j = Job{Order: 8, Zones: []string{"api"}, BuilderID: "cello", BuilderVendor: "openai"}
	if d := DispatchInspector(agents(), j, p); d.Picked != "kora" {
		t.Fatalf("picked %s", d.Picked)
	}
}

// Property: dispatch is deterministic, never picks an ineligible agent and
// never violates two-key.
func TestDispatchProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	vendors := []string{"anthropic", "openai", "google"}
	for i := 0; i < 3000; i++ {
		var as []AgentFacts
		for k := 0; k < 1+r.IntN(6); k++ {
			roles := []Role{RoleBuilder}
			if r.IntN(2) == 0 {
				roles = append(roles, RoleInspector)
			}
			as = append(as, AgentFacts{ID: string(rune('a' + k)), Vendor: vendors[r.IntN(3)], Roles: roles,
				Benched: r.IntN(4) == 0, WIP: r.IntN(3), WIPLimit: 1 + r.IntN(2), FPY: r.Float64(),
				Trust: map[string]int{"z": r.IntN(5)}})
		}
		j := Job{Order: i, Zones: []string{"z"}, Ceilings: map[string]int{"z": 4}, ZoneRisk: map[string]int{}, BuilderID: "a", BuilderVendor: vendors[r.IntN(3)]}
		d1, d2 := DispatchBuilder(as, j, DefaultPolicy()), DispatchBuilder(as, j, DefaultPolicy())
		if d1.Picked != d2.Picked {
			t.Fatal("nondeterministic")
		}
		in := DispatchInspector(as, j, DefaultPolicy())
		for _, a := range as {
			if a.ID == d1.Picked && (a.Benched || a.WIP >= a.WIPLimit) {
				t.Fatalf("picked ineligible %+v", a)
			}
			if a.ID == in.Picked && (a.Vendor == j.BuilderVendor || a.ID == j.BuilderID) {
				t.Fatalf("two-key violated %+v", a)
			}
		}
	}
}

func TestPreGates(t *testing.T) {
	p := DefaultPolicy()
	zp := map[string][]string{"api": {"api/"}}
	good := SubmissionFacts{TouchedPaths: []string{"api/a.go"}, PlannedPaths: []string{"api/"}, ZonePaths: zp,
		LinesAdded: 30, LinesRemoved: 5, TestsRun: 12, TestsPassed: 12, EvidenceHash: "sha256:" + strings.Repeat("ab", 32), SHA: "a1b2c3d4e5f6", Text: "adds pagination"}
	if o := PreGates(good, p); !o.Pass || o.StopLine {
		t.Fatalf("good failed: %+v", o.Gates)
	}
	bad := good
	bad.TestsPassed = 11
	if PreGates(bad, p).Pass {
		t.Fatal("failing tests passed the gate")
	}
	bad = good
	bad.TouchedPaths = []string{"secrets/vault.yaml"}
	if PreGates(bad, p).Pass {
		t.Fatal("unzoned path passed")
	}
	bad = good
	bad.Text = "config: AKIAIOSFODNN7EXAMPLE"
	if o := PreGates(bad, p); o.Pass || !o.StopLine {
		t.Fatal("secret must stop the line")
	}
	bad = good
	bad.LinesAdded = 5000
	if PreGates(bad, p).Pass {
		t.Fatal("huge diff passed")
	}
}

func TestPostGates(t *testing.T) {
	p := DefaultPolicy()
	if _, ok := PostGates(InspectionFacts{"pass", 10, 10, "openai", "anthropic"}, p); !ok {
		t.Fatal("good inspection failed")
	}
	for _, f := range []InspectionFacts{
		{"pass", 10, 10, "anthropic", "anthropic"}, // two-key
		{"pass", 2, 2, "openai", "anthropic"},      // too few scenarios
		{"pass", 10, 8, "openai", "anthropic"},     // 80% < 90%
		{"fail", 10, 10, "openai", "anthropic"},
	} {
		if _, ok := PostGates(f, p); ok {
			t.Fatalf("%+v passed", f)
		}
	}
}

func TestCheckClock(t *testing.T) {
	p := DefaultPolicy()
	o := OrderClock{State: Building, LeaseExpiresAt: t0, StartedAt: t0.Add(-time.Hour), EstHours: 2}
	if CheckClock(o, p, t0).Action != ActRequeue {
		t.Fatal("expired lease must requeue")
	}
	o.Handoffs = 2
	if CheckClock(o, p, t0).Action != ActAndon {
		t.Fatal("third lost lease must pull the andon")
	}
	o = OrderClock{State: Building, LeaseExpiresAt: t0.Add(time.Hour), StartedAt: t0.Add(-7 * time.Hour), EstHours: 2}
	if CheckClock(o, p, t0).Action != ActRequeue {
		t.Fatal("stuck build must requeue")
	}
	o = OrderClock{State: Shipped, ShippedAt: t0.Add(-13 * time.Hour)}
	if CheckClock(o, p, t0).Action != ActRecord {
		t.Fatal("soak must record")
	}
	o = OrderClock{State: AwaitingHuman, EnteredAt: t0.Add(-5 * time.Hour)}
	if CheckClock(o, p, t0).Action != ActEscalate {
		t.Fatal("human wait must escalate")
	}
}

func TestBreaker(t *testing.T) {
	p := DefaultPolicy()
	ks := []OutcomeKind{OutClean, OutRework, OutAbandoned, OutClean, OutRework, OutAndon}
	if trip, n := Breaker(ks, p); !trip || n != 4 {
		t.Fatalf("trip=%v n=%d", trip, n)
	}
	if trip, _ := Breaker(ks[:5], p); trip {
		t.Fatal("tripped too early")
	}
}

func TestPolicyPatch(t *testing.T) {
	p := DefaultPolicy()
	q, err := p.ApplyPatch(map[string]any{"max_darkness": float64(2), "two_key": false})
	if err != nil || q.MaxDarkness != 2 || q.TwoKey {
		t.Fatalf("%v %+v", err, q)
	}
	for _, bad := range []map[string]any{{"max_darkness": float64(9)}, {"nope": 1.0}, {"max_rework": 1.5}, {"two_key": "yes"}} {
		if _, err := p.ApplyPatch(bad); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
	if err := DefaultPolicy().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestMetrics(t *testing.T) {
	p := DefaultPolicy()
	ships := []Shipment{
		{Order: 1, CreatedAt: t0.Add(-5 * time.Hour), ShippedAt: t0.Add(-time.Hour), Darkness: 4, Submissions: 1},
		{Order: 2, CreatedAt: t0.Add(-6 * time.Hour), ShippedAt: t0.Add(-2 * time.Hour), Darkness: 0, Submissions: 2, HumanChanges: 1},
		{Order: 3, CreatedAt: t0.Add(-50 * time.Hour), ShippedAt: t0.Add(-48 * time.Hour), Darkness: 4, Submissions: 1},
	}
	m := Compute(ships, 1, 24*time.Hour, time.Hour, p, t0)
	if m.Shipped != 2 || m.FPY != 0.5 || m.DarknessIndex != 0.5 {
		t.Fatalf("%+v", m)
	}
	// order 2: 20 floodlit + 10 change request = 30; baseline 40.
	if m.HumanMinutes != 30 || m.SavedMinutes != 10 {
		t.Fatalf("minutes %v saved %v", m.HumanMinutes, m.SavedMinutes)
	}
	total := 0
	for _, b := range m.Series {
		total += b.Shipped
	}
	if total != 2 || len(m.CycleHistogram) == 0 {
		t.Fatal("series")
	}
}

func FuzzPreGatesNeverPanic(f *testing.F) {
	f.Add("api/a.go", "AKIAIOSFODNN7EXAMPLE", 10, 3, 3)
	f.Fuzz(func(t *testing.T, path, text string, lines, run, passed int) {
		o := PreGates(SubmissionFacts{TouchedPaths: []string{path}, ZonePaths: map[string][]string{"api": {"api/"}},
			LinesAdded: lines, TestsRun: run, TestsPassed: passed, EvidenceHash: "abcdefabcdefabcdef", SHA: "abcdef1", Text: text}, DefaultPolicy())
		if o.StopLine && o.Pass {
			t.Fatal("stop-line submission passed")
		}
	})
}
