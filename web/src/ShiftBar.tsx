import { useEffect, useState } from 'react';
import { NavLink, useLocation } from 'react-router';
import { Menu, X } from 'lucide-react';
import { useLive } from './live/LiveProvider';
import { useMeta } from './lib/queries';
import { darknessLabel } from './lib/vocab';
import { fmtClock } from './lib/format';

const NAV = [
  { to: '/', label: 'Floor', end: true },
  { to: '/orders', label: 'Orders' },
  { to: '/band', label: 'Band' },
  { to: '/zones', label: 'Zones' },
  { to: '/ledger', label: 'Ledger' },
  { to: '/metrics', label: 'Metrics' },
  { to: '/policy', label: 'Policy' },
];

export function ShiftBar() {
  const factory = useLive((s) => s.factory);
  const connection = useLive((s) => s.connection);
  const meta = useMeta().data;
  const [open, setOpen] = useState(false);
  const loc = useLocation();
  useEffect(() => setOpen(false), [loc.pathname]);

  const connLabel =
    connection === 'live'
      ? 'Live'
      : connection === 'reconnecting'
        ? 'Reconnecting'
        : connection === 'offline'
          ? 'Server unreachable'
          : 'Connecting';

  return (
    <header className="shift-bar">
      <NavLink to="/" className="wordmark" aria-label="BAND floor">
        <span className="wordmark-lamp" aria-hidden />
        BAND
      </NavLink>
      <button
        className="icon-btn nav-toggle"
        aria-expanded={open}
        aria-controls="primary-nav"
        aria-label={open ? 'Close menu' : 'Open menu'}
        onClick={() => setOpen((o) => !o)}
      >
        {open ? <X size={20} aria-hidden /> : <Menu size={20} aria-hidden />}
      </button>
      <nav id="primary-nav" className={`nav${open ? ' nav-open' : ''}`} aria-label="Primary">
        {NAV.map((n) => (
          <NavLink key={n.to} to={n.to} end={n.end} className="nav-link">
            {n.label}
            {n.to === '/' && factory && factory.needs_human > 0 && (
              <span className="nav-count" aria-label={`${factory.needs_human} need a human`}>
                {factory.needs_human}
              </span>
            )}
          </NavLink>
        ))}
      </nav>
      <div className="shift-status">
        {factory?.mode === 'rehearsal' && <span className="rehearsal-tag">Rehearsal</span>}
        {factory && (
          <span className={`run-state${factory.halted ? ' run-halted' : ''}`} title={factory.halt_reason || undefined}>
            {factory.halted ? 'Halted' : 'Running'}
          </span>
        )}
        {factory && (
          <span className="factory-clock" title="Factory clock (UTC)">
            <span className="sr-only">Factory clock </span>
            {fmtClock(factory.clock.now)}
            {factory.clock.speed !== 1 && <span className="muted small"> ×{factory.clock.speed}</span>}
          </span>
        )}
        {factory && (
          <NavLink to="/policy" className="master-lights" title="Master light switch: the darkest any change may ship">
            <span className={`lvl-swatch lvl-${factory.max_darkness}`} aria-hidden />
            <span className="sr-only">Master lights: </span>
            {darknessLabel(meta, factory.max_darkness)}
          </NavLink>
        )}
        <span className={`live-dot live-${connection}`} role="status" aria-label={connLabel} title={connLabel}>
          <span className="live-dot-led" aria-hidden />
          <span className="live-dot-label">{connLabel}</span>
        </span>
      </div>
    </header>
  );
}
