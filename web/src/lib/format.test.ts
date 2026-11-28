import { describe, expect, it } from 'vitest';
import { fmtAgo, fmtClock, fmtDuration, fmtHours, fmtInt, fmtMinutes, fmtPct, isUnset, parsePaths, shortHash } from './format';
import { buildQuery } from '../api/client';

describe('formatters', () => {
  it('formats integers in full under 10,000 and compact above', () => {
    expect(fmtInt(1284)).toBe('1,284');
    expect(fmtInt(12900)).toBe('12.9K');
    expect(fmtInt(undefined)).toBe('–');
  });
  it('formats shares as percent', () => {
    expect(fmtPct(0.625)).toBe('63%');
    expect(fmtPct(0.625, 1)).toBe('62.5%');
  });
  it('formats hours and minutes at readable scales', () => {
    expect(fmtHours(0.5)).toBe('30 min');
    expect(fmtHours(3.25)).toBe('3.3 h');
    expect(fmtHours(72)).toBe('3 d');
    expect(fmtMinutes(42)).toBe('42 min');
    expect(fmtMinutes(450)).toBe('7.5 h');
  });
  it('formats durations', () => {
    expect(fmtDuration(42_000)).toBe('42s');
    expect(fmtDuration(252_000)).toBe('4m 12s');
    expect(fmtDuration(3 * 3600_000 + 5 * 60_000)).toBe('3h 05m');
    expect(fmtDuration(-1)).toBe('–');
  });
  it('treats empty and zero-time strings as unset', () => {
    expect(isUnset('')).toBe(true);
    expect(isUnset('0001-01-01T00:00:00Z')).toBe(true);
    expect(fmtClock('')).toBe('–');
    expect(fmtClock('2026-11-26T14:03:27Z')).toBe('14:03:27');
  });
  it('measures age against the factory clock', () => {
    expect(fmtAgo('2026-11-26T14:00:00Z', '2026-11-26T14:04:12Z')).toBe('4m 12s ago');
    expect(fmtAgo('2026-11-26T14:00:00Z', '2026-11-26T14:00:01Z')).toBe('just now');
  });
  it('shortens hashes and parses path lists', () => {
    expect(shortHash('abcdef0123456789')).toBe('abcdef01');
    expect(parsePaths('api/**\n docs/*.md, ,web/')).toEqual(['api/**', 'docs/*.md', 'web/']);
  });
  it('builds query strings without empty values', () => {
    expect(buildQuery({ state: '', zone: 'api', limit: 50, q: undefined })).toBe('?zone=api&limit=50');
    expect(buildQuery({})).toBe('');
  });
});
