import { useEffect, useRef, useState, type FormEvent } from 'react';
import { KeyRound } from 'lucide-react';
import { setAuthHandler, setToken, type ApiError } from '../api/client';
import { Dialog } from './Dialog';

/** Shown when a write comes back 401/403. The token is kept in sessionStorage as band.token. */
export function TokenPrompt() {
  const [pending, setPending] = useState<ApiError | null>(null);
  const [value, setValue] = useState('');
  const resolver = useRef<((ok: boolean) => void) | null>(null);

  useEffect(() => {
    setAuthHandler(
      (err) =>
        new Promise<boolean>((resolve) => {
          resolver.current?.(false);
          resolver.current = resolve;
          setValue('');
          setPending(err);
        }),
    );
    return () => setAuthHandler(null);
  }, []);

  const finish = (ok: boolean) => {
    resolver.current?.(ok);
    resolver.current = null;
    setPending(null);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!value.trim()) return;
    setToken(value.trim());
    finish(true);
  };

  return (
    <Dialog open={pending !== null} title="Operator token needed" onClose={() => finish(false)}>
      <form onSubmit={submit} className="form-stack">
        <p className="muted small">
          {pending?.message || 'This server only accepts operator actions with a token.'} Paste the value of
          BAND_OPERATOR_TOKEN. It is kept for this browser tab only.
        </p>
        <label className="field">
          <span className="field-label">Operator token</span>
          <input
            type="password"
            autoComplete="off"
            autoFocus
            value={value}
            onChange={(e) => setValue(e.target.value)}
          />
        </label>
        <div className="form-actions">
          <button type="button" className="btn btn-quiet" onClick={() => finish(false)}>
            Cancel
          </button>
          <button type="submit" className="btn btn-default" disabled={!value.trim()}>
            <KeyRound size={16} aria-hidden /> Use token and retry
          </button>
        </div>
      </form>
    </Dialog>
  );
}
