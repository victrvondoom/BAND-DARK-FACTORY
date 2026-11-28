import { Link } from 'react-router';
import type { Order, Vocab } from '../../api/types';
import { fmtAgo } from '../../lib/format';
import { kindLabel, needsHuman } from '../../lib/vocab';
import { DarknessChip, StateChip } from '../../ui/Chips';
import { OrderActions } from '../../ui/OrderActions';
import { Empty } from '../../ui/States';

export function NeedsHuman({ vocab, orders, now }: { vocab: Vocab; orders: Order[]; now: string }) {
  const queue = orders
    .filter(needsHuman)
    .sort((a, b) =>
      a.state !== b.state ? (a.state === 'ANDON' ? -1 : 1) : a.entered_state_at < b.entered_state_at ? -1 : 1,
    );
  return (
    <section className="rail-panel needs" aria-labelledby="needs-title">
      <header className="rail-head">
        <h2 id="needs-title">Needs a human</h2>
        {queue.length > 0 && <span className="count-pill count-sodium">{queue.length}</span>}
      </header>
      {queue.length === 0 ? (
        <Empty>No one needs you right now. The swarm is working.</Empty>
      ) : (
        <ul className="needs-list">
          {queue.map((o) => (
            <li key={o.id} className={`needs-item needs-${o.state === 'ANDON' ? 'alarm' : 'human'}`}>
              <div className="needs-top">
                <Link to={`/orders/${o.id}`} className="needs-ref">
                  {o.ref}
                </Link>
                <StateChip vocab={vocab} state={o.state} />
                <span className="muted small needs-age">{fmtAgo(o.entered_state_at, now)}</span>
              </div>
              <Link to={`/orders/${o.id}`} className="needs-title">
                {o.title}
              </Link>
              <p className="small muted">
                {kindLabel(vocab, o.kind)}
                {o.zones.length > 0 && ` in ${o.zones.join(', ')}`}
                {o.builder && `, built by ${o.builder}`}
              </p>
              {o.state === 'ANDON' && o.andon_reason && <p className="small needs-reason">{o.andon_reason}</p>}
              {o.state === 'AWAITING_HUMAN' && o.darkness >= 0 && (
                <p className="small">
                  <DarknessChip vocab={vocab} level={o.darkness} />{' '}
                  <span className="muted">{vocab.darkness.find((d) => d.level === o.darkness)?.description}</span>
                </p>
              )}
              <OrderActions order={o} vocab={vocab} compact />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
