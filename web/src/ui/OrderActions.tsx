import { useState } from 'react';
import { Check, CircleStop, MessageSquareWarning, Play, Undo2, X } from 'lucide-react';
import { api } from '../api/client';
import type { Order, Vocab } from '../api/types';
import { orderActions } from '../lib/vocab';
import { qk } from '../lib/queries';
import { PromptDialog } from './Dialog';
import { useAction } from './useAction';

type Ask = null | 'changes' | 'andon' | 'cancel' | 'regression';

export function OrderActions({
  order,
  vocab,
  compact = false,
}: {
  order: Order;
  vocab: Vocab | undefined;
  /** compact: only the human-queue actions (approve / request changes / resume). */
  compact?: boolean;
}) {
  const [ask, setAsk] = useState<Ask>(null);
  const can = orderActions(vocab, order);
  const inv = { invalidate: [[...qk.order(order.id)], ['orders']] };
  const approve = useAction(() => api.approve(order.id), { success: `${order.ref} approved`, ...inv });
  const changes = useAction((note: string) => api.requestChanges(order.id, note), {
    success: `Changes requested on ${order.ref}`,
    ...inv,
  });
  const andon = useAction((reason: string) => api.andon(order.id, reason), {
    success: `Andon pulled on ${order.ref}`,
    ...inv,
  });
  const resume = useAction(() => api.resume(order.id), { success: `${order.ref} resumed`, ...inv });
  const cancel = useAction((reason: string) => api.cancel(order.id, reason || undefined), {
    success: `${order.ref} cancelled`,
    ...inv,
  });
  const regression = useAction((note: string) => api.regression(order.id, note), {
    success: `Regression reported on ${order.ref}`,
    ...inv,
  });
  const close = () => setAsk(null);
  const after = (p: Promise<unknown>) => p.then(close, () => undefined);

  return (
    <div className={`actions${compact ? ' actions-compact' : ''}`}>
      {can.approve && (
        <button className="btn btn-sodium" disabled={approve.isPending} onClick={() => approve.mutate(undefined)}>
          <Check size={16} aria-hidden /> Approve
        </button>
      )}
      {can.changes && (
        <button className="btn btn-default" onClick={() => setAsk('changes')}>
          <MessageSquareWarning size={16} aria-hidden /> Request changes
        </button>
      )}
      {can.resume && (
        <button className="btn btn-default" disabled={resume.isPending} onClick={() => resume.mutate(undefined)}>
          <Play size={16} aria-hidden /> Resume
        </button>
      )}
      {!compact && can.andon && (
        <button className="btn btn-andon" onClick={() => setAsk('andon')}>
          <CircleStop size={16} aria-hidden /> Pull the andon
        </button>
      )}
      {!compact && can.regression && (
        <button className="btn btn-andon" onClick={() => setAsk('regression')}>
          <Undo2 size={16} aria-hidden /> Report regression
        </button>
      )}
      {!compact && can.cancel && (
        <button className="btn btn-quiet" onClick={() => setAsk('cancel')}>
          <X size={16} aria-hidden /> Cancel order
        </button>
      )}

      <PromptDialog
        open={ask === 'changes'}
        title={`Request changes on ${order.ref}`}
        label="What needs to change"
        help="The builder gets this note with the order. It counts as rework."
        confirm="Request changes"
        busy={changes.isPending}
        onClose={close}
        onSubmit={(t) => after(changes.mutateAsync(t))}
      />
      <PromptDialog
        open={ask === 'andon'}
        title={`Pull the andon on ${order.ref}`}
        label="Why stop this order"
        help="The order stops where it is until someone resumes it."
        confirm="Pull the andon"
        tone="andon"
        busy={andon.isPending}
        onClose={close}
        onSubmit={(t) => after(andon.mutateAsync(t))}
      />
      <PromptDialog
        open={ask === 'cancel'}
        title={`Cancel ${order.ref}`}
        label="Reason (optional)"
        confirm="Cancel order"
        tone="andon"
        required={false}
        busy={cancel.isPending}
        onClose={close}
        onSubmit={(t) => after(cancel.mutateAsync(t))}
      />
      <PromptDialog
        open={ask === 'regression'}
        title={`Report a regression on ${order.ref}`}
        label="What broke"
        help="The builder loses trust in the touched zones."
        confirm="Report regression"
        tone="andon"
        busy={regression.isPending}
        onClose={close}
        onSubmit={(t) => after(regression.mutateAsync(t))}
      />
    </div>
  );
}
