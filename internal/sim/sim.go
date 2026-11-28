// Package sim is the rehearsal swarm: seeded synthetic agents that work the
// factory through exactly the same service calls a real agent makes. Each
// agent has a hidden competence per zone; the ledger never sees it. Trust
// emerges only from the evidence the agents produce, so the lights go out
// zone by zone as the band proves itself.
package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/config"
	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
	"github.com/victrvondoom/band-dark-factory/internal/service"
)

// Clock is a virtual clock that advances only when the simulator steps.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock starts a virtual clock.
func NewClock(start time.Time) *Clock { return &Clock{now: start.UTC()} }

// Now reads the clock.
func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

// Advance moves the clock forward.
func (c *Clock) Advance(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

type job struct {
	wo     int
	lease  string
	role   engine.Role
	doneAt time.Time
	beatAt time.Time
	crash  bool // this agent will silently drop the lease
}

type persona struct {
	skill    map[string]float64 // zone -> probability a build passes first time
	speed    float64            // multiplier on the estimate
	flaky    float64            // chance of dropping a lease
	leaky    float64            // chance a submission leaks a secret
	rigorous float64            // inspector: chance of catching a bad change
}

// Sim drives the rehearsal.
type Sim struct {
	S     *service.Service
	Clock *Clock
	Cfg   *config.Config
	rng   *rand.Rand
	jobs  map[string][]*job
	pers  map[string]persona
	bad   map[int]bool // hidden truth: this change carries a latent defect
	wait  map[int]time.Time
	seed  uint64
	zones []config.Zone
	mu    sync.Mutex

	Speed   float64 // factory seconds per real second
	Running bool
	// Humans: when true the simulator plays the operators too.
	Humans bool
}

// New builds a simulator over an initialised service.
func New(s *service.Service, clock *Clock, cfg *config.Config, seed uint64) *Sim {
	m := &Sim{S: s, Clock: clock, Cfg: cfg, rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), jobs: map[string][]*job{},
		pers: map[string]persona{}, bad: map[int]bool{}, wait: map[int]time.Time{}, seed: seed, zones: cfg.Zones,
		Speed: 180, Running: true, Humans: true}
	ids := []string{}
	for _, a := range cfg.Agents {
		ids = append(ids, a.ID)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := persona{skill: map[string]float64{}, speed: 0.6 + m.rng.Float64()*0.9, flaky: 0.02 + m.rng.Float64()*0.05,
			leaky: 0.004, rigorous: 0.75 + m.rng.Float64()*0.22}
		for _, z := range cfg.Zones {
			base := 0.62 + m.rng.Float64()*0.36
			if z.Risk > 0 {
				base -= 0.08
			}
			p.skill[z.ID] = math.Min(0.98, base)
		}
		m.pers[id] = p
	}
	return m
}

// Seed is the simulator's seed.
func (m *Sim) Seed() uint64 { return m.seed }

var titles = map[string][]string{
	"web":      {"Lazy-load product images", "Fix cart badge count on reload", "Keyboard focus ring on checkout steps", "Dark mode for order history", "Skeleton states on PDP"},
	"api":      {"Paginate GET /invoices", "Idempotency keys on POST /orders", "Return 422 with field errors", "Rate-limit headers on public API", "ETag support for /products"},
	"search":   {"Typo tolerance for product search", "Boost in-stock items", "Facet counts for brand filter", "Synonyms for size queries"},
	"docs":     {"Document webhook retries", "Changelog for v2.4", "Quickstart for API keys", "Explain refund states"},
	"db":       {"Index orders(customer_id, created_at)", "Migrate users.email to citext", "Partition events by month", "Drop unused carts.legacy_id"},
	"auth":     {"Rotate session secret without logout", "Rate-limit password reset", "PKCE for mobile OAuth"},
	"payments": {"Retry failed captures with backoff", "Partial refunds", "Reconcile payouts nightly"},
	"infra":    {"Cache Go modules in CI", "Pin Terraform provider versions", "Blue/green deploy for API"},
}

var kinds = map[string]string{"db": "migration", "auth": "security", "docs": "docs", "infra": "chore"}

// Step advances factory time by d and lets every actor act once.
func (m *Sim) Step(d time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Clock.Advance(d)
	now := m.Clock.Now()
	m.arrivals(d)
	if _, err := m.S.Tick(); err != nil {
		return err
	}
	ids := make([]string, 0, len(m.Cfg.Agents))
	for _, a := range m.Cfg.Agents {
		ids = append(ids, a.ID)
	}
	sort.Strings(ids)
	for _, id := range ids {
		m.act(id, now)
	}
	m.integrate()
	if m.Humans {
		m.humans(now)
	}
	return nil
}

// Backlog seeds n orders at once (a fresh rehearsal starts with a queue).
func (m *Sim) Backlog(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := 0; i < n; i++ {
		m.arrive()
	}
}

// arrivals: roughly one new order per 25 factory minutes.
func (m *Sim) arrivals(d time.Duration) {
	for n := poisson(m.rng, d.Minutes()/25); n > 0; n-- {
		m.arrive()
	}
}

func (m *Sim) arrive() {
	{
		z := m.zones[m.rng.IntN(len(m.zones))]
		list := titles[z.ID]
		if len(list) == 0 {
			list = []string{"Improve " + z.Name}
		}
		title := list[m.rng.IntN(len(list))]
		kind := kinds[z.ID]
		if kind == "" {
			kind = []string{"feature", "bugfix", "refactor"}[m.rng.IntN(3)]
		}
		in := service.NewOrder{Title: title, Spec: fmt.Sprintf("%s in %s. Acceptance: existing tests pass, hidden scenarios cover the new behaviour.", title, z.Name),
			Kind: kind, Priority: weighted(m.rng, []int{1, 3, 10, 4}), Source: "rehearsal", By: "intake"}
		// Half the orders arrive pre-planned (from an issue template); the rest wait for an architect.
		if m.rng.IntN(2) == 0 {
			in.Paths = []string{z.Paths[0] + slug(title)}
			in.EstHours = 0.5 + float64(m.rng.IntN(8))*0.5
		}
		_, _ = m.S.Intake(in)
	}
}

func (m *Sim) act(id string, now time.Time) {
	var roles []engine.Role
	for _, a := range m.Cfg.Agents {
		if a.ID == id {
			roles = a.Roles
		}
	}
	p := m.pers[id]
	limit := 1
	for _, a := range m.Cfg.Agents {
		if a.ID == id {
			limit = max(a.WIPLimit, 1)
		}
	}
	// Finish or keep working each held job.
	var keep []*job
	var done []*job
	for _, j := range m.jobs[id] {
		switch {
		case j.crash:
			if now.Sub(j.beatAt) < 6*time.Hour {
				keep = append(keep, j) // silent; the clock takes the lease back
			}
		case now.Before(j.doneAt):
			if now.Sub(j.beatAt) >= 15*time.Minute {
				if _, err := m.S.Heartbeat(id, j.wo, j.lease); err != nil {
					continue
				}
				j.beatAt = now
			}
			keep = append(keep, j)
		default:
			done = append(done, j)
		}
	}
	m.jobs[id] = keep
	for _, j := range done {
		m.finish(id, j, p)
	}
	// Ask for more work while there is room.
	for len(m.jobs[id]) < limit {
		claimed := false
		for _, role := range shuffle(m.rng, roles) {
			res, err := m.S.Claim(id, role)
			if err != nil || res.Order == nil {
				continue
			}
			o := res.Order
			lease, _ := res.Data.(map[string]any)["lease_id"].(string)
			est := math.Max(o.EstHours, 0.5)
			dur := time.Duration(est * p.speed * (0.7 + m.rng.Float64()*0.6) * float64(time.Hour))
			switch role {
			case engine.RoleArchitect:
				dur = time.Duration(10+m.rng.IntN(20)) * time.Minute
			case engine.RoleInspector:
				dur = time.Duration(15+m.rng.IntN(40)) * time.Minute
			}
			m.jobs[id] = append(m.jobs[id], &job{wo: o.ID, lease: lease, role: role, doneAt: now.Add(dur), beatAt: now, crash: m.rng.Float64() < p.flaky})
			claimed = true
			break
		}
		if !claimed {
			return
		}
	}
}

func (m *Sim) finish(id string, j *job, p persona) {
	switch j.role {
	case engine.RoleArchitect:
		o, err := m.order(j.wo)
		if err != nil {
			return
		}
		z := m.zoneFor(o.Title)
		_, _ = m.S.Plan(id, j.wo, j.lease, []string{z.Paths[0] + slug(o.Title)}, 0.5+float64(m.rng.IntN(8))*0.5, "")
	case engine.RoleBuilder:
		m.build(id, j, p)
	case engine.RoleInspector:
		m.inspect(id, j, p)
	}
}

func (m *Sim) build(id string, j *job, p persona) {
	o, err := m.order(j.wo)
	if err != nil {
		return
	}
	skill := 1.0
	for _, z := range o.Zones {
		skill = math.Min(skill, p.skill[z])
	}
	good := m.rng.Float64() < skill
	m.bad[j.wo] = !good
	paths := append([]string(nil), o.Paths...)
	if len(paths) == 0 {
		paths = []string{"docs/" + slug(o.Title)}
	}
	sub := service.Submission{LeaseID: j.lease, SHA: hexOf(m.rng, 40), Branch: fmt.Sprintf("band/wo-%d", j.wo),
		TouchedPaths: paths, LinesAdded: 20 + m.rng.IntN(260), LinesRemoved: m.rng.IntN(80),
		EvidenceHash: "sha256:" + hexOf(m.rng, 64), Summary: "Implements " + o.Title}
	sub.TestsRun = 20 + m.rng.IntN(200)
	sub.TestsPassed = sub.TestsRun
	if !good && m.rng.Float64() < 0.45 {
		sub.TestsPassed = sub.TestsRun - 1 - m.rng.IntN(3) // the visible tests catch it
	}
	if m.rng.Float64() < 0.06 {
		sub.TouchedPaths = append(sub.TouchedPaths, m.zones[m.rng.IntN(len(m.zones))].Paths[0]+"shared/util.go") // scope drift
	}
	if m.rng.Float64() < p.leaky {
		sub.DiffExcerpt = "+ const key = \"AKIA" + strings.ToUpper(hexOf(m.rng, 16)) + "\""
	}
	_, _ = m.S.Submit(id, j.wo, sub)
}

func (m *Sim) inspect(id string, j *job, p persona) {
	n := 8 + m.rng.IntN(17)
	passed := n
	if m.bad[j.wo] && m.rng.Float64() < p.rigorous {
		passed = n - 2 - m.rng.IntN(4)
		m.bad[j.wo] = false // caught: the rework will start clean
	}
	verdict := "pass"
	if passed < n {
		verdict = "fail"
	}
	_, _ = m.S.Inspect(id, j.wo, service.InspectionIn{LeaseID: j.lease, Verdict: verdict, ScenariosRun: n, ScenariosPassed: max(passed, 0)})
}

// integrate merges cleared work and, rarely, lets a latent defect escape.
func (m *Sim) integrate() {
	cleared, err := m.S.Orders(ledger.OrderFilter{States: []engine.State{engine.Cleared}, Limit: 200})
	if err != nil {
		return
	}
	for _, o := range cleared {
		_, _ = m.S.Ship("integrator", o.ID, "", "")
	}
	soaking, err := m.S.Orders(ledger.OrderFilter{States: []engine.State{engine.Shipped}, Limit: 500})
	if err != nil {
		return
	}
	for _, o := range soaking {
		if m.bad[o.ID] && m.rng.Float64() < 0.08 {
			delete(m.bad, o.ID)
			_, _ = m.S.ReportRegression(o.ID, "pager", "error rate rose after deploy")
		}
	}
}

// humans plays operators: approve after a realistic delay, sometimes ask for changes, resume andons.
func (m *Sim) humans(now time.Time) {
	waiting, err := m.S.Orders(ledger.OrderFilter{States: []engine.State{engine.AwaitingHuman, engine.Andon}, Limit: 200})
	if err != nil {
		return
	}
	for _, o := range waiting {
		due, ok := m.wait[o.ID]
		if !ok {
			delay := time.Duration(20+m.rng.IntN(100)) * time.Minute
			if o.State == engine.Andon {
				delay *= 2
			}
			m.wait[o.ID] = now.Add(delay)
			continue
		}
		if now.Before(due) {
			continue
		}
		delete(m.wait, o.ID)
		who := []string{"ines", "dev", "priya"}[m.rng.IntN(3)]
		switch {
		case o.State == engine.Andon:
			_, _ = m.S.Resume(o.ID, who)
		case m.bad[o.ID] && m.rng.Float64() < 0.6:
			delete(m.bad, o.ID)
			_, _ = m.S.RequestChanges(o.ID, who, "Edge case: empty input returns 500")
		default:
			_, _ = m.S.Approve(o.ID, who)
		}
	}
}

func (m *Sim) order(id int) (ledger.Order, error) {
	d, err := m.S.Detail(id)
	if err != nil {
		return ledger.Order{}, err
	}
	return d.Order, nil
}

func (m *Sim) zoneFor(title string) config.Zone {
	for zid, list := range titles {
		for _, t := range list {
			if t == title {
				for _, z := range m.zones {
					if z.ID == zid {
						return z
					}
				}
			}
		}
	}
	return m.zones[0]
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-") + ".go"
}

func hexOf(r *rand.Rand, n int) string {
	const h = "0123456789abcdef"
	b := make([]byte, n)
	for i := range b {
		b[i] = h[r.IntN(16)]
	}
	return string(b)
}

func poisson(r *rand.Rand, lambda float64) int {
	l, k, p := math.Exp(-lambda), 0, 1.0
	for {
		p *= r.Float64()
		if p <= l {
			return k
		}
		k++
	}
}

func weighted(r *rand.Rand, w []int) int {
	t := 0
	for _, x := range w {
		t += x
	}
	n := r.IntN(t)
	for i, x := range w {
		if n < x {
			return i
		}
		n -= x
	}
	return len(w) - 1
}

func shuffle(r *rand.Rand, rs []engine.Role) []engine.Role {
	out := append([]engine.Role(nil), rs...)
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
