import { Link, useParams } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { Check, X } from 'lucide-react';
import type { DispatchDecision, OrderDetail, Vocab } from '../../api/types';
import { fmtAgo, fmtDateTime, fmtDuration, fmtHours, fmtNum, fmtPct, parseISO, shortHash } from '../../lib/format';
import { qk, useMeta, useOrder } from '../../lib/queries';
import { darknessLabel, gateLabel, kindLabel, roleLabel, trustLabel } from '../../lib/vocab';
import { frameTouchesOrder } from '../../live/reducer';
import { useLedgerFrames, useLive } from '../../live/LiveProvider';
import { DarknessChip, StateChip } from '../../ui/Chips';
import { OrderActions } from '../../ui/OrderActions';
import { ErrorState, Loading } from '../../ui/States';
import { EventList } from '../ledger/EventList';

export default function OrderDetailView() {
  const { id = '' } = useParams();
  const meta = useMeta();
  const q = useOrder(id);
  const qc = useQueryClient();
  const now = useLive((s) => s.factory?.clock.now ?? '');
  useLedgerFrames(
    (f) => frameTouchesOrder(f, Number(id)),
    () => qc.invalidateQueries({ queryKey: qk.order(id) }),
  );

  return (
    <main id="main" className="page">
      <p className="crumb">
        <Link to="/orders">Orders</Link>
      </p>
      {q.data && meta.data ? (
        <Detail o={q.data} vocab={meta.data} now={now} />
      ) : q.error ? (
        <ErrorState error={q.error} retry={() => q.refetch()} />
      ) : (
        <Loading />
      )}
    </main>
  );
}

function Detail({ o, vocab, now }: { o: OrderDetail; vocab: Vocab; now: string }) {
  return (
    <>
      <header className="detail-head">
        <div>
          <h1>
            <span className="detail-ref">{o.ref}</span> {o.title}
          </h1>
          <p className="detail-sub">
            <StateChip vocab={vocab} state={o.state} />
            <span>{kindLabel(vocab, o.kind)}</span>
            <span>Priority {o.priority}</span>
            {o.zones.length > 0 && <span>Zones {o.zones.join(', ')}</span>}
            {o.est_hours > 0 && <span>Estimate {fmtHours(o.est_hours)}</span>}
            {o.sample && <span className="rehearsal-tag">Rehearsal sample</span>}
          </p>
        </div>
        <OrderActions order={o} vocab={vocab} />
      </header>

      {o.state === 'ANDON' && o.andon_reason && (
        <div className="halt-banner" role="alert">
          <strong>Andon pulled.</strong> {o.andon_reason}
          {o.halted_from && <> Stopped while {vocab.states.find((s) => s.id === o.halted_from)?.label ?? o.halted_from}.</>}
        </div>
      )}

      <section className="section" aria-labelledby="line-h">
        <h2 id="line-h">Line progress</h2>
        <LineProgress o={o} vocab={vocab} now={now} />
      </section>

      <div className="detail-grid">
        <section className="section" aria-labelledby="ovs-h">
          <h2 id="ovs-h">Oversight</h2>
          {o.oversight ? (
            <div className="oversight">
              <p className="formula mono">{o.oversight.formula}</p>
              <dl className="kv">
                <dt>Builder trust</dt>
                <dd>
                  {trustLabel(vocab, o.oversight.trust)} in {o.oversight.trust_zone || '–'}
                </dd>
                <dt>Zone ceiling</dt>
                <dd>
                  {darknessLabel(vocab, o.oversight.ceiling)} in {o.oversight.ceiling_zone || '–'}
                </dd>
                <dt>Master lights</dt>
                <dd>{darknessLabel(vocab, o.oversight.master)}</dd>
                <dt>Risk</dt>
                <dd>
                  −{o.oversight.risk}
                  {o.oversight.risk_factors.length > 0 && (
                    <span className="muted">
                      {' '}
                      ({o.oversight.risk_factors.map((r) => `${r.factor} ${r.points}`).join(', ')})
                    </span>
                  )}
                </dd>
                <dt>Result</dt>
                <dd>
                  <DarknessChip vocab={vocab} level={o.oversight.darkness} audit={o.oversight.audit} />{' '}
                  <span className="muted small">
                    {o.oversight.requires_human ? 'A person must clear it.' : 'Ships without a person.'}
                  </span>
                </dd>
              </dl>
            </div>
          ) : (
            <p className="muted">Darkness is computed when the change clears its gates.</p>
          )}
        </section>

        <section className="section" aria-labelledby="gates-h">
          <h2 id="gates-h">Gates</h2>
          {o.gates.length === 0 ? (
            <p className="muted">No submission has been gated yet.</p>
          ) : (
            <ul className="gates">
              {o.gates.map((g) => (
                <li key={g.gate} className={`gate gate-${g.pass ? 'pass' : g.severity === 'block' ? 'block' : 'warn'}`}>
                  {g.pass ? <Check size={16} aria-label="Passed" /> : <X size={16} aria-label="Failed" />}
                  <span className="gate-name">{gateLabel(vocab, g.gate)}</span>
                  <span className="muted small">{g.detail}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>

      <DispatchTable d={o.dispatch} vocab={vocab} title="Builder dispatch" />
      <DispatchTable d={o.inspector_dispatch} vocab={vocab} title="Inspector dispatch" />

      <div className="detail-grid">
        <section className="section" aria-labelledby="sub-h">
          <h2 id="sub-h">Submission</h2>
          {o.submission ? (
            <dl className="kv">
              <dt>By</dt>
              <dd>
                <Link to={`/band/${o.submission.by}`}>{o.submission.by}</Link>{' '}
                <span className="muted">{fmtAgo(o.submission.at, now)}</span>
              </dd>
              <dt>Commit</dt>
              <dd>
                <span className="mono">{shortHash(o.submission.sha, 12)}</span>
                {o.submission.branch && <span className="muted"> on {o.submission.branch}</span>}
              </dd>
              {o.submission.pr_url && (
                <>
                  <dt>Pull request</dt>
                  <dd>
                    <a href={o.submission.pr_url} target="_blank" rel="noreferrer">
                      {o.submission.pr_url}
                    </a>
                  </dd>
                </>
              )}
              <dt>Diff</dt>
              <dd className="num-inline">
                +{o.submission.lines_added} −{o.submission.lines_removed} in {(o.submission.touched_paths ?? []).length} paths
              </dd>
              <dt>Tests</dt>
              <dd>
                {o.submission.tests_passed} of {o.submission.tests_run} passed
              </dd>
              <dt>Evidence</dt>
              <dd className="mono">{shortHash(o.submission.evidence_hash, 16)}</dd>
              <dt>Summary</dt>
              <dd>{o.submission.summary}</dd>
              <dt>Touched</dt>
              <dd>
                <ul className="paths">
                  {o.submission.touched_paths.map((p) => (
                    <li key={p} className="mono">
                      {p}
                    </li>
                  ))}
                </ul>
              </dd>
            </dl>
          ) : (
            <p className="muted">Nothing submitted yet.</p>
          )}
        </section>
        <section className="section" aria-labelledby="ins-h">
          <h2 id="ins-h">Inspection</h2>
          {o.inspection ? (
            <dl className="kv">
              <dt>By</dt>
              <dd>
                <Link to={`/band/${o.inspection.by}`}>{o.inspection.by}</Link>{' '}
                <span className="muted">{fmtAgo(o.inspection.at, now)}</span>
              </dd>
              <dt>Verdict</dt>
              <dd className={o.inspection.verdict === 'pass' ? '' : 'text-andon'}>
                {o.inspection.verdict === 'pass' ? 'Passed' : 'Failed'}
              </dd>
              <dt>Hidden scenarios</dt>
              <dd>
                {o.inspection.scenarios_passed} of {o.inspection.scenarios_run} passed
              </dd>
              <dt>Satisfaction</dt>
              <dd>{fmtPct(o.inspection.satisfaction)}</dd>
              {(o.inspection.findings ?? []).length > 0 && (
                <>
                  <dt>Findings</dt>
                  <dd>
                    <ul className="plain-list">
                      {o.inspection.findings.map((f, i) => (
                        <li key={i}>{f}</li>
                      ))}
                    </ul>
                  </dd>
                </>
              )}
            </dl>
          ) : (
            <p className="muted">Not inspected yet.</p>
          )}
          <h2 className="section-sub">Attestation</h2>
          {o.attestation ? (
            <dl className="kv">
              <dt>Status</dt>
              <dd className={o.attestation.valid ? '' : 'text-andon'}>{o.attestation.valid ? 'Valid' : 'Invalid'}</dd>
              <dt>For commit</dt>
              <dd className="mono">{shortHash(o.attestation.sha, 12)}</dd>
              <dt>Cleared by</dt>
              <dd>
                {o.attestation.cleared_by} <span className="muted">{fmtDateTime(o.attestation.cleared_at)}</span>
              </dd>
              <dt>Darkness</dt>
              <dd>{darknessLabel(vocab, o.attestation.darkness)}</dd>
              <dt>Token</dt>
              <dd className="mono token-text">{o.attestation.token}</dd>
            </dl>
          ) : (
            <p className="muted">Issued when the order is cleared.</p>
          )}
        </section>
      </div>

      <section className="section" aria-labelledby="spec-h">
        <h2 id="spec-h">Spec</h2>
        <p className="spec">{o.spec}</p>
        {o.paths.length > 0 && (
          <ul className="paths">
            {o.paths.map((p) => (
              <li key={p} className="mono">
                {p}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="section" aria-labelledby="ev-h">
        <h2 id="ev-h">Ledger events</h2>
        <EventList events={[...o.events].reverse()} empty="No events recorded for this order." />
      </section>
    </>
  );
}

function LineProgress({ o, vocab, now }: { o: OrderDetail; vocab: Vocab; now: string }) {
  const visits = o.timeline;
  const nowMs = parseISO(now) ?? Date.now();
  return (
    <ol className="line-progress">
      {vocab.stations.map((st) => {
        const vs = visits.filter((v) => v.station === st.id);
        const current = o.station === st.id && !vocab.states.find((s) => s.id === o.state)?.terminal;
        const visited = vs.length > 0;
        const total = vs.reduce((sum, v) => {
          const a = parseISO(v.entered_at);
          const b = parseISO(v.left_at) ?? nowMs;
          return a === null ? sum : sum + (b - a);
        }, 0);
        return (
          <li key={st.id} className={`lp-step${visited ? ' lp-visited' : ''}${current ? ' lp-current' : ''}`}>
            <span className="lp-mark" aria-hidden />
            <span className="lp-label">{st.label}</span>
            <span className="lp-time muted xsmall">
              {visited ? (
                <>
                  {fmtDateTime(vs[0].entered_at)}
                  <br />
                  {fmtDuration(total)}
                  {vs.length > 1 && ` (${vs.length} visits)`}
                </>
              ) : (
                '–'
              )}
            </span>
            {current && <span className="sr-only">(current station)</span>}
          </li>
        );
      })}
    </ol>
  );
}

function DispatchTable({ d, vocab, title }: { d: DispatchDecision | null; vocab: Vocab; title: string }) {
  if (!d) return null;
  const ranked = [...d.candidates].sort((a, b) => Number(b.eligible) - Number(a.eligible) || b.score - a.score);
  return (
    <section className="section" aria-label={title}>
      <h2>
        {title}: why {d.picked || 'nobody'}
      </h2>
      <p className="muted small">
        {roleLabel(vocab, d.role)}, decided {fmtDateTime(d.at)}. {d.summary}
      </p>
      <div className="table-wrap">
        <table className="table why-table">
          <thead>
            <tr>
              <th>Candidate</th>
              <th className="hide-sm">Vendor</th>
              <th className="num">Score</th>
              <th className="num">Fit</th>
              <th className="num">Explore</th>
              <th className="num hide-sm">Reliability</th>
              <th className="num hide-sm">Load</th>
              <th>Filter</th>
            </tr>
          </thead>
          <tbody>
            {ranked.map((c) => (
              <tr key={c.agent} className={c.agent === d.picked ? 'row-picked' : c.eligible ? '' : 'row-filtered'}>
                <td>
                  <Link to={`/band/${c.agent}`}>{c.agent}</Link>
                  {c.agent === d.picked && <span className="picked-tag">picked</span>}
                </td>
                <td className="hide-sm">{c.vendor}</td>
                <td className="num">{c.eligible ? fmtNum(c.score, 2) : '–'}</td>
                <td className="num">{fmtNum(c.fit, 2)}</td>
                <td className="num">{fmtNum(c.explore, 2)}</td>
                <td className="num hide-sm">{fmtNum(c.reliability, 2)}</td>
                <td className="num hide-sm">{fmtNum(c.load, 2)}</td>
                <td>{c.eligible ? <span className="muted">eligible</span> : c.reason.replace(/_/g, ' ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
