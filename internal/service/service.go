// Package service runs BAND's operations. Each operation is one ledger
// transaction: read facts, ask the engine for a decision, write the new
// state, append hash-chained events, and return the exact messages an agent
// should relay. Agents deliver words; they never decide.
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/config"
	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
)

// Message is one notice an agent or integration should post, verbatim.
type Message struct {
	Channel string `json:"channel"` // floor | andon | human | agent:<id>
	Text    string `json:"text"`
}

// RuleError is a refusal by a factory rule (CLI exit 2, HTTP 409).
type RuleError struct {
	Code       string      `json:"code"`
	Message    string      `json:"message"`
	Violations []Violation `json:"violations,omitempty"`
}

// Violation is one concrete reason behind a refusal.
type Violation struct {
	Rule   string `json:"rule"`
	Detail string `json:"detail"`
}

func (e *RuleError) Error() string { return e.Message }

func refuse(code, f string, a ...any) error {
	return &RuleError{Code: code, Message: fmt.Sprintf(f, a...)}
}

// IsRule reports whether err is a rule refusal.
func IsRule(err error) (*RuleError, bool) {
	var r *RuleError
	ok := errors.As(err, &r)
	return r, ok
}

// Result is what every operation returns.
type Result struct {
	OK         bool          `json:"ok"`
	Action     string        `json:"action"`
	Order      *ledger.Order `json:"order"`
	Messages   []Message     `json:"messages"`
	AgentTasks []string      `json:"agent_tasks"`
	Data       any           `json:"data,omitempty"`
	Error      *RuleError    `json:"error"`
}

func newResult(action string) *Result {
	return &Result{OK: true, Action: action, Messages: []Message{}, AgentTasks: []string{}}
}

func (r *Result) say(ch, f string, a ...any) {
	r.Messages = append(r.Messages, Message{Channel: ch, Text: fmt.Sprintf(f, a...)})
}

func (r *Result) setOrder(o ledger.Order) { r.Order = &o }

// Service holds everything an operation needs.
type Service struct {
	L      *ledger.Ledger
	Now    func() time.Time
	Mode   string // live | rehearsal
	Sample bool   // mark created orders as rehearsal samples
}

// New wraps a ledger.
func New(l *ledger.Ledger, now func() time.Time, mode string) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if mode == "" {
		mode = "live"
	}
	return &Service{L: l, Now: now, Mode: mode, Sample: mode == "rehearsal"}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func (s *Service) tx(fn func(*ledger.Tx) error) error {
	return s.L.Tx(context.Background(), fn)
}

// ---------- policy & factory meta ----------

func (s *Service) policy(tx *ledger.Tx) (engine.Policy, error) {
	p := engine.DefaultPolicy()
	v, err := tx.Meta("policy")
	if err != nil || v == "" {
		return p, err
	}
	if err := json.Unmarshal([]byte(v), &p); err != nil {
		return p, fmt.Errorf("stored policy is corrupt: %w", err)
	}
	return p, nil
}

func (s *Service) savePolicy(tx *ledger.Tx, p engine.Policy) error {
	b, _ := json.Marshal(p)
	return tx.SetMeta("policy", string(b))
}

func (s *Service) halted(tx *ledger.Tx) (bool, string, error) {
	v, err := tx.Meta("factory.halted")
	if err != nil {
		return false, "", err
	}
	r, err := tx.Meta("factory.halt_reason")
	return v == "1", r, err
}

// AttestKey returns the factory's signing key: BAND_ATTEST_KEY if set,
// otherwise a random key generated once and kept in the ledger.
func (s *Service) attestKey(tx *ledger.Tx) ([]byte, error) {
	if k := os.Getenv("BAND_ATTEST_KEY"); len(k) >= 16 {
		return []byte(k), nil
	}
	k, err := tx.Meta("attest_key")
	if err != nil {
		return nil, err
	}
	if k == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		k = hex.EncodeToString(b)
		if err := tx.SetMeta("attest_key", k); err != nil {
			return nil, err
		}
	}
	return []byte(k), nil
}

// Init loads a config into the ledger: zones, agents and the policy. It is
// idempotent; on a fresh ledger it records factory.started.
func (s *Service) Init(c *config.Config) (*Result, error) {
	r := newResult("init")
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		prevName, err := tx.Meta("factory.name")
		if err != nil {
			return err
		}
		for _, z := range c.Zones {
			if err := tx.UpsertZone(ledger.Zone{ID: z.ID, Name: z.Name, Description: z.Description, Paths: z.Paths, Ceiling: z.Ceiling, Risk: z.Risk}); err != nil {
				return err
			}
		}
		for _, a := range c.Agents {
			if err := tx.UpsertAgent(ledger.Agent{ID: a.ID, Name: a.Name, Vendor: a.Vendor, Model: a.Model, Roles: a.Roles, WIPLimit: a.WIPLimit}); err != nil {
				return err
			}
		}
		if err := tx.SetMeta("factory.name", c.Name); err != nil {
			return err
		}
		if err := tx.SetMeta("factory.mode", s.Mode); err != nil {
			return err
		}
		if _, err := s.attestKey(tx); err != nil {
			return err
		}
		if prevName == "" {
			if err := s.savePolicy(tx, c.Policy); err != nil {
				return err
			}
			if _, err := tx.Append(now, 0, "ledger", "factory.started",
				fmt.Sprintf("%s opened with %d zones and %d agents", c.Name, len(c.Zones), len(c.Agents)),
				map[string]any{"zones": c.ZoneIDs(), "agents": len(c.Agents), "mode": s.Mode}); err != nil {
				return err
			}
			r.say("floor", "%s is open: %d zones, %d agents. Every light is on until the band earns the dark.", c.Name, len(c.Zones), len(c.Agents))
		}
		return s.refreshLights(tx, now, "ledger")
	})
	return r, err
}

// event appends to the chain.
func event(tx *ledger.Tx, now time.Time, wo int, actor, kind, summary string, data any) error {
	_, err := tx.Append(now, wo, actor, kind, summary, data)
	return err
}

// move applies a lifecycle transition or refuses it.
func move(o *ledger.Order, to engine.State, now time.Time) error {
	if !engine.CanTransition(o.State, to) {
		return &RuleError{Code: "bad_state", Message: (&engine.TransitionError{Order: o.ID, From: o.State, To: to}).Error()}
	}
	if o.State != to {
		o.EnteredStateAt = ledger.At(now)
	}
	o.State = to
	o.UpdatedAt = ledger.At(now)
	o.Station = string(engine.StationOf(o.State, o.HaltedFrom))
	return nil
}

func clearLease(o *ledger.Order) {
	o.LeaseID, o.LeaseHolder, o.LeaseExpiresAt = "", "", ledger.Stamp{}
}

func leaseID(o ledger.Order, holder string, now time.Time) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("lease:%d:%s:%d:%d:%s", o.ID, holder, o.Handoffs, o.Submissions, now.Format(time.RFC3339Nano))))
	return "ls_" + hex.EncodeToString(h[:12])
}

func minutes(f float64) time.Duration { return time.Duration(f * float64(time.Minute)) }

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func addUnique(s []string, x string) []string {
	for _, v := range s {
		if v == x {
			return s
		}
	}
	return append(s, x)
}

// ---------- agent facts ----------

type band struct {
	agents []ledger.Agent
	facts  []engine.AgentFacts
	byID   map[string]*engine.AgentFacts
	trust  map[string]map[string]engine.Trust
}

func (s *Service) band(tx *ledger.Tx, now time.Time) (*band, error) {
	as, err := tx.Agents()
	if err != nil {
		return nil, err
	}
	tm, err := tx.TrustMap()
	if err != nil {
		return nil, err
	}
	stats, err := tx.BuilderStats()
	if err != nil {
		return nil, err
	}
	open, err := tx.Orders(ledger.OrderFilter{OpenOnly: true, Limit: 2000})
	if err != nil {
		return nil, err
	}
	wip := map[string]int{}
	for _, o := range open {
		if o.LeaseHolder != "" && (o.State.Leased() || o.State == engine.Queued) {
			wip[o.LeaseHolder]++
		}
	}
	b := &band{agents: as, byID: map[string]*engine.AgentFacts{}, trust: tm}
	for _, a := range as {
		fpy := 0.5
		if st := stats[a.ID]; st[0] > 0 {
			fpy = float64(st[1]) / float64(st[0])
		}
		t := map[string]int{}
		for z, v := range tm[a.ID] {
			t[z] = v.Level
		}
		b.facts = append(b.facts, engine.AgentFacts{ID: a.ID, Vendor: a.Vendor, Roles: a.Roles,
			Benched: !a.BenchedUntil.IsZero() && now.Before(a.BenchedUntil.Time), WIP: wip[a.ID], WIPLimit: a.WIPLimit, FPY: fpy, Trust: t})
	}
	for i := range b.facts {
		b.byID[b.facts[i].ID] = &b.facts[i]
	}
	return b, nil
}

func (b *band) vendor(id string) string {
	if f, ok := b.byID[id]; ok {
		return f.Vendor
	}
	return ""
}

// zoneMaps loads zone globs, ceilings and risks.
func zoneMaps(tx *ledger.Tx) ([]ledger.Zone, map[string][]string, map[string]int, map[string]int, error) {
	zs, err := tx.Zones()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	paths, ceil, risk := map[string][]string{}, map[string]int{}, map[string]int{}
	for _, z := range zs {
		paths[z.ID], ceil[z.ID], risk[z.ID] = z.Paths, z.Ceiling, z.Risk
	}
	return zs, paths, ceil, risk, nil
}

// refreshLights recomputes each zone's achievable darkness and records changes.
func (s *Service) refreshLights(tx *ledger.Tx, now time.Time, actor string) error {
	p, err := s.policy(tx)
	if err != nil {
		return err
	}
	zs, err := tx.Zones()
	if err != nil {
		return err
	}
	b, err := s.band(tx, now)
	if err != nil {
		return err
	}
	for _, z := range zs {
		lvl, _ := achievable(z, p, b)
		last, err := tx.LastZoneLight(z.ID)
		if err != nil {
			return err
		}
		if last == lvl {
			continue
		}
		if err := tx.AddZoneLight(z.ID, ledger.At(now), lvl); err != nil {
			return err
		}
		if last >= 0 {
			verb := "went darker"
			if lvl < last {
				verb = "lit up"
			}
			if err := event(tx, now, 0, actor, "zone.light",
				fmt.Sprintf("%s %s: %s → %s", z.Name, verb, engine.DarknessNames[last], engine.DarknessNames[lvl]),
				map[string]any{"zone": z.ID, "from": last, "to": lvl}); err != nil {
				return err
			}
		}
	}
	return nil
}

func achievable(z ledger.Zone, p engine.Policy, b *band) (int, string) {
	var trusts []int
	best, bestLvl := "", -1
	for _, f := range b.facts {
		if !f.HasRole(engine.RoleBuilder) || f.Benched {
			continue
		}
		t := f.Trust[z.ID]
		trusts = append(trusts, t)
		if t > bestLvl {
			best, bestLvl = f.ID, t
		}
	}
	return engine.Achievable(z.Ceiling, p.MaxDarkness, trusts), best
}

// addOutcome records an outcome and trips the circuit breaker when needed.
func (s *Service) addOutcome(tx *ledger.Tx, r *Result, agent string, wo int, kind engine.OutcomeKind, now time.Time) error {
	if agent == "" {
		return nil
	}
	if err := tx.AddOutcome(agent, ledger.At(now), wo, kind); err != nil {
		return err
	}
	if !kind.Failure() {
		return nil
	}
	p, err := s.policy(tx)
	if err != nil {
		return err
	}
	a, err := tx.Agent(agent)
	if err != nil {
		return err
	}
	if !a.BenchedUntil.IsZero() && now.Before(a.BenchedUntil.Time) {
		return nil
	}
	recent, err := tx.RecentOutcomes(agent, p.BreakerWindow)
	if err != nil {
		return err
	}
	reset, _ := tx.Meta("breaker_reset." + agent)
	var kinds []engine.OutcomeKind
	for _, o := range recent {
		if reset != "" && !o.At.After(parseStamp(reset)) {
			continue
		}
		kinds = append(kinds, engine.OutcomeKind(o.Kind))
	}
	trip, n := engine.Breaker(kinds, p)
	if !trip {
		return nil
	}
	until := engine.BenchUntil(p, now)
	reason := fmt.Sprintf("circuit breaker: %d failures in the last %d outcomes", n, len(kinds))
	if err := tx.SetBench(agent, ledger.At(until), reason); err != nil {
		return err
	}
	if err := event(tx, now, 0, "ledger", "agent.benched", fmt.Sprintf("%s benched for %gh (%s)", a.Name, p.BreakerCooldownH, reason),
		map[string]any{"agent": agent, "until": until.Format(time.RFC3339), "failures": n}); err != nil {
		return err
	}
	r.say("andon", "%s is benched until %s: %s.", a.Name, until.Format("15:04"), reason)
	return nil
}

func parseStamp(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}

func sortOrdersForDispatch(os []ledger.Order) {
	sort.SliceStable(os, func(i, j int) bool {
		if os[i].Priority != os[j].Priority {
			return os[i].Priority < os[j].Priority
		}
		return os[i].ID < os[j].ID
	})
}
