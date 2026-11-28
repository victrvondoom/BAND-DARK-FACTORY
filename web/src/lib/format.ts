// Pure formatters. Every number the UI shows passes through here.

const nf0 = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });
const nf1 = new Intl.NumberFormat('en-US', { maximumFractionDigits: 1 });

export function isUnset(iso: string | null | undefined): boolean {
  return !iso || iso.startsWith('0001-');
}

export function parseISO(iso: string | null | undefined): number | null {
  if (isUnset(iso)) return null;
  const t = Date.parse(iso as string);
  return Number.isNaN(t) ? null : t;
}

/** Integer with thousands separators; compact above 10,000. */
export function fmtInt(n: number | null | undefined): string {
  if (n === null || n === undefined || Number.isNaN(n)) return '–';
  if (Math.abs(n) >= 10_000) {
    return new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 }).format(n);
  }
  return nf0.format(n);
}

export function fmtNum(n: number | null | undefined, digits = 1): string {
  if (n === null || n === undefined || Number.isNaN(n)) return '–';
  return new Intl.NumberFormat('en-US', { maximumFractionDigits: digits }).format(n);
}

/** 0..1 → "62%". */
export function fmtPct(n: number | null | undefined, digits = 0): string {
  if (n === null || n === undefined || Number.isNaN(n)) return '–';
  return `${new Intl.NumberFormat('en-US', { maximumFractionDigits: digits }).format(n * 100)}%`;
}

/** Hours → "45 min", "3.2 h", "2.1 d". */
export function fmtHours(h: number | null | undefined): string {
  if (h === null || h === undefined || Number.isNaN(h)) return '–';
  if (h < 1) return `${nf0.format(h * 60)} min`;
  if (h < 48) return `${nf1.format(h)} h`;
  return `${nf1.format(h / 24)} d`;
}

/** Minutes → "42 min" / "7.5 h". */
export function fmtMinutes(m: number | null | undefined): string {
  if (m === null || m === undefined || Number.isNaN(m)) return '–';
  if (Math.abs(m) < 120) return `${nf0.format(m)} min`;
  return `${nf1.format(m / 60)} h`;
}

/** Duration between two instants in ms → "4m 12s", "3h 05m", "2d 4h". */
export function fmtDuration(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || Number.isNaN(ms) || ms < 0) return '–';
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, '0')}s`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h}h ${String(m % 60).padStart(2, '0')}m`;
  const d = Math.floor(h / 24);
  return `${d}d ${h % 24}h`;
}

/** Relative age against a reference "now" (the factory clock, not the wall clock). */
export function fmtAgo(iso: string | null | undefined, nowIso: string | null | undefined): string {
  const t = parseISO(iso);
  const n = parseISO(nowIso) ?? Date.now();
  if (t === null) return '–';
  const d = n - t;
  if (d < 0) return `in ${fmtDuration(-d)}`;
  if (d < 5000) return 'just now';
  return `${fmtDuration(d)} ago`;
}

/** Clock time "14:03:27" in UTC (factory time is UTC). */
export function fmtClock(iso: string | null | undefined): string {
  const t = parseISO(iso);
  if (t === null) return '–';
  return new Date(t).toISOString().slice(11, 19);
}

/** "Nov 26, 14:03" UTC. */
export function fmtDateTime(iso: string | null | undefined): string {
  const t = parseISO(iso);
  if (t === null) return '–';
  const d = new Date(t);
  const mon = d.toLocaleString('en-US', { month: 'short', timeZone: 'UTC' });
  return `${mon} ${d.getUTCDate()}, ${d.toISOString().slice(11, 16)}`;
}

/** First n chars of a hash. */
export function shortHash(h: string | null | undefined, n = 8): string {
  if (!h) return '–';
  return h.length > n ? h.slice(0, n) : h;
}

/** Split a textarea of paths into a clean list. */
export function parsePaths(text: string): string[] {
  return text
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}
