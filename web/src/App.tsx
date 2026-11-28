import { lazy, Suspense } from 'react';
import { Route, Routes } from 'react-router';
import { ShiftBar } from './ShiftBar';
import { Loading } from './ui/States';
import { TokenPrompt } from './ui/TokenPrompt';
import { FloorView } from './views/floor/FloorView';

const OrdersView = lazy(() => import('./views/orders/OrdersView'));
const OrderDetailView = lazy(() => import('./views/orders/OrderDetailView'));
const BandView = lazy(() => import('./views/band/BandView'));
const AgentDetailView = lazy(() => import('./views/band/AgentDetailView'));
const ZonesView = lazy(() => import('./views/zones/ZonesView'));
const LedgerView = lazy(() => import('./views/ledger/LedgerView'));
const MetricsView = lazy(() => import('./views/metrics/MetricsView'));
const PolicyView = lazy(() => import('./views/policy/PolicyView'));

function NotFound() {
  return (
    <main id="main" className="page">
      <h1>Nothing on this route</h1>
      <p className="muted">Use the shift bar to go to the floor, orders or the ledger.</p>
    </main>
  );
}

export function App() {
  return (
    <>
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      <ShiftBar />
      <Suspense fallback={<Loading />}>
        <Routes>
          <Route path="/" element={<FloorView />} />
          <Route path="/orders" element={<OrdersView />} />
          <Route path="/orders/:id" element={<OrderDetailView />} />
          <Route path="/band" element={<BandView />} />
          <Route path="/band/:id" element={<AgentDetailView />} />
          <Route path="/zones" element={<ZonesView />} />
          <Route path="/ledger" element={<LedgerView />} />
          <Route path="/metrics" element={<MetricsView />} />
          <Route path="/policy" element={<PolicyView />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </Suspense>
      <TokenPrompt />
    </>
  );
}
