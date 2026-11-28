import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';

/** Observe an element's content width. */
export function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T | null>(null);
  const [w, setW] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    setW(el.clientWidth);
    const ro = new ResizeObserver((entries) => {
      for (const e of entries) setW(Math.floor(e.contentRect.width));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

export interface LegendItem {
  label: string;
  className: string;
  kind?: 'swatch' | 'line';
}

export function Legend({ items }: { items: LegendItem[] }) {
  if (items.length < 2) return null;
  return (
    <ul className="chart-legend">
      {items.map((i) => (
        <li key={i.label}>
          <span className={`${i.kind === 'line' ? 'legend-line' : 'swatch'} ${i.className}`} aria-hidden />
          {i.label}
        </li>
      ))}
    </ul>
  );
}

export function Tooltip({ x, y, width, children }: { x: number; y: number; width: number; children: ReactNode }) {
  // Flip to the left of the pointer when near the right edge.
  const left = x > width - 180 ? x - 12 : x + 12;
  const transform = x > width - 180 ? 'translate(-100%, -50%)' : 'translate(0, -50%)';
  return (
    <div className="chart-tip" style={{ left, top: y, transform }} role="presentation">
      {children}
    </div>
  );
}

/** A figure with title, chart, legend and a toggleable data table. */
export function ChartCard({
  title,
  note,
  legend,
  table,
  children,
}: {
  title: string;
  note?: string;
  legend?: LegendItem[];
  table: { head: string[]; rows: (string | number)[][] };
  children: ReactNode;
}) {
  const [showTable, setShowTable] = useState(false);
  return (
    <figure className="chart-card">
      <figcaption className="chart-head">
        <h2>{title}</h2>
        {note && <p className="small muted">{note}</p>}
      </figcaption>
      {legend && <Legend items={legend} />}
      {showTable ? (
        <div className="chart-table-wrap">
          <table className="chart-table">
            <thead>
              <tr>
                {table.head.map((h, i) => (
                  <th key={h} className={i > 0 ? 'num' : undefined}>
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {table.rows.map((r, i) => (
                <tr key={i}>
                  {r.map((c, j) => (
                    <td key={j} className={j > 0 ? 'num' : undefined}>
                      {c}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        children
      )}
      <button className="btn btn-quiet btn-small chart-toggle" onClick={() => setShowTable((s) => !s)}>
        {showTable ? 'Show chart' : 'Show table'}
      </button>
    </figure>
  );
}

/** Pick ~n evenly spaced indices from a length (always includes first and last). */
export function tickIndices(len: number, n: number): number[] {
  if (len <= n) return Array.from({ length: len }, (_, i) => i);
  const step = (len - 1) / (n - 1);
  return Array.from({ length: n }, (_, i) => Math.round(i * step));
}
