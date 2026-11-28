package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
)

func jsonUnmarshal(b []byte, v any) error {
	if len(b) == 0 {
		return fmt.Errorf("empty")
	}
	return json.Unmarshal(b, v)
}

// Tick runs the factory clock once: unbench rested agents, apply the clock
// rules (lost leases, stuck builds, human wait, soak) to every open or
// soaking order, then dispatch. It is safe to call from many processes.
func (s *Service) Tick() (*Result, error) {
	r := newResult("tick")
	now := s.now()
	err := s.tx(func(tx *ledger.Tx) error {
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		as, err := tx.Agents()
		if err != nil {
			return err
		}
		unbenched := false
		for _, a := range as {
			if !a.BenchedUntil.IsZero() && !now.Before(a.BenchedUntil.Time) {
				if err := tx.SetBench(a.ID, ledger.Stamp{}, ""); err != nil {
					return err
				}
				_ = tx.SetMeta("breaker_reset."+a.ID, now.Format(time.RFC3339Nano))
				if err := event(tx, now, 0, "ledger", "agent.unbenched", fmt.Sprintf("%s is back on the floor", a.Name), map[string]any{"agent": a.ID}); err != nil {
					return err
				}
				unbenched = true
			}
		}
		if unbenched {
			if err := s.refreshLights(tx, now, "ledger"); err != nil {
				return err
			}
		}
		os, err := tx.Orders(ledger.OrderFilter{States: []engine.State{engine.Queued, engine.Dispatched, engine.Building,
			engine.Inspecting, engine.AwaitingHuman, engine.Shipped}, Limit: 2000})
		if err != nil {
			return err
		}
		for i := range os {
			o := os[i]
			if o.State == engine.Queued {
				if o.LeaseHolder != "" && !o.LeaseExpiresAt.IsZero() && !now.Before(o.LeaseExpiresAt.Time) {
					holder := o.LeaseHolder
					clearLease(&o)
					o.UpdatedAt = ledger.At(now)
					if err := tx.SaveOrder(o); err != nil {
						return err
					}
					if err := event(tx, now, o.ID, "ledger", "order.lease_expired", fmt.Sprintf("%s let the planning lease on WO-%d lapse", holder, o.ID), nil); err != nil {
						return err
					}
				}
				continue
			}
			t := engine.CheckClock(engine.OrderClock{State: o.State, EnteredAt: o.EnteredStateAt.Time, LeaseExpiresAt: o.LeaseExpiresAt.Time,
				StartedAt: o.StartedAt.Time, ShippedAt: o.ShippedAt.Time, EstHours: o.EstHours, Handoffs: o.Handoffs, Escalated: o.Escalated}, p, now)
			if err := s.applyTick(tx, r, &o, t, p, now); err != nil {
				return err
			}
		}
		return s.dispatchAll(tx, r, now)
	})
	return r, err
}

func (s *Service) applyTick(tx *ledger.Tx, r *Result, o *ledger.Order, t engine.Tick, p engine.Policy, now time.Time) error {
	holder := o.LeaseHolder
	// An offer nobody claimed is not abandoned work: withdraw it without a
	// handoff or a failure, so busy agents are never benched for being busy.
	if o.LeaseID == "" && (t.Action == engine.ActAndon || t.Action == engine.ActRequeue || t.Action == engine.ActReinspect) {
		if o.State == engine.Building && o.Builder != "" {
			// A rework offer to the original builder: open it to the band instead.
			o.PastBuilders = addUnique(o.PastBuilders, o.Builder)
		}
		if o.State == engine.Inspecting {
			o.Inspector = ""
		} else {
			if err := move(o, engine.Planned, now); err != nil {
				return err
			}
			o.Builder = ""
		}
		clearLease(o)
		o.UpdatedAt = ledger.At(now)
		if err := tx.SaveOrder(*o); err != nil {
			return err
		}
		return event(tx, now, o.ID, "ledger", "order.offer_withdrawn", fmt.Sprintf("WO-%d offer to %s withdrawn: not claimed in time", o.ID, holder),
			map[string]any{"agent": holder})
	}
	switch t.Action {
	case engine.ActNone:
		return nil
	case engine.ActAndon:
		if err := s.addOutcome(tx, r, holder, o.ID, engine.OutAbandoned, now); err != nil {
			return err
		}
		return s.stopLine(tx, r, o, "ledger", t.Reason, now)
	case engine.ActRequeue:
		o.Handoffs++
		if err := move(o, engine.Planned, now); err != nil {
			return err
		}
		if o.Builder == "" {
			o.Builder = holder
		}
		o.PastBuilders = addUnique(o.PastBuilders, holder)
		o.Builder = ""
		clearLease(o)
		if err := tx.SaveOrder(*o); err != nil {
			return err
		}
		if err := s.addOutcome(tx, r, holder, o.ID, engine.OutAbandoned, now); err != nil {
			return err
		}
		return event(tx, now, o.ID, "ledger", "order.lease_expired", fmt.Sprintf("WO-%d taken back from %s: %s", o.ID, holder, t.Reason),
			map[string]any{"agent": holder, "handoffs": o.Handoffs, "reason": t.Reason})
	case engine.ActReinspect:
		o.Handoffs++
		o.Inspector = ""
		clearLease(o)
		o.UpdatedAt = ledger.At(now)
		if err := tx.SaveOrder(*o); err != nil {
			return err
		}
		if err := s.addOutcome(tx, r, holder, o.ID, engine.OutAbandoned, now); err != nil {
			return err
		}
		return event(tx, now, o.ID, "ledger", "order.lease_expired", fmt.Sprintf("WO-%d inspection taken back from %s", o.ID, holder),
			map[string]any{"agent": holder, "handoffs": o.Handoffs})
	case engine.ActEscalate:
		o.Escalated = true
		o.UpdatedAt = ledger.At(now)
		if err := tx.SaveOrder(*o); err != nil {
			return err
		}
		r.say("human", "WO-%d has waited %gh for a human: %s", o.ID, p.HumanSLAHours, o.Title)
		return event(tx, now, o.ID, "ledger", "order.escalated", fmt.Sprintf("WO-%d escalated: %s", o.ID, t.Reason), nil)
	case engine.ActRecord:
		return s.record(tx, r, o, p, now)
	}
	return nil
}

// record credits a soaked delivery to its builder's trust.
func (s *Service) record(tx *ledger.Tx, r *Result, o *ledger.Order, p engine.Policy, now time.Time) error {
	if err := move(o, engine.Recorded, now); err != nil {
		return err
	}
	if err := tx.SaveOrder(*o); err != nil {
		return err
	}
	clean := engine.IsClean(o.Submissions, o.HumanChanges)
	b, err := s.band(tx, now)
	if err != nil {
		return err
	}
	t := b.trust[o.Builder]
	if t == nil {
		t = map[string]engine.Trust{}
	}
	ch := engine.OnRecord(t, o.Zones, clean, p)
	kind := engine.OutDelivered
	if clean {
		kind = engine.OutClean
	}
	if err := s.addOutcome(tx, r, o.Builder, o.ID, kind, now); err != nil {
		return err
	}
	word := "with rework"
	if clean {
		word = "clean"
	}
	if err := event(tx, now, o.ID, "ledger", "order.recorded",
		fmt.Sprintf("WO-%d survived the soak; %s credited (%s)", o.ID, o.Builder, word),
		map[string]any{"clean": clean, "builder": o.Builder, "zones": o.Zones}); err != nil {
		return err
	}
	for _, c := range ch {
		r.say("floor", "%s earned %s in %s.", o.Builder, engine.TrustNames[c.To], c.Zone)
	}
	return s.saveTrustChanges(tx, o.Builder, t, ch, o.ID, now)
}

// dispatchAll assigns planned orders to builders and submitted orders to inspectors.
func (s *Service) dispatchAll(tx *ledger.Tx, r *Result, now time.Time) error {
	if h, _, err := s.halted(tx); err != nil || h {
		return err
	}
	p, err := s.policy(tx)
	if err != nil {
		return err
	}
	planned, err := tx.Orders(ledger.OrderFilter{States: []engine.State{engine.Planned}, Limit: 2000})
	if err != nil {
		return err
	}
	sortOrdersForDispatch(planned)
	if len(planned) > 0 {
		b, err := s.band(tx, now)
		if err != nil {
			return err
		}
		_, _, ceil, risk, err := zoneMaps(tx)
		if err != nil {
			return err
		}
		for i := range planned {
			o := planned[i]
			d := engine.DispatchBuilder(b.facts, engine.Job{Order: o.ID, Zones: o.Zones, Ceilings: ceil, ZoneRisk: risk,
				Urgent: o.Priority == 0, PastBuilders: o.PastBuilders, Rework: o.Rework}, p)
			if d.Picked == "" {
				// Record why it waits only when the reason changes, so the tape stays readable.
				prev := ""
				var last engine.Decision
				if jsonUnmarshal(o.Dispatch, &last) == nil {
					prev = last.Summary
				}
				if prev != d.Summary {
					o.Dispatch = mustJSON(dispatchRecord(d, now))
					o.UpdatedAt = ledger.At(now)
					if err := tx.SaveOrder(o); err != nil {
						return err
					}
				}
				continue
			}
			if err := move(&o, engine.Dispatched, now); err != nil {
				return err
			}
			o.Builder, o.LeaseHolder, o.LeaseID = d.Picked, d.Picked, ""
			o.LeaseExpiresAt = ledger.At(now.Add(minutes(p.OfferMinutes)))
			o.Dispatch = mustJSON(dispatchRecord(d, now))
			if err := tx.SaveOrder(o); err != nil {
				return err
			}
			b.byID[d.Picked].WIP++
			r.say("agent:"+d.Picked, "WO-%d is yours: %s", o.ID, o.Title)
			if err := event(tx, now, o.ID, "ledger", "order.dispatched", d.Summary, map[string]any{"agent": d.Picked, "role": "builder"}); err != nil {
				return err
			}
		}
	}
	waiting, err := tx.Orders(ledger.OrderFilter{States: []engine.State{engine.Inspecting}, Limit: 2000})
	if err != nil {
		return err
	}
	sortOrdersForDispatch(waiting)
	for i := range waiting {
		if waiting[i].LeaseHolder != "" {
			continue
		}
		if err := s.dispatchInspector(tx, r, &waiting[i], now); err != nil {
			return err
		}
	}
	return nil
}

// DispatchRecord is a decision as stored and shown in "why".
type DispatchRecord struct {
	engine.Decision
	At ledger.Stamp `json:"at"`
}

func dispatchRecord(d engine.Decision, now time.Time) DispatchRecord {
	return DispatchRecord{Decision: d, At: ledger.At(now)}
}

func (s *Service) dispatchInspector(tx *ledger.Tx, r *Result, o *ledger.Order, now time.Time) error {
	if h, _, err := s.halted(tx); err != nil || h {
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
	d := engine.DispatchInspector(b.facts, engine.Job{Order: o.ID, Zones: o.Zones, BuilderID: o.Builder, BuilderVendor: b.vendor(o.Builder)}, p)
	o.InspectorDispatch = mustJSON(dispatchRecord(d, now))
	if d.Picked == "" {
		o.UpdatedAt = ledger.At(now)
		return tx.SaveOrder(*o)
	}
	o.Inspector, o.LeaseHolder, o.LeaseID = d.Picked, d.Picked, ""
	o.LeaseExpiresAt = ledger.At(now.Add(minutes(p.OfferMinutes)))
	o.UpdatedAt = ledger.At(now)
	if err := tx.SaveOrder(*o); err != nil {
		return err
	}
	r.say("agent:"+d.Picked, "Inspect WO-%d: %s", o.ID, o.Title)
	return event(tx, now, o.ID, "ledger", "order.dispatched", d.Summary, map[string]any{"agent": d.Picked, "role": "inspector"})
}

// ---------- factory controls ----------

// Halt stops all dispatch; agents are told to stop at their next heartbeat.
func (s *Service) Halt(by, reason string) (*Result, error) {
	r := newResult("halt")
	now := s.now()
	by = actor(by, "operator")
	if strings.TrimSpace(reason) == "" {
		return nil, refuse("bad_input", "say why the factory is stopping")
	}
	err := s.tx(func(tx *ledger.Tx) error {
		if h, _, err := s.halted(tx); err != nil {
			return err
		} else if h {
			return refuse("bad_state", "the factory is already halted")
		}
		if err := tx.SetMeta("factory.halted", "1"); err != nil {
			return err
		}
		if err := tx.SetMeta("factory.halt_reason", clip(reason, 300)); err != nil {
			return err
		}
		r.say("andon", "Factory halted by %s: %s", by, reason)
		return event(tx, now, 0, by, "factory.halted", fmt.Sprintf("Factory halted by %s: %s", by, clip(reason, 200)), nil)
	})
	return r, err
}

// ResumeFactory restarts dispatch.
func (s *Service) ResumeFactory(by string) (*Result, error) {
	r := newResult("resume_factory")
	now := s.now()
	by = actor(by, "operator")
	err := s.tx(func(tx *ledger.Tx) error {
		if h, _, err := s.halted(tx); err != nil {
			return err
		} else if !h {
			return refuse("bad_state", "the factory is running")
		}
		_ = tx.SetMeta("factory.halted", "0")
		_ = tx.SetMeta("factory.halt_reason", "")
		r.say("floor", "Factory running again (%s).", by)
		return event(tx, now, 0, by, "factory.resumed", fmt.Sprintf("Factory resumed by %s", by), nil)
	})
	return r, err
}

// UpdatePolicy applies a validated patch and records it.
func (s *Service) UpdatePolicy(by string, patch map[string]any) (*Result, error) {
	r := newResult("policy")
	now := s.now()
	by = actor(by, "operator")
	if len(patch) == 0 {
		return nil, refuse("bad_input", "nothing to change")
	}
	err := s.tx(func(tx *ledger.Tx) error {
		p, err := s.policy(tx)
		if err != nil {
			return err
		}
		q, err := p.ApplyPatch(patch)
		if err != nil {
			return &RuleError{Code: "bad_policy", Message: err.Error()}
		}
		if err := s.savePolicy(tx, q); err != nil {
			return err
		}
		var keys []string
		for k := range patch {
			keys = append(keys, k)
		}
		kind, summary := "policy.changed", fmt.Sprintf("%s changed %s", by, strings.Join(sortedStrings(keys), ", "))
		if len(patch) == 1 && patch["max_darkness"] != nil {
			kind = "factory.lights"
			summary = fmt.Sprintf("%s set the master light switch to %s", by, engine.DarknessNames[q.MaxDarkness])
		}
		if err := event(tx, now, 0, by, kind, summary, map[string]any{"patch": patch}); err != nil {
			return err
		}
		r.say("floor", "%s.", summary)
		r.Data = q
		return s.refreshLights(tx, now, by)
	})
	return r, err
}

// Lights sets the master light switch.
func (s *Service) Lights(by string, level int) (*Result, error) {
	return s.UpdatePolicy(by, map[string]any{"max_darkness": float64(level)})
}

// Bench takes an agent off the floor (hours 0 = 24h).
func (s *Service) Bench(id, by, reason string, hours float64) (*Result, error) {
	r := newResult("bench")
	now := s.now()
	by = actor(by, "operator")
	if hours <= 0 {
		hours = 24
	}
	if hours > 720 {
		return nil, refuse("bad_input", "hours must be at most 720")
	}
	err := s.tx(func(tx *ledger.Tx) error {
		a, err := tx.Agent(id)
		if err != nil {
			return refuse("not_found", "%q is not in the band", id)
		}
		until := now.Add(time.Duration(hours * float64(time.Hour)))
		reason = actor(reason, "benched by "+by)
		if err := tx.SetBench(id, ledger.At(until), reason); err != nil {
			return err
		}
		if err := event(tx, now, 0, by, "agent.benched", fmt.Sprintf("%s benched by %s: %s", a.Name, by, clip(reason, 200)),
			map[string]any{"agent": id, "until": until.Format(time.RFC3339)}); err != nil {
			return err
		}
		return s.refreshLights(tx, now, by)
	})
	return r, err
}

// Unbench returns an agent to the floor.
func (s *Service) Unbench(id, by string) (*Result, error) {
	r := newResult("unbench")
	now := s.now()
	by = actor(by, "operator")
	err := s.tx(func(tx *ledger.Tx) error {
		a, err := tx.Agent(id)
		if err != nil {
			return refuse("not_found", "%q is not in the band", id)
		}
		if a.BenchedUntil.IsZero() {
			return refuse("bad_state", "%s is not benched", a.Name)
		}
		if err := tx.SetBench(id, ledger.Stamp{}, ""); err != nil {
			return err
		}
		_ = tx.SetMeta("breaker_reset."+id, now.Format(time.RFC3339Nano))
		if err := event(tx, now, 0, by, "agent.unbenched", fmt.Sprintf("%s returned %s to the floor", by, a.Name), map[string]any{"agent": id}); err != nil {
			return err
		}
		return s.refreshLights(tx, now, by)
	})
	return r, err
}

func sortedStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}
