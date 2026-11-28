// Package ledger is BAND's source of truth: a SQLite database (WAL mode,
// immediate transactions) that any number of agents, servers and CLI
// processes share. Every write goes through Tx; every change appends a
// hash-chained event, so the history can be replayed and checked.
package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go "sqlite" driver
)

//go:embed schema.sql
var schema string

// SchemaVersion is bumped when schema.sql changes incompatibly.
const SchemaVersion = "1"

// Genesis is the prev_hash of the first event.
var Genesis = strings.Repeat("0", 64)

// Ledger wraps the database.
type Ledger struct {
	db   *sql.DB
	path string
}

// Open creates the database (and its folder) if needed and applies the schema.
func Open(path string) (*Ledger, error) {
	dsn := "file::memory:?_txlock=immediate&_pragma=foreign_keys(1)"
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		dsn = "file:" + filepath.ToSlash(path) +
			"?_pragma=busy_timeout(15000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(8)
	}
	l := &Ledger{db: db, path: path}
	if err := l.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return l, nil
}

// Path is the file the ledger lives in.
func (l *Ledger) Path() string { return l.path }

func (l *Ledger) migrate() error {
	return l.Tx(context.Background(), func(tx *Tx) error {
		if _, err := tx.tx.Exec(schema); err != nil {
			return fmt.Errorf("apply schema: %w", err)
		}
		v, err := tx.Meta("schema_version")
		if err != nil {
			return err
		}
		switch v {
		case "":
			return tx.SetMeta("schema_version", SchemaVersion)
		case SchemaVersion:
			return nil
		}
		return fmt.Errorf("ledger schema version %s, this band expects %s", v, SchemaVersion)
	})
}

// Close closes the database.
func (l *Ledger) Close() error { return l.db.Close() }

// Tx runs fn in an immediate transaction, retrying briefly if another writer holds the lock.
func (l *Ledger) Tx(ctx context.Context, fn func(*Tx) error) error {
	var last error
	for attempt := 0; attempt < 10; attempt++ {
		sqlTx, err := l.db.BeginTx(ctx, nil)
		if err != nil {
			if isBusy(err) {
				last = err
				time.Sleep(time.Duration(20*(attempt+1)) * time.Millisecond)
				continue
			}
			return err
		}
		if err := fn(&Tx{tx: sqlTx}); err != nil {
			_ = sqlTx.Rollback()
			if isBusy(err) {
				last = err
				time.Sleep(time.Duration(20*(attempt+1)) * time.Millisecond)
				continue
			}
			return err
		}
		if err := sqlTx.Commit(); err != nil {
			if isBusy(err) {
				last = err
				continue
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("ledger busy: %w", last)
}

// Read runs fn in a read transaction (still immediate in SQLite terms, but short).
func (l *Ledger) Read(ctx context.Context, fn func(*Tx) error) error { return l.Tx(ctx, fn) }

func isBusy(err error) bool {
	s := err.Error()
	return strings.Contains(s, "SQLITE_BUSY") || strings.Contains(s, "database is locked")
}

// Tx is an open transaction.
type Tx struct{ tx *sql.Tx }

// ---------- time ----------

const tsLayout = time.RFC3339Nano

// Stamp is a time that marshals to "" when zero, matching the API contract.
type Stamp struct{ time.Time }

// At wraps t (UTC).
func At(t time.Time) Stamp {
	if t.IsZero() {
		return Stamp{}
	}
	return Stamp{t.UTC()}
}

// MarshalJSON writes RFC3339 or "".
func (s Stamp) MarshalJSON() ([]byte, error) {
	if s.IsZero() {
		return []byte(`""`), nil
	}
	return json.Marshal(s.UTC().Format(time.RFC3339))
}

// UnmarshalJSON reads RFC3339 or "".
func (s *Stamp) UnmarshalJSON(b []byte) error {
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return err
	}
	*s = parseTS(str)
	return nil
}

func ts(s Stamp) string {
	if s.IsZero() {
		return ""
	}
	return s.UTC().Format(tsLayout)
}

func parseTS(v string) Stamp {
	if v == "" {
		return Stamp{}
	}
	t, err := time.Parse(tsLayout, v)
	if err != nil {
		return Stamp{}
	}
	return Stamp{t.UTC()}
}

// ---------- meta ----------

// Meta reads a key ("" if absent).
func (tx *Tx) Meta(key string) (string, error) {
	var v string
	err := tx.tx.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetMeta writes a key.
func (tx *Tx) SetMeta(key, value string) error {
	_, err := tx.tx.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// ---------- events ----------

// Event is one entry in the black box.
type Event struct {
	ID       int64           `json:"id"`
	At       Stamp           `json:"at"`
	WO       int             `json:"wo"`
	Actor    string          `json:"actor"`
	Kind     string          `json:"kind"`
	Summary  string          `json:"summary"`
	Data     json.RawMessage `json:"data"`
	PrevHash string          `json:"prev_hash"`
	Hash     string          `json:"hash"`
}

// ChainHash binds an event to its position and to everything before it.
func ChainHash(prev string, id int64, at string, wo int, actor, kind, summary, data string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%d\n%s\n%d\n%s\n%s\n%s\n%s", prev, id, at, wo, actor, kind, summary, data)
	return hex.EncodeToString(h.Sum(nil))
}

// Append adds an event to the chain inside the caller's transaction. The
// immediate transaction holds the write lock, so reading the head and
// inserting the next link cannot interleave with another writer.
func (tx *Tx) Append(at time.Time, wo int, actor, kind, summary string, data any) (Event, error) {
	raw := []byte("{}")
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return Event{}, err
		}
		raw = b
	}
	var lastID int64
	prev := Genesis
	err := tx.tx.QueryRow(`SELECT id, hash FROM events ORDER BY id DESC LIMIT 1`).Scan(&lastID, &prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Event{}, err
	}
	if errors.Is(err, sql.ErrNoRows) {
		prev = Genesis
	}
	id := lastID + 1
	atS := ts(At(at))
	hash := ChainHash(prev, id, atS, wo, actor, kind, summary, string(raw))
	if _, err := tx.tx.Exec(`INSERT INTO events(id,at,wo,actor,kind,summary,data,prev_hash,hash) VALUES(?,?,?,?,?,?,?,?,?)`,
		id, atS, wo, actor, kind, summary, string(raw), prev, hash); err != nil {
		return Event{}, err
	}
	return Event{ID: id, At: At(at), WO: wo, Actor: actor, Kind: kind, Summary: summary, Data: raw, PrevHash: prev, Hash: hash}, nil
}

// EventFilter narrows an event query.
type EventFilter struct {
	After, Before int64
	Limit         int
	Kind, Actor   string
	WO            int
	Newest        bool // take the newest `Limit` (still returned ascending)
}

// Events returns events ascending by id.
func (tx *Tx) Events(f EventFilter) ([]Event, error) {
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	q := `SELECT id,at,wo,actor,kind,summary,data,prev_hash,hash FROM events WHERE id > ?`
	args := []any{f.After}
	if f.Before > 0 {
		q += ` AND id < ?`
		args = append(args, f.Before)
	}
	if f.Kind != "" {
		if strings.HasSuffix(f.Kind, ".") || !strings.Contains(f.Kind, ".") {
			q += ` AND kind LIKE ?`
			args = append(args, strings.TrimSuffix(f.Kind, ".")+".%")
		} else {
			q += ` AND kind = ?`
			args = append(args, f.Kind)
		}
	}
	if f.Actor != "" {
		q += ` AND actor = ?`
		args = append(args, f.Actor)
	}
	if f.WO > 0 {
		q += ` AND wo = ?`
		args = append(args, f.WO)
	}
	order := "ASC"
	if f.Newest {
		order = "DESC"
	}
	q += ` ORDER BY id ` + order + ` LIMIT ?`
	args = append(args, f.Limit)
	rows, err := tx.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var at, data string
		if err := rows.Scan(&e.ID, &at, &e.WO, &e.Actor, &e.Kind, &e.Summary, &data, &e.PrevHash, &e.Hash); err != nil {
			return nil, err
		}
		e.At, e.Data = parseTS(at), json.RawMessage(data)
		out = append(out, e)
	}
	if f.Newest {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, rows.Err()
}

// LastEventID is the head of the chain (0 when empty).
func (tx *Tx) LastEventID() (int64, error) {
	var id sql.NullInt64
	err := tx.tx.QueryRow(`SELECT MAX(id) FROM events`).Scan(&id)
	return id.Int64, err
}

// ChainReport is the result of replaying the chain.
type ChainReport struct {
	OK        bool   `json:"ok"`
	Events    int    `json:"events"`
	Head      string `json:"head"`
	BrokenAt  int64  `json:"broken_at"`
	Detail    string `json:"detail"`
	CheckedAt Stamp  `json:"checked_at"`
}

// Verify recomputes every link. Any edit to a stored event, or a gap, breaks it.
func (l *Ledger) Verify(ctx context.Context, now time.Time) (ChainReport, error) {
	r := ChainReport{OK: true, CheckedAt: At(now)}
	rows, err := l.db.QueryContext(ctx, `SELECT id,at,wo,actor,kind,summary,data,prev_hash,hash FROM events ORDER BY id`)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	prev := Genesis
	var want int64 = 1
	for rows.Next() {
		var id int64
		var wo int
		var at, actor, kind, summary, data, ph, h string
		if err := rows.Scan(&id, &at, &wo, &actor, &kind, &summary, &data, &ph, &h); err != nil {
			return r, err
		}
		switch {
		case id != want:
			r.OK, r.BrokenAt, r.Detail = false, want, fmt.Sprintf("event %d is missing", want)
		case ph != prev:
			r.OK, r.BrokenAt, r.Detail = false, id, fmt.Sprintf("event %d does not link to event %d", id, id-1)
		case ChainHash(prev, id, at, wo, actor, kind, summary, data) != h:
			r.OK, r.BrokenAt, r.Detail = false, id, fmt.Sprintf("event %d was altered after it was written", id)
		}
		if !r.OK {
			return r, nil
		}
		prev, want = h, id+1
		r.Events++
	}
	r.Head = prev
	r.Detail = fmt.Sprintf("%d events, every link intact", r.Events)
	return r, rows.Err()
}

// ---------- helpers ----------

func jsonOr(v any, def string) string {
	if v == nil {
		return def
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return def
	}
	return string(b)
}

func strs(s string) []string {
	var out []string
	_ = json.Unmarshal([]byte(s), &out)
	if out == nil {
		out = []string{}
	}
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
