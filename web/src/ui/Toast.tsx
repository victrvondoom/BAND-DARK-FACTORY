import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { CircleAlert, CircleCheck, X } from 'lucide-react';

export type ToastTone = 'ok' | 'error';
interface Toast {
  id: number;
  tone: ToastTone;
  text: string;
  detail?: string[];
}

interface ToastApi {
  show: (tone: ToastTone, text: string, detail?: string[]) => void;
  error: (text: string, detail?: string[]) => void;
  ok: (text: string) => void;
}

const ToastContext = createContext<ToastApi | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const seq = useRef(0);
  const dismiss = useCallback((id: number) => setToasts((t) => t.filter((x) => x.id !== id)), []);
  const show = useCallback(
    (tone: ToastTone, text: string, detail?: string[]) => {
      const id = ++seq.current;
      setToasts((t) => [...t.slice(-3), { id, tone, text, detail }]);
      setTimeout(() => dismiss(id), tone === 'error' ? 8000 : 4000);
    },
    [dismiss],
  );
  const api = useMemo<ToastApi>(
    () => ({ show, error: (t, d) => show('error', t, d), ok: (t) => show('ok', t) }),
    [show],
  );
  return (
    <ToastContext.Provider value={api}>
      {children}
      <div className="toasts" role="region" aria-label="Notifications">
        <div aria-live="polite" className="toasts-inner">
          <AnimatePresence initial={false}>
            {toasts.map((t) => (
              <motion.div
                key={t.id}
                layout
                initial={{ opacity: 0, y: 8 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.18 }}
                className={`toast toast-${t.tone}`}
                role={t.tone === 'error' ? 'alert' : 'status'}
              >
                {t.tone === 'error' ? <CircleAlert size={18} aria-hidden /> : <CircleCheck size={18} aria-hidden />}
                <div className="toast-body">
                  <p>{t.text}</p>
                  {t.detail?.map((d, i) => (
                    <p key={i} className="small muted">
                      {d}
                    </p>
                  ))}
                </div>
                <button className="icon-btn" aria-label="Dismiss notification" onClick={() => dismiss(t.id)}>
                  <X size={16} aria-hidden />
                </button>
              </motion.div>
            ))}
          </AnimatePresence>
        </div>
      </div>
    </ToastContext.Provider>
  );
}

export function useToast(): ToastApi {
  const t = useContext(ToastContext);
  if (!t) throw new Error('useToast outside ToastProvider');
  return t;
}
