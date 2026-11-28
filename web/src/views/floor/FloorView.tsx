import { useMemo } from 'react';
import { useLive, useLiveStore } from '../../live/LiveProvider';
import { useMeta, useMetrics, useZones } from '../../lib/queries';
import { ErrorState, Loading } from '../../ui/States';
import { FloorPlan } from './FloorPlan';
import { LightMeter } from './LightMeter';
import { NeedsHuman } from './NeedsHuman';
import { Tape } from './Tape';

export function FloorView() {
  const meta = useMeta();
  const zones = useZones();
  const metrics = useMetrics(24, 60);
  const ready = useLive((s) => s.ready);
  const ordersMap = useLive((s) => s.orders);
  const tape = useLive((s) => s.tape);
  const factory = useLive((s) => s.factory);
  const connection = useLive((s) => s.connection);
  const store = useLiveStore();
  const orders = useMemo(() => Object.values(ordersMap), [ordersMap]);

  const vocab = meta.data;
  if (meta.error) return <Page><ErrorState error={meta.error} retry={() => meta.refetch()} /></Page>;
  if (!ready && connection === 'offline')
    return (
      <Page>
        <ErrorState error={store.snapshotError} />
        <Loading label="Retrying the factory server" />
      </Page>
    );
  if (!vocab || !ready || !factory) return <Page><Loading label="Powering up the floor" /></Page>;

  return (
    <main id="main" className="floor-page">
      <h1 className="sr-only">Factory floor</h1>
      <div className="floor-main">
        {factory.halted && (
          <div className="halt-banner" role="alert">
            <strong>The line is stopped.</strong> {factory.halt_reason || 'An operator halted the factory.'} Resume it
            from Policy.
          </div>
        )}
        {metrics.data ? (
          <LightMeter vocab={vocab} metrics={metrics.data} />
        ) : metrics.error ? (
          <ErrorState error={metrics.error} retry={() => metrics.refetch()} />
        ) : (
          <Loading label="Reading the light meter" />
        )}
        {zones.data ? (
          zones.data.zones.length === 0 && orders.length === 0 ? (
            <div className="state state-empty">
              <p>No zones are configured. Add zones in .band/zones.yaml and restart band serve.</p>
            </div>
          ) : (
            <FloorPlan vocab={vocab} zones={zones.data.zones} orders={orders} />
          )
        ) : zones.error ? (
          <ErrorState error={zones.error} retry={() => zones.refetch()} />
        ) : (
          <Loading />
        )}
      </div>
      <aside className="floor-rail" aria-label="Operator rail">
        <NeedsHuman vocab={vocab} orders={orders} now={factory.clock.now} />
        <Tape events={tape} />
      </aside>
    </main>
  );
}

function Page({ children }: { children: React.ReactNode }) {
  return (
    <main id="main" className="page">
      {children}
    </main>
  );
}
