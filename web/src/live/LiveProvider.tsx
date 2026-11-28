import { createContext, useContext, useEffect, useRef, useSyncExternalStore, type ReactNode } from 'react';
import { useQueryClient, type QueryClient } from '@tanstack/react-query';
import { api, API_BASE } from '../api/client';
import type { FactoryStatus, LedgerFrame, Snapshot } from '../api/types';
import { initialLiveState, liveReducer, type LiveAction, type LiveState } from './reducer';
import { throttle } from './throttle';
import { qk } from '../lib/queries';

type FrameListener = (frame: LedgerFrame) => void;

export interface LiveStore {
  getState: () => LiveState;
  subscribe: (fn: () => void) => () => void;
  dispatch: (a: LiveAction) => void;
  onFrame: (fn: FrameListener) => () => void;
  emitFrame: (f: LedgerFrame) => void;
  snapshotError: Error | null;
}

export function createLiveStore(): LiveStore {
  let state = initialLiveState;
  const subs = new Set<() => void>();
  const frameSubs = new Set<FrameListener>();
  return {
    snapshotError: null,
    getState: () => state,
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    dispatch(a) {
      const next = liveReducer(state, a);
      if (next !== state) {
        state = next;
        subs.forEach((s) => s());
      }
    },
    onFrame(fn) {
      frameSubs.add(fn);
      return () => frameSubs.delete(fn);
    },
    emitFrame(f) {
      frameSubs.forEach((s) => s(f));
    },
  };
}

const LiveContext = createContext<LiveStore | null>(null);

function seedQueries(qc: QueryClient, s: Snapshot) {
  qc.setQueryData(qk.zones, { zones: s.zones });
  qc.setQueryData(qk.agents, { agents: s.agents });
  if (s.metrics) qc.setQueryData(qk.metrics(s.metrics.window_hours || 24, 60), s.metrics);
}

const STALE_MS = 5000; // no pulse for this long → reconnecting

export function LiveProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient();
  const storeRef = useRef<LiveStore | null>(null);
  if (!storeRef.current) storeRef.current = createLiveStore();
  const store = storeRef.current;

  useEffect(() => {
    let es: EventSource | null = null;
    let cancelled = false;
    let retryTimer: ReturnType<typeof setTimeout> | null = null;
    let retryDelay = 1000;

    const refetchAggregates = throttle(() => {
      qc.invalidateQueries({ queryKey: qk.agents });
      qc.invalidateQueries({ queryKey: qk.zones });
      qc.invalidateQueries({ queryKey: ['metrics'] });
      qc.invalidateQueries({ queryKey: ['orders'] });
    }, 1500);

    const open = () => {
      if (cancelled) return;
      const after = store.getState().lastEventId;
      es = new EventSource(`${API_BASE}/stream?after=${after}`);
      es.onopen = () => {
        retryDelay = 1000;
        store.dispatch({ type: 'connection', connection: 'live' });
      };
      es.addEventListener('ledger', (ev) => {
        try {
          const frame = JSON.parse((ev as MessageEvent<string>).data) as LedgerFrame;
          store.dispatch({ type: 'ledger', frame, receivedAt: Date.now() });
          store.emitFrame(frame);
          refetchAggregates();
        } catch {
          /* malformed frame: ignore, the next snapshot heals state */
        }
      });
      es.addEventListener('pulse', (ev) => {
        try {
          const factory = JSON.parse((ev as MessageEvent<string>).data) as FactoryStatus;
          store.dispatch({ type: 'pulse', factory, receivedAt: Date.now() });
        } catch {
          /* ignore */
        }
      });
      es.onerror = () => {
        store.dispatch({ type: 'connection', connection: 'reconnecting' });
        if (es && es.readyState === EventSource.CLOSED) {
          es.close();
          es = null;
          retryTimer = setTimeout(open, retryDelay);
          retryDelay = Math.min(retryDelay * 2, 15000);
        }
        // readyState CONNECTING: the browser retries itself and sends Last-Event-ID.
      };
    };

    const load = async () => {
      try {
        const snap = await api.snapshot();
        if (cancelled) return;
        store.snapshotError = null;
        store.dispatch({ type: 'snapshot', snapshot: snap });
        seedQueries(qc, snap);
        open();
      } catch (e) {
        if (cancelled) return;
        store.snapshotError = e as Error;
        store.dispatch({ type: 'connection', connection: 'offline' });
        retryTimer = setTimeout(load, retryDelay);
        retryDelay = Math.min(retryDelay * 2, 15000);
      }
    };
    load();

    const watchdog = setInterval(() => {
      const s = store.getState();
      if (s.connection === 'live' && s.lastPulseAt && Date.now() - s.lastPulseAt > STALE_MS) {
        store.dispatch({ type: 'connection', connection: 'reconnecting' });
      }
    }, 1000);

    return () => {
      cancelled = true;
      es?.close();
      if (retryTimer) clearTimeout(retryTimer);
      clearInterval(watchdog);
      refetchAggregates.cancel();
    };
  }, [qc, store]);

  return <LiveContext.Provider value={store}>{children}</LiveContext.Provider>;
}

export function useLiveStore(): LiveStore {
  const s = useContext(LiveContext);
  if (!s) throw new Error('useLiveStore outside LiveProvider');
  return s;
}

/** Subscribe to a slice of live state. The selector must return stable references. */
export function useLive<T>(selector: (s: LiveState) => T): T {
  const store = useLiveStore();
  return useSyncExternalStore(
    store.subscribe,
    () => selector(store.getState()),
    () => selector(store.getState()),
  );
}

/** Run `fn` for every ledger frame that matches `match` (detail views refetch with this). */
export function useLedgerFrames(match: (f: LedgerFrame) => boolean, fn: (f: LedgerFrame) => void) {
  const store = useLiveStore();
  const ref = useRef({ match, fn });
  ref.current = { match, fn };
  useEffect(
    () =>
      store.onFrame((f) => {
        if (ref.current.match(f)) ref.current.fn(f);
      }),
    [store],
  );
}
