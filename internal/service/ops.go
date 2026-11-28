package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/attest"
	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
)

// NewOrder is an intake request.
type NewOrder struct {
	Title     string   `json:"title"`
	Spec      string   `json:"spec"`
	Kind      string   `json:"kind"`
	Priority  int      `json:"priority"`
	Paths     []string `json:"paths"`
	EstHours  float64  `json:"est_hours"`
	DueAt     string   `json:"due_at"`
	Source    string   `json:"source"`
	SourceURL string   `json:"source_url"`
	By        string   `json:"by"`
}

func actor(by, def string) string {
	by = strings.TrimSpace(by)
	if by == "" {
		return def
	}
	if len(by) > 64 {
		by = by[:64]
	}
	return by
}

func (s *Service) load(tx *ledger.Tx, id int) (ledger.Order, error) {
	o, err := tx.Order(id)
	if errors.Is(err, ledger.ErrNotFound) {
		return o, refuse("not_found", "WO-%d does not exist", id)
	}
	return o, err
}

// Intake receives a work order. If it arrives with paths and an estimate it
// is planned immediately; otherwise it waits for an architect.
func (s *Service) Intake(in NewOrder) (*Result, error) {
	r := newResult("intake")
	now := s.now()
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len(in.Title) > 200 {
		return nil, refuse("bad_input", "title is required and must be at most 200 characters")
	}
	if len(in.Spec) > 20000 {
		return nil, refuse("bad_input", "spec must be at most 20000 characters")
	}
	if in.Kind == "" {
		in.Kind = "feature"
	}
	if !engine.ValidKind(engine.Kind(in.Kind)) {
		return nil, refuse("bad_input", "unknown kind %q", in.Kind)
	}
	if in.Priority < 0 || in.Priority > 3 {
		return nil, refuse("bad_input", "priority must be 0 (urgent) to 3 (low)")
	}
	if in.EstHours < 0 || in.EstHours > 200 {
		return nil, refuse("bad_input", "est_hours must be 0..200")
	}
	var due ledger.Stamp
	if in.DueAt != "" {
		t, err := time.Parse(time.RFC3339, in.DueAt)
		if err != nil {
			return nil, refuse("bad_input", "due_at must be RFC3339")
		}
		due = ledger.At(t)
	}
	err := s.tx(func(tx *ledger.Tx) error {
		o := ledger.Order{Title: in.Title, Spec: in.Spec, Kind: engine.Kind(in.Kind), Priority: in.Priority,
			Source: actor(in.Source, "manual"), SourceURL: in.SourceURL, State: engine.Queued, EstHours: in.EstHours,
			DueAt: due, CreatedAt: ledger.At(now), UpdatedAt: ledger.At(now), EnteredStateAt: ledger.At(now), Sample: s.Sample}
		id, err := tx.InsertOrder(o)
		if err != nil {
			return err
		}
		o, err = tx.Order(id)
		if err != nil {
			return err
		}
		by := actor(in.By, "intake")
		if err := event(tx, now, id, by, "order.received", fmt.Sprintf("WO-%d received: %s", id, o.Title),
			map[string]any{"kind": in.Kind, "priority": in.Priority, "source": o.Source}); err != nil {
			return err
		}
		if len(in.Paths) > 0 && in.EstHours > 0 {
			if err := s.applyPlan(tx, r, &o, by, in.Paths, in.EstHours, engine.Kind(in.Kind), now); err != nil {
				return err
			}
		}
		r.setOrder(o)
		r.say("floor", "WO-%d received: %s", id, o.Title)
		return nil
	})
	return r, err
}

// applyPlan maps the proposed paths to zones and moves the order to PLANNED.
func (s *Service) applyPlan(tx *ledger.Tx, r *Result, o *ledger.Order, by string, paths []string, est float64, kind engine.Kind, now time.Time) error {
	if len(paths) == 0 || len(paths) > 200 {
		return refuse("bad_input", "a plan needs 1..200 paths")
	}
	if est <= 0 || est > 200 {
		return refuse("bad_input", "est_hours must be between 0 and 200")
	}
	if kind != "" && !engine.ValidKind(kind) {
		return refuse("bad_input", "unknown kind %q", kind)
	}
	_, zp, _, _, err := zoneMaps(tx)
	if err != nil {
		return err
	}
	zones, unmatched := engine.MatchZones(paths, zp)
	if len(unmatched) > 0 {
		return &RuleError{Code: "unzoned_paths", Message: fmt.Sprintf("%d path(s) belong to no zone; add a zone or fix the plan", len(unmatched)),
			Violations: []Violation{{"scope", strings.Join(unmatched, ", ")}}}
	}
	if err := move(o, engine.Planned, now); err != nil {
		return err
	}
	norm := make([]string, 0, len(paths))
	for _, p := range paths {
		norm = append(norm, engine.NormPath(p))
	}
	o.Paths, o.Zones, o.EstHours = norm, zones, est
	if kind != "" {
		o.Kind = kind
	}
	o.Planner = by
	clearLease(o)
	if err := tx.SaveOrder(*o); err != nil {
		return err
	}
	return event(tx, now, o.ID, by, "order.planned",
		fmt.Sprintf("WO-%d planned in %s, %.1fh", o.ID, strings.Join(zones, ", "), est),
		map[string]any{"zones": zones, "paths": norm, "est_hours": est})
}

// Plan is an architect's proposal for a queued order it has claimed.
func (s *Service) Plan(agent string, wo int, lease string, paths []string, est float64, kind string) (*Result, error) {
	r := newResult("plan")
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.Queued {
			return refuse("bad_state", "WO-%d is %s; only QUEUED orders are planned", wo, o.State)
		}
		if err := checkLease(o, agent, lease); err != nil {
			return err
		}
		if err := s.applyPlan(tx, r, &o, agent, paths, est, engine.Kind(kind), now); err != nil {
			return err
		}
		_ = tx.Touch(agent, ledger.At(now))
		r.setOrder(o)
		return nil
	})
	return r, err
}

func checkLease(o ledger.Order, agent, lease string) error {
	if o.LeaseHolder != agent {
		return refuse("not_your_lease", "WO-%d is not leased to %s", o.ID, agent)
	}
	if o.LeaseID == "" || o.LeaseID != lease {
		return refuse("stale_lease", "lease for WO-%d is no longer valid; claim again", o.ID)
	}
	return nil
}

// Claim gives an agent its next piece of work for a role. The ledger, not the
// agent, chooses which order: the agent only asks.
func (s *Service) Claim(agent string, role engine.Role) (*Result, error) {
	r := newResult("claim")
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		a, err := tx.Agent(agent)
		if errors.Is(err, ledger.ErrNotFound) {
			return refuse("unknown_agent", "%q is not in the band", agent)
		}
		if err != nil {
			return err
		}
		if !hasRole(a.Roles, role) {
			return refuse("no_role", "%s does not play %s", agent, role)
		}
		if h, why, err := s.halted(tx); err != nil {
			return err
		} else if h {
			return refuse("halted", "the factory is halted: %s", why)
		}
		if !a.BenchedUntil.IsZero() && now.Before(a.BenchedUntil.Time) {
			return refuse("benched", "%s is benched until %s: %s", agent, a.BenchedUntil.Format(time.RFC3339), a.BenchedReason)
		}
		_ = tx.Touch(agent, ledger.At(now))
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		o, ok, err := s.offered(tx, agent, role)
		if err != nil {
			return err
		}
		if !ok && role != engine.RoleArchitect {
			if err := s.dispatchAll(tx, r, now); err != nil {
				return err
			}
			o, ok, err = s.offered(tx, agent, role)
			if err != nil {
				return err
			}
		}
		if !ok {
			r.Data = map[string]any{"lease_id": "", "reason": "nothing for " + agent + " right now"}
			return nil
		}
		o.LeaseHolder = agent
		o.LeaseID = leaseID(o, agent, now)
		o.LeaseExpiresAt = ledger.At(now.Add(minutes(p.LeaseMinutes)))
		o.UpdatedAt = ledger.At(now)
		if role == engine.RoleBuilder && o.State == engine.Dispatched {
			if err := move(&o, engine.Building, now); err != nil {
				return err
			}
			o.StartedAt = ledger.At(now)
		}
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		if err := event(tx, now, o.ID, agent, "order.claimed", fmt.Sprintf("%s took WO-%d as %s", a.Name, o.ID, role),
			map[string]any{"role": role, "lease_expires_at": o.LeaseExpiresAt.Format(time.RFC3339)}); err != nil {
			return err
		}
		r.setOrder(o)
		r.Data = map[string]any{"lease_id": o.LeaseID, "lease_expires_at": o.LeaseExpiresAt, "spec": o.Spec, "paths": o.Paths, "zones": o.Zones}
		r.AgentTasks = append(r.AgentTasks, taskFor(role, o))
		return nil
	})
	return r, err
}

func taskFor(role engine.Role, o ledger.Order) string {
	switch role {
	case engine.RoleArchitect:
		return fmt.Sprintf("Plan WO-%d: list the paths the change will touch and estimate hours, then run `band plan %d`.", o.ID, o.ID)
	case engine.RoleInspector:
		return fmt.Sprintf("Inspect WO-%d: run hidden holdout scenarios against commit the builder submitted, then `band inspect %d`.", o.ID, o.ID)
	}
	return fmt.Sprintf("Build WO-%d in %s; heartbeat while working; submit evidence with `band submit %d`.", o.ID, strings.Join(o.Zones, ", "), o.ID)
}

func hasRole(rs []engine.Role, r engine.Role) bool {
	for _, x := range rs {
		if x == r {
			return true
		}
	}
	return false
}

// offered finds work already assigned to the agent for a role.
func (s *Service) offered(tx *ledger.Tx, agent string, role engine.Role) (ledger.Order, bool, error) {
	var states []engine.State
	switch role {
	case engine.RoleArchitect:
		states = []engine.State{engine.Queued}
	case engine.RoleBuilder:
		states = []engine.State{engine.Dispatched, engine.Building}
	case engine.RoleInspector:
		states = []engine.State{engine.Inspecting}
	}
	os, err := tx.Orders(ledger.OrderFilter{States: states, Limit: 2000})
	if err != nil {
		return ledger.Order{}, false, err
	}
	sortOrdersForDispatch(os)
	for _, o := range os {
		if role == engine.RoleArchitect {
			if o.LeaseHolder == "" {
				return o, true, nil
			}
			continue
		}
		if o.LeaseHolder == agent && o.LeaseID == "" {
			return o, true, nil
		}
	}
	return ledger.Order{}, false, nil
}

// Heartbeat extends a lease and tells the agent whether to stop.
func (s *Service) Heartbeat(agent string, wo int, lease string) (*Result, error) {
	r := newResult("heartbeat")
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if err := checkLease(o, agent, lease); err != nil {
			return err
		}
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		h, _, err := s.halted(tx)
		if err != nil {
			return err
		}
		o.LeaseExpiresAt = ledger.At(now.Add(minutes(p.LeaseMinutes)))
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		_ = tx.Touch(agent, ledger.At(now))
		r.Data = map[string]any{"lease_expires_at": o.LeaseExpiresAt, "halt": h}
		return nil
	})
	return r, err
}

// Submission is what a builder hands in.
type Submission struct {
	By           string   `json:"by"`
	At           string   `json:"at"`
	LeaseID      string   `json:"lease_id"`
	SHA          string   `json:"sha"`
	Branch       string   `json:"branch"`
	PRURL        string   `json:"pr_url"`
	TouchedPaths []string `json:"touched_paths"`
	LinesAdded   int      `json:"lines_added"`
	LinesRemoved int      `json:"lines_removed"`
	TestsRun     int      `json:"tests_run"`
	TestsPassed  int      `json:"tests_passed"`
	EvidenceHash string   `json:"evidence_hash"`
	Summary      string   `json:"summary"`
	DiffExcerpt  string   `json:"diff_excerpt,omitempty"`
	OutOfPlan    int      `json:"out_of_plan"`
}

// Submit runs the pre-inspection gates on a builder's work.
func (s *Service) Submit(agent string, wo int, sub Submission) (*Result, error) {
	r := newResult("submit")
	now := s.now()
	if len(sub.Summary) > 4000 || len(sub.DiffExcerpt) > 200000 || len(sub.TouchedPaths) > 500 {
		return nil, refuse("bad_input", "submission too large: summary ≤4000, diff_excerpt ≤200000, ≤500 paths")
	}
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State == engine.Inspecting && o.Builder == agent && len(o.Submission) > 0 {
			var last Submission
			if jsonUnmarshal(o.Submission, &last) == nil && last.LeaseID == sub.LeaseID && last.SHA == sub.SHA {
				r.setOrder(o)
				r.Data = map[string]any{"duplicate": true}
				return nil
			}
		}
		if o.State != engine.Building {
			return refuse("bad_state", "WO-%d is %s; only BUILDING orders take a submission", wo, o.State)
		}
		if err := checkLease(o, agent, sub.LeaseID); err != nil {
			return err
		}
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		_, zp, _, _, err := zoneMaps(tx)
		if err != nil {
			return err
		}
		pg := engine.PreGates(engine.SubmissionFacts{TouchedPaths: sub.TouchedPaths, PlannedPaths: o.Paths, ZonePaths: zp,
			LinesAdded: sub.LinesAdded, LinesRemoved: sub.LinesRemoved, TestsRun: sub.TestsRun, TestsPassed: sub.TestsPassed,
			EvidenceHash: sub.EvidenceHash, SHA: sub.SHA, Text: sub.Summary + "\n" + sub.DiffExcerpt + "\n" + sub.Branch}, p)
		sub.By, sub.At, sub.OutOfPlan = agent, now.Format(time.RFC3339), pg.OutOfPlan
		if sub.TouchedPaths == nil {
			sub.TouchedPaths = []string{}
		}
		sub.DiffExcerpt = "" // never store diff text (it may hold the secret we just caught)
		o.Submissions++
		o.Submission = mustJSON(sub)
		o.Gates = mustJSON(pg.Gates)
		o.Builder = agent
		o.PastBuilders = addUnique(o.PastBuilders, agent)
		_ = tx.Touch(agent, ledger.At(now))
		a, _ := tx.Agent(agent)
		switch {
		case pg.StopLine:
			if err := s.stopLine(tx, r, &o, "ledger", "secret found in a submission", now); err != nil {
				return err
			}
			if err := s.demoteForAndon(tx, r, agent, o, "secret in submission", now); err != nil {
				return err
			}
		case !pg.Pass:
			if err := s.rework(tx, r, &o, "gates failed: "+failedGates(pg.Gates), now); err != nil {
				return err
			}
		default:
			if len(pg.Zones) > 0 {
				o.Zones = pg.Zones // the ledger decides zones from the real touched paths
			}
			if err := move(&o, engine.Inspecting, now); err != nil {
				return err
			}
			clearLease(&o)
			o.Inspector = ""
			if err := tx.SaveOrder(o); err != nil {
				return err
			}
			if err := event(tx, now, o.ID, agent, "order.submitted",
				fmt.Sprintf("%s submitted WO-%d: %d/%d tests, %d lines; gates passed", a.Name, o.ID, sub.TestsPassed, sub.TestsRun, sub.LinesAdded+sub.LinesRemoved),
				map[string]any{"sha": sub.SHA, "gates": pg.Gates}); err != nil {
				return err
			}
			if err := s.dispatchInspector(tx, r, &o, now); err != nil {
				return err
			}
		}
		r.setOrder(o)
		r.Data = map[string]any{"gates": pg.Gates}
		return nil
	})
	return r, err
}

func failedGates(gs []engine.GateResult) string {
	var out []string
	for _, g := range gs {
		if !g.Pass {
			out = append(out, g.Gate+" ("+g.Detail+")")
		}
	}
	return strings.Join(out, "; ")
}

// rework sends a failed order back, to fresh eyes, or to the andon.
func (s *Service) rework(tx *ledger.Tx, r *Result, o *ledger.Order, why string, now time.Time) error {
	p, err := s.policy(tx)
	if err != nil {
		return err
	}
	o.Rework++
	builder := o.Builder
	if err := s.addOutcome(tx, r, builder, o.ID, engine.OutRework, now); err != nil {
		return err
	}
	next, note := engine.AfterInspectionFail(o.Rework, p)
	if next == engine.Andon {
		if err := s.stopLine(tx, r, o, "ledger", note, now); err != nil {
			return err
		}
		return s.demoteForAndon(tx, r, builder, *o, note, now)
	}
	if engine.NeedsFreshEyes(o.Rework, p) {
		if err := move(o, engine.Planned, now); err != nil {
			return err
		}
		clearLease(o)
		o.Builder = ""
		if err := tx.SaveOrder(*o); err != nil {
			return err
		}
		return event(tx, now, o.ID, "ledger", "order.rework", fmt.Sprintf("WO-%d back to planning for fresh eyes (%s): %s", o.ID, note, why),
			map[string]any{"rework": o.Rework, "fresh_eyes": true, "why": why})
	}
	if err := move(o, engine.Building, now); err != nil {
		return err
	}
	o.LeaseHolder, o.LeaseID = builder, ""
	o.LeaseExpiresAt = ledger.At(now.Add(minutes(p.OfferMinutes)))
	o.StartedAt = ledger.At(now)
	if err := tx.SaveOrder(*o); err != nil {
		return err
	}
	r.say("agent:"+builder, "WO-%d needs rework (%s): %s", o.ID, note, why)
	return event(tx, now, o.ID, "ledger", "order.rework", fmt.Sprintf("WO-%d back to %s (%s): %s", o.ID, builder, note, why),
		map[string]any{"rework": o.Rework, "why": why})
}

// stopLine pulls the andon on one order.
func (s *Service) stopLine(tx *ledger.Tx, r *Result, o *ledger.Order, by, reason string, now time.Time) error {
	from := o.State
	if err := move(o, engine.Andon, now); err != nil {
		return err
	}
	o.HaltedFrom = from
	o.Station = string(engine.StationOf(o.State, o.HaltedFrom))
	o.AndonReason = reason
	clearLease(o)
	if err := tx.SaveOrder(*o); err != nil {
		return err
	}
	r.say("andon", "Andon on WO-%d (%s): %s. A human needs to look.", o.ID, from, reason)
	return event(tx, now, o.ID, by, "order.andon", fmt.Sprintf("Andon pulled on WO-%d: %s", o.ID, reason),
		map[string]any{"from": from, "reason": reason})
}

func (s *Service) demoteForAndon(tx *ledger.Tx, r *Result, agent string, o ledger.Order, reason string, now time.Time) error {
	if agent == "" {
		return nil
	}
	b, err := s.band(tx, now)
	if err != nil {
		return err
	}
	t := b.trust[agent]
	if t == nil {
		t = map[string]engine.Trust{}
	}
	ch := engine.OnAndon(t, o.Zones, reason)
	if err := s.saveTrustChanges(tx, agent, t, ch, o.ID, now); err != nil {
		return err
	}
	return s.addOutcome(tx, r, agent, o.ID, engine.OutAndon, now)
}

func (s *Service) saveTrustChanges(tx *ledger.Tx, agent string, t map[string]engine.Trust, ch []engine.TrustChange, wo int, now time.Time) error {
	if err := tx.SaveTrust(agent, t); err != nil {
		return err
	}
	for _, c := range ch {
		if err := event(tx, now, wo, "ledger", "trust.changed",
			fmt.Sprintf("%s in %s: %s → %s (%s)", agent, c.Zone, engine.TrustNames[c.From], engine.TrustNames[c.To], c.Reason),
			map[string]any{"agent": agent, "zone": c.Zone, "from": c.From, "to": c.To, "reason": c.Reason}); err != nil {
			return err
		}
	}
	if len(ch) > 0 {
		return s.refreshLights(tx, now, "ledger")
	}
	return nil
}

// InspectionIn is what an inspector hands in.
type InspectionIn struct {
	By              string   `json:"by"`
	At              string   `json:"at"`
	LeaseID         string   `json:"lease_id"`
	Verdict         string   `json:"verdict"`
	ScenariosRun    int      `json:"scenarios_run"`
	ScenariosPassed int      `json:"scenarios_passed"`
	Satisfaction    float64  `json:"satisfaction"`
	Findings        []string `json:"findings"`
}

// Inspect runs the post-inspection gates and decides the order's darkness.
func (s *Service) Inspect(agent string, wo int, in InspectionIn) (*Result, error) {
	r := newResult("inspect")
	now := s.now()
	if in.Verdict != "pass" && in.Verdict != "fail" {
		return nil, refuse("bad_input", "verdict must be pass or fail")
	}
	if len(in.Findings) > 50 {
		in.Findings = in.Findings[:50]
	}
	if in.Findings == nil {
		in.Findings = []string{} // the contract says an array, never null
	}
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.Inspecting {
			return refuse("bad_state", "WO-%d is %s; only INSPECTING orders take an inspection", wo, o.State)
		}
		if err := checkLease(o, agent, in.LeaseID); err != nil {
			return err
		}
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		b, err := s.band(tx, now)
		if err != nil {
			return err
		}
		gates, ok := engine.PostGates(engine.InspectionFacts{Verdict: in.Verdict, ScenariosRun: in.ScenariosRun,
			ScenariosPassed: in.ScenariosPassed, InspectorVendor: b.vendor(agent), BuilderVendor: b.vendor(o.Builder)}, p)
		in.By, in.At = agent, now.Format(time.RFC3339)
		in.Satisfaction = engine.Satisfaction(in.ScenariosRun, in.ScenariosPassed)
		o.Inspection = mustJSON(in)
		var pre []engine.GateResult
		_ = jsonUnmarshal(o.Gates, &pre)
		all := append(pre, gates...)
		o.Gates = mustJSON(all)
		o.Inspector = agent
		_ = tx.Touch(agent, ledger.At(now))
		if err := s.addOutcome(tx, r, agent, o.ID, engine.OutInspected, now); err != nil {
			return err
		}
		if !ok {
			if err := event(tx, now, o.ID, agent, "order.inspected", fmt.Sprintf("%s failed WO-%d: %s", agent, o.ID, failedGates(gates)),
				map[string]any{"verdict": in.Verdict, "satisfaction": in.Satisfaction}); err != nil {
				return err
			}
			clearLease(&o)
			if err := s.rework(tx, r, &o, failedGates(gates), now); err != nil {
				return err
			}
			r.setOrder(o)
			return nil
		}
		if err := event(tx, now, o.ID, agent, "order.inspected",
			fmt.Sprintf("%s passed WO-%d: %d/%d hidden scenarios", agent, o.ID, in.ScenariosPassed, in.ScenariosRun),
			map[string]any{"verdict": in.Verdict, "satisfaction": in.Satisfaction}); err != nil {
			return err
		}
		ex, err := s.oversight(tx, o, b, p)
		if err != nil {
			return err
		}
		o.Oversight = mustJSON(ex)
		o.Darkness, o.Audit = ex.Darkness, ex.Audit
		clearLease(&o)
		if ex.RequiresHuman {
			if err := move(&o, engine.AwaitingHuman, now); err != nil {
				return err
			}
			if err := tx.SaveOrder(o); err != nil {
				return err
			}
			r.say("human", "WO-%d needs you (%s): %s", o.ID, engine.DarknessNames[ex.Darkness], o.Title)
			if err := event(tx, now, o.ID, "ledger", "order.awaiting_human",
				fmt.Sprintf("WO-%d waits for a human: %s", o.ID, ex.Formula), ex); err != nil {
				return err
			}
		} else if err := s.clear(tx, r, &o, "ledger", now); err != nil {
			return err
		}
		r.setOrder(o)
		r.Data = map[string]any{"gates": gates, "oversight": ex}
		return nil
	})
	return r, err
}

// oversight gathers facts and asks the engine how dark this change may ship.
func (s *Service) oversight(tx *ledger.Tx, o ledger.Order, b *band, p engine.Policy) (engine.Explain, error) {
	zs, _, _, _, err := zoneMaps(tx)
	if err != nil {
		return engine.Explain{}, err
	}
	byID := map[string]ledger.Zone{}
	for _, z := range zs {
		byID[z.ID] = z
	}
	var facts []engine.ZoneFacts
	for _, id := range o.Zones {
		z, ok := byID[id]
		if !ok {
			continue
		}
		facts = append(facts, engine.ZoneFacts{ID: id, Ceiling: z.Ceiling, Risk: z.Risk, Trust: b.trust[o.Builder][id].Level})
	}
	var sub Submission
	_ = jsonUnmarshal(o.Submission, &sub)
	return engine.Oversight(facts, engine.ChangeFacts{Order: o.ID, Kind: o.Kind, LinesChanged: sub.LinesAdded + sub.LinesRemoved,
		OutOfPlan: sub.OutOfPlan, Rework: o.Rework}, p), nil
}

// clear marks an order cleared and issues its attestation.
func (s *Service) clear(tx *ledger.Tx, r *Result, o *ledger.Order, by string, now time.Time) error {
	if err := move(o, engine.Cleared, now); err != nil {
		return err
	}
	o.ClearedBy = by
	key, err := s.attestKey(tx)
	if err != nil {
		return err
	}
	var sub Submission
	_ = jsonUnmarshal(o.Submission, &sub)
	var gates []engine.GateResult
	_ = jsonUnmarshal(o.Gates, &gates)
	var passed []string
	for _, g := range gates {
		if g.Pass {
			passed = append(passed, g.Gate)
		}
	}
	name, _ := tx.Meta("factory.name")
	tok, err := attest.Sign(key, attest.Payload{Factory: name, WO: o.ID, SHA: sub.SHA, Darkness: o.Darkness,
		Gates: passed, ClearedBy: by, ClearedAt: now.Format(time.RFC3339)})
	if err != nil {
		return err
	}
	o.Attestation = tok
	if err := tx.SaveOrder(*o); err != nil {
		return err
	}
	how := "lights-out"
	if by != "ledger" {
		how = "approved by " + by
	}
	r.say("floor", "WO-%d cleared (%s, %s). Attest with: %s%s", o.ID, engine.DarknessNames[max(o.Darkness, 0)], how, attest.Prefix, tok)
	return event(tx, now, o.ID, by, "order.cleared",
		fmt.Sprintf("WO-%d cleared at %s (%s)", o.ID, engine.DarknessNames[max(o.Darkness, 0)], how),
		map[string]any{"darkness": o.Darkness, "sha": sub.SHA, "audit": o.Audit})
}

// Approve is a human clearing a change that waits in the light.
func (s *Service) Approve(wo int, by string) (*Result, error) {
	r := newResult("approve")
	now := s.now()
	by = actor(by, "operator")
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.AwaitingHuman {
			return refuse("bad_state", "WO-%d is %s; only AWAITING_HUMAN can be approved", wo, o.State)
		}
		if err := s.clear(tx, r, &o, by, now); err != nil {
			return err
		}
		r.setOrder(o)
		return nil
	})
	return r, err
}

// RequestChanges is a human sending a change back to its builder.
func (s *Service) RequestChanges(wo int, by, note string) (*Result, error) {
	r := newResult("changes")
	now := s.now()
	by = actor(by, "operator")
	if strings.TrimSpace(note) == "" {
		return nil, refuse("bad_input", "say what needs to change")
	}
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.AwaitingHuman {
			return refuse("bad_state", "WO-%d is %s; only AWAITING_HUMAN can take a change request", wo, o.State)
		}
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		o.HumanChanges++
		if err := move(&o, engine.Building, now); err != nil {
			return err
		}
		o.LeaseHolder, o.LeaseID = o.Builder, ""
		o.LeaseExpiresAt = ledger.At(now.Add(minutes(p.OfferMinutes)))
		o.StartedAt = ledger.At(now)
		o.Darkness = -1
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		if err := s.addOutcome(tx, r, o.Builder, o.ID, engine.OutRework, now); err != nil {
			return err
		}
		r.say("agent:"+o.Builder, "%s asked for changes on WO-%d: %s", by, o.ID, note)
		r.setOrder(o)
		return event(tx, now, o.ID, by, "order.changes_requested", fmt.Sprintf("%s asked for changes on WO-%d: %s", by, o.ID, clip(note, 200)),
			map[string]any{"note": clip(note, 2000)})
	})
	return r, err
}

// PullAndon is a human stopping one order.
func (s *Service) PullAndon(wo int, by, reason string) (*Result, error) {
	r := newResult("andon")
	now := s.now()
	by = actor(by, "operator")
	if strings.TrimSpace(reason) == "" {
		reason = "stopped by " + by
	}
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if !o.State.Open() || o.State == engine.Andon {
			return refuse("bad_state", "WO-%d is %s; the andon only stops open work", wo, o.State)
		}
		if err := s.stopLine(tx, r, &o, by, clip(reason, 300), now); err != nil {
			return err
		}
		r.setOrder(o)
		return nil
	})
	return r, err
}

// Resume returns a stopped order to planning with a fresh rework budget.
func (s *Service) Resume(wo int, by string) (*Result, error) {
	r := newResult("resume")
	now := s.now()
	by = actor(by, "operator")
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.Andon {
			return refuse("bad_state", "WO-%d is %s; only ANDON orders can be resumed", wo, o.State)
		}
		target := engine.Planned
		if len(o.Zones) == 0 {
			target = engine.Queued
		}
		if err := move(&o, target, now); err != nil {
			return err
		}
		o.HaltedFrom, o.AndonReason, o.Builder, o.Inspector = "", "", "", ""
		o.Rework, o.Handoffs, o.Darkness = 0, 0, -1
		clearLease(&o)
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		r.setOrder(o)
		return event(tx, now, o.ID, by, "order.resumed", fmt.Sprintf("%s resumed WO-%d", by, o.ID), nil)
	})
	return r, err
}

// Cancel withdraws an order.
func (s *Service) Cancel(wo int, by, reason string) (*Result, error) {
	r := newResult("cancel")
	now := s.now()
	by = actor(by, "operator")
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if err := move(&o, engine.Cancelled, now); err != nil {
			return err
		}
		clearLease(&o)
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		r.setOrder(o)
		return event(tx, now, o.ID, by, "order.cancelled", fmt.Sprintf("%s cancelled WO-%d %s", by, o.ID, clip(reason, 200)), nil)
	})
	return r, err
}

// Ship records that the cleared commit was merged. The sha must be the one
// the attestation covers.
func (s *Service) Ship(agent string, wo int, sha, prURL string) (*Result, error) {
	r := newResult("ship")
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.Cleared {
			return refuse("bad_state", "WO-%d is %s; only CLEARED orders ship", wo, o.State)
		}
		var sub Submission
		_ = jsonUnmarshal(o.Submission, &sub)
		if sha != "" && !strings.EqualFold(sha, sub.SHA) {
			return refuse("sha_mismatch", "the attestation for WO-%d covers %s, not %s", wo, sub.SHA, sha)
		}
		if err := move(&o, engine.Shipped, now); err != nil {
			return err
		}
		o.ShippedAt = ledger.At(now)
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		r.setOrder(o)
		return event(tx, now, o.ID, actor(agent, "integrator"), "order.shipped",
			fmt.Sprintf("WO-%d shipped at %s; soak starts", o.ID, engine.DarknessNames[max(o.Darkness, 0)]),
			map[string]any{"sha": sub.SHA, "pr_url": prURL, "darkness": o.Darkness})
	})
	return r, err
}

// ReportRegression marks a shipped change as escaped, demotes its builder,
// charges its inspector with an escape and opens a fix-forward order.
func (s *Service) ReportRegression(wo int, by, note string) (*Result, error) {
	r := newResult("regression")
	now := s.now()
	by = actor(by, "operator")
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, wo)
		if err != nil {
			return err
		}
		if o.State != engine.Shipped && o.State != engine.Recorded {
			return refuse("bad_state", "WO-%d is %s; only shipped changes can regress", wo, o.State)
		}
		if err := move(&o, engine.Regressed, now); err != nil {
			return err
		}
		if err := tx.SaveOrder(o); err != nil {
			return err
		}
		if err := event(tx, now, o.ID, by, "order.regressed", fmt.Sprintf("WO-%d regressed after shipping: %s", o.ID, clip(note, 200)),
			map[string]any{"note": clip(note, 2000)}); err != nil {
			return err
		}
		b, err := s.band(tx, now)
		if err != nil {
			return err
		}
		t := b.trust[o.Builder]
		if t == nil {
			t = map[string]engine.Trust{}
		}
		if err := s.saveTrustChanges(tx, o.Builder, t, engine.OnRegression(t, o.Zones), o.ID, now); err != nil {
			return err
		}
		if err := s.addOutcome(tx, r, o.Builder, o.ID, engine.OutRegression, now); err != nil {
			return err
		}
		if err := s.addOutcome(tx, r, o.Inspector, o.ID, engine.OutEscape, now); err != nil {
			return err
		}
		fix := ledger.Order{Title: clip("Fix forward: "+o.Title, 200), Spec: fmt.Sprintf("Regression from WO-%d: %s", o.ID, note),
			Kind: "bugfix", Priority: 0, Source: fmt.Sprintf("WO-%d", o.ID), State: engine.Queued,
			CreatedAt: ledger.At(now), UpdatedAt: ledger.At(now), EnteredStateAt: ledger.At(now), Sample: o.Sample}
		id, err := tx.InsertOrder(fix)
		if err != nil {
			return err
		}
		fix, _ = tx.Order(id)
		if err := event(tx, now, id, "ledger", "order.received", fmt.Sprintf("WO-%d received: %s", id, fix.Title), map[string]any{"fix_for": o.ID}); err != nil {
			return err
		}
		if len(o.Paths) > 0 {
			if err := s.applyPlan(tx, r, &fix, "ledger", o.Paths, max(o.EstHours/2, 0.5), "bugfix", now); err != nil {
				return err
			}
		}
		r.say("andon", "WO-%d regressed. %s loses trust in %s; WO-%d opened to fix forward.", o.ID, o.Builder, strings.Join(o.Zones, ", "), id)
		r.setOrder(o)
		r.Data = map[string]any{"fix_forward": id}
		return nil
	})
	return r, err
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}
