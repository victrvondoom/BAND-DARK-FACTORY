import { Link } from 'react-router';
import type { LedgerEvent } from '../../api/types';
import { fmtDateTime, shortHash } from '../../lib/format';
import { eventTone } from '../floor/Tape';

/** Hash-chained event rows, newest first as given. */
export function EventList({ events, empty }: { events: LedgerEvent[]; empty: string }) {
  if (events.length === 0) return <p className="muted">{empty}</p>;
  return (
    <ol className="event-list">
      {events.map((e) => (
        <li key={e.id} className={`event-row tone-${eventTone(e.kind)}`}>
          <span className="event-id num muted">#{e.id}</span>
          <span className="event-time muted small num">{fmtDateTime(e.at)}</span>
          <span className="event-body">
            <span className="event-summary">{e.summary}</span>
            <span className="small muted">
              {e.kind}
              {e.actor && (
                <>
                  {' '}
                  by <Link to={`/ledger?actor=${encodeURIComponent(e.actor)}`}>{e.actor}</Link>
                </>
              )}
              {e.wo > 0 && (
                <>
                  {' '}
                  on <Link to={`/orders/${e.wo}`}>WO-{e.wo}</Link>
                </>
              )}
            </span>
          </span>
          <span className="event-hash mono small" title={`hash ${e.hash}\nprev ${e.prev_hash}`}>
            {shortHash(e.hash, 8)}
          </span>
        </li>
      ))}
    </ol>
  );
}
