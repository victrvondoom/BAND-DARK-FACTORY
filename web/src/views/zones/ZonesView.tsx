import { Link } from 'react-router';
import type { Vocab, Zone } from '../../api/types';
import { Lines } from '../../charts/Lines';
import { fmtDateTime, fmtPct, parseISO } from '../../lib/format';
import { useMeta, useZones } from '../../lib/queries';
import { darknessLabel, LEVELS } from '../../lib/vocab';
import { useLive } from '../../live/LiveProvider';
import { DarknessChip } from '../../ui/Chips';
import { Empty, ErrorState, Loading } from '../../ui/States';

export default function ZonesView() {
  const meta = useMeta();
  const zones = useZones();
  const now = useLive((s) => s.factory?.clock.now ?? '');
  return (
    <main id="main" className="page">
      <header className="page-head">
        <h1>Zones</h1>
      </header>
      <p className="muted lede">
        Paths decide zones. Each zone can never go darker than its ceiling; how dark it can go today depends on the
        trust its best active builder has earned there.
      </p>
      {zones.error && !zones.data ? (
        <ErrorState error={zones.error} retry={() => zones.refetch()} />
      ) : !zones.data || !meta.data ? (
        <Loading />
      ) : zones.data.zones.length === 0 ? (
        <Empty>No zones are configured. Add them in .band/zones.yaml.</Empty>
      ) : (
        <div className="zone-grid">
          {zones.data.zones.map((z) => (
            <ZoneCard key={z.id} z={z} vocab={meta.data} now={now} />
          ))}
        </div>
      )}
    </main>
  );
}

function ZoneCard({ z, vocab, now }: { z: Zone; vocab: Vocab; now: string }) {
  const hist = z.history ?? [];
  const nowMs = parseISO(now) ?? Date.now();
  const times = hist.map((h) => parseISO(h.at) ?? 0);
  const values: (number | null)[] = hist.map((h) => h.level);
  // Extend the step to the factory clock so the current level reaches "now".
  if (hist.length > 0 && nowMs > times[times.length - 1]) {
    times.push(nowMs);
    values.push(hist[hist.length - 1].level);
  }
  return (
    <article className={`zone-card bay-lvl-${z.achievable}`} aria-labelledby={`zone-${z.id}`}>
      <div className="bay-pool" aria-hidden />
      <header className="zone-head">
        <h2 id={`zone-${z.id}`} className="zone-stencil">
          {z.name}
        </h2>
        <p className="small muted">{z.description}</p>
      </header>
      <dl className="kv kv-tight">
        <dt>Achievable now</dt>
        <dd>
          <DarknessChip vocab={vocab} level={z.achievable} />
        </dd>
        <dt>Ceiling</dt>
        <dd>{darknessLabel(vocab, z.ceiling)}</dd>
        <dt>Risk points</dt>
        <dd>{z.risk}</dd>
        <dt>Best builder</dt>
        <dd>{z.best_agent ? <Link to={`/band/${z.best_agent}`}>{z.best_agent}</Link> : '–'}</dd>
        <dt>Open orders</dt>
        <dd>
          <Link to={`/orders?zone=${encodeURIComponent(z.id)}`}>{z.open}</Link>
        </dd>
        <dt>Shipped dark</dt>
        <dd>
          {z.shipped_dark} of {z.shipped}
          {z.shipped > 0 && <span className="muted"> ({fmtPct(z.shipped_dark / z.shipped)})</span>}
        </dd>
        <dt>Paths</dt>
        <dd>
          <ul className="paths">
            {z.paths.map((p) => (
              <li key={p} className="mono">
                {p}
              </li>
            ))}
          </ul>
        </dd>
      </dl>
      <div className="zone-chart">
        <h3 className="small">Achievable darkness over time</h3>
        {hist.length === 0 ? (
          <p className="muted small">No history yet.</p>
        ) : (
          <Lines
            times={times}
            series={[{ label: 'Achievable', className: 'stroke-sodium', values }]}
            step
            height={150}
            yDomain={[0, 4]}
            yTicks={[...LEVELS]}
            yFormat={(n) => darknessLabel(vocab, n)}
            leftMargin={72}
            tipTime={(t) => fmtDateTime(new Date(t).toISOString())}
            ariaLabel={`${z.name}: achievable darkness over time, now ${darknessLabel(vocab, z.achievable)}`}
          />
        )}
      </div>
    </article>
  );
}
