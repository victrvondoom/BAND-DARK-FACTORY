import { describe, expect, it } from 'vitest';
import type { FactoryStatus, LedgerEvent, Order, Snapshot } from '../api/types';
import { appendTape, frameTouchesAgent, frameTouchesOrder, initialLiveState, liveReducer, mergeOrder } from './reducer';

// Minimal builders for test inputs (test-only; never used by the app).
const ev = (id: number, over: Partial<LedgerEvent> = {}): LedgerEvent => ({
  id, at: '2026-01-01T00:00:00Z', wo: 0, actor: 'x', kind: 'k', summary: '', data: {}, prev_hash: '', hash: String(id), ...over,
});
const order = (id: number, over: Partial<Order> = {}) => ({ id, updated_at: '2026-01-01T00:00:00Z', state: 'QUEUED', ...over }) as Order;
const factory = (last: number) => ({ last_event_id: last }) as FactoryStatus;

describe('appendTape', () => {
  it('appends ascending and drops duplicates', () => {
    const t = appendTape([ev(1), ev(2)], [ev(2), ev(3)]);
    expect(t.map((e) => e.id)).toEqual([1, 2, 3]);
  });
  it('keeps only the newest N', () => {
    const t = appendTape([], [ev(1), ev(2), ev(3), ev(4)], 3);
    expect(t.map((e) => e.id)).toEqual([2, 3, 4]);
  });
  it('returns the same reference when nothing is new', () => {
    const tape = [ev(5)];
    expect(appendTape(tape, [ev(4), ev(5)])).toBe(tape);
  });
});

describe('mergeOrder', () => {
  it('replaces by id', () => {
    const m = mergeOrder({ 1: order(1) }, order(1, { state: 'BUILDING', updated_at: '2026-01-02T00:00:00Z' }));
    expect(m[1].state).toBe('BUILDING');
  });
  it('ignores an older copy', () => {
    const cur = { 1: order(1, { state: 'SHIPPED', updated_at: '2026-01-03T00:00:00Z' }) };
    expect(mergeOrder(cur, order(1, { state: 'BUILDING', updated_at: '2026-01-02T00:00:00Z' }))).toBe(cur);
  });
});

describe('liveReducer', () => {
  const snap = { factory: factory(10), orders: [order(1), order(2)], tape: [ev(10), ev(9)], zones: [], agents: [] } as unknown as Snapshot;

  it('loads a snapshot and takes the stream cursor from it', () => {
    const s = liveReducer(initialLiveState, { type: 'snapshot', snapshot: snap });
    expect(s.ready).toBe(true);
    expect(Object.keys(s.orders)).toHaveLength(2);
    expect(s.tape.map((e) => e.id)).toEqual([9, 10]);
    expect(s.lastEventId).toBe(10);
  });

  it('merges ledger frames: order by id, event onto the tape, cursor forward', () => {
    let s = liveReducer(initialLiveState, { type: 'snapshot', snapshot: snap });
    s = liveReducer(s, { type: 'ledger', frame: { event: ev(11, { wo: 3 }), order: order(3, { state: 'PLANNED' }) } });
    expect(s.orders[3].state).toBe('PLANNED');
    expect(s.tape.at(-1)!.id).toBe(11);
    expect(s.lastEventId).toBe(11);
    expect(s.factory!.last_event_id).toBe(11);
    expect(s.connection).toBe('live');
  });

  it('ignores a replayed event with no order', () => {
    const s = liveReducer(initialLiveState, { type: 'snapshot', snapshot: snap });
    expect(liveReducer(s, { type: 'ledger', frame: { event: ev(10), order: null } })).toBe(s);
  });

  it('pulse replaces factory status but does not advance the stream cursor', () => {
    let s = liveReducer(initialLiveState, { type: 'snapshot', snapshot: snap });
    s = liveReducer(s, { type: 'pulse', factory: factory(50) });
    expect(s.factory!.last_event_id).toBe(50);
    expect(s.lastEventId).toBe(10);
  });

  it('connection changes are idempotent', () => {
    const s = liveReducer(initialLiveState, { type: 'connection', connection: 'connecting' });
    expect(s).toBe(initialLiveState);
  });
});

describe('frame matching', () => {
  it('matches orders by event.wo or order.id', () => {
    expect(frameTouchesOrder({ event: ev(1, { wo: 7 }), order: null }, 7)).toBe(true);
    expect(frameTouchesOrder({ event: ev(1), order: order(7) }, 7)).toBe(true);
    expect(frameTouchesOrder({ event: ev(1, { wo: 8 }), order: null }, 7)).toBe(false);
  });
  it('matches agents by actor, order roles or data.agent', () => {
    expect(frameTouchesAgent({ event: ev(1, { actor: 'oboe' }), order: null }, 'oboe')).toBe(true);
    expect(frameTouchesAgent({ event: ev(1), order: order(1, { builder: 'oboe' }) }, 'oboe')).toBe(true);
    expect(frameTouchesAgent({ event: ev(1, { data: { agent: 'oboe' } }), order: null }, 'oboe')).toBe(true);
    expect(frameTouchesAgent({ event: ev(1), order: null }, 'oboe')).toBe(false);
  });
});
