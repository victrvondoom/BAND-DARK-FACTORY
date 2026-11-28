// Package server exposes the factory over HTTP: REST under /api/v1, a
// Server-Sent Events stream that tails the ledger, and the embedded console.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
	"github.com/victrvondoom/band-dark-factory/internal/service"
	"github.com/victrvondoom/band-dark-factory/internal/ui"
)

// SimControl lets the API drive the rehearsal clock.
type SimControl interface {
	Status() map[string]any
	Set(running *bool, speed *float64) error
}

// Server is the HTTP front of one factory.
type Server struct {
	S             *service.Service
	OperatorToken string
	AgentToken    string
	Sim           SimControl // nil in live mode
	Version       string
	hub           *hub
}

// New builds a server and starts its ledger tail.
func New(s *service.Service) *Server { return &Server{S: s, hub: newHub()} }

// Handler returns the full HTTP handler.
func (sv *Server) Handler() http.Handler {
	m := http.NewServeMux()
	get := func(p string, h http.HandlerFunc) { m.HandleFunc("GET "+p, sv.read(h)) }
	op := func(method, p string, h http.HandlerFunc) { m.HandleFunc(method+" "+p, sv.write(sv.OperatorToken, h)) }
	ag := func(p string, h http.HandlerFunc) { m.HandleFunc("POST "+p, sv.write(sv.AgentToken, h)) }

	get("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "version": sv.Version, "mode": sv.S.Mode})
	})
	get("/api/v1/meta", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, service.GetVocab()) })
	get("/api/v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		{
			v, err := sv.S.Snapshot()
			respond(w, v, err)
		}
	})
	get("/api/v1/orders", sv.listOrders)
	get("/api/v1/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if ok {
			{
				v, err := sv.S.Detail(id)
				respond(w, v, err)
			}
		}
	})
	get("/api/v1/agents", func(w http.ResponseWriter, r *http.Request) {
		as, err := sv.S.Agents()
		respond(w, map[string]any{"agents": as}, err)
	})
	get("/api/v1/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		{
			v, err := sv.S.Agent(r.PathValue("id"))
			respond(w, v, err)
		}
	})
	get("/api/v1/zones", func(w http.ResponseWriter, r *http.Request) {
		zs, err := sv.S.Zones()
		respond(w, map[string]any{"zones": zs}, err)
	})
	get("/api/v1/ledger", sv.listEvents)
	get("/api/v1/ledger/verify", func(w http.ResponseWriter, r *http.Request) {
		{
			v, err := sv.S.Verify()
			respond(w, v, err)
		}
	})
	get("/api/v1/metrics", func(w http.ResponseWriter, r *http.Request) {
		wh := clampF(qf(r, "window_hours", 24), 1, 24*30)
		bm := clampF(qf(r, "bucket_minutes", 60), 5, 24*60)
		v, err := sv.S.Metrics(time.Duration(wh*float64(time.Hour)), time.Duration(bm*float64(time.Minute)))
		respond(w, v, err)
	})
	get("/api/v1/policy", func(w http.ResponseWriter, r *http.Request) {
		{
			v, err := sv.S.Policy()
			respond(w, v, err)
		}
	})
	get("/api/v1/stream", sv.stream)
	get("/api/v1/sim", func(w http.ResponseWriter, r *http.Request) {
		if sv.Sim == nil {
			writeJSON(w, 200, map[string]any{"enabled": false, "running": false, "speed": 1, "seed": 0})
			return
		}
		writeJSON(w, 200, sv.Sim.Status())
	})

	type by struct {
		By     string  `json:"by"`
		Note   string  `json:"note"`
		Reason string  `json:"reason"`
		Hours  float64 `json:"hours"`
	}
	orderOp := func(path string, fn func(id int, b by) (*service.Result, error)) {
		op("POST", path, func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathID(w, r)
			if !ok {
				return
			}
			var b by
			if !decode(w, r, &b) {
				return
			}
			res, err := fn(id, b)
			envelope(w, res, err)
		})
	}
	op("POST", "/api/v1/orders", func(w http.ResponseWriter, r *http.Request) {
		var in service.NewOrder
		if decode(w, r, &in) {
			{
				res, err := sv.S.Intake(in)
				envelope(w, res, err)
			}
		}
	})
	orderOp("/api/v1/orders/{id}/approve", func(id int, b by) (*service.Result, error) { return sv.S.Approve(id, b.By) })
	orderOp("/api/v1/orders/{id}/changes", func(id int, b by) (*service.Result, error) { return sv.S.RequestChanges(id, b.By, b.Note) })
	orderOp("/api/v1/orders/{id}/andon", func(id int, b by) (*service.Result, error) { return sv.S.PullAndon(id, b.By, b.Reason) })
	orderOp("/api/v1/orders/{id}/resume", func(id int, b by) (*service.Result, error) { return sv.S.Resume(id, b.By) })
	orderOp("/api/v1/orders/{id}/cancel", func(id int, b by) (*service.Result, error) { return sv.S.Cancel(id, b.By, b.Reason) })
	orderOp("/api/v1/orders/{id}/regression", func(id int, b by) (*service.Result, error) { return sv.S.ReportRegression(id, b.By, b.Note) })
	op("POST", "/api/v1/agents/{id}/bench", func(w http.ResponseWriter, r *http.Request) {
		var b by
		if decode(w, r, &b) {
			{
				res, err := sv.S.Bench(r.PathValue("id"), b.By, b.Reason, b.Hours)
				envelope(w, res, err)
			}
		}
	})
	op("POST", "/api/v1/agents/{id}/unbench", func(w http.ResponseWriter, r *http.Request) {
		var b by
		if decode(w, r, &b) {
			{
				res, err := sv.S.Unbench(r.PathValue("id"), b.By)
				envelope(w, res, err)
			}
		}
	})
	op("POST", "/api/v1/factory/halt", func(w http.ResponseWriter, r *http.Request) {
		var b by
		if decode(w, r, &b) {
			{
				res, err := sv.S.Halt(b.By, b.Reason)
				envelope(w, res, err)
			}
		}
	})
	op("POST", "/api/v1/factory/resume", func(w http.ResponseWriter, r *http.Request) {
		var b by
		if decode(w, r, &b) {
			{
				res, err := sv.S.ResumeFactory(b.By)
				envelope(w, res, err)
			}
		}
	})
	op("POST", "/api/v1/factory/lights", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			By          string `json:"by"`
			MaxDarkness *int   `json:"max_darkness"`
		}
		if !decode(w, r, &b) {
			return
		}
		if b.MaxDarkness == nil {
			envelope(w, nil, &service.RuleError{Code: "bad_input", Message: "max_darkness is required"})
			return
		}
		{
			res, err := sv.S.Lights(b.By, *b.MaxDarkness)
			envelope(w, res, err)
		}
	})
	op("PUT", "/api/v1/policy", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			By     string         `json:"by"`
			Policy map[string]any `json:"policy"`
		}
		if decode(w, r, &b) {
			{
				res, err := sv.S.UpdatePolicy(b.By, b.Policy)
				envelope(w, res, err)
			}
		}
	})
	op("POST", "/api/v1/sim", func(w http.ResponseWriter, r *http.Request) {
		if sv.Sim == nil {
			envelope(w, nil, &service.RuleError{Code: "not_rehearsal", Message: "the simulator only runs in rehearsal mode"})
			return
		}
		var b struct {
			Running *bool    `json:"running"`
			Speed   *float64 `json:"speed"`
		}
		if !decode(w, r, &b) {
			return
		}
		if err := sv.Sim.Set(b.Running, b.Speed); err != nil {
			envelope(w, nil, &service.RuleError{Code: "bad_input", Message: err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "action": "sim", "messages": []any{}, "data": sv.Sim.Status()})
	})

	// Agent protocol.
	ag("/api/v1/agent/claim", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Agent, Role string }
		if decode(w, r, &b) {
			{
				res, err := sv.S.Claim(b.Agent, engine.Role(b.Role))
				envelope(w, res, err)
			}
		}
	})
	ag("/api/v1/agent/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Agent   string `json:"agent"`
			WO      int    `json:"wo"`
			LeaseID string `json:"lease_id"`
		}
		if decode(w, r, &b) {
			{
				res, err := sv.S.Heartbeat(b.Agent, b.WO, b.LeaseID)
				envelope(w, res, err)
			}
		}
	})
	ag("/api/v1/agent/plan", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Agent    string   `json:"agent"`
			WO       int      `json:"wo"`
			LeaseID  string   `json:"lease_id"`
			Paths    []string `json:"paths"`
			EstHours float64  `json:"est_hours"`
			Kind     string   `json:"kind"`
		}
		if decode(w, r, &b) {
			{
				res, err := sv.S.Plan(b.Agent, b.WO, b.LeaseID, b.Paths, b.EstHours, b.Kind)
				envelope(w, res, err)
			}
		}
	})
	ag("/api/v1/agent/submit", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Agent string `json:"agent"`
			WO    int    `json:"wo"`
			service.Submission
		}
		if decode(w, r, &b) {
			{
				res, err := sv.S.Submit(b.Agent, b.WO, b.Submission)
				envelope(w, res, err)
			}
		}
	})
	ag("/api/v1/agent/inspect", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Agent string `json:"agent"`
			WO    int    `json:"wo"`
			service.InspectionIn
		}
		if decode(w, r, &b) {
			{
				res, err := sv.S.Inspect(b.Agent, b.WO, b.InspectionIn)
				envelope(w, res, err)
			}
		}
	})
	ag("/api/v1/agent/ship", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Agent string `json:"agent"`
			WO    int    `json:"wo"`
			SHA   string `json:"sha"`
			PRURL string `json:"pr_url"`
		}
		if decode(w, r, &b) {
			{
				res, err := sv.S.Ship(b.Agent, b.WO, b.SHA, b.PRURL)
				envelope(w, res, err)
			}
		}
	})

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, errBody("not_found", "no such endpoint"))
	})
	m.Handle("/", sv.console())
	return secure(m)
}

// ---------- auth ----------

func loopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if t, ok := strings.CutPrefix(h, "Bearer "); ok {
		return strings.TrimSpace(t)
	}
	return ""
}

func tokenOK(want, got string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// read: open on loopback; elsewhere any configured token is required.
func (sv *Server) read(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r) {
			t := bearer(r)
			if t == "" {
				t = r.URL.Query().Get("token") // EventSource cannot set headers
			}
			if !tokenOK(sv.OperatorToken, t) && !tokenOK(sv.AgentToken, t) {
				writeJSON(w, 401, errBody("unauthorized", "a bearer token is required off the local machine"))
				return
			}
		}
		h(w, r)
	}
}

// write: the role's token when configured; otherwise loopback only.
func (sv *Server) write(token string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case token != "":
			if !tokenOK(token, bearer(r)) && !tokenOK(sv.OperatorToken, bearer(r)) {
				writeJSON(w, 401, errBody("unauthorized", "this action needs a valid bearer token"))
				return
			}
		case !loopback(r):
			writeJSON(w, 403, errBody("forbidden", "set BAND_OPERATOR_TOKEN / BAND_AGENT_TOKEN to allow writes from other machines"))
			return
		}
		// Browsers only: refuse cross-site form posts (CSRF) to the loopback API.
		if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r) {
			writeJSON(w, 403, errBody("forbidden", "cross-origin writes are refused"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		h(w, r)
	}
}

func sameOrigin(origin string, r *http.Request) bool {
	o := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
	return o == r.Host || strings.HasPrefix(o, "localhost:5173") || strings.HasPrefix(o, "127.0.0.1:5173")
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func errBody(code, msg string) map[string]any {
	return map[string]any{"ok": false, "messages": []any{}, "error": map[string]any{"code": code, "message": msg}}
}

func respond[T any](w http.ResponseWriter, v T, err error) {
	if err != nil {
		if re, ok := service.IsRule(err); ok {
			code := 409
			if re.Code == "not_found" {
				code = 404
			}
			writeJSON(w, code, map[string]any{"ok": false, "messages": []any{}, "error": re})
			return
		}
		writeJSON(w, 500, errBody("internal", "the ledger could not answer; see server logs"))
		fmt.Printf("band: %v\n", err)
		return
	}
	writeJSON(w, 200, v)
}

func envelope(w http.ResponseWriter, r *service.Result, err error) {
	if err != nil {
		if re, ok := service.IsRule(err); ok {
			code := 409
			switch re.Code {
			case "not_found", "unknown_agent":
				code = 404
			case "bad_input":
				code = 400
			}
			writeJSON(w, code, map[string]any{"ok": false, "action": "", "messages": []any{}, "error": re})
			return
		}
		fmt.Printf("band: %v\n", err)
		writeJSON(w, 500, errBody("internal", "the operation failed; nothing was changed"))
		return
	}
	writeJSON(w, 200, r)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, 413, errBody("too_large", "request body is too large"))
		return false
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return true
	}
	if err := json.Unmarshal(b, v); err != nil {
		writeJSON(w, 400, errBody("bad_input", "body is not valid JSON: "+err.Error()))
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int, bool) {
	s := strings.TrimPrefix(strings.ToUpper(r.PathValue("id")), "WO-")
	id, err := strconv.Atoi(s)
	if err != nil || id <= 0 {
		writeJSON(w, 400, errBody("bad_input", "order id must be a positive number"))
		return 0, false
	}
	return id, true
}

func qf(r *http.Request, k string, def float64) float64 {
	if v, err := strconv.ParseFloat(r.URL.Query().Get(k), 64); err == nil {
		return v
	}
	return def
}

func qi(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return def
}

func clampF(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }

func (sv *Server) listOrders(w http.ResponseWriter, r *http.Request) {
	f := ledger.OrderFilter{Zone: r.URL.Query().Get("zone"), Query: r.URL.Query().Get("q"), Limit: qi(r, "limit", 200)}
	for _, s := range strings.Split(r.URL.Query().Get("state"), ",") {
		if st := engine.State(strings.TrimSpace(s)); st.Valid() {
			f.States = append(f.States, st)
		}
	}
	os, err := sv.S.Orders(f)
	respond(w, map[string]any{"orders": os}, err)
}

func (sv *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := ledger.EventFilter{After: int64(qi(r, "after", 0)), Before: int64(qi(r, "before", 0)), Limit: qi(r, "limit", 200),
		Kind: q.Get("kind"), Actor: q.Get("actor"), WO: qi(r, "wo", 0)}
	f.Newest = f.After == 0
	evs, err := sv.S.Ledger(f)
	respond(w, map[string]any{"events": evs}, err)
}

// ---------- console ----------

func (sv *Server) console() http.Handler {
	fsys, built := ui.FS()
	if !built {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>BAND</title><body style="background:#202328;color:#ede9e1;font:16px system-ui;padding:40px">
<h1>The console is not built yet</h1><p>Run <code>make web</code> (or <code>cd web &amp;&amp; npm ci &amp;&amp; npm run build</code>) and restart <code>band serve</code>. The API is live at <a style="color:#ffb24a" href="/api/v1/snapshot">/api/v1/snapshot</a>.</p>`)
		})
	}
	files := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(fsys, p); err == nil {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback: client routes render index.html.
		b, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			http.Error(w, "console missing", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b)
	})
}

// ---------- stream ----------

type frame struct {
	id   int64
	name string
	data []byte
}

type hub struct {
	mu   sync.Mutex
	subs map[chan frame]struct{}
}

func newHub() *hub { return &hub{subs: map[chan frame]struct{}{}} }

func (h *hub) sub() chan frame {
	c := make(chan frame, 512)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c
}

func (h *hub) unsub(c chan frame) {
	h.mu.Lock()
	delete(h.subs, c)
	h.mu.Unlock()
}

func (h *hub) publish(f frame) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- f:
		default: // a slow client misses frames; it resumes with Last-Event-ID on reconnect
		}
	}
}

// Tail polls the event table and publishes new events with their orders.
// Every writer (this process, the CLI, other servers) reaches the console
// through this one path.
func (sv *Server) Tail(ctx context.Context) {
	last := int64(0)
	if st, err := sv.S.Status(); err == nil {
		last = st.LastEventID
	}
	tick := time.NewTicker(150 * time.Millisecond)
	pulse := time.NewTicker(time.Second)
	defer tick.Stop()
	defer pulse.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-pulse.C:
			if st, err := sv.S.Status(); err == nil {
				b, _ := json.Marshal(st)
				sv.hub.publish(frame{name: "pulse", data: b})
			}
		case <-tick.C:
			frames, n, err := sv.frames(last, 500)
			if err != nil {
				continue
			}
			for _, f := range frames {
				sv.hub.publish(f)
			}
			last = n
		}
	}
}

func (sv *Server) frames(after int64, limit int) ([]frame, int64, error) {
	evs, err := sv.S.Ledger(ledger.EventFilter{After: after, Limit: limit})
	if err != nil {
		return nil, after, err
	}
	cache := map[int]*ledger.Order{}
	out := make([]frame, 0, len(evs))
	for _, e := range evs {
		var o *ledger.Order
		if e.WO > 0 {
			if c, ok := cache[e.WO]; ok {
				o = c
			} else if d, err := sv.S.Detail(e.WO); err == nil {
				o = &d.Order
				cache[e.WO] = o
			}
		}
		b, _ := json.Marshal(map[string]any{"event": e, "order": o})
		out = append(out, frame{id: e.ID, name: "ledger", data: b})
		after = e.ID
	}
	return out, after, nil
}

func (sv *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, 500, errBody("internal", "streaming unsupported"))
		return
	}
	after := int64(qi(r, "after", -1))
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			after = n
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	c := sv.hub.sub()
	defer sv.hub.unsub(c)
	send := func(f frame) error {
		if f.id > 0 {
			if _, err := fmt.Fprintf(w, "id: %d\n", f.id); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", f.name, f.data)
		fl.Flush()
		return err
	}
	fmt.Fprint(w, "retry: 2000\n\n")
	sent := after
	if after >= 0 {
		// Replay what the client missed, then continue from the live hub.
		for {
			frames, n, err := sv.frames(sent, 500)
			if err != nil || len(frames) == 0 {
				break
			}
			for _, f := range frames {
				if send(f) != nil {
					return
				}
			}
			sent = n
		}
	}
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keep.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			fl.Flush()
		case f := <-c:
			if f.id > 0 && f.id <= sent {
				continue
			}
			if send(f) != nil {
				return
			}
			if f.id > 0 {
				sent = f.id
			}
		}
	}
}

// ErrClosed is returned by Serve after shutdown.
var ErrClosed = errors.New("server closed")
