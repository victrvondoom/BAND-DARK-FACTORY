import { useState } from 'react';
import { Link, useParams } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { AgentDetail, Vocab, Zone } from '../../api/types';
import { fmtAgo, fmtDateTime, fmtPct } from '../../lib/format';
import { qk, useAgent, useMeta, useZones } from '../../lib/queries';
import { roleLabel, trustLabel } from '../../lib/vocab';
import { frameTouchesAgent } from '../../live/reducer';
import { useLedgerFrames, useLive } from '../../live/LiveProvider';
import { TrustChip } from '../../ui/Chips';
import { PromptDialog } from '../../ui/Dialog';
import { ErrorState, Loading } from '../../ui/States';
import { useAction } from '../../ui/useAction';
import { EventList } from '../ledger/EventList';

export default function AgentDetailView() {
  const { id = '' } = useParams();
  const meta = useMeta();
  const q = useAgent(id);
  const zones = useZones();
  const qc = useQueryClient();
  const now = useLive((s) => s.factory?.clock.now ?? '');
  useLedgerFrames(
    (f) => frameTouchesAgent(f, id),
    () => qc.invalidateQueries({ queryKey: qk.agent(id) }),
  );
  return (
    <main id="main" className="page">
      <p className="crumb">
        <Link to="/band">The band</Link>
      </p>
      {q.data && meta.data ? (
        <Detail a={q.data} vocab={meta.data} zones={zones.data?.zones ?? []} now={now} />
      ) : q.error ? (
        <ErrorState error={q.error} retry={() => q.refetch()} />
      ) : (
        <Loading />
      )}
    </main>
  );
}

function Detail({ a, vocab, zones, now }: { a: AgentDetail; vocab: Vocab; zones: Zone[]; now: string }) {
  const [asking, setAsking] = useState(false);
  const [hours, setHours] = useState('');
  const inv = { invalidate: [[...qk.agent(a.id)], [...qk.agents]] };
  const bench = useAction((reason: string) => api.bench(a.id, reason || undefined, hours ? Number(hours) : undefined), {
    success: `${a.name} benched`,
    ...inv,
  });
  const unbench = useAction(() => api.unbench(a.id), { success: `${a.name} is back on the line`, ...inv });
  const zoneName = (id: string) => zones.find((z) => z.id === id)?.name ?? id;
  const cells = Object.entries(a.trust ?? {});

  return (
    <>
      <header className="detail-head">
        <div>
          <h1>{a.name || a.id}</h1>
          <p className="detail-sub">
            <span>
              {a.vendor} {a.model}
            </span>
            <span>{a.roles.map((r) => roleLabel(vocab, r)).join(', ')}</span>
            <span>Last seen {fmtAgo(a.last_seen_at, now)}</span>
          </p>
        </div>
        <div className="actions">
          {a.status === 'benched' ? (
            <button className="btn btn-default" disabled={unbench.isPending} onClick={() => unbench.mutate(undefined)}>
              Put back on the line
            </button>
          ) : (
            <button className="btn btn-andon" onClick={() => setAsking(true)}>
              Bench this agent
            </button>
          )}
        </div>
      </header>
      {a.status === 'benched' && (
        <div className="halt-banner" role="status">
          <strong>Benched.</strong> {a.benched_reason || 'No reason recorded.'}
          {a.benched_until && <> Until {fmtDateTime(a.benched_until)}.</>}
        </div>
      )}

      <dl className="stat-row">
        <div className="stat">
          <dt>Work in progress</dt>
          <dd>
            {a.wip}/{a.wip_limit}
          </dd>
        </div>
        <div className="stat">
          <dt>First pass yield</dt>
          <dd>{a.deliveries ? fmtPct(a.fpy) : '–'}</dd>
        </div>
        <div className="stat">
          <dt>Deliveries</dt>
          <dd>{a.deliveries}</dd>
        </div>
        <div className="stat">
          <dt>Clean</dt>
          <dd>{a.clean}</dd>
        </div>
        <div className="stat">
          <dt>Regressions</dt>
          <dd className={a.regressions ? 'text-andon' : undefined}>{a.regressions}</dd>
        </div>
      </dl>

      {a.current.length > 0 && (
        <p className="small">
          Holding{' '}
          {a.current.map((wo, i) => (
            <span key={wo}>
              {i > 0 && ', '}
              <Link to={`/orders/${wo}`}>order {wo}</Link>
            </span>
          ))}
        </p>
      )}

      <section className="section" aria-labelledby="trust-h">
        <h2 id="trust-h">Trust by zone</h2>
        {cells.length === 0 ? (
          <p className="muted">No trust record yet.</p>
        ) : (
          <ul className="trust-list">
            {cells.map(([zid, c]) => {
              const nextLabel = c.needed > 0 ? trustLabel(vocab, Math.min(4, c.level + 1)) : '';
              return (
                <li key={zid} className="trust-row">
                  <span className="trust-zone">{zoneName(zid)}</span>
                  <TrustChip vocab={vocab} level={c.level} />
                  <span className="trust-progress">
                    {c.needed > 0 ? (
                      <>
                        <span className="progress" aria-hidden>
                          <span style={{ width: `${Math.min(100, (c.streak / c.needed) * 100)}%` }} />
                        </span>
                        <span className="small muted">
                          {c.streak} of {c.needed} clean to {nextLabel}
                        </span>
                      </>
                    ) : (
                      <span className="small muted">Highest level</span>
                    )}
                  </span>
                  <span className="small muted trust-counts">
                    {c.clean}/{c.deliveries} clean
                    {c.regressions > 0 && <span className="text-andon">, {c.regressions} regressions</span>}
                  </span>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <section className="section" aria-labelledby="out-h">
        <h2 id="out-h">Recent outcomes</h2>
        {a.recent.length === 0 ? (
          <p className="muted">No outcomes yet.</p>
        ) : (
          <ol className="outcomes">
            {[...a.recent].reverse().map((o, i) => (
              <li key={i} className={`outcome ${o.ok ? 'outcome-ok' : 'outcome-bad'}`}>
                <span className="outcome-mark" aria-hidden />
                <span>{o.kind}</span>
                <Link to={`/orders/${o.wo}`} className="small">
                  order {o.wo}
                </Link>
                <span className="muted small">{fmtAgo(o.at, now)}</span>
              </li>
            ))}
          </ol>
        )}
      </section>

      <section className="section" aria-labelledby="aev-h">
        <h2 id="aev-h">Ledger events</h2>
        <EventList events={[...a.events].reverse()} empty="No events by this agent yet." />
      </section>

      <PromptDialog
        open={asking}
        title={`Bench ${a.name}`}
        label="Reason (optional)"
        required={false}
        confirm="Bench this agent"
        tone="andon"
        busy={bench.isPending}
        onClose={() => setAsking(false)}
        onSubmit={(t) => bench.mutateAsync(t).then(() => setAsking(false), () => undefined)}
        extra={
          <label className="field">
            <span className="field-label">For how many hours (optional)</span>
            <input type="number" min={0} step={1} value={hours} onChange={(e) => setHours(e.target.value)} />
            <span className="field-help">Leave empty to bench until someone puts it back.</span>
          </label>
        }
      />
    </>
  );
}
