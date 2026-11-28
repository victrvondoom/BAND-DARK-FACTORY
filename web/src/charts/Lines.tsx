import { useState, type PointerEvent } from 'react';
import { scaleLinear, scaleUtc } from 'd3-scale';
import { curveLinear, curveStepAfter, line } from 'd3-shape';
import { Tooltip, useWidth } from './frame';

/** UTC axis ticks in one style per axis: clock time within two days, else "Nov 29". */
export function utcTick(d: Date, spanMs: number): string {
  if (spanMs <= 48 * 3600_000) return d.toISOString().slice(11, 16);
  return d.toLocaleString('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' });
}

export interface LineSeries {
  label: string;
  className: string; // stroke class
  values: (number | null)[];
}

const M = { top: 14, right: 16, bottom: 26, left: 40 };

/** Line chart over time on one y axis. `step` draws a step-after series (state changes). */
export function Lines({
  times,
  series,
  height = 200,
  yDomain,
  yTicks,
  yFormat = (n: number) => String(n),
  step = false,
  ariaLabel,
  tipTime,
  endLabels = false,
  leftMargin = M.left,
}: {
  times: number[];
  series: LineSeries[];
  height?: number;
  yDomain?: [number, number];
  yTicks?: number[];
  yFormat?: (n: number) => string;
  step?: boolean;
  ariaLabel: string;
  tipTime: (t: number) => string;
  endLabels?: boolean;
  leftMargin?: number;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const m = { ...M, left: leftMargin, right: endLabels ? 70 : M.right };
  const iw = Math.max(0, width - m.left - m.right);
  const ih = height - m.top - m.bottom;
  const all = series.flatMap((s) => s.values.filter((v): v is number => v !== null));
  const domain = yDomain ?? [0, Math.max(1, ...all)];
  const y = scaleLinear().domain(domain).range([ih, 0]);
  if (!yDomain) y.nice(4);
  const tmin = times[0] ?? 0;
  const tmax = times[times.length - 1] ?? 1;
  const x = scaleUtc()
    .domain([tmin, tmax === tmin ? tmin + 1 : tmax])
    .range([0, iw]);
  const gen = line<[number, number | null]>()
    .defined((d) => d[1] !== null)
    .x((d) => x(d[0]))
    .y((d) => y(d[1] as number))
    .curve(step ? curveStepAfter : curveLinear);
  const xTicks = x.ticks(Math.max(2, Math.floor(iw / 90)));
  const span = x.domain()[1].getTime() - x.domain()[0].getTime();
  const tickFmt = (d: Date) => utcTick(d, span);

  const onMove = (e: PointerEvent<SVGRectElement>) => {
    const box = (e.currentTarget as SVGRectElement).getBoundingClientRect();
    const px = e.clientX - box.left;
    const t = x.invert(px).getTime();
    let best = 0;
    for (let i = 0; i < times.length; i++) {
      if (step ? times[i] <= t : Math.abs(times[i] - t) < Math.abs(times[best] - t)) best = i;
    }
    setHover(best);
  };

  return (
    <div className="chart" ref={ref} style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} role="img" aria-label={ariaLabel}>
          <g transform={`translate(${m.left},${m.top})`}>
            {(yTicks ?? y.ticks(4)).map((t) => (
              <g key={t} transform={`translate(0,${y(t)})`}>
                <line x2={iw} className="grid" />
                <text x={-8} dy="0.32em" className="axis-text" textAnchor="end">
                  {yFormat(t)}
                </text>
              </g>
            ))}
            <line y1={ih} y2={ih} x2={iw} className="axis" />
            {xTicks.map((t) => (
              <text key={+t} x={x(t)} y={ih + 18} className="axis-text" textAnchor="middle">
                {tickFmt(t)}
              </text>
            ))}
            {series.map((s) => {
              const pts = times.map((t, i) => [t, s.values[i] ?? null] as [number, number | null]);
              // Extend a step series to the right edge so the current level reads as "now".
              return <path key={s.label} d={gen(pts) ?? ''} className={`line ${s.className}`} />;
            })}
            {endLabels &&
              series.map((s) => {
                const lastI = s.values.map((v, i) => (v === null ? -1 : i)).filter((i) => i >= 0).pop();
                if (lastI === undefined) return null;
                return (
                  <text
                    key={s.label}
                    x={x(times[lastI]) + 8}
                    y={y(s.values[lastI] as number)}
                    dy="0.32em"
                    className="end-label"
                  >
                    {s.label}
                  </text>
                );
              })}
            {hover !== null && (
              <g>
                <line x1={x(times[hover])} x2={x(times[hover])} y2={ih} className="crosshair" />
                {series.map((s) =>
                  s.values[hover] === null || s.values[hover] === undefined ? null : (
                    <circle
                      key={s.label}
                      cx={x(times[hover])}
                      cy={y(s.values[hover] as number)}
                      r={4}
                      className={`dot ${s.className}`}
                    />
                  ),
                )}
              </g>
            )}
            <rect
              width={iw}
              height={ih}
              fill="transparent"
              onPointerMove={onMove}
              onPointerLeave={() => setHover(null)}
            />
          </g>
        </svg>
      )}
      {hover !== null && times[hover] !== undefined && (
        <Tooltip x={m.left + x(times[hover])} y={m.top + ih / 3} width={width}>
          <p className="tip-head">{tipTime(times[hover])}</p>
          {series.map((s) => (
            <p key={s.label} className="tip-row">
              {series.length > 1 && <span className={`legend-line ${s.className}`} aria-hidden />}
              {s.label}
              <span className="num">
                {s.values[hover] === null || s.values[hover] === undefined ? '–' : yFormat(s.values[hover] as number)}
              </span>
            </p>
          ))}
        </Tooltip>
      )}
    </div>
  );
}
