import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../api/client';
import type { Envelope } from '../api/types';
import { useToast } from './Toast';

/**
 * Wrap an operator write: toast the envelope's first message on success,
 * toast error.message (and violations) on refusal, refresh affected queries.
 */
export function useAction<V>(fn: (v: V) => Promise<unknown>, opts: { success?: string; invalidate?: unknown[][] } = {}) {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (res) => {
      const env = res as Partial<Envelope> | undefined;
      const msg = env?.messages?.[0]?.text || opts.success;
      if (msg) toast.ok(msg);
      for (const key of opts.invalidate ?? []) qc.invalidateQueries({ queryKey: key });
    },
    onError: (err) => {
      if (err instanceof ApiError) {
        toast.error(
          err.message,
          err.violations.map((v) => `${v.rule}: ${v.detail}`),
        );
      } else {
        toast.error((err as Error)?.message || 'The action failed.');
      }
    },
  });
}
