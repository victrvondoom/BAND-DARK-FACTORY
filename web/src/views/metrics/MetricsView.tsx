import { useState } from 'react';
import type { Metrics, Vocab } from '../../api/types';
import { Columns } from '../../charts/Columns';
import { ChartCard } from '../../charts/frame';
import { Lines } from '../../charts/Lines';
import { fmtDateTime, fmtHours, fmtInt, fmtMinutes, fmtNum, fmtPct, parseISO } from '../../lib/format';
import { useMeta, useMetrics } from '../../lib/queries';
import { darknessLabel, LEVELS } from '../../lib/vocab';
import { ErrorState, Loading } from '../../ui/States';

const WINDOWS = [
  { hours: 24, bucket: 60, label: 'Last 24 hours' },
  { hours: 72, bucket: 180, label: 'Last 3 days' },
  { hours: 168, bucket: 360, label: 'Last 7 days' },
];

export default function MetricsView() {
  const [wi, setWi] = useState(0);
  const w = WINDOWS[wi];
  const meta = useMeta();
  const m = useMetrics(w.hours, w.bucket);
  return (
    <main id="main" className="page">
      <header className="page-head">
        <h1>Metrics</h1>
        <div className="segmented" role="radiogroup" aria-label="Time window">
          {WINDOWS.map((x, i) => (
            <button key={x.hours} role="radio" aria-checked={i === wi} className="seg-btn" onClick={() => setWi(i)}>
              {x.label}
            </button>
          ))}
        </div>
      </header>
      {m.error && !m.data ? (
        <ErrorState error={m.error} retry={() => m.refetch()} />
      ) : !m.data || !meta.data ? (
        <Loading />
      ) : (
        <Body m={m.data} vocab={meta.data} bucketMinutes={w.bucket} />
      )}
    </main>
  );
}

function Body({ m, vocab, bucketMinutes }: { m: Metrics; vocab: Vocab; bucketMinutes: number }) {
  const times = m.series.map((b) => parseISO(b.bucket) ?? 0);
  const tick = (iso: string) => {
    const d = new Date(parseISO(iso) ?? 0);
    return bucketMinutes >= 360
      ? d.toLocaleString('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' })
      : d.toISOString().slice(11, 16);
  };
  const tipTime = (t: number) => fmtDateTime(new Date(t).toISOString());
  const empty = m.shipped === 0;

  return (
    <>
      <dl className="stat-row">
        <div className="stat">
          <dt>Shipped</dt>
          <dd>{fmtInt(m.shipped)}</dd>
        </div>
        <div className="stat">
          <dt>First pass yield</dt>
          <dd>{empty ? '–' : fmtPct(m.fpy)}</dd>
        </div>
        <div className="stat">
          <dt>Shipped without a human</dt>
          <dd>{empty ? '–' : fmtPct(m.darkness_index)}</dd>
        </div>
        <div className="stat">
          <dt>Cycle time, median</dt>
          <dd>{empty ? '–' : fmtHours(m.cycle_p50_h)}</dd>
          <p className="stat-note">90th percentile {empty ? '–' : fmtHours(m.cycle_p90_h)}</p>
        </div>
        <div className="stat">
          <dt>Rework rate</dt>
          <dd>{empty ? '–' : fmtPct(m.rework_rate)}</dd>
        </div>
        <div className="stat">
          <dt>Escapes</dt>
          <dd className={m.escapes ? 'text-andon' : undefined}>{fmtInt(m.escapes)}</dd>
          <p className="stat-note">{empty ? '' : `${fmtPct(m.escape_rate, 1)} of shipped`}</p>
        </div>
        <div className="stat">
          <dt>Andons</dt>
          <dd className={m.andons ? 'text-andon' : undefined}>{fmtInt(m.andons)}</dd>
        </div>
        <div className="stat">
          <dt>Human time saved (estimate)</dt>
          <dd>{fmtMinutes(m.saved_minutes)}</dd>
          <p className="stat-note">
            {fmtMinutes(m.human_minutes)} spent against {fmtMinutes(m.baseline_minutes)} if every change were reviewed
          </p>
        </div>
      </dl>

      <div className="chart-grid">
        <ChartCard
          title="Darkness of shipped changes"
          note="How each change shipped, per bucket. As trust grows the stack shifts from lit to dark."
          legend={LEVELS.map((l) => ({ label: darknessLabel(vocab, l), className: `ramp-${l}` }))}
          table={{
            head: ['Bucket', ...LEVELS.map((l) => darknessLabel(vocab, l))],
            rows: m.series.map((b) => [fmtDateTime(b.bucket), ...b.by_darkness]),
          }}
        >
          <Columns
            data={m.series.map((b) => ({ key: b.bucket, tick: tick(b.bucket), tip: fmtDateTime(b.bucket), values: [...b.by_darkness] }))}
            series={LEVELS.map((l) => ({ label: darknessLabel(vocab, l), className: `ramp-${l}` }))}
            ariaLabel="Stacked columns of shipped changes per darkness level over time"
            yFormat={(n) => fmtInt(n)}
          />
        </ChartCard>

        <ChartCard
          title="Throughput"
          note="Changes shipped per bucket"
          table={{ head: ['Bucket', 'Shipped'], rows: m.series.map((b) => [fmtDateTime(b.bucket), b.shipped]) }}
        >
          <Columns
            data={m.series.map((b) => ({ key: b.bucket, tick: tick(b.bucket), tip: fmtDateTime(b.bucket), values: [b.shipped] }))}
            series={[{ label: 'Shipped', className: 'fill-led' }]}
            ariaLabel="Columns of changes shipped per bucket"
            yFormat={(n) => fmtInt(n)}
          />
        </ChartCard>

        <ChartCard
          title="First pass yield"
          note="Share of shipped changes that needed no rework"
          table={{
            head: ['Bucket', 'First pass', 'Shipped'],
            rows: m.series.map((b) => [fmtDateTime(b.bucket), b.first_pass, b.shipped]),
          }}
        >
          <Lines
            times={times}
            series={[
              {
                label: 'First pass yield',
                className: 'stroke-led',
                values: m.series.map((b) => (b.shipped ? b.first_pass / b.shipped : null)),
              },
            ]}
            yDomain={[0, 1]}
            yTicks={[0, 0.25, 0.5, 0.75, 1]}
            yFormat={(n) => fmtPct(n)}
            tipTime={tipTime}
            ariaLabel="Line of first pass yield over time"
          />
        </ChartCard>

        <ChartCard
          title="Human minutes against review-everything (estimate)"
          note="Estimated from policy human cost. The baseline is the time if a person reviewed every change."
          legend={[
            { label: 'Human minutes', className: 'stroke-sodium', kind: 'line' },
            { label: 'Baseline', className: 'stroke-dust', kind: 'line' },
          ]}
          table={{
            head: ['Bucket', 'Human minutes', 'Baseline minutes'],
            rows: m.series.map((b) => [fmtDateTime(b.bucket), fmtNum(b.human_minutes), fmtNum(b.baseline_minutes)]),
          }}
        >
          <Lines
            times={times}
            series={[
              { label: 'Human minutes', className: 'stroke-sodium', values: m.series.map((b) => b.human_minutes) },
              { label: 'Baseline', className: 'stroke-dust', values: m.series.map((b) => b.baseline_minutes) },
            ]}
            yFormat={(n) => fmtInt(n)}
            tipTime={tipTime}
            endLabels
            ariaLabel="Lines of estimated human minutes and the review-everything baseline"
          />
        </ChartCard>

        <ChartCard
          title="Cycle time"
          note="Hours from intake to ship, per shipped change"
          table={{
            head: ['Hours', 'Changes'],
            rows: m.cycle_histogram.map((h) => [`${fmtNum(h.lo)} to ${fmtNum(h.hi)}`, h.n]),
          }}
        >
          {m.cycle_histogram.length === 0 ? (
            <p className="muted small chart-empty">Nothing has shipped in this window yet.</p>
          ) : (
            <Columns
              data={m.cycle_histogram.map((h) => ({
                key: `${h.lo}-${h.hi}`,
                tick: fmtNum(h.lo),
                tip: `${fmtNum(h.lo)} to ${fmtNum(h.hi)} h`,
                values: [h.n],
              }))}
              series={[{ label: 'Changes', className: 'fill-led' }]}
              ariaLabel="Histogram of cycle time in hours"
              yFormat={(n) => fmtInt(n)}
            />
          )}
        </ChartCard>
      </div>
    </>
  );
}
