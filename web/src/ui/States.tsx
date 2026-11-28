import type { ReactNode } from 'react';
import { ApiError } from '../api/client';

export function Loading({ label = 'Reading the ledger' }: { label?: string }) {
  return (
    <div className="state state-loading" role="status" aria-live="polite">
      <span className="loading-led" aria-hidden />
      <span>{label}</span>
    </div>
  );
}

export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="state state-empty">
      <p>{children}</p>
      {action}
    </div>
  );
}

export function ErrorState({ error, retry }: { error: unknown; retry?: () => void }) {
  const msg =
    error instanceof ApiError || error instanceof Error ? error.message : 'Something went wrong reading the ledger.';
  const notFound = error instanceof ApiError && error.status === 404;
  return (
    <div className="state state-error" role="alert">
      <p>{notFound ? 'The ledger has no record of this.' : msg}</p>
      {notFound && <p className="small muted">{msg}</p>}
      {retry && (
        <button className="btn btn-quiet" onClick={retry}>
          Try again
        </button>
      )}
    </div>
  );
}

/** Render loading / error / content for a query result. */
export function QueryView<T>({
  q,
  children,
  label,
}: {
  q: { data: T | undefined; error: unknown; isPending: boolean; refetch: () => unknown };
  children: (data: T) => ReactNode;
  label?: string;
}) {
  if (q.data !== undefined) return <>{children(q.data)}</>;
  if (q.error) return <ErrorState error={q.error} retry={() => q.refetch()} />;
  return <Loading label={label} />;
}
