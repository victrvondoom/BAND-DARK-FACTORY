import { Link } from 'react-router';
import type { Agent, Vocab, Zone } from '../../api/types';
import { fmtPct } from '../../lib/format';
import { useAgents, useMeta, useZones } from '../../lib/queries';
import { roleLabel, trustLabel } from '../../lib/vocab';
import { Empty, ErrorState, Loading } from '../../ui/States';

export default function BandView() {
  const meta = useMeta();
  const agents = useAgents();
  const zones = useZones();
  const vocab = meta.data;
  const err = agents.error || zones.error || meta.error;

  return (
    <main id="main" className="page">
      <header className="page-head">
        <h1>The band</h1>
      </header>
      {err && !agents.data ? (
        <ErrorState error={err} retry={() => agents.refetch()} />
      ) : !agents.data || !zones.data || !vocab ? (
        <Loading />
      ) : agents.data.agents.length === 0 ? (
        <Empty>No agents have joined. Add them in .band/band.yaml.</Empty>
      ) : (
        <>
          <section className="section" aria-labelledby="roster-h">
            <h2 id="roster-h">Roster</h2>
            <Roster agents={agents.data.agents} vocab={vocab} />
          </section>
          <section className="section" aria-labelledby="heat-h">
            <h2 id="heat-h">Trust by zone</h2>
            <p className="muted small lede">
              Darker cells mean more autonomy earned. The number is clean deliveries toward the next level.
            </p>
            <Heatmap agents={agents.data.agents} zones={zones.data.zones} vocab={vocab} />
          </section>
        </>
      )}
    </main>
  );
}

function Roster({ agents, vocab }: { agents: Agent[]; vocab: Vocab }) {
  return (
    <div className="table-wrap">
      <table className="table">
        <thead>
          <tr>
            <th>Agent</th>
            <th className="hide-sm">Vendor</th>
            <th className="hide-sm">Roles</th>
            <th>Status</th>
            <th className="num">WIP</th>
            <th className="num">First pass</th>
            <th className="num hide-sm">Deliveries</th>
            <th className="num hide-sm">Regressions</th>
          </tr>
        </thead>
        <tbody>
          {agents.map((a) => (
            <tr key={a.id}>
              <td>
                <Link to={`/band/${a.id}`} className="agent-name">
                  {a.wip > 0 && <span className="led led-static" aria-label="working" />}
                  {a.name || a.id}
                </Link>
              </td>
              <td className="hide-sm">
                {a.vendor} <span className="muted small">{a.model}</span>
              </td>
              <td className="hide-sm">{a.roles.map((r) => roleLabel(vocab, r)).join(', ')}</td>
              <td>
                {a.status === 'benched' ? (
                  <span className="chip chip-alarm">
                    <span className="chip-dot" aria-hidden />
                    Benched
                  </span>
                ) : (
                  <span className="chip chip-normal">
                    <span className="chip-dot" aria-hidden />
                    Active
                  </span>
                )}
              </td>
              <td className="num">
                {a.wip}/{a.wip_limit}
              </td>
              <td className="num">{a.deliveries ? fmtPct(a.fpy) : '–'}</td>
              <td className="num hide-sm">{a.deliveries}</td>
              <td className={`num hide-sm${a.regressions ? ' text-andon' : ''}`}>{a.regressions}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Heatmap({ agents, zones, vocab }: { agents: Agent[]; zones: Zone[]; vocab: Vocab }) {
  const builders = agents.filter((a) => Object.keys(a.trust ?? {}).length > 0);
  if (builders.length === 0) return <p className="muted">No agent holds trust in any zone yet.</p>;
  return (
    <div className="heat-wrap">
      <table className="heatmap">
        <thead>
          <tr>
            <th scope="col">
              <span className="sr-only">Agent</span>
            </th>
            {zones.map((z) => (
              <th key={z.id} scope="col" title={z.description}>
                {z.name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {builders.map((a) => (
            <tr key={a.id}>
              <th scope="row">
                <Link to={`/band/${a.id}`}>{a.name || a.id}</Link>
              </th>
              {zones.map((z) => {
                const c = a.trust[z.id];
                if (!c)
                  return (
                    <td key={z.id} className="heat-cell heat-none">
                      <span className="sr-only">no record</span>
                    </td>
                  );
                return (
                  <td
                    key={z.id}
                    className={`heat-cell heat-${c.level}`}
                    title={`${a.name} in ${z.name}: ${trustLabel(vocab, c.level)}, ${c.streak} of ${c.needed || c.streak} clean toward next, ${c.regressions} regressions`}
                  >
                    <span className="heat-label">{trustLabel(vocab, c.level)}</span>
                    {c.needed > 0 && (
                      <span className="heat-progress">
                        {c.streak}/{c.needed}
                      </span>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
