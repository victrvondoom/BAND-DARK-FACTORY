package ledger

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/victrvondoom/band-dark-factory/internal/engine"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Order is one work order. JSON tags match the API contract's Order.
type Order struct {
	ID             int          `json:"id"`
	Ref            string       `json:"ref"`
	Title          string       `json:"title"`
	Spec           string       `json:"spec"`
	Kind           engine.Kind  `json:"kind"`
	Priority       int          `json:"priority"`
	Source         string       `json:"source"`
	SourceURL      string       `json:"source_url"`
	State          engine.State `json:"state"`
	Station        string       `json:"station"`
	HaltedFrom     engine.State `json:"halted_from"`
	Zones          []string     `json:"zones"`
	Paths          []string     `json:"paths"`
	EstHours       float64      `json:"est_hours"`
	DueAt          Stamp        `json:"due_at"`
	Planner        string       `json:"planner"`
	Builder        string       `json:"builder"`
	Inspector      string       `json:"inspector"`
	PastBuilders   []string     `json:"-"`
	LeaseID        string       `json:"-"`
	LeaseHolder    string       `json:"lease_holder"`
	LeaseExpiresAt Stamp        `json:"lease_expires_at"`
	StartedAt      Stamp        `json:"-"`
	Submissions    int          `json:"submissions"`
	Rework         int          `json:"rework"`
	Handoffs       int          `json:"handoffs"`
	HumanChanges   int          `json:"-"`
	Darkness       int          `json:"darkness"`
	Audit          bool         `json:"audit"`
	Escalated      bool         `json:"-"`
	ClearedBy      string       `json:"cleared_by"`
	AndonReason    string       `json:"andon_reason"`
	CreatedAt      Stamp        `json:"created_at"`
	UpdatedAt      Stamp        `json:"updated_at"`
	EnteredStateAt Stamp        `json:"entered_state_at"`
	ShippedAt      Stamp        `json:"shipped_at"`
	Sample         bool         `json:"sample"`

	// Detail blobs, written by the service as JSON.
	Dispatch          json.RawMessage `json:"-"`
	InspectorDispatch json.RawMessage `json:"-"`
	Gates             json.RawMessage `json:"-"`
	Submission        json.RawMessage `json:"-"`
	Inspection        json.RawMessage `json:"-"`
	Oversight         json.RawMessage `json:"-"`
	Attestation       string          `json:"-"`
}

const orderCols = `id,title,spec,kind,priority,source,source_url,state,halted_from,zones,paths,est_hours,due_at,
planner,builder,inspector,past_builders,lease_id,lease_holder,lease_expires_at,started_at,submissions,rework,
handoffs,human_changes,darkness,audit,escalated,cleared_by,andon_reason,dispatch,inspector_dispatch,gates,
submission,inspection,oversight,attestation,created_at,updated_at,entered_state_at,shipped_at,sample`

func scanOrder(sc interface{ Scan(...any) error }) (Order, error) {
	var o Order
	var zones, paths, past, due, leaseExp, started, created, updated, entered, shipped string
	var dispatch, idispatch, gates, sub, insp, over string
	var audit, esc, sample int
	err := sc.Scan(&o.ID, &o.Title, &o.Spec, &o.Kind, &o.Priority, &o.Source, &o.SourceURL, &o.State, &o.HaltedFrom,
		&zones, &paths, &o.EstHours, &due, &o.Planner, &o.Builder, &o.Inspector, &past, &o.LeaseID, &o.LeaseHolder,
		&leaseExp, &started, &o.Submissions, &o.Rework, &o.Handoffs, &o.HumanChanges, &o.Darkness, &audit, &esc,
		&o.ClearedBy, &o.AndonReason, &dispatch, &idispatch, &gates, &sub, &insp, &over, &o.Attestation,
		&created, &updated, &entered, &shipped, &sample)
	if err != nil {
		return o, err
	}
	o.Ref = fmt.Sprintf("WO-%d", o.ID)
	o.Zones, o.Paths, o.PastBuilders = strs(zones), strs(paths), strs(past)
	o.DueAt, o.LeaseExpiresAt, o.StartedAt = parseTS(due), parseTS(leaseExp), parseTS(started)
	o.CreatedAt, o.UpdatedAt, o.EnteredStateAt, o.ShippedAt = parseTS(created), parseTS(updated), parseTS(entered), parseTS(shipped)
	o.Audit, o.Escalated, o.Sample = audit == 1, esc == 1, sample == 1
	o.Dispatch, o.InspectorDispatch, o.Submission, o.Inspection, o.Oversight = raw(dispatch), raw(idispatch), raw(sub), raw(insp), raw(over)
	o.Gates = raw(gates)
	o.Station = string(engine.StationOf(o.State, o.HaltedFrom))
	return o, nil
}

func raw(s string) json.RawMessage {
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

func rawStr(r json.RawMessage, def string) string {
	if len(r) == 0 {
		return def
	}
	return string(r)
}

// Order loads one order.
func (tx *Tx) Order(id int) (Order, error) {
	o, err := scanOrder(tx.tx.QueryRow(`SELECT `+orderCols+` FROM orders WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	return o, err
}

// OrderFilter narrows an order listing.
type OrderFilter struct {
	States       []engine.State
	Zone, Query  string
	Limit        int
	UpdatedSince Stamp // include terminal orders only if updated after this
	OpenOnly     bool
}

// Orders lists orders, newest first.
func (tx *Tx) Orders(f OrderFilter) ([]Order, error) {
	q := `SELECT ` + orderCols + ` FROM orders WHERE 1=1`
	var args []any
	if len(f.States) > 0 {
		ph := strings.TrimRight(strings.Repeat("?,", len(f.States)), ",")
		q += ` AND state IN (` + ph + `)`
		for _, s := range f.States {
			args = append(args, string(s))
		}
	}
	if f.Zone != "" {
		q += ` AND zones LIKE ?`
		args = append(args, `%"`+f.Zone+`"%`)
	}
	if f.Query != "" {
		q += ` AND (title LIKE ? OR spec LIKE ? OR CAST(id AS TEXT) = ?)`
		like := "%" + f.Query + "%"
		args = append(args, like, like, strings.TrimPrefix(strings.ToUpper(f.Query), "WO-"))
	}
	if f.OpenOnly {
		q += ` AND state NOT IN ('SHIPPED','RECORDED','REGRESSED','CANCELLED')`
	}
	if !f.UpdatedSince.IsZero() {
		q += ` AND (state NOT IN ('RECORDED','REGRESSED','CANCELLED') OR updated_at >= ?)`
		args = append(args, ts(f.UpdatedSince))
	}
	if f.Limit <= 0 || f.Limit > 2000 {
		f.Limit = 500
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := tx.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// InsertOrder creates an order and returns its id.
func (tx *Tx) InsertOrder(o Order) (int, error) {
	res, err := tx.tx.Exec(`INSERT INTO orders(title,spec,kind,priority,source,source_url,state,zones,paths,est_hours,due_at,
created_at,updated_at,entered_state_at,sample) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		o.Title, o.Spec, string(o.Kind), o.Priority, o.Source, o.SourceURL, string(o.State), jsonOr(o.Zones, "[]"),
		jsonOr(o.Paths, "[]"), o.EstHours, ts(o.DueAt), ts(o.CreatedAt), ts(o.UpdatedAt), ts(o.EnteredStateAt), b2i(o.Sample))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// SaveOrder writes every mutable column.
func (tx *Tx) SaveOrder(o Order) error {
	_, err := tx.tx.Exec(`UPDATE orders SET title=?,spec=?,kind=?,priority=?,state=?,halted_from=?,zones=?,paths=?,est_hours=?,
due_at=?,planner=?,builder=?,inspector=?,past_builders=?,lease_id=?,lease_holder=?,lease_expires_at=?,started_at=?,
submissions=?,rework=?,handoffs=?,human_changes=?,darkness=?,audit=?,escalated=?,cleared_by=?,andon_reason=?,
dispatch=?,inspector_dispatch=?,gates=?,submission=?,inspection=?,oversight=?,attestation=?,updated_at=?,
entered_state_at=?,shipped_at=? WHERE id=?`,
		o.Title, o.Spec, string(o.Kind), o.Priority, string(o.State), string(o.HaltedFrom), jsonOr(o.Zones, "[]"),
		jsonOr(o.Paths, "[]"), o.EstHours, ts(o.DueAt), o.Planner, o.Builder, o.Inspector, jsonOr(o.PastBuilders, "[]"),
		o.LeaseID, o.LeaseHolder, ts(o.LeaseExpiresAt), ts(o.StartedAt), o.Submissions, o.Rework, o.Handoffs,
		o.HumanChanges, o.Darkness, b2i(o.Audit), b2i(o.Escalated), o.ClearedBy, o.AndonReason,
		rawStr(o.Dispatch, ""), rawStr(o.InspectorDispatch, ""), rawStr(o.Gates, "[]"), rawStr(o.Submission, ""),
		rawStr(o.Inspection, ""), rawStr(o.Oversight, ""), o.Attestation, ts(o.UpdatedAt), ts(o.EnteredStateAt),
		ts(o.ShippedAt), o.ID)
	return err
}

// CountByState counts orders per state.
func (tx *Tx) CountByState() (map[engine.State]int, error) {
	rows, err := tx.tx.Query(`SELECT state, COUNT(*) FROM orders GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[engine.State]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		m[engine.State(s)] = n
	}
	return m, rows.Err()
}

// ShippedSince returns every order shipped at or after t (any later state).
func (tx *Tx) ShippedSince(t Stamp) ([]Order, error) {
	rows, err := tx.tx.Query(`SELECT `+orderCols+` FROM orders WHERE shipped_at != '' AND shipped_at >= ? ORDER BY shipped_at`, ts(t))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// CountEventsSince counts events of a kind after t.
func (tx *Tx) CountEventsSince(kind string, t Stamp) (int, error) {
	var n int
	err := tx.tx.QueryRow(`SELECT COUNT(*) FROM events WHERE kind=? AND at >= ?`, kind, ts(t)).Scan(&n)
	return n, err
}

// ---------- zones ----------

// Zone is one code area with its darkness ceiling.
type Zone struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Paths       []string `json:"paths"`
	Ceiling     int      `json:"ceiling"`
	Risk        int      `json:"risk"`
}

// UpsertZone writes a zone.
func (tx *Tx) UpsertZone(z Zone) error {
	_, err := tx.tx.Exec(`INSERT INTO zones(id,name,description,paths,ceiling,risk) VALUES(?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,paths=excluded.paths,
ceiling=excluded.ceiling,risk=excluded.risk`, z.ID, z.Name, z.Description, jsonOr(z.Paths, "[]"), z.Ceiling, z.Risk)
	return err
}

// Zones lists zones by id.
func (tx *Tx) Zones() ([]Zone, error) {
	rows, err := tx.tx.Query(`SELECT id,name,description,paths,ceiling,risk FROM zones ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Zone{}
	for rows.Next() {
		var z Zone
		var paths string
		if err := rows.Scan(&z.ID, &z.Name, &z.Description, &paths, &z.Ceiling, &z.Risk); err != nil {
			return nil, err
		}
		z.Paths = strs(paths)
		out = append(out, z)
	}
	return out, rows.Err()
}

// ZoneLight is one point of a zone's achievable-darkness history.
type ZoneLight struct {
	At    Stamp `json:"at"`
	Level int   `json:"level"`
}

// LastZoneLight returns the latest recorded level (-1 when none).
func (tx *Tx) LastZoneLight(zone string) (int, error) {
	var lvl int
	err := tx.tx.QueryRow(`SELECT level FROM zone_light WHERE zone=? ORDER BY id DESC LIMIT 1`, zone).Scan(&lvl)
	if errors.Is(err, sql.ErrNoRows) {
		return -1, nil
	}
	return lvl, err
}

// AddZoneLight appends a history point.
func (tx *Tx) AddZoneLight(zone string, at Stamp, level int) error {
	_, err := tx.tx.Exec(`INSERT INTO zone_light(zone,at,level) VALUES(?,?,?)`, zone, ts(at), level)
	return err
}

// ZoneHistory returns a zone's history, oldest first (last 200 points).
func (tx *Tx) ZoneHistory(zone string) ([]ZoneLight, error) {
	rows, err := tx.tx.Query(`SELECT at, level FROM (SELECT id, at, level FROM zone_light WHERE zone=? ORDER BY id DESC LIMIT 200) ORDER BY id`, zone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ZoneLight{}
	for rows.Next() {
		var at string
		var z ZoneLight
		if err := rows.Scan(&at, &z.Level); err != nil {
			return nil, err
		}
		z.At = parseTS(at)
		out = append(out, z)
	}
	return out, rows.Err()
}

// ---------- agents ----------

// Agent is one band member.
type Agent struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Vendor        string        `json:"vendor"`
	Model         string        `json:"model"`
	Roles         []engine.Role `json:"roles"`
	WIPLimit      int           `json:"wip_limit"`
	BenchedUntil  Stamp         `json:"benched_until"`
	BenchedReason string        `json:"benched_reason"`
	LastSeenAt    Stamp         `json:"last_seen_at"`
}

// UpsertAgent writes an agent's identity (never its bench state).
func (tx *Tx) UpsertAgent(a Agent) error {
	_, err := tx.tx.Exec(`INSERT INTO agents(id,name,vendor,model,roles,wip_limit) VALUES(?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,vendor=excluded.vendor,model=excluded.model,roles=excluded.roles,
wip_limit=excluded.wip_limit`, a.ID, a.Name, a.Vendor, a.Model, jsonOr(a.Roles, "[]"), max(a.WIPLimit, 1))
	return err
}

// SetBench benches (until non-zero) or unbenches an agent.
func (tx *Tx) SetBench(id string, until Stamp, reason string) error {
	_, err := tx.tx.Exec(`UPDATE agents SET benched_until=?, benched_reason=? WHERE id=?`, ts(until), reason, id)
	return err
}

// Touch records that an agent was seen.
func (tx *Tx) Touch(id string, at Stamp) error {
	_, err := tx.tx.Exec(`UPDATE agents SET last_seen_at=? WHERE id=?`, ts(at), id)
	return err
}

// Agents lists agents by id.
func (tx *Tx) Agents() ([]Agent, error) {
	rows, err := tx.tx.Query(`SELECT id,name,vendor,model,roles,wip_limit,benched_until,benched_reason,last_seen_at FROM agents ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Agent{}
	for rows.Next() {
		var a Agent
		var roles, bu, ls string
		if err := rows.Scan(&a.ID, &a.Name, &a.Vendor, &a.Model, &roles, &a.WIPLimit, &bu, &a.BenchedReason, &ls); err != nil {
			return nil, err
		}
		for _, r := range strs(roles) {
			a.Roles = append(a.Roles, engine.Role(r))
		}
		a.BenchedUntil, a.LastSeenAt = parseTS(bu), parseTS(ls)
		out = append(out, a)
	}
	return out, rows.Err()
}

// Agent loads one agent.
func (tx *Tx) Agent(id string) (Agent, error) {
	as, err := tx.Agents()
	if err != nil {
		return Agent{}, err
	}
	for _, a := range as {
		if a.ID == id {
			return a, nil
		}
	}
	return Agent{}, ErrNotFound
}

// ---------- trust ----------

// TrustMap returns agent -> zone -> trust.
func (tx *Tx) TrustMap() (map[string]map[string]engine.Trust, error) {
	rows, err := tx.tx.Query(`SELECT agent,zone,level,streak,deliveries,clean,regressions FROM trust`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]map[string]engine.Trust{}
	for rows.Next() {
		var a, z string
		var t engine.Trust
		if err := rows.Scan(&a, &z, &t.Level, &t.Streak, &t.Deliveries, &t.Clean, &t.Regressions); err != nil {
			return nil, err
		}
		if m[a] == nil {
			m[a] = map[string]engine.Trust{}
		}
		m[a][z] = t
	}
	return m, rows.Err()
}

// SaveTrust writes one agent's trust in the given zones.
func (tx *Tx) SaveTrust(agent string, t map[string]engine.Trust) error {
	for z, s := range t {
		if _, err := tx.tx.Exec(`INSERT INTO trust(agent,zone,level,streak,deliveries,clean,regressions) VALUES(?,?,?,?,?,?,?)
ON CONFLICT(agent,zone) DO UPDATE SET level=excluded.level,streak=excluded.streak,deliveries=excluded.deliveries,
clean=excluded.clean,regressions=excluded.regressions`, agent, z, s.Level, s.Streak, s.Deliveries, s.Clean, s.Regressions); err != nil {
			return err
		}
	}
	return nil
}

// ---------- outcomes ----------

// Outcome is one recorded result for an agent.
type Outcome struct {
	At   Stamp  `json:"at"`
	WO   int    `json:"wo"`
	Kind string `json:"kind"`
	OK   bool   `json:"ok"`
}

// AddOutcome appends an outcome.
func (tx *Tx) AddOutcome(agent string, at Stamp, wo int, kind engine.OutcomeKind) error {
	_, err := tx.tx.Exec(`INSERT INTO outcomes(agent,at,wo,kind) VALUES(?,?,?,?)`, agent, ts(at), wo, string(kind))
	return err
}

// RecentOutcomes returns an agent's last n outcomes, oldest first.
func (tx *Tx) RecentOutcomes(agent string, n int) ([]Outcome, error) {
	rows, err := tx.tx.Query(`SELECT at,wo,kind FROM (SELECT id,at,wo,kind FROM outcomes WHERE agent=? ORDER BY id DESC LIMIT ?) ORDER BY id`, agent, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Outcome{}
	for rows.Next() {
		var o Outcome
		var at string
		if err := rows.Scan(&at, &o.WO, &o.Kind); err != nil {
			return nil, err
		}
		o.At = parseTS(at)
		o.OK = !engine.OutcomeKind(o.Kind).Failure()
		out = append(out, o)
	}
	return out, rows.Err()
}

// BuilderStats returns, per builder, cleared deliveries and first-pass ones.
func (tx *Tx) BuilderStats() (map[string][2]int, error) {
	rows, err := tx.tx.Query(`SELECT builder, COUNT(*), SUM(CASE WHEN submissions=1 AND human_changes=0 THEN 1 ELSE 0 END)
FROM orders WHERE builder != '' AND state IN ('CLEARED','SHIPPED','RECORDED','REGRESSED') GROUP BY builder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string][2]int{}
	for rows.Next() {
		var b string
		var n, c int
		if err := rows.Scan(&b, &n, &c); err != nil {
			return nil, err
		}
		m[b] = [2]int{n, c}
	}
	return m, rows.Err()
}
