// Typed fetch client for every endpoint in .agent/api-contract.md.
import type {
  Agent,
  AgentDetail,
  ChainReport,
  Darkness,
  Envelope,
  Kind,
  LedgerEvent,
  Metrics,
  Mode,
  Order,
  OrderDetail,
  Policy,
  PolicyField,
  Role,
  SimStatus,
  Snapshot,
  State,
  Vocab,
  Zone,
} from './types';

export const API_BASE = '/api/v1';
export const TOKEN_KEY = 'band.token';

export class ApiError extends Error {
  status: number;
  code: string;
  violations: { rule: string; detail: string }[];
  constructor(status: number, code: string, message: string, violations: { rule: string; detail: string }[] = []) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.violations = violations;
  }
  get isAuth() {
    return this.status === 401 || this.status === 403;
  }
}

// ---------- token ----------
export function getToken(): string {
  try {
    return sessionStorage.getItem(TOKEN_KEY) ?? '';
  } catch {
    return '';
  }
}
export function setToken(token: string) {
  try {
    if (token) sessionStorage.setItem(TOKEN_KEY, token);
    else sessionStorage.removeItem(TOKEN_KEY);
  } catch {
    /* storage unavailable: token lives for this request only */
  }
}

/** Installed by the UI: asks the operator for a token. Resolves true when a token was entered. */
type AuthHandler = (err: ApiError) => Promise<boolean>;
let authHandler: AuthHandler | null = null;
export function setAuthHandler(h: AuthHandler | null) {
  authHandler = h;
}

// ---------- core ----------
type Query = Record<string, string | number | boolean | undefined | null>;

export function buildQuery(q?: Query): string {
  if (!q) return '';
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) {
    if (v === undefined || v === null || v === '') continue;
    p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : '';
}

async function parseError(res: Response): Promise<ApiError> {
  let code = `http_${res.status}`;
  let message = `${res.status} ${res.statusText || 'request failed'}`;
  let violations: { rule: string; detail: string }[] = [];
  try {
    const body = (await res.json()) as Partial<Envelope>;
    if (body?.error) {
      code = body.error.code || code;
      message = body.error.message || message;
      violations = body.error.violations ?? [];
    }
  } catch {
    /* non-JSON error body */
  }
  return new ApiError(res.status, code, message, violations);
}

async function request<T>(method: string, path: string, body?: unknown, retried = false): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  const isWrite = method !== 'GET';
  const token = getToken();
  if (token) headers.Authorization = `Bearer ${token}`;
  let res: Response;
  try {
    res = await fetch(API_BASE + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'network', 'The factory server is not reachable. Check that band serve is running.');
  }
  if (!res.ok) {
    const err = await parseError(res);
    if (err.isAuth && !retried && authHandler) {
      const gotToken = await authHandler(err);
      if (gotToken) return request<T>(method, path, body, true);
    }
    throw err;
  }
  const data = (await res.json()) as T;
  // Writes return an Envelope; a refusal can arrive with 200 + ok:false on some paths.
  if (isWrite && data && typeof data === 'object' && 'ok' in data && (data as Envelope).ok === false) {
    const e = (data as Envelope).error;
    throw new ApiError(res.status, e?.code ?? 'refused', e?.message ?? 'The ledger refused this action.', e?.violations ?? []);
  }
  return data;
}

const get = <T>(path: string, q?: Query) => request<T>('GET', path + buildQuery(q));
const post = <T = Envelope>(path: string, body: unknown = {}) => request<T>('POST', path, body);
const put = <T = Envelope>(path: string, body: unknown = {}) => request<T>('PUT', path, body);

// ---------- reads ----------
export interface OrderFilters {
  state?: State | '';
  zone?: string;
  q?: string;
  limit?: number;
}
export interface LedgerFilters {
  after?: number;
  before?: number;
  limit?: number;
  kind?: string;
  actor?: string;
  wo?: number | '';
}

export const api = {
  meta: () => get<Vocab>('/meta'),
  snapshot: () => get<Snapshot>('/snapshot'),
  orders: (f: OrderFilters = {}) => get<{ orders: Order[] }>('/orders', { ...f }),
  order: (id: number | string) => get<OrderDetail>(`/orders/${encodeURIComponent(String(id))}`),
  agents: () => get<{ agents: Agent[] }>('/agents'),
  agent: (id: string) => get<AgentDetail>(`/agents/${encodeURIComponent(id)}`),
  zones: () => get<{ zones: Zone[] }>('/zones'),
  ledger: (f: LedgerFilters = {}) => get<{ events: LedgerEvent[] }>('/ledger', { ...f }),
  verify: () => get<ChainReport>('/ledger/verify'),
  metrics: (windowHours = 24, bucketMinutes = 60) =>
    get<Metrics>('/metrics', { window_hours: windowHours, bucket_minutes: bucketMinutes }),
  policy: () => get<{ policy: Policy; fields: PolicyField[] }>('/policy'),
  health: () => get<{ ok: boolean; version: string; mode: Mode }>('/health'),
  sim: () => get<SimStatus>('/sim'),

  // ---------- operator writes ----------
  createOrder: (b: {
    title: string;
    spec: string;
    kind: Kind;
    priority: 0 | 1 | 2 | 3;
    paths?: string[];
    est_hours?: number;
    due_at?: string;
  }) => post('/orders', b),
  approve: (id: number, by?: string) => post(`/orders/${id}/approve`, { by }),
  requestChanges: (id: number, note: string, by?: string) => post(`/orders/${id}/changes`, { by, note }),
  andon: (id: number, reason: string, by?: string) => post(`/orders/${id}/andon`, { by, reason }),
  resume: (id: number, by?: string) => post(`/orders/${id}/resume`, { by }),
  cancel: (id: number, reason?: string, by?: string) => post(`/orders/${id}/cancel`, { by, reason }),
  regression: (id: number, note: string, by?: string) => post(`/orders/${id}/regression`, { by, note }),
  bench: (id: string, reason?: string, hours?: number, by?: string) =>
    post(`/agents/${encodeURIComponent(id)}/bench`, { by, reason, hours }),
  unbench: (id: string, by?: string) => post(`/agents/${encodeURIComponent(id)}/unbench`, { by }),
  halt: (reason: string, by?: string) => post('/factory/halt', { by, reason }),
  resumeFactory: (by?: string) => post('/factory/resume', { by }),
  lights: (max_darkness: Darkness, by?: string) => post('/factory/lights', { by, max_darkness }),
  updatePolicy: (policy: Partial<Policy>, by?: string) => put('/policy', { by, policy }),
  setSim: (b: { running?: boolean; speed?: number }) => post<SimStatus | Envelope<SimStatus>>('/sim', b),
};

export type Api = typeof api;
export type { Role };
