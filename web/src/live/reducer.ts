// Pure live-store reducer: snapshot + SSE frames → floor state. No I/O here.
import type { FactoryStatus, LedgerEvent, LedgerFrame, Order, Snapshot } from '../api/types';

export const TAPE_SIZE = 300;

export type Connection = 'connecting' | 'live' | 'reconnecting' | 'offline';

export interface LiveState {
  ready: boolean;
  factory: FactoryStatus | null;
  /** All orders the floor knows about, keyed by id. */
  orders: Record<number, Order>;
  /** Ring buffer of the newest ledger events, ascending by id. */
  tape: LedgerEvent[];
  lastEventId: number;
  connection: Connection;
  lastPulseAt: number; // wall-clock ms of the last pulse/ledger frame, 0 = never
}

export type LiveAction =
  | { type: 'snapshot'; snapshot: Snapshot }
  | { type: 'ledger'; frame: LedgerFrame; receivedAt?: number }
  | { type: 'pulse'; factory: FactoryStatus; receivedAt?: number }
  | { type: 'connection'; connection: Connection };

export const initialLiveState: LiveState = {
  ready: false,
  factory: null,
  orders: {},
  tape: [],
  lastEventId: 0,
  connection: 'connecting',
  lastPulseAt: 0,
};

/** Append events to an ascending ring buffer, dropping duplicates and keeping the newest `size`. */
export function appendTape(tape: LedgerEvent[], events: LedgerEvent[], size = TAPE_SIZE): LedgerEvent[] {
  if (events.length === 0) return tape;
  const lastId = tape.length ? tape[tape.length - 1].id : 0;
  const fresh = events.filter((e) => e.id > lastId);
  if (fresh.length === 0) return tape;
  const next = tape.concat(fresh);
  return next.length > size ? next.slice(next.length - size) : next;
}

/** Merge an order by id, keeping the newer copy when updated_at says so. */
export function mergeOrder(orders: Record<number, Order>, order: Order): Record<number, Order> {
  const prev = orders[order.id];
  if (prev && prev.updated_at && order.updated_at && order.updated_at < prev.updated_at) return orders;
  return { ...orders, [order.id]: order };
}

export function liveReducer(state: LiveState, action: LiveAction): LiveState {
  switch (action.type) {
    case 'snapshot': {
      const s = action.snapshot;
      const orders: Record<number, Order> = {};
      for (const o of s.orders ?? []) orders[o.id] = o;
      const tape = appendTape([], [...(s.tape ?? [])].sort((a, b) => a.id - b.id));
      return {
        ...state,
        ready: true,
        factory: s.factory,
        orders,
        tape,
        lastEventId: Math.max(s.factory?.last_event_id ?? 0, tape.length ? tape[tape.length - 1].id : 0),
      };
    }
    case 'ledger': {
      const { event, order } = action.frame;
      if (event.id <= state.lastEventId && !order) return state;
      const tape = appendTape(state.tape, [event]);
      const orders = order ? mergeOrder(state.orders, order) : state.orders;
      const lastEventId = Math.max(state.lastEventId, event.id);
      const factory =
        state.factory && lastEventId > state.factory.last_event_id
          ? { ...state.factory, last_event_id: lastEventId }
          : state.factory;
      return {
        ...state,
        tape,
        orders,
        lastEventId,
        factory,
        connection: 'live',
        lastPulseAt: action.receivedAt ?? state.lastPulseAt,
      };
    }
    case 'pulse': {
      const f = action.factory;
      return {
        ...state,
        // The stream cursor (lastEventId) only advances on ledger frames we actually received,
        // so a reconnect never skips events the pulse merely announced.
        factory: f,
        connection: 'live',
        lastPulseAt: action.receivedAt ?? state.lastPulseAt,
      };
    }
    case 'connection':
      if (state.connection === action.connection) return state;
      return { ...state, connection: action.connection };
  }
}

/** Should a ledger frame cause a detail view for this order to refetch? */
export function frameTouchesOrder(frame: LedgerFrame, orderId: number): boolean {
  return frame.event.wo === orderId || frame.order?.id === orderId;
}

/** Should a ledger frame cause a detail view for this agent to refetch? */
export function frameTouchesAgent(frame: LedgerFrame, agentId: string): boolean {
  if (frame.event.actor === agentId) return true;
  const o = frame.order;
  if (o && (o.builder === agentId || o.inspector === agentId || o.planner === agentId || o.lease_holder === agentId))
    return true;
  const d = frame.event.data ?? {};
  return d.agent === agentId;
}
