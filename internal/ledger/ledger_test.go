package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

var t0 = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func open(t *testing.T) (*Ledger, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "l.sqlite")
	l, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, p
}

func TestChainAppendVerify(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		if err := l.Tx(ctx, func(tx *Tx) error {
			_, err := tx.Append(t0.Add(time.Duration(i)*time.Minute), i%5, "oboe", "order.test", fmt.Sprintf("event %d", i), map[string]int{"i": i})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := l.Verify(ctx, t0)
	if err != nil || !r.OK || r.Events != 50 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestEventsAreAppendOnly(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	_ = l.Tx(ctx, func(tx *Tx) error { _, err := tx.Append(t0, 1, "a", "k", "s", nil); return err })
	err := l.Tx(ctx, func(tx *Tx) error { _, err := tx.tx.Exec(`UPDATE events SET summary='forged'`); return err })
	if err == nil {
		t.Fatal("UPDATE on events must be refused by the trigger")
	}
	err = l.Tx(ctx, func(tx *Tx) error { _, err := tx.tx.Exec(`DELETE FROM events`); return err })
	if err == nil {
		t.Fatal("DELETE on events must be refused by the trigger")
	}
}

// Tampering that bypasses the trigger (dropping it with raw SQL) is still caught by the chain.
func TestVerifyCatchesTampering(t *testing.T) {
	l, p := open(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		_ = l.Tx(ctx, func(tx *Tx) error { _, err := tx.Append(t0, 1, "a", "k", fmt.Sprint(i), nil); return err })
	}
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TRIGGER events_no_update; UPDATE events SET summary='forged' WHERE id=3`); err != nil {
		t.Fatal(err)
	}
	r, _ := l.Verify(ctx, t0)
	if r.OK || r.BrokenAt != 3 {
		t.Fatalf("tampering not detected: %+v", r)
	}
}

// Many concurrent writers must never fork the chain or lose an event.
func TestConcurrentWritersKeepChain(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	const workers, each = 16, 25
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				if err := l.Tx(ctx, func(tx *Tx) error {
					_, err := tx.Append(t0, w, fmt.Sprint("agent", w), "stress", "", nil)
					return err
				}); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	r, _ := l.Verify(ctx, t0)
	if !r.OK || r.Events != workers*each {
		t.Fatalf("%+v", r)
	}
}

func TestOrderRoundTrip(t *testing.T) {
	l, _ := open(t)
	ctx := context.Background()
	var id int
	err := l.Tx(ctx, func(tx *Tx) error {
		var err error
		id, err = tx.InsertOrder(Order{Title: "Paginate invoices", Kind: "feature", State: "QUEUED", Paths: []string{"api/"},
			CreatedAt: At(t0), UpdatedAt: At(t0), EnteredStateAt: At(t0)})
		if err != nil {
			return err
		}
		o, err := tx.Order(id)
		if err != nil {
			return err
		}
		o.State, o.Zones, o.Darkness = "PLANNED", []string{"api"}, 3
		return tx.SaveOrder(o)
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Tx(ctx, func(tx *Tx) error {
		o, err := tx.Order(id)
		if err != nil || o.State != "PLANNED" || o.Zones[0] != "api" || o.Ref != "WO-1" || o.Station != "plan" {
			t.Fatalf("%+v %v", o, err)
		}
		return nil
	})
}
