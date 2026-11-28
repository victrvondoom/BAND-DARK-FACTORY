import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { ShieldCheck, ShieldAlert } from 'lucide-react';
import { api } from '../../api/client';
import type { ChainReport, LedgerEvent } from '../../api/types';
import { fmtDateTime, fmtInt, shortHash } from '../../lib/format';
import { qk } from '../../lib/queries';
import { useLive } from '../../live/LiveProvider';
import { ErrorState, Loading } from '../../ui/States';
import { useAction } from '../../ui/useAction';
import { EventList } from './EventList';

const PAGE = 200;

export default function LedgerView() {
  const [params, setParams] = useSearchParams();
  const kind = params.get('kind') ?? '';
  const actor = params.get('actor') ?? '';
  const woRaw = params.get('wo') ?? '';
  const wo: number | '' = woRaw && /^\d+$/.test(woRaw) ? Number(woRaw) : '';
  const [older, setOlder] = useState<LedgerEvent[]>([]);
  const [report, setReport] = useState<ChainReport | null>(null);
  const filters = { kind, actor, wo, limit: PAGE };

  // Newest page (the API returns the newest `limit`, ascending); live tape events extend it.
  const base = useQuery({
    queryKey: qk.ledger(filters),
    queryFn: () => api.ledger(filters),
    staleTime: Infinity,
  });
  const tape = useLive((s) => s.tape);

  const events = useMemo(() => {
    const fetched = base.data?.events ?? [];
    const maxId = fetched.length ? fetched[fetched.length - 1].id : 0;
    const live = tape.filter(
      (e) =>
        e.id > maxId &&
        (!kind || e.kind === kind || e.kind.startsWith(`${kind}.`)) &&
        (!actor || e.actor === actor) &&
        (wo === '' || e.wo === wo),
    );
    return [...older, ...fetched, ...live].reverse();
  }, [base.data, older, tape, kind, actor, wo]);

  const verify = useAction(api.verify);
  const runVerify = () => verify.mutate(undefined, { onSuccess: (r) => setReport(r as ChainReport) });

  const loadOlder = async () => {
    const oldest = older[0]?.id ?? base.data?.events[0]?.id;
    if (!oldest) return;
    const res = await api.ledger({ ...filters, before: oldest });
    setOlder((o) => [...res.events, ...o]);
  };

  const set = (k: string, v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set(k, v);
    else next.delete(k);
    setOlder([]);
    setParams(next, { replace: true });
  };

  const oldestShown = events[events.length - 1]?.id ?? 0;

  return (
    <main id="main" className="page">
      <header className="page-head">
        <h1>Ledger</h1>
        <button className="btn btn-default" onClick={runVerify} disabled={verify.isPending}>
          <ShieldCheck size={16} aria-hidden /> {verify.isPending ? 'Verifying' : 'Verify chain'}
        </button>
      </header>
      <p className="muted lede">
        Every decision the factory makes, append-only and hash-chained. Each row carries the start of its hash.
      </p>
      {report && (
        <div className={`chain-report ${report.ok ? 'chain-ok' : 'chain-broken'}`} role="status">
          {report.ok ? <ShieldCheck size={20} aria-hidden /> : <ShieldAlert size={20} aria-hidden />}
          <div>
            <p>
              <strong>{report.ok ? 'The chain is intact.' : `The chain breaks at event ${report.broken_at}.`}</strong>{' '}
              {fmtInt(report.events)} events replayed, head <span className="mono">{shortHash(report.head, 12)}</span>.
            </p>
            <p className="small muted">
              {report.detail} Checked {fmtDateTime(report.checked_at)}.
            </p>
          </div>
        </div>
      )}
      <div className="filters" role="search">
        <label className="field field-inline">
          <span className="field-label">Kind</span>
          <input value={kind} placeholder="order.shipped" onChange={(e) => set('kind', e.target.value.trim())} />
        </label>
        <label className="field field-inline">
          <span className="field-label">Actor</span>
          <input value={actor} placeholder="Agent or operator" onChange={(e) => set('actor', e.target.value.trim())} />
        </label>
        <label className="field field-inline">
          <span className="field-label">Order id</span>
          <input
            value={woRaw}
            inputMode="numeric"
            placeholder="12"
            onChange={(e) => set('wo', e.target.value.replace(/\D/g, ''))}
          />
        </label>
      </div>
      {base.error ? (
        <ErrorState error={base.error} retry={() => base.refetch()} />
      ) : !base.data ? (
        <Loading />
      ) : (
        <>
          <EventList events={events} empty="No events match these filters." />
          {oldestShown > 1 && events.length >= PAGE && (
            <button className="btn btn-quiet load-older" onClick={loadOlder}>
              Load older events
            </button>
          )}
        </>
      )}
    </main>
  );
}
