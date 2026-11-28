import { useMemo, useState, type CSSProperties } from 'react';
import { Link } from 'react-router';
import { LayoutGroup, motion } from 'motion/react';
import type { Order, Vocab, Zone } from '../../api/types';
import { darknessLabel, isActive, needsHuman, stateLabel, stationLabel } from '../../lib/vocab';

const POWER_KEY = 'band.poweredUp';

/** True once per browser session: the floor powers up only on the first visit. */
function usePowerUp(): boolean {
  const [first] = useState(() => {
    try {
      if (sessionStorage.getItem(POWER_KEY)) return false;
      sessionStorage.setItem(POWER_KEY, '1');
      return true;
    } catch {
      return false;
    }
  });
  return first;
}

const UNZONED = '__unzoned__';
const DONE_SHOWN = 3;
const CELL_SHOWN = 6;
const urgency = (o: Order) => (o.state === 'ANDON' || o.state === 'REGRESSED' ? 0 : needsHuman(o) ? 1 : 2);

interface Bay {
  id: string;
  name: string;
  level: number; // oversight level = achievable darkness; -1 = unknown
  zone: Zone | null;
  cells: Record<string, Order[]>;
  count: number;
}

function buildBays(zones: Zone[], orders: Order[], stations: string[], vocab: Vocab | undefined): Bay[] {
  const bays = new Map<string, Bay>();
  for (const z of zones) {
    bays.set(z.id, { id: z.id, name: z.name || z.id, level: z.achievable, zone: z, cells: {}, count: 0 });
  }
  for (const o of orders) {
    if (o.state === 'CANCELLED') continue;
    const zid = o.zones.find((z) => bays.has(z)) ?? UNZONED;
    if (!bays.has(zid)) bays.set(zid, { id: zid, name: '', level: -1, zone: null, cells: {}, count: 0 });
    const bay = bays.get(zid)!;
    const st = stations.includes(o.station) ? o.station : stations[0];
    (bay.cells[st] ??= []).push(o);
    if (!vocab || !vocab.states.find((s) => s.id === o.state)?.terminal) bay.count++;
  }
  for (const b of bays.values()) {
    for (const k of Object.keys(b.cells)) {
      b.cells[k].sort((a, c) => (a.entered_state_at < c.entered_state_at ? -1 : 1));
    }
  }
  const list = [...bays.values()];
  // Unzoned intake row first, then zones in ledger order.
  return list.sort((a, b) => (a.id === UNZONED ? -1 : b.id === UNZONED ? 1 : 0));
}

export function FloorPlan({ vocab, zones, orders }: { vocab: Vocab; zones: Zone[]; orders: Order[] }) {
  const powerUp = usePowerUp();
  const stations = vocab.stations.map((s) => s.id);
  const terminalStation = useMemo(() => {
    // The last station in line order is where finished work rests.
    return stations[stations.length - 1];
  }, [stations]);
  const gateIndex = Math.max(0, stations.indexOf('gate'));
  const bays = useMemo(() => buildBays(zones, orders, stations, vocab), [zones, orders, stations, vocab]);
  const style = {
    '--stations': stations.length,
    '--gate-x': `${((gateIndex + 0.5) / stations.length) * 100}%`,
  } as CSSProperties;
  let ledIndex = 0;

  return (
    <section className={`floor${powerUp ? ' floor-powerup' : ''}`} style={style} aria-label="Factory floor">
      <div className="floor-head" aria-hidden>
        <span className="floor-head-bay" />
        <div className="floor-stations">
          {vocab.stations.map((s) => (
            <span key={s.id} className={`floor-station${s.id === 'gate' ? ' floor-station-gate' : ''}`} title={s.description}>
              <span className="station-full">{s.label}</span>
              <span className="station-short">{s.label.slice(0, 3)}</span>
            </span>
          ))}
        </div>
      </div>
      <LayoutGroup>
        {bays.map((bay, bi) => {
          const lvl = bay.level < 0 ? 'x' : String(bay.level);
          const humans = Object.values(bay.cells).flat().filter(needsHuman).length;
          return (
            <article
              key={bay.id}
              className={`bay bay-lvl-${lvl}`}
              style={{ '--bay-i': bi } as CSSProperties}
              aria-label={
                bay.zone
                  ? `${bay.name}: ${darknessLabel(vocab, bay.level)}, ${bay.count} open, ${humans} need a human`
                  : `Not yet zoned: ${bay.count} open`
              }
            >
              <div className="bay-pool" aria-hidden />
              <header className="bay-label">
                {bay.zone ? (
                  <Link to="/zones" className="bay-stencil" title={bay.zone.description}>
                    {bay.name}
                  </Link>
                ) : (
                  <span className="bay-stencil bay-stencil-quiet">Not yet zoned</span>
                )}
                {bay.zone && (
                  <span className="bay-meta">
                    <span className={`lvl-swatch lvl-${bay.level}`} aria-hidden />
                    {darknessLabel(vocab, bay.level)}
                    {humans > 0 && <span className="bay-humans">{humans} waiting</span>}
                  </span>
                )}
              </header>
              <div className="bay-stations">
                {stations.map((st) => {
                  let list = bay.cells[st] ?? [];
                  const isDone = st === terminalStation;
                  const cap = isDone ? DONE_SHOWN : CELL_SHOWN;
                  const more = list.length > cap ? list.length - cap : 0;
                  if (isDone) list = list.slice(-cap);
                  else if (more) list = [...list].sort((a, b) => urgency(a) - urgency(b)).slice(0, cap);
                  return (
                    <div
                      key={st}
                      className={`cell${st === 'gate' ? ' cell-gate' : ''}${isDone ? ' cell-done' : ''}`}
                      aria-label={`${stationLabel(vocab, st)}: ${list.length + more}`}
                    >
                      {list.map((o) => (
                        <Token key={o.id} order={o} vocab={vocab} ledIndex={ledIndex++} />
                      ))}
                      {more > 0 && <span className="cell-more">+{more}</span>}
                    </div>
                  );
                })}
              </div>
            </article>
          );
        })}
      </LayoutGroup>
    </section>
  );
}

function Token({ order, vocab, ledIndex }: { order: Order; vocab: Vocab; ledIndex: number }) {
  const human = needsHuman(order);
  const alarm = order.state === 'ANDON' || order.state === 'REGRESSED';
  const active = isActive(vocab, order.state) && !!order.lease_holder;
  const done = vocab.states.find((s) => s.id === order.state)?.terminal;
  const tone = alarm ? 'alarm' : human ? 'human' : done ? 'done' : 'normal';
  return (
    <motion.div
      layout="position"
      layoutId={`wo-${order.id}`}
      transition={{ duration: 0.4, ease: [0.2, 0.7, 0.2, 1] }}
      className={`token token-${tone}`}
    >
      <Link
        to={`/orders/${order.id}`}
        className="token-link"
        title={`${order.ref} ${order.title} (${stateLabel(vocab, order.state)})`}
        aria-label={`${order.ref}: ${order.title}, ${stateLabel(vocab, order.state)}${active ? `, ${order.lease_holder} working` : ''}`}
      >
        <span className="token-ref">{order.ref}</span>
        {active && (
          <span className="token-agent">
            <span className="led" style={{ '--led-i': ledIndex } as CSSProperties} aria-hidden />
            <span className="token-agent-name">{order.lease_holder}</span>
          </span>
        )}
      </Link>
    </motion.div>
  );
}
