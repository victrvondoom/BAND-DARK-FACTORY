package sim

import (
	"testing"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/config"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
	"github.com/victrvondoom/band-dark-factory/internal/service"
)

func run(t *testing.T, seed uint64, hours int) (*service.Service, *Sim) {
	t.Helper()
	l, err := ledger.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	clock := NewClock(time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC))
	s := service.New(l, clock.Now, "rehearsal")
	cfg := config.Rehearsal()
	if _, err := s.Init(cfg); err != nil {
		t.Fatal(err)
	}
	m := New(s, clock, cfg, seed)
	for i := 0; i < hours*12; i++ {
		if err := m.Step(5 * time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	return s, m
}

// The whole factory runs end to end through the real service, the chain
// stays intact, and some zones earn darkness from evidence alone.
func TestRehearsalEndToEnd(t *testing.T) {
	hours := 72
	if testing.Short() {
		hours = 60
	}
	s, _ := run(t, 7, hours)
	r, err := s.Verify()
	if err != nil || !r.OK {
		t.Fatalf("chain: %+v %v", r, err)
	}
	m, err := s.Metrics(72*time.Hour, 6*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if m.Shipped < 20 {
		t.Fatalf("only %d shipped in 72h", m.Shipped)
	}
	zs, _ := s.Zones()
	dark := 0
	for _, z := range zs {
		if z.Achievable > z.Ceiling {
			t.Fatalf("zone %s achievable %d above ceiling %d", z.ID, z.Achievable, z.Ceiling)
		}
		if z.Achievable >= 3 {
			dark++
		}
	}
	if dark == 0 {
		t.Fatal("no zone earned darkness in 72 factory hours")
	}
	t.Logf("shipped=%d fpy=%.2f darkness_index=%.2f dark_zones=%d events=%d", m.Shipped, m.FPY, m.DarknessIndex, dark, r.Events)
}

// Same seed, same factory: the head of the chain is identical.
func TestRehearsalDeterministic(t *testing.T) {
	a, _ := run(t, 42, 12)
	b, _ := run(t, 42, 12)
	ra, _ := a.Verify()
	rb, _ := b.Verify()
	if ra.Head != rb.Head || ra.Events != rb.Events {
		t.Fatalf("not deterministic: %d/%s vs %d/%s", ra.Events, ra.Head, rb.Events, rb.Head)
	}
}
