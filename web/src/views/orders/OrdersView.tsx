import { useState, type FormEvent } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Plus } from 'lucide-react';
import { api } from '../../api/client';
import type { Kind, State, Vocab } from '../../api/types';
import { fmtAgo, parsePaths } from '../../lib/format';
import { useMeta, useOrders, useZones } from '../../lib/queries';
import { kindLabel } from '../../lib/vocab';
import { useLive } from '../../live/LiveProvider';
import { DarknessChip, StateChip } from '../../ui/Chips';
import { Dialog } from '../../ui/Dialog';
import { Empty, ErrorState, Loading } from '../../ui/States';
import { useAction } from '../../ui/useAction';

export default function OrdersView() {
  const meta = useMeta();
  const zones = useZones();
  const [params, setParams] = useSearchParams();
  const state = (params.get('state') ?? '') as State | '';
  const zone = params.get('zone') ?? '';
  const q = params.get('q') ?? '';
  const orders = useOrders({ state, zone, q, limit: 200 });
  const now = useLive((s) => s.factory?.clock.now ?? '');
  const [creating, setCreating] = useState(false);
  const vocab = meta.data;

  const set = (k: string, v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set(k, v);
    else next.delete(k);
    setParams(next, { replace: true });
  };

  return (
    <main id="main" className="page">
      <header className="page-head">
        <h1>Orders</h1>
        <button className="btn btn-default" onClick={() => setCreating(true)} disabled={!vocab}>
          <Plus size={16} aria-hidden /> New work order
        </button>
      </header>
      <div className="filters" role="search">
        <label className="field field-inline">
          <span className="field-label">State</span>
          <select value={state} onChange={(e) => set('state', e.target.value)}>
            <option value="">Any state</option>
            {vocab?.states.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
        <label className="field field-inline">
          <span className="field-label">Zone</span>
          <select value={zone} onChange={(e) => set('zone', e.target.value)}>
            <option value="">Any zone</option>
            {zones.data?.zones.map((z) => (
              <option key={z.id} value={z.id}>
                {z.name}
              </option>
            ))}
          </select>
        </label>
        <label className="field field-inline field-grow">
          <span className="field-label">Search</span>
          <input type="search" value={q} placeholder="Title, ref or spec" onChange={(e) => set('q', e.target.value)} />
        </label>
      </div>
      {orders.error && !orders.data ? (
        <ErrorState error={orders.error} retry={() => orders.refetch()} />
      ) : !orders.data || !vocab ? (
        <Loading />
      ) : orders.data.orders.length === 0 ? (
        <Empty
          action={
            <button className="btn btn-default" onClick={() => setCreating(true)}>
              <Plus size={16} aria-hidden /> New work order
            </button>
          }
        >
          {state || zone || q ? 'No orders match these filters.' : 'No work orders yet. Add one to start the line.'}
        </Empty>
      ) : (
        <div className="table-wrap">
          <table className="table orders-table">
            <thead>
              <tr>
                <th>Order</th>
                <th>Title</th>
                <th className="hide-sm">Kind</th>
                <th>State</th>
                <th className="hide-sm">Zones</th>
                <th className="hide-md">Builder</th>
                <th className="hide-md">Darkness</th>
                <th className="num hide-sm">Updated</th>
              </tr>
            </thead>
            <tbody>
              {orders.data.orders.map((o) => (
                <tr key={o.id}>
                  <td>
                    <Link to={`/orders/${o.id}`} className="order-ref">
                      {o.ref}
                    </Link>
                  </td>
                  <td className="cell-title">
                    <Link to={`/orders/${o.id}`}>{o.title}</Link>
                  </td>
                  <td className="hide-sm">{kindLabel(vocab, o.kind)}</td>
                  <td>
                    <StateChip vocab={vocab} state={o.state} />
                  </td>
                  <td className="hide-sm">{o.zones.join(', ') || <span className="muted">–</span>}</td>
                  <td className="hide-md">{o.builder || <span className="muted">–</span>}</td>
                  <td className="hide-md">
                    <DarknessChip vocab={vocab} level={o.darkness} audit={o.audit} />
                  </td>
                  <td className="num muted hide-sm">{fmtAgo(o.updated_at, now)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {vocab && <NewOrderDialog open={creating} vocab={vocab} onClose={() => setCreating(false)} />}
    </main>
  );
}

function NewOrderDialog({ open, vocab, onClose }: { open: boolean; vocab: Vocab; onClose: () => void }) {
  const [title, setTitle] = useState('');
  const [spec, setSpec] = useState('');
  const [kind, setKind] = useState<Kind>((vocab.kinds[0]?.id as Kind) ?? 'feature');
  const [priority, setPriority] = useState<0 | 1 | 2 | 3>(2);
  const [paths, setPaths] = useState('');
  const [est, setEst] = useState('');
  const [due, setDue] = useState('');
  const create = useAction(api.createOrder, { invalidate: [['orders']] });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const p = parsePaths(paths);
    create.mutate(
      {
        title: title.trim(),
        spec: spec.trim(),
        kind,
        priority,
        paths: p.length ? p : undefined,
        est_hours: est ? Number(est) : undefined,
        due_at: due ? new Date(due).toISOString() : undefined,
      },
      {
        onSuccess: () => {
          setTitle('');
          setSpec('');
          setPaths('');
          setEst('');
          setDue('');
          onClose();
        },
      },
    );
  };

  return (
    <Dialog open={open} title="New work order" onClose={onClose} wide>
      <form className="form-stack" onSubmit={submit}>
        <label className="field">
          <span className="field-label">Title</span>
          <input required value={title} onChange={(e) => setTitle(e.target.value)} autoFocus />
        </label>
        <label className="field">
          <span className="field-label">Spec</span>
          <textarea
            required
            rows={4}
            value={spec}
            onChange={(e) => setSpec(e.target.value)}
            placeholder="What to build and how the inspector will know it works"
          />
        </label>
        <div className="form-row">
          <label className="field">
            <span className="field-label">Kind</span>
            <select value={kind} onChange={(e) => setKind(e.target.value as Kind)}>
              {vocab.kinds.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.label}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            <span className="field-label">Priority</span>
            <select value={priority} onChange={(e) => setPriority(Number(e.target.value) as 0 | 1 | 2 | 3)}>
              <option value={0}>0, urgent</option>
              <option value={1}>1, high</option>
              <option value={2}>2, normal</option>
              <option value={3}>3, low</option>
            </select>
          </label>
          <label className="field">
            <span className="field-label">Estimate (hours)</span>
            <input type="number" min={0} step={0.5} value={est} onChange={(e) => setEst(e.target.value)} />
          </label>
        </div>
        <label className="field">
          <span className="field-label">Paths (optional)</span>
          <textarea rows={2} value={paths} onChange={(e) => setPaths(e.target.value)} placeholder="services/api/handlers.go" />
          <span className="field-help">One per line. Leave empty and an architect plans the paths; paths decide zones.</span>
        </label>
        <label className="field">
          <span className="field-label">Due (optional)</span>
          <input type="datetime-local" value={due} onChange={(e) => setDue(e.target.value)} />
        </label>
        <div className="form-actions">
          <button type="button" className="btn btn-quiet" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="btn btn-default" disabled={create.isPending || !title.trim() || !spec.trim()}>
            Add to the line
          </button>
        </div>
      </form>
    </Dialog>
  );
}
