import type { Order, State, Vocab } from '../api/types';
import { ALARM_STATES, darknessLabel, darknessNeedsHuman, stateEntry, stateLabel, trustLabel } from '../lib/vocab';

/** ISA-101: normal states are grey; light (sodium) for human-needed; red for alarms; LED for shipped. */
export function stateTone(state: State): 'alarm' | 'human' | 'shipped' | 'normal' | 'dim' {
  if (ALARM_STATES.includes(state)) return 'alarm';
  if (state === 'AWAITING_HUMAN') return 'human';
  if (state === 'SHIPPED' || state === 'RECORDED') return 'shipped';
  if (state === 'CANCELLED') return 'dim';
  return 'normal';
}

export function StateChip({ vocab, state }: { vocab: Vocab | undefined; state: State }) {
  const tone = stateTone(state);
  return (
    <span className={`chip chip-${tone}`} title={stateEntry(vocab, state)?.description}>
      <span className="chip-dot" aria-hidden />
      {stateLabel(vocab, state)}
    </span>
  );
}

/** A darkness level: swatch from the light scale + label from /meta. */
export function DarknessChip({ vocab, level, audit }: { vocab: Vocab | undefined; level: number; audit?: boolean }) {
  if (level < 0) return <span className="muted">–</span>;
  const human = darknessNeedsHuman(vocab, level);
  return (
    <span
      className={`lvl-chip lvl-${level}${human ? ' lvl-human' : ''}`}
      title={vocab?.darkness.find((d) => d.level === level)?.description}
    >
      <span className="lvl-swatch" aria-hidden />
      {darknessLabel(vocab, level)}
      {audit && <span className="muted"> (sampled)</span>}
    </span>
  );
}

export function TrustChip({ vocab, level }: { vocab: Vocab | undefined; level: number }) {
  return (
    <span className={`lvl-chip lvl-${level}`} title={vocab?.trust.find((d) => d.level === level)?.description}>
      <span className="lvl-swatch" aria-hidden />
      {trustLabel(vocab, level)}
    </span>
  );
}

export function OrderRef({ order }: { order: Pick<Order, 'ref' | 'sample'> }) {
  return <span className="order-ref">{order.ref}</span>;
}
