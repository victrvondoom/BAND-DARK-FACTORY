import { Link } from 'react-router';
import type { LedgerEvent } from '../../api/types';
import { fmtClock, shortHash } from '../../lib/format';
import { Empty } from '../../ui/States';

/** Which events are alarms or human calls: decided by the event kind, coloured accordingly. */
export function eventTone(kind: string): 'alarm' | 'human' | 'shipped' | 'normal' {
  if (/andon|regress|halt|broken|secret|escape/.test(kind)) return 'alarm';
  if (/awaiting|approve|changes|human|lights/.test(kind)) return 'human';
  if (/ship|recorded|cleared/.test(kind)) return 'shipped';
  return 'normal';
}

export function Tape({ events, limit = 40 }: { events: LedgerEvent[]; limit?: number }) {
  const rows = events.slice(-limit).reverse();
  return (
    <section className="rail-panel tape" aria-labelledby="tape-title">
      <header className="rail-head">
        <h2 id="tape-title">Black box tape</h2>
        <Link to="/ledger" className="small rail-link">
          Open the ledger
        </Link>
      </header>
      {rows.length === 0 ? (
        <Empty>The ledger is empty. Events appear here the moment anything happens.</Empty>
      ) : (
        <ol className="tape-list" aria-live="off">
          {rows.map((e) => (
            <li key={e.id} className={`tape-row tone-${eventTone(e.kind)}`}>
              <span className="tape-time num">{fmtClock(e.at)}</span>
              <span className="tape-mark" aria-hidden />
              <div className="tape-body">
                <p className="tape-summary">
                  {e.wo > 0 ? <Link to={`/orders/${e.wo}`}>{e.summary}</Link> : e.summary}
                </p>
                <p className="xsmall muted">
                  {e.kind}
                  {e.actor && <> by {e.actor}</>} <span className="mono">{shortHash(e.hash, 6)}</span>
                </p>
              </div>
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
