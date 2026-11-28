import { useState } from 'react';
import { scaleBand, scaleLinear } from 'd3-scale';
import { Tooltip, tickIndices, useWidth } from './frame';

export interface ColumnDatum {
  key: string;
  tick: string; // axis label
  tip: string; // tooltip heading
  values: number[]; // one per series (stacked bottom → top)
}
export interface ColumnSeries {
  label: string;
  className: string; // fill class
}

const M = { top: 12, right: 8, bottom: 26, left: 40 };
const GAP = 2;
const MAX_BAR = 24;

/** Column chart, stacked when there is more than one series. */
export function Columns({
  data,
  series,
  height = 200,
  yFormat = (n: number) => String(n),
  ariaLabel,
}: {
  data: ColumnDatum[];
  series: ColumnSeries[];
  height?: number;
  yFormat?: (n: number) => string;
  ariaLabel: string;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const iw = Math.max(0, width - M.left - M.right);
  const ih = height - M.top - M.bottom;
  const totals = data.map((d) => d.values.reduce((a, b) => a + b, 0));
  const max = Math.max(1, ...totals);
  const y = scaleLinear().domain([0, max]).nice(4).range([ih, 0]);
  const x = scaleBand<string>()
    .domain(data.map((d) => d.key))
    .range([0, iw])
    .paddingInner(data.length > 30 ? 0.12 : 0.3)
    .paddingOuter(0.1);
  const bw = Math.min(MAX_BAR, x.bandwidth());
  const ticks = tickIndices(data.length, Math.max(2, Math.floor(iw / 70)));

  return (
    <div className="chart" ref={ref} style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} role="img" aria-label={ariaLabel}>
          <g transform={`translate(${M.left},${M.top})`}>
            {y.ticks(4).map((t) => (
              <g key={t} transform={`translate(0,${y(t)})`}>
                <line x2={iw} className="grid" />
                <text x={-8} dy="0.32em" className="axis-text" textAnchor="end">
                  {yFormat(t)}
                </text>
              </g>
            ))}
            {data.map((d, i) => {
              const cx = (x(d.key) ?? 0) + (x.bandwidth() - bw) / 2;
              let acc = 0;
              const top = d.values.reduce((last, v, si) => (v > 0 ? si : last), -1);
              return (
                <g key={d.key}>
                  {d.values.map((v, si) => {
                    if (v <= 0) return null;
                    const y0 = y(acc);
                    acc += v;
                    const y1 = y(acc);
                    const h = Math.max(1, y0 - y1 - (si === top ? 0 : GAP));
                    const r = si === top ? Math.min(4, bw / 2, h) : 0;
                    const path = `M${cx},${y0}V${y0 - h + r}${r ? `Q${cx},${y0 - h} ${cx + r},${y0 - h}` : ''}H${cx + bw - r}${r ? `Q${cx + bw},${y0 - h} ${cx + bw},${y0 - h + r}` : ''}V${y0}Z`;
                    // Lower segments sit on the gap: shift them so the gap is above each one.
                    return (
                      <path
                        key={si}
                        d={path}
                        className={`${series[si]?.className ?? ''}${hover !== null && hover !== i ? ' is-dim' : ''}`}
                      />
                    );
                  })}
                </g>
              );
            })}
            <line y1={ih} y2={ih} x2={iw} className="axis" />
            {ticks.map((i) => {
              const d = data[i];
              if (!d) return null;
              return (
                <text
                  key={d.key}
                  x={(x(d.key) ?? 0) + x.bandwidth() / 2}
                  y={ih + 18}
                  className="axis-text"
                  textAnchor="middle"
                >
                  {d.tick}
                </text>
              );
            })}
            {data.map((d, i) => (
              <rect
                key={d.key}
                x={x(d.key) ?? 0}
                width={x.step()}
                y={0}
                height={ih}
                fill="transparent"
                onPointerEnter={() => setHover(i)}
                onPointerLeave={() => setHover(null)}
              />
            ))}
          </g>
        </svg>
      )}
      {hover !== null && data[hover] && (
        <Tooltip x={M.left + (x(data[hover].key) ?? 0) + x.bandwidth() / 2} y={M.top + ih / 3} width={width}>
          <p className="tip-head">{data[hover].tip}</p>
          {series.length > 1 ? (
            [...series]
              .map((s, si) => ({ s, si }))
              .reverse()
              .map(({ s, si }) => (
                <p key={s.label} className="tip-row">
                  <span className={`swatch ${s.className}`} aria-hidden />
                  {s.label}
                  <span className="num">{yFormat(data[hover].values[si] ?? 0)}</span>
                </p>
              ))
          ) : (
            <p className="tip-row">
              {series[0]?.label}
              <span className="num">{yFormat(data[hover].values[0] ?? 0)}</span>
            </p>
          )}
        </Tooltip>
      )}
    </div>
  );
}
