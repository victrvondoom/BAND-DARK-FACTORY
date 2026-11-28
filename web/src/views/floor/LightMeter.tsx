import { useState } from 'react';
import type { Metrics, Vocab } from '../../api/types';
import { fmtInt, fmtPct } from '../../lib/format';
import { LEVELS } from '../../lib/vocab';

/** Share of shipped changes per darkness level over the metrics window: one tall segmented bar. */
export function LightMeter({ vocab, metrics }: { vocab: Vocab; metrics: Metrics }) {
  const totals = LEVELS.map((l) => metrics.series.reduce((sum, b) => sum + (b.by_darkness?.[l] ?? 0), 0));
  const total = totals.reduce((a, b) => a + b, 0);
  const [hover, setHover] = useState<number | null>(null);
  const label = (l: number) => vocab.darkness.find((d) => d.level === l)?.label ?? String(l);

  return (
    <section className="meter" aria-labelledby="meter-title">
      <div className="meter-readout">
        <span className="meter-figure">{fmtPct(metrics.darkness_index)}</span>
        <div>
          <h2 id="meter-title" className="meter-title">
            Shipped without a human
          </h2>
          <p className="muted small">
            {fmtInt(total)} changes shipped in the last {metrics.window_hours} h
          </p>
        </div>
      </div>
      <div className="meter-bar-wrap">
        {total === 0 ? (
          <div className="meter-bar meter-bar-empty">
            <span className="muted small">Nothing has shipped in this window yet.</span>
          </div>
        ) : (
          <div
            className="meter-bar"
            role="img"
            aria-label={LEVELS.map((l) => `${label(l)} ${fmtPct(totals[l] / total)}`).join(', ')}
          >
            {LEVELS.map((l) =>
              totals[l] === 0 ? null : (
                <div
                  key={l}
                  className={`meter-seg ramp-${l}${hover === l ? ' is-hover' : ''}`}
                  style={{ flexGrow: totals[l] }}
                  tabIndex={0}
                  aria-label={`${label(l)}: ${fmtInt(totals[l])} changes, ${fmtPct(totals[l] / total)}`}
                  onPointerEnter={() => setHover(l)}
                  onPointerLeave={() => setHover(null)}
                  onFocus={() => setHover(l)}
                  onBlur={() => setHover(null)}
                >
                  {totals[l] / total >= 0.09 && <span className="meter-seg-label">{fmtPct(totals[l] / total)}</span>}
                </div>
              ),
            )}
          </div>
        )}
        <ul className="meter-legend" aria-hidden={total === 0}>
          {LEVELS.map((l) => (
            <li key={l} className={hover === l ? 'is-hover' : undefined}>
              <span className={`swatch ramp-${l}`} aria-hidden />
              {label(l)}
              {hover === l && <span className="muted"> {fmtInt(totals[l])}</span>}
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}
