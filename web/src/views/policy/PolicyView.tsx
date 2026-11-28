import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Pause, Play, Power, PowerOff } from 'lucide-react';
import { api } from '../../api/client';
import type { Darkness, Envelope, Policy, PolicyField, SimStatus, Vocab } from '../../api/types';
import { qk, useMeta, usePolicy, useSim } from '../../lib/queries';
import { useLive } from '../../live/LiveProvider';
import { PromptDialog } from '../../ui/Dialog';
import { ErrorState, Loading } from '../../ui/States';
import { useAction } from '../../ui/useAction';

export default function PolicyView() {
  const meta = useMeta();
  const policy = usePolicy();
  const factory = useLive((s) => s.factory);
  return (
    <main id="main" className="page">
      <header className="page-head">
        <h1>Policy</h1>
      </header>
      {!factory || !meta.data ? (
        meta.error ? <ErrorState error={meta.error} /> : <Loading />
      ) : (
        <>
          <div className="policy-top">
            <LightSwitch vocab={meta.data} current={factory.max_darkness} />
            <div className="policy-side">
              <LineControl halted={factory.halted} reason={factory.halt_reason} />
              {factory.mode === 'rehearsal' && <Rehearsal />}
            </div>
          </div>
          {policy.error && !policy.data ? (
            <ErrorState error={policy.error} retry={() => policy.refetch()} />
          ) : !policy.data ? (
            <Loading />
          ) : (
            <PolicyForm policy={policy.data.policy} fields={policy.data.fields} />
          )}
        </>
      )}
    </main>
  );
}

function LightSwitch({ vocab, current }: { vocab: Vocab; current: Darkness }) {
  const qc = useQueryClient();
  const set = useAction((l: Darkness) => api.lights(l), {});
  return (
    <section className="panel light-switch" aria-labelledby="ls-h">
      <h2 id="ls-h">Master light switch</h2>
      <p className="small muted">The darkest any change may ship, whatever trust the band has earned.</p>
      <div className="switch-row" role="radiogroup" aria-label="Master light switch">
        {vocab.darkness.map((d) => (
          <button
            key={d.level}
            role="radio"
            aria-checked={d.level === current}
            className={`switch-btn lvl-btn-${d.level}`}
            disabled={set.isPending}
            title={d.description}
            onClick={() =>
              d.level !== current && set.mutate(d.level, { onSuccess: () => qc.invalidateQueries({ queryKey: qk.policy }) })
            }
          >
            <span className={`lvl-swatch lvl-${d.level}`} aria-hidden />
            {d.label}
          </button>
        ))}
      </div>
      <p className="small">{vocab.darkness.find((d) => d.level === current)?.description}</p>
      {current > 0 && (
        <button
          className="btn btn-sodium btn-small"
          disabled={set.isPending}
          onClick={() => set.mutate(0, { onSuccess: () => qc.invalidateQueries({ queryKey: qk.policy }) })}
        >
          Turn the lights on
        </button>
      )}
    </section>
  );
}

function LineControl({ halted, reason }: { halted: boolean; reason: string }) {
  const [asking, setAsking] = useState(false);
  const halt = useAction((r: string) => api.halt(r), { success: 'The line is stopped' });
  const resume = useAction(() => api.resumeFactory(), { success: 'The line is running' });
  return (
    <section className="panel" aria-labelledby="line-h">
      <h2 id="line-h">The line</h2>
      {halted ? (
        <>
          <p className="text-andon">Stopped. {reason}</p>
          <button className="btn btn-default" disabled={resume.isPending} onClick={() => resume.mutate(undefined)}>
            <Power size={16} aria-hidden /> Resume the factory
          </button>
        </>
      ) : (
        <>
          <p className="small muted">Running. Halting stops every agent at its next heartbeat.</p>
          <button className="btn btn-andon" onClick={() => setAsking(true)}>
            <PowerOff size={16} aria-hidden /> Halt the factory
          </button>
        </>
      )}
      <PromptDialog
        open={asking}
        title="Halt the factory"
        label="Why stop the line"
        confirm="Halt the factory"
        tone="andon"
        busy={halt.isPending}
        onClose={() => setAsking(false)}
        onSubmit={(t) => halt.mutateAsync(t).then(() => setAsking(false), () => undefined)}
      />
    </section>
  );
}

const SPEEDS = [60, 300, 600, 1200, 3600];

function Rehearsal() {
  const sim = useSim(true);
  const qc = useQueryClient();
  const set = useAction((b: { running?: boolean; speed?: number }) => api.setSim(b), {});
  const apply = (b: { running?: boolean; speed?: number }) =>
    set.mutate(b, {
      onSuccess: (res) => {
        const r = res as SimStatus | Envelope<SimStatus>;
        const status = 'data' in r && r.data ? r.data : (r as SimStatus);
        if ('enabled' in status) qc.setQueryData(qk.sim, status);
        else qc.invalidateQueries({ queryKey: qk.sim });
      },
    });
  const s = sim.data;
  return (
    <section className="panel" aria-labelledby="sim-h">
      <h2 id="sim-h">Rehearsal</h2>
      {!s ? (
        sim.error ? <ErrorState error={sim.error} /> : <Loading />
      ) : !s.enabled ? (
        <p className="muted small">The simulated swarm is not enabled on this server.</p>
      ) : (
        <>
          <p className="small muted">
            A seeded swarm (seed {s.seed}) on a virtual clock. Nothing here touches the live ledger.
          </p>
          <div className="sim-row">
            <button className="btn btn-default" disabled={set.isPending} onClick={() => apply({ running: !s.running })}>
              {s.running ? <Pause size={16} aria-hidden /> : <Play size={16} aria-hidden />}
              {s.running ? 'Pause' : 'Play'}
            </button>
            <label className="field field-inline">
              <span className="field-label">Speed</span>
              <select value={s.speed} disabled={set.isPending} onChange={(e) => apply({ speed: Number(e.target.value) })}>
                {[...new Set([...SPEEDS, s.speed])].sort((a, b) => a - b).map((v) => (
                  <option key={v} value={v}>
                    {v}× real time
                  </option>
                ))}
              </select>
            </label>
          </div>
        </>
      )}
    </section>
  );
}

function PolicyForm({ policy, fields }: { policy: Policy; fields: PolicyField[] }) {
  const [draft, setDraft] = useState<Record<string, number | boolean>>({});
  const qc = useQueryClient();
  useEffect(() => setDraft({}), [policy]);
  const save = useAction((p: Partial<Policy>) => api.updatePolicy(p), { success: 'Policy saved' });
  const groups = useMemo(() => {
    const m = new Map<string, PolicyField[]>();
    for (const f of fields) {
      if (!m.has(f.group)) m.set(f.group, []);
      m.get(f.group)!.push(f);
    }
    return [...m.entries()];
  }, [fields]);
  const dirty = Object.keys(draft).length > 0;
  const value = (f: PolicyField) => (f.key in draft ? draft[f.key] : (policy[f.key] as number | boolean));
  const change = (f: PolicyField, v: number | boolean) => {
    setDraft((d) => {
      const next = { ...d };
      if (v === policy[f.key]) delete next[f.key];
      else next[f.key] = v;
      return next;
    });
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(draft, { onSuccess: () => qc.invalidateQueries({ queryKey: qk.policy }) });
  };

  if (fields.length === 0) return <p className="muted">This server exposes no editable policy.</p>;
  return (
    <form className="policy-form" onSubmit={submit}>
      {groups.map(([group, fs]) => (
        <fieldset key={group} className="policy-group">
          <legend>{group}</legend>
          {fs.map((f) => {
            const v = value(f);
            const id = `pf-${f.key}`;
            return (
              <div key={f.key} className={`policy-field${f.key in draft ? ' is-dirty' : ''}`}>
                {f.type === 'bool' ? (
                  <label className="check" htmlFor={id}>
                    <input id={id} type="checkbox" checked={Boolean(v)} onChange={(e) => change(f, e.target.checked)} />
                    <span className="field-label">{f.label}</span>
                  </label>
                ) : (
                  <label className="field-label" htmlFor={id}>
                    {f.label}
                  </label>
                )}
                {f.type !== 'bool' && (
                  <input
                    id={id}
                    type="number"
                    min={f.min}
                    max={f.max}
                    step={f.step || (f.type === 'int' ? 1 : 0.01)}
                    value={typeof v === 'number' ? v : ''}
                    onChange={(e) => {
                      const n = e.target.value === '' ? NaN : Number(e.target.value);
                      if (!Number.isNaN(n)) change(f, f.type === 'int' ? Math.round(n) : n);
                    }}
                  />
                )}
                <p className="field-help">
                  {f.help}
                  {f.type !== 'bool' && (
                    <span className="muted">
                      {' '}
                      Range {f.min} to {f.max}.
                    </span>
                  )}
                </p>
              </div>
            );
          })}
        </fieldset>
      ))}
      <div className="form-actions policy-actions">
        <button type="button" className="btn btn-quiet" disabled={!dirty} onClick={() => setDraft({})}>
          Discard changes
        </button>
        <button type="submit" className="btn btn-default" disabled={!dirty || save.isPending}>
          Save policy
        </button>
      </div>
    </form>
  );
}
