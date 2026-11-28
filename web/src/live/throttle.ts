/**
 * Leading + trailing throttle: runs `fn` at most once per `ms`.
 * Calls inside the window collapse into one trailing run.
 */
export function throttle(fn: () => void, ms: number, now: () => number = Date.now) {
  let last = -Infinity;
  let timer: ReturnType<typeof setTimeout> | null = null;
  const run = () => {
    timer = null;
    last = now();
    fn();
  };
  const call = () => {
    const wait = last + ms - now();
    if (wait <= 0 && !timer) {
      run();
    } else if (!timer) {
      timer = setTimeout(run, Math.max(0, wait));
    }
  };
  call.cancel = () => {
    if (timer) clearTimeout(timer);
    timer = null;
  };
  return call;
}
