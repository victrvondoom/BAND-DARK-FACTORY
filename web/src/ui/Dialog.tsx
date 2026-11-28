import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { X } from 'lucide-react';

interface DialogProps {
  open: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
}

/** Native modal dialog: focus trap, Escape and inert background come from the platform. */
export function Dialog({ open, title, onClose, children, wide }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);
  return (
    <dialog
      ref={ref}
      className={`dialog${wide ? ' dialog-wide' : ''}`}
      aria-labelledby={titleId}
      onClose={onClose}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      {open && (
        <>
          <header className="dialog-head">
            <h2 id={titleId}>{title}</h2>
            <button className="icon-btn" aria-label="Close" onClick={onClose}>
              <X size={18} aria-hidden />
            </button>
          </header>
          <div className="dialog-body">{children}</div>
        </>
      )}
    </dialog>
  );
}

interface PromptProps {
  open: boolean;
  title: string;
  label: string;
  help?: string;
  confirm: string;
  tone?: 'default' | 'sodium' | 'andon';
  required?: boolean;
  multiline?: boolean;
  extra?: ReactNode;
  busy?: boolean;
  onClose: () => void;
  onSubmit: (text: string) => void;
}

/** Ask for one line of text (a reason, a note) before an action. */
export function PromptDialog({
  open,
  title,
  label,
  help,
  confirm,
  tone = 'default',
  required = true,
  multiline = true,
  extra,
  busy,
  onClose,
  onSubmit,
}: PromptProps) {
  const [text, setText] = useState('');
  const id = useId();
  useEffect(() => {
    if (open) setText('');
  }, [open]);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (required && !text.trim()) return;
    onSubmit(text.trim());
  };
  return (
    <Dialog open={open} title={title} onClose={onClose}>
      <form onSubmit={submit} className="form-stack">
        <label className="field">
          <span className="field-label">{label}</span>
          {multiline ? (
            <textarea
              id={id}
              rows={3}
              value={text}
              required={required}
              autoFocus
              onChange={(e) => setText(e.target.value)}
            />
          ) : (
            <input id={id} value={text} required={required} autoFocus onChange={(e) => setText(e.target.value)} />
          )}
          {help && <span className="field-help">{help}</span>}
        </label>
        {extra}
        <div className="form-actions">
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            Keep it as is
          </button>
          <button type="submit" className={`btn btn-${tone}`} disabled={busy || (required && !text.trim())}>
            {confirm}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
