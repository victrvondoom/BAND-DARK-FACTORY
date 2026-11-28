// Every label the UI shows for a state/station/darkness/trust/kind/role/gate comes from GET /meta.
// When the vocabulary has no entry, the raw id is shown (never an invented label).
import type { Darkness, Order, State, StateVocab, Vocab } from '../api/types';

export function stateEntry(v: Vocab | undefined, id: string): StateVocab | undefined {
  return v?.states.find((s) => s.id === id);
}
export function stateLabel(v: Vocab | undefined, id: string): string {
  return stateEntry(v, id)?.label ?? id;
}
export function stationLabel(v: Vocab | undefined, id: string): string {
  return v?.stations.find((s) => s.id === id)?.label ?? id;
}
export function kindLabel(v: Vocab | undefined, id: string): string {
  return v?.kinds.find((s) => s.id === id)?.label ?? id;
}
export function roleLabel(v: Vocab | undefined, id: string): string {
  return v?.roles.find((s) => s.id === id)?.label ?? id;
}
export function gateLabel(v: Vocab | undefined, id: string): string {
  return v?.gates.find((s) => s.id === id)?.label ?? id;
}
export function darknessLabel(v: Vocab | undefined, level: number): string {
  if (level < 0) return '–';
  return v?.darkness.find((d) => d.level === level)?.label ?? String(level);
}
export function trustLabel(v: Vocab | undefined, level: number): string {
  return v?.trust.find((d) => d.level === level)?.label ?? String(level);
}
export function darknessNeedsHuman(v: Vocab | undefined, level: number): boolean {
  if (level < 0) return false;
  const e = v?.darkness.find((d) => d.level === level);
  return e ? e.requires_human : level <= 2;
}
export function isTerminal(v: Vocab | undefined, state: State): boolean {
  return stateEntry(v, state)?.terminal ?? false;
}
export function isActive(v: Vocab | undefined, state: State): boolean {
  return stateEntry(v, state)?.active ?? false;
}

/** Contract-level state ids that need a person (see FactoryStatus.needs_human). */
export const HUMAN_STATES: readonly State[] = ['AWAITING_HUMAN', 'ANDON'];
export const ALARM_STATES: readonly State[] = ['ANDON', 'REGRESSED'];

export function needsHuman(o: Order): boolean {
  return HUMAN_STATES.includes(o.state);
}

/** What the operator may do with an order, derived from its state. */
export function orderActions(v: Vocab | undefined, o: Order) {
  const terminal = isTerminal(v, o.state);
  return {
    approve: o.state === 'AWAITING_HUMAN',
    changes: o.state === 'AWAITING_HUMAN',
    andon: !terminal && o.state !== 'ANDON',
    resume: o.state === 'ANDON',
    cancel: !terminal,
    regression: o.state === 'SHIPPED' || o.state === 'RECORDED',
  };
}

export const LEVELS: readonly Darkness[] = [0, 1, 2, 3, 4];
