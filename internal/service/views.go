package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/attest"
	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
)

// Clock is the factory clock as the UI sees it.
type Clock struct {
	Now     ledger.Stamp `json:"now"`
	Mode    string       `json:"mode"`
	Speed   float64      `json:"speed"`
	Running bool         `json:"running"`
}

// FactoryStatus is the pulse of the floor.
type FactoryStatus struct {
	Name          string         `json:"name"`
	Mode          string         `json:"mode"`
	Halted        bool           `json:"halted"`
	HaltReason    string         `json:"halt_reason"`
	MaxDarkness   int            `json:"max_darkness"`
	Clock         Clock          `json:"clock"`
	LastEventID   int64          `json:"last_event_id"`
	Counts        map[string]int `json:"counts"`
	NeedsHuman    int            `json:"needs_human"`
	Andons        int            `json:"andons"`
	DarknessIndex float64        `json:"darkness_index"`
	ChainOK       bool           `json:"chain_ok"`
}

// ClockInfo is supplied by whoever drives time (the simulator or real time).
var ClockInfo = func() (speed float64, running bool) { return 1, true }

// Status reads the factory status.
func (s *Service) Status() (FactoryStatus, error) {
	var st FactoryStatus
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error { var err error; st, err = s.status(tx, now); return err })
	return st, err
}

func (s *Service) status(tx *ledger.Tx, now time.Time) (FactoryStatus, error) {
	st := FactoryStatus{Mode: s.Mode, Counts: map[string]int{}, ChainOK: true}
	var err error
	if st.Name, err = tx.Meta("factory.name"); err != nil {
		return st, err
	}
	if st.Halted, st.HaltReason, err = s.halted(tx); err != nil {
		return st, err
	}
	p, err := s.policy(tx)
	if err != nil {
		return st, err
	}
	st.MaxDarkness = p.MaxDarkness
	speed, running := ClockInfo()
	st.Clock = Clock{Now: ledger.At(now), Mode: s.Mode, Speed: speed, Running: running}
	if st.LastEventID, err = tx.LastEventID(); err != nil {
		return st, err
	}
	c, err := tx.CountByState()
	if err != nil {
		return st, err
	}
	for k, v := range c {
		st.Counts[string(k)] = v
	}
	st.Andons = c[engine.Andon]
	st.NeedsHuman = c[engine.AwaitingHuman] + c[engine.Andon]
	ships, err := tx.ShippedSince(ledger.At(now.Add(-24 * time.Hour)))
	if err != nil {
		return st, err
	}
	dark := 0
	for _, o := range ships {
		if o.Darkness >= 3 {
			dark++
		}
	}
	if len(ships) > 0 {
		st.DarknessIndex = float64(int(float64(dark)/float64(len(ships))*100+0.5)) / 100
	}
	if v, _ := tx.Meta("chain.broken"); v == "1" {
		st.ChainOK = false
	}
	return st, nil
}

// TrustCell is one agent×zone cell.
type TrustCell struct {
	Level       int `json:"level"`
	Streak      int `json:"streak"`
	Needed      int `json:"needed"`
	Deliveries  int `json:"deliveries"`
	Clean       int `json:"clean"`
	Regressions int `json:"regressions"`
}

// AgentView is an agent with its numbers.
type AgentView struct {
	ledger.Agent
	Status      string               `json:"status"`
	WIP         int                  `json:"wip"`
	Current     []int                `json:"current"`
	Deliveries  int                  `json:"deliveries"`
	Clean       int                  `json:"clean"`
	FPY         float64              `json:"fpy"`
	Regressions int                  `json:"regressions"`
	Trust       map[string]TrustCell `json:"trust"`
	Recent      []ledger.Outcome     `json:"recent"`
	Events      []ledger.Event       `json:"events,omitempty"`
}

func (s *Service) agents(tx *ledger.Tx, now time.Time) ([]AgentView, error) {
	as, err := tx.Agents()
	if err != nil {
		return nil, err
	}
	tm, err := tx.TrustMap()
	if err != nil {
		return nil, err
	}
	zs, err := tx.Zones()
	if err != nil {
		return nil, err
	}
	p, err := s.policy(tx)
	if err != nil {
		return nil, err
	}
	open, err := tx.Orders(ledger.OrderFilter{OpenOnly: true, Limit: 2000})
	if err != nil {
		return nil, err
	}
	stats, err := tx.BuilderStats()
	if err != nil {
		return nil, err
	}
	out := []AgentView{}
	for _, a := range as {
		v := AgentView{Agent: a, Status: "active", Current: []int{}, Trust: map[string]TrustCell{}}
		if !a.BenchedUntil.IsZero() && now.Before(a.BenchedUntil.Time) {
			v.Status = "benched"
		} else {
			v.BenchedUntil, v.BenchedReason = ledger.Stamp{}, ""
		}
		for _, o := range open {
			if o.LeaseHolder == a.ID {
				v.WIP++
				v.Current = append(v.Current, o.ID)
			}
		}
		for _, z := range zs {
			t := tm[a.ID][z.ID]
			v.Trust[z.ID] = TrustCell{t.Level, t.Streak, engine.Needed(t.Level, p), t.Deliveries, t.Clean, t.Regressions}
			v.Deliveries += t.Deliveries
			v.Clean += t.Clean
			v.Regressions += t.Regressions
		}
		if st := stats[a.ID]; st[0] > 0 {
			v.FPY = float64(int(float64(st[1])/float64(st[0])*100+0.5)) / 100
		}
		if v.Recent, err = tx.RecentOutcomes(a.ID, 12); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Agents lists the band.
func (s *Service) Agents() ([]AgentView, error) {
	var out []AgentView
	err := s.tx(func(tx *ledger.Tx) error { var err error; out, err = s.agents(tx, s.now()); return err })
	return out, err
}

// Agent returns one agent with its recent events.
func (s *Service) Agent(id string) (*AgentView, error) {
	var out *AgentView
	err := s.tx(func(tx *ledger.Tx) error {
		as, err := s.agents(tx, s.now())
		if err != nil {
			return err
		}
		for i := range as {
			if as[i].ID == id {
				out = &as[i]
				out.Events, err = tx.Events(ledger.EventFilter{Actor: id, Limit: 60, Newest: true})
				return err
			}
		}
		return refuse("not_found", "%q is not in the band", id)
	})
	return out, err
}

// ZoneView is a zone with its light.
type ZoneView struct {
	ledger.Zone
	Achievable  int                `json:"achievable"`
	BestAgent   string             `json:"best_agent"`
	Open        int                `json:"open"`
	Shipped     int                `json:"shipped"`
	ShippedDark int                `json:"shipped_dark"`
	History     []ledger.ZoneLight `json:"history"`
}

func (s *Service) zones(tx *ledger.Tx, now time.Time) ([]ZoneView, error) {
	zs, err := tx.Zones()
	if err != nil {
		return nil, err
	}
	p, err := s.policy(tx)
	if err != nil {
		return nil, err
	}
	b, err := s.band(tx, now)
	if err != nil {
		return nil, err
	}
	all, err := tx.Orders(ledger.OrderFilter{Limit: 2000})
	if err != nil {
		return nil, err
	}
	out := []ZoneView{}
	for _, z := range zs {
		v := ZoneView{Zone: z}
		v.Achievable, v.BestAgent = achievable(z, p, b)
		for _, o := range all {
			if !containsStr(o.Zones, z.ID) {
				continue
			}
			if o.State.Open() {
				v.Open++
			} else if !o.ShippedAt.IsZero() {
				v.Shipped++
				if o.Darkness >= 3 {
					v.ShippedDark++
				}
			}
		}
		if v.History, err = tx.ZoneHistory(z.ID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Zones lists zones.
func (s *Service) Zones() ([]ZoneView, error) {
	var out []ZoneView
	err := s.tx(func(tx *ledger.Tx) error { var err error; out, err = s.zones(tx, s.now()); return err })
	return out, err
}

func containsStr(s []string, x string) bool {
	for _, v := range s {
		if v == x {
			return true
		}
	}
	return false
}

// Metrics computes the window's numbers.
func (s *Service) Metrics(window, bucket time.Duration) (engine.Metrics, error) {
	var m engine.Metrics
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error { var err error; m, err = s.metrics(tx, window, bucket, now); return err })
	return m, err
}

func (s *Service) metrics(tx *ledger.Tx, window, bucket time.Duration, now time.Time) (engine.Metrics, error) {
	p, err := s.policy(tx)
	if err != nil {
		return engine.Metrics{}, err
	}
	since := ledger.At(now.Add(-window))
	os, err := tx.ShippedSince(since)
	if err != nil {
		return engine.Metrics{}, err
	}
	var ships []engine.Shipment
	for _, o := range os {
		ships = append(ships, engine.Shipment{Order: o.ID, CreatedAt: o.CreatedAt.Time, ShippedAt: o.ShippedAt.Time, Darkness: max(o.Darkness, 0),
			Submissions: o.Submissions, HumanChanges: o.HumanChanges, Audited: o.Audit, Regressed: o.State == engine.Regressed})
	}
	andons, err := tx.CountEventsSince("order.andon", since)
	if err != nil {
		return engine.Metrics{}, err
	}
	return engine.Compute(ships, andons, window, bucket, p, now), nil
}

// Snapshot is everything the floor needs at once.
type Snapshot struct {
	Factory FactoryStatus  `json:"factory"`
	Zones   []ZoneView     `json:"zones"`
	Agents  []AgentView    `json:"agents"`
	Orders  []ledger.Order `json:"orders"`
	Tape    []ledger.Event `json:"tape"`
	Metrics engine.Metrics `json:"metrics"`
}

// Snapshot reads a consistent picture inside one transaction.
func (s *Service) Snapshot() (*Snapshot, error) {
	sn := &Snapshot{}
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		var err error
		if sn.Factory, err = s.status(tx, now); err != nil {
			return err
		}
		if sn.Zones, err = s.zones(tx, now); err != nil {
			return err
		}
		if sn.Agents, err = s.agents(tx, now); err != nil {
			return err
		}
		if sn.Orders, err = tx.Orders(ledger.OrderFilter{UpdatedSince: ledger.At(now.Add(-6 * time.Hour)), Limit: 300}); err != nil {
			return err
		}
		if sn.Tape, err = tx.Events(ledger.EventFilter{Limit: 60, Newest: true}); err != nil {
			return err
		}
		sn.Metrics, err = s.metrics(tx, 24*time.Hour, time.Hour, now)
		return err
	})
	return sn, err
}

// Orders lists orders.
func (s *Service) Orders(f ledger.OrderFilter) ([]ledger.Order, error) {
	var out []ledger.Order
	err := s.tx(func(tx *ledger.Tx) error { var err error; out, err = tx.Orders(f); return err })
	return out, err
}

// StationVisit is one stop on the line.
type StationVisit struct {
	Station   string       `json:"station"`
	State     string       `json:"state"`
	EnteredAt ledger.Stamp `json:"entered_at"`
	LeftAt    ledger.Stamp `json:"left_at"`
}

// AttestationView is an attestation with its verification.
type AttestationView struct {
	Token     string `json:"token"`
	WO        int    `json:"wo"`
	SHA       string `json:"sha"`
	Darkness  int    `json:"darkness"`
	ClearedBy string `json:"cleared_by"`
	ClearedAt string `json:"cleared_at"`
	Valid     bool   `json:"valid"`
}

// OrderDetail is an order with every "why".
type OrderDetail struct {
	ledger.Order
	Dispatch          json.RawMessage  `json:"dispatch"`
	InspectorDispatch json.RawMessage  `json:"inspector_dispatch"`
	Gates             json.RawMessage  `json:"gates"`
	Submission        json.RawMessage  `json:"submission"`
	Inspection        json.RawMessage  `json:"inspection"`
	Oversight         json.RawMessage  `json:"oversight"`
	Attestation       *AttestationView `json:"attestation"`
	Timeline          []StationVisit   `json:"timeline"`
	Events            []ledger.Event   `json:"events"`
}

func orNull(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage("null")
	}
	return r
}

// Detail returns one order with its history.
func (s *Service) Detail(id int) (*OrderDetail, error) {
	var d *OrderDetail
	err := s.tx(func(tx *ledger.Tx) error {
		o, err := s.load(tx, id)
		if err != nil {
			return err
		}
		d = &OrderDetail{Order: o, Dispatch: orNull(o.Dispatch), InspectorDispatch: orNull(o.InspectorDispatch),
			Gates: orNull(o.Gates), Submission: orNull(o.Submission), Inspection: orNull(o.Inspection), Oversight: orNull(o.Oversight), Timeline: []StationVisit{}}
		if string(d.Gates) == "null" {
			d.Gates = json.RawMessage("[]")
		}
		if d.Events, err = tx.Events(ledger.EventFilter{WO: id, Limit: 500}); err != nil {
			return err
		}
		if o.Attestation != "" {
			key, err := s.attestKey(tx)
			if err != nil {
				return err
			}
			p, verr := attest.Verify(key, o.Attestation)
			d.Attestation = &AttestationView{Token: o.Attestation, WO: p.WO, SHA: p.SHA, Darkness: p.Darkness, ClearedBy: p.ClearedBy, ClearedAt: p.ClearedAt, Valid: verr == nil}
		}
		d.Timeline = timeline(d.Events)
		return nil
	})
	return d, err
}

var kindState = map[string]engine.State{
	"order.received": engine.Queued, "order.planned": engine.Planned, "order.claimed": "", "order.submitted": engine.Inspecting,
	"order.awaiting_human": engine.AwaitingHuman, "order.cleared": engine.Cleared, "order.shipped": engine.Shipped,
	"order.recorded": engine.Recorded, "order.andon": engine.Andon, "order.regressed": engine.Regressed,
	"order.cancelled": engine.Cancelled, "order.resumed": engine.Planned,
}

// timeline derives station visits from the order's events.
func timeline(evs []ledger.Event) []StationVisit {
	out := []StationVisit{}
	push := func(st engine.State, at ledger.Stamp) {
		station := string(engine.StationOf(st, ""))
		if n := len(out); n > 0 {
			if out[n-1].State == string(st) {
				return
			}
			out[n-1].LeftAt = at
		}
		out = append(out, StationVisit{Station: station, State: string(st), EnteredAt: at})
	}
	for _, e := range evs {
		switch e.Kind {
		case "order.dispatched":
			var d struct{ Role string }
			_ = json.Unmarshal(e.Data, &d)
			if d.Role == "builder" {
				push(engine.Dispatched, e.At)
			}
		case "order.claimed":
			var d struct{ Role string }
			_ = json.Unmarshal(e.Data, &d)
			if d.Role == "builder" {
				push(engine.Building, e.At)
			}
		case "order.rework":
			var d struct {
				FreshEyes bool `json:"fresh_eyes"`
			}
			_ = json.Unmarshal(e.Data, &d)
			if d.FreshEyes {
				push(engine.Planned, e.At)
			} else {
				push(engine.Building, e.At)
			}
		case "order.changes_requested":
			push(engine.Building, e.At)
		case "order.lease_expired":
			push(engine.Planned, e.At)
		default:
			if st, ok := kindState[e.Kind]; ok && st != "" {
				push(st, e.At)
			}
		}
	}
	return out
}

// Ledger reads events.
func (s *Service) Ledger(f ledger.EventFilter) ([]ledger.Event, error) {
	var out []ledger.Event
	err := s.tx(func(tx *ledger.Tx) error { var err error; out, err = tx.Events(f); return err })
	return out, err
}

// Verify replays the chain and remembers a break for the status light.
func (s *Service) Verify() (ledger.ChainReport, error) {
	r, err := s.L.Verify(context.Background(), s.now())
	if err != nil {
		return r, err
	}
	v := "0"
	if !r.OK {
		v = "1"
	}
	_ = s.tx(func(tx *ledger.Tx) error { return tx.SetMeta("chain.broken", v) })
	return r, nil
}

// PolicyView is the policy plus the form that edits it.
type PolicyView struct {
	Policy engine.Policy        `json:"policy"`
	Fields []engine.PolicyField `json:"fields"`
}

// Policy reads the policy.
func (s *Service) Policy() (PolicyView, error) {
	var v PolicyView
	err := s.tx(func(tx *ledger.Tx) error { var err error; v.Policy, err = s.policy(tx); return err })
	v.Fields = engine.PolicyFields
	return v, err
}

// ---------- vocabulary ----------

// VocabEntry is one labelled term.
type VocabEntry struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// StateVocab describes a state.
type StateVocab struct {
	VocabEntry
	Station  string `json:"station"`
	Terminal bool   `json:"terminal"`
	Active   bool   `json:"active"`
}

// LevelVocab describes a level on the light scale.
type LevelVocab struct {
	Level         int    `json:"level"`
	Label         string `json:"label"`
	Description   string `json:"description"`
	RequiresHuman bool   `json:"requires_human"`
}

// Vocab is every label the UI shows, single-sourced here.
type Vocab struct {
	States   []StateVocab `json:"states"`
	Stations []VocabEntry `json:"stations"`
	Darkness []LevelVocab `json:"darkness"`
	Trust    []LevelVocab `json:"trust"`
	Kinds    []VocabEntry `json:"kinds"`
	Roles    []VocabEntry `json:"roles"`
	Gates    []VocabEntry `json:"gates"`
}

var stateHelp = map[engine.State][2]string{
	engine.Queued: {"Queued", "Received; waiting for an architect to plan it."}, engine.Planned: {"Planned", "Zones and estimate set; waiting for a builder."},
	engine.Dispatched: {"Dispatched", "Offered to a builder, not yet claimed."}, engine.Building: {"Building", "A builder holds the lease."},
	engine.Inspecting: {"Inspecting", "Gates passed; an inspector runs hidden scenarios."}, engine.AwaitingHuman: {"Needs a human", "Cleared by the machines; the zone's light needs a person."},
	engine.Cleared: {"Cleared", "Attested and ready to merge."}, engine.Shipped: {"Soaking", "Merged; trust is credited if it survives the soak."},
	engine.Recorded: {"Recorded", "Survived the soak; evidence credited."}, engine.Andon: {"Andon", "The line stopped for this order; a human must look."},
	engine.Regressed: {"Regressed", "Escaped to production; trust demoted, fix-forward opened."}, engine.Cancelled: {"Cancelled", "Withdrawn."},
}

var stationLabels = map[engine.Station][2]string{
	engine.StIntake: {"Intake", "Orders arrive"}, engine.StPlan: {"Plan", "Paths and zones decided"}, engine.StDispatch: {"Dispatch", "The ledger picks a builder"},
	engine.StBuild: {"Build", "Agents write the change"}, engine.StInspect: {"Inspect", "Hidden scenarios, second vendor"}, engine.StGate: {"Gate", "Darkness decides who signs"},
	engine.StShip: {"Ship", "Merged and soaking"}, engine.StDone: {"Done", "Recorded, regressed or cancelled"},
}

// GetVocab builds the vocabulary.
func GetVocab() Vocab {
	v := Vocab{}
	for _, s := range engine.AllStates {
		h := stateHelp[s]
		v.States = append(v.States, StateVocab{VocabEntry{string(s), h[0], h[1]}, string(engine.StationOf(s, "")), s.Terminal(), s.Leased()})
	}
	for _, st := range engine.Stations {
		l := stationLabels[st]
		v.Stations = append(v.Stations, VocabEntry{string(st), l[0], l[1]})
	}
	for i := 0; i <= engine.MaxLevel; i++ {
		v.Darkness = append(v.Darkness, LevelVocab{i, engine.DarknessNames[i], engine.DarknessHelp[i], engine.RequiresHuman(i)})
		v.Trust = append(v.Trust, LevelVocab{i, engine.TrustNames[i], engine.TrustHelp[i], false})
	}
	for _, k := range []string{"feature", "bugfix", "refactor", "migration", "security", "docs", "test", "chore"} {
		v.Kinds = append(v.Kinds, VocabEntry{k, upperFirst(k), fmt.Sprintf("Adds %d risk point(s) at the gate", engine.Kinds[engine.Kind(k)])})
	}
	v.Roles = []VocabEntry{{"architect", "Architect", "Plans paths and estimates"}, {"builder", "Builder", "Writes the change"}, {"inspector", "Inspector", "Runs hidden scenarios"}}
	for _, g := range engine.GateNames {
		v.Gates = append(v.Gates, VocabEntry{g[0], upperFirst(g[0]), g[1]})
	}
	return v
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'a' && b[0] <= 'z' {
		b[0] -= 32
	}
	for i := range b {
		if b[i] == '_' {
			b[i] = ' '
		}
	}
	return string(b)
}
