// BAND API v1 — the contract. Go structs in internal/service and internal/server
// carry identical JSON tags. Do not change shapes here without updating Go.

export type ISO = string; // RFC3339 UTC; "" means unset

export type Mode = 'live' | 'rehearsal';

export type State =
  | 'QUEUED'
  | 'PLANNED'
  | 'DISPATCHED'
  | 'BUILDING'
  | 'INSPECTING'
  | 'AWAITING_HUMAN'
  | 'CLEARED'
  | 'SHIPPED'
  | 'RECORDED'
  | 'ANDON'
  | 'REGRESSED'
  | 'CANCELLED';

export type Station = 'intake' | 'plan' | 'dispatch' | 'build' | 'inspect' | 'gate' | 'ship' | 'done';

/** 0 Floodlit · 1 Lit · 2 Dim · 3 Dusk · 4 Dark. -1 = not yet computed. */
export type Darkness = 0 | 1 | 2 | 3 | 4;

export type Kind = 'feature' | 'bugfix' | 'refactor' | 'migration' | 'docs' | 'test' | 'chore' | 'security';
export type Role = 'architect' | 'builder' | 'inspector';

// ---------- vocabulary (GET /meta) ----------
export interface VocabEntry {
  id: string;
  label: string;
  description: string;
}
export interface StateVocab extends VocabEntry {
  station: Station;
  terminal: boolean;
  active: boolean; // an agent holds a lease in this state
}
export interface LevelVocab {
  level: Darkness;
  label: string;
  description: string;
  requires_human: boolean; // darkness only
}
export interface Vocab {
  states: StateVocab[];
  stations: VocabEntry[]; // in line order
  darkness: LevelVocab[]; // 0..4
  trust: LevelVocab[]; // 0..4
  kinds: VocabEntry[];
  roles: VocabEntry[];
  gates: VocabEntry[];
}

// ---------- factory ----------
export interface Clock {
  now: ISO;
  mode: Mode;
  speed: number; // factory seconds per real second (1 in live mode)
  running: boolean;
}

export interface FactoryStatus {
  name: string;
  mode: Mode;
  halted: boolean;
  halt_reason: string;
  max_darkness: Darkness; // master light switch
  clock: Clock;
  last_event_id: number;
  counts: Partial<Record<State, number>>;
  needs_human: number; // AWAITING_HUMAN + ANDON
  andons: number;
  darkness_index: number; // 0..1, share of shipped changes (24h) that shipped without a human
  chain_ok: boolean;
}

// ---------- orders ----------
export interface Order {
  id: number;
  ref: string; // "WO-12"
  title: string;
  spec: string;
  kind: Kind;
  priority: 0 | 1 | 2 | 3; // 0 urgent … 3 low
  source: string;
  source_url: string;
  state: State;
  station: Station;
  halted_from: State | ''; // for ANDON: the state it was stopped in
  zones: string[];
  paths: string[];
  est_hours: number;
  due_at: ISO;
  planner: string;
  builder: string;
  inspector: string;
  lease_holder: string;
  lease_expires_at: ISO;
  submissions: number;
  rework: number;
  handoffs: number;
  darkness: Darkness | -1;
  audit: boolean;
  cleared_by: string;
  andon_reason: string;
  created_at: ISO;
  updated_at: ISO;
  entered_state_at: ISO;
  shipped_at: ISO;
  sample: boolean;
}

export interface DispatchCandidate {
  agent: string;
  vendor: string;
  eligible: boolean;
  reason: string; // '' when eligible; benched | at_capacity | fresh_eyes | same_vendor | conflict | no_role
  score: number;
  fit: number;
  explore: number;
  reliability: number;
  load: number;
  trust: Record<string, number>; // zone -> level
}

export interface DispatchDecision {
  role: Role;
  picked: string; // '' if nobody eligible
  at: ISO;
  candidates: DispatchCandidate[];
  summary: string;
}

export interface GateResult {
  gate: string; // scope | size | evidence | secrets | two_key | holdout | verdict
  pass: boolean;
  severity: 'info' | 'warn' | 'block';
  detail: string;
}

export interface Submission {
  by: string;
  at: ISO;
  sha: string;
  branch: string;
  pr_url: string;
  touched_paths: string[];
  lines_added: number;
  lines_removed: number;
  tests_run: number;
  tests_passed: number;
  evidence_hash: string;
  summary: string;
}

export interface Inspection {
  by: string;
  at: ISO;
  verdict: 'pass' | 'fail';
  scenarios_run: number;
  scenarios_passed: number;
  satisfaction: number; // 0..1
  findings: string[];
}

export interface RiskFactor {
  factor: string;
  points: number;
}

export interface OversightExplain {
  trust: number;
  trust_zone: string;
  ceiling: number;
  ceiling_zone: string;
  master: number;
  risk: number;
  risk_factors: RiskFactor[];
  darkness: Darkness;
  requires_human: boolean;
  audit: boolean;
  formula: string; // e.g. "min(trust 3 in api, ceiling 4 in api, master 4) − risk 1 = 2 (Dim)"
}

export interface Attestation {
  token: string;
  wo: number;
  sha: string;
  darkness: Darkness;
  cleared_by: string;
  cleared_at: ISO;
  valid: boolean;
}

export interface StationVisit {
  station: Station;
  state: State;
  entered_at: ISO;
  left_at: ISO; // '' while still there
}

export interface OrderDetail extends Order {
  dispatch: DispatchDecision | null;
  inspector_dispatch: DispatchDecision | null;
  gates: GateResult[];
  submission: Submission | null;
  inspection: Inspection | null;
  oversight: OversightExplain | null;
  attestation: Attestation | null;
  timeline: StationVisit[];
  events: LedgerEvent[];
}

// ---------- ledger ----------
export interface LedgerEvent {
  id: number;
  at: ISO;
  wo: number; // 0 when not about an order
  actor: string;
  kind: string; // e.g. order.dispatched, trust.changed, factory.halted
  summary: string; // human sentence, part of the hash
  data: Record<string, unknown>;
  prev_hash: string;
  hash: string;
}

export interface ChainReport {
  ok: boolean;
  events: number;
  head: string;
  broken_at: number; // 0 when intact
  detail: string;
  checked_at: ISO;
}

// ---------- agents ----------
export interface TrustCell {
  level: Darkness;
  streak: number; // clean deliveries at this level
  needed: number; // clean deliveries needed for the next level (0 at max)
  deliveries: number;
  clean: number;
  regressions: number;
}

export interface Outcome {
  at: ISO;
  wo: number;
  kind: 'clean' | 'delivered' | 'rework' | 'abandoned' | 'regression' | 'andon' | 'inspected' | 'escape';
  ok: boolean;
}

export interface Agent {
  id: string;
  name: string;
  vendor: string;
  model: string;
  roles: Role[];
  status: 'active' | 'benched';
  benched_until: ISO;
  benched_reason: string;
  wip: number;
  wip_limit: number;
  current: number[]; // order ids it holds
  deliveries: number;
  clean: number;
  fpy: number; // 0..1
  regressions: number;
  trust: Record<string, TrustCell>; // zone id -> cell
  last_seen_at: ISO;
  recent: Outcome[]; // newest last, up to 12
}

export interface AgentDetail extends Agent {
  events: LedgerEvent[];
}

// ---------- zones ----------
export interface Zone {
  id: string;
  name: string;
  description: string;
  paths: string[];
  ceiling: Darkness;
  risk: number;
  achievable: Darkness; // min(ceiling, master, best active builder trust)
  best_agent: string;
  open: number;
  shipped: number;
  shipped_dark: number;
  history: { at: ISO; level: Darkness }[]; // step series, oldest first
}

// ---------- metrics ----------
export interface MetricsBucket {
  bucket: ISO;
  shipped: number;
  first_pass: number;
  by_darkness: [number, number, number, number, number];
  human_minutes: number;
  baseline_minutes: number;
  cycle_p50_h: number;
}

export interface Metrics {
  window_hours: number;
  generated_at: ISO;
  shipped: number;
  fpy: number;
  rework_rate: number;
  cycle_p50_h: number;
  cycle_p90_h: number;
  darkness_index: number;
  avg_darkness: number;
  human_minutes: number; // estimate
  baseline_minutes: number; // estimate
  saved_minutes: number; // estimate
  escapes: number;
  escape_rate: number;
  andons: number;
  series: MetricsBucket[];
  cycle_histogram: { lo: number; hi: number; n: number }[];
}

// ---------- policy ----------
export type Policy = Record<string, number | boolean | number[] | Record<string, number | number[]>>;

export interface PolicyField {
  key: string;
  label: string;
  help: string;
  type: 'int' | 'float' | 'bool';
  min: number;
  max: number;
  step: number;
  group: string;
}

// ---------- snapshot ----------
export interface Snapshot {
  factory: FactoryStatus;
  zones: Zone[];
  agents: Agent[];
  orders: Order[]; // all open + recently finished
  tape: LedgerEvent[]; // last 60, ascending
  metrics: Metrics;
}

export interface SimStatus {
  enabled: boolean;
  running: boolean;
  speed: number;
  seed: number;
}

// ---------- write envelope ----------
export interface Envelope<T = unknown> {
  ok: boolean;
  action: string;
  order?: Order | null;
  messages: { channel: string; text: string }[];
  agent_tasks?: string[];
  data?: T;
  error?: { code: string; message: string; violations?: { rule: string; detail: string }[] } | null;
}

// ---------- stream ----------
export interface LedgerFrame {
  event: LedgerEvent;
  order: Order | null;
}
