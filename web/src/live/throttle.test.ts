import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { throttle } from './throttle';

describe('throttle', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('runs once immediately, then collapses a burst into one trailing run', () => {
    const fn = vi.fn();
    const t = throttle(fn, 1500);
    t();
    t();
    t();
    expect(fn).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(1499);
    expect(fn).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(1);
    expect(fn).toHaveBeenCalledTimes(2);
  });

  it('never runs more than once per window under constant load', () => {
    const fn = vi.fn();
    const t = throttle(fn, 1500);
    for (let i = 0; i < 60; i++) {
      t();
      vi.advanceTimersByTime(100);
    }
    // 6 s of calls → at most 1 leading + 4 windows
    expect(fn.mock.calls.length).toBeLessThanOrEqual(5);
  });
});
