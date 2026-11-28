package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/config"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
	"github.com/victrvondoom/band-dark-factory/internal/service"
)

type env struct {
	t  *testing.T
	h  http.Handler
	sv *Server
}

func setup(t *testing.T) *env {
	l, err := ledger.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	now := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	s := service.New(l, func() time.Time { return now }, "live")
	if _, err := s.Init(config.Rehearsal()); err != nil {
		t.Fatal(err)
	}
	sv := New(s)
	return &env{t: t, h: sv.Handler(), sv: sv}
}

func (e *env) call(method, path string, body any, remote string) (int, map[string]any) {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

const local = "127.0.0.1:5000"

func (e *env) ok(method, path string, body any) map[string]any {
	code, out := e.call(method, path, body, local)
	if code != 200 {
		e.t.Fatalf("%s %s → %d %v", method, path, code, out)
	}
	return out
}

func lease(out map[string]any) string {
	d, _ := out["data"].(map[string]any)
	s, _ := d["lease_id"].(string)
	return s
}

// One order through the whole agent protocol over HTTP, with a human gate.
func TestAgentProtocolOverHTTP(t *testing.T) {
	e := setup(t)
	out := e.ok("POST", "/api/v1/orders", map[string]any{"title": "Partial refunds", "kind": "feature"})
	id := int(out["order"].(map[string]any)["id"].(float64))

	c := e.ok("POST", "/api/v1/agent/claim", map[string]any{"agent": "oboe", "role": "architect"})
	e.ok("POST", "/api/v1/agent/plan", map[string]any{"agent": "oboe", "wo": id, "lease_id": lease(c), "paths": []string{"services/payments/refunds.go"}, "est_hours": 2})

	// The ledger picks the builder; find who got it.
	var builder string
	for _, a := range []string{"bassoon", "cello", "marimba", "oboe", "sitar", "tabla"} {
		c = e.ok("POST", "/api/v1/agent/claim", map[string]any{"agent": a, "role": "builder"})
		if c["order"] != nil {
			builder = a
			break
		}
	}
	if builder == "" {
		t.Fatal("nobody was dispatched the order")
	}
	// A stale lease is refused with 409.
	if code, _ := e.call("POST", "/api/v1/agent/heartbeat", map[string]any{"agent": builder, "wo": id, "lease_id": "ls_forged"}, local); code != 409 {
		t.Fatalf("forged lease accepted: %d", code)
	}
	sub := map[string]any{"agent": builder, "wo": id, "lease_id": lease(c), "sha": "a1b2c3d4e5f6a7b8", "touched_paths": []string{"services/payments/refunds.go"},
		"lines_added": 80, "lines_removed": 4, "tests_run": 40, "tests_passed": 40, "evidence_hash": "sha256:" + strings.Repeat("cd", 32), "summary": "partial refunds"}
	out = e.ok("POST", "/api/v1/agent/submit", sub)
	if st := out["order"].(map[string]any)["state"]; st != "INSPECTING" {
		t.Fatalf("after submit: %v", st)
	}
	d := e.ok("GET", "/api/v1/orders/"+itoa(id), nil)
	inspector := d["inspector"].(string)
	c = e.ok("POST", "/api/v1/agent/claim", map[string]any{"agent": inspector, "role": "inspector"})
	out = e.ok("POST", "/api/v1/agent/inspect", map[string]any{"agent": inspector, "wo": id, "lease_id": lease(c), "verdict": "pass", "scenarios_run": 12, "scenarios_passed": 12})
	// Payments' ceiling is Dim, so a human must sign.
	if st := out["order"].(map[string]any)["state"]; st != "AWAITING_HUMAN" {
		t.Fatalf("payments must wait for a human, got %v", st)
	}
	// Writes from another machine without a token are refused.
	if code, _ := e.call("POST", "/api/v1/orders/"+itoa(id)+"/approve", map[string]any{"by": "mallory"}, "10.0.0.9:1"); code != 403 {
		t.Fatalf("remote write allowed: %d", code)
	}
	e.ok("POST", "/api/v1/orders/"+itoa(id)+"/approve", map[string]any{"by": "ines"})
	d = e.ok("GET", "/api/v1/orders/"+itoa(id), nil)
	att := d["attestation"].(map[string]any)
	if att["valid"] != true || att["sha"] != "a1b2c3d4e5f6a7b8" {
		t.Fatalf("attestation %v", att)
	}
	// Shipping a different commit than the attested one is refused.
	if code, _ := e.call("POST", "/api/v1/agent/ship", map[string]any{"agent": "x", "wo": id, "sha": "deadbeef"}, local); code != 409 {
		t.Fatalf("mismatched sha shipped: %d", code)
	}
	e.ok("POST", "/api/v1/agent/ship", map[string]any{"agent": "integrator", "wo": id, "sha": "a1b2c3d4e5f6a7b8"})
	v := e.ok("GET", "/api/v1/ledger/verify", nil)
	if v["ok"] != true {
		t.Fatalf("chain %v", v)
	}
}

func TestTokens(t *testing.T) {
	e := setup(t)
	e.sv.OperatorToken = "op-secret-token-123"
	e.h = e.sv.Handler()
	if code, _ := e.call("GET", "/api/v1/snapshot", nil, "10.0.0.9:1"); code != 401 {
		t.Fatalf("remote read without token: %d", code)
	}
	if code, _ := e.call("POST", "/api/v1/factory/halt", map[string]any{"reason": "x"}, local); code != 401 {
		t.Fatalf("write without token when one is set: %d", code)
	}
	r := httptest.NewRequest("POST", "/api/v1/factory/halt", strings.NewReader(`{"reason":"drill"}`))
	r.RemoteAddr = "10.0.0.9:1"
	r.Header.Set("Authorization", "Bearer op-secret-token-123")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("token write refused: %d %s", w.Code, w.Body)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
