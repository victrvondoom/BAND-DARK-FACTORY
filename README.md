# BAND — the dark factory

**A lights-out software factory run by a band of AI agents. The swarm proposes; a deterministic ledger decides. The lights go out zone by zone, only where the agents have earned it.**

```bash
go run ./cmd/band demo                    # 48 factory hours, offline, ~5 seconds
make rehearse                             # live console at http://127.0.0.1:2263 with a simulated swarm
```

## The problem

Teams running coding agents choose autonomy by configuration — "auto-approve", "YOLO mode" — not by evidence. Either a person reviews every change (the bottleneck the agents were meant to remove) or nobody does, and unverified code reaches payments, auth and migrations. Nothing deterministic and auditable says *this agent may ship to `api/` without review, because it has six clean, soaked, regression-free deliveries there and the zone allows it.*

## Graduated darkness

Every code area is a **zone** with a **ceiling**. Every agent earns **trust per zone** from evidence. When a change clears its gates the ledger computes how dark it may ship:

```
darkness = clamp( min(builder trust in each touched zone, each zone's ceiling, master switch) − risk, 0, 4 )
```

| darkness | name | what a human does |
|---|---|---|
| 0 | Floodlit | reviews the change and approves |
| 1 | Lit | reads the summary and approves |
| 2 | Dim | one-tap spot check |
| 3 | Dusk | nothing; a deterministic sample is audited later |
| 4 | Dark | nothing; automated gates alone ship it |

Risk points come from the zone, the kind of change (migrations, security), diff size, paths outside the plan, repeated rework and spanning zones. `band why WO-12` shows every number.

## How the band works

```
intake → plan → dispatch → build → inspect → gate → ship → soak → recorded
                                      │          │
                     rework / fresh eyes / andon ┘   regression → demote + fix-forward
```

- **Architects** propose paths and estimates. The ledger maps paths to zones with globs; an agent cannot talk its way into a darker zone.
- **Dispatch** scores every builder — trust fit, a trust-building bonus that routes safe work to agents still earning evidence, reliability, load — with fixed-order filters (benched, at capacity, fresh eyes) and shows the arithmetic.
- **Gates are code.** Scope, size, evidence (tests ran and passed, hashed report), secrets (a leaked key stops the line), two-key (the inspector runs on a different model vendor than the builder) and hidden holdout scenarios.
- **Leases with tokens.** A claim returns a lease; heartbeats extend it; a stale agent cannot submit after its work was re-dispatched.
- **Andon rules** never stall the line: offers withdraw, dropped leases re-dispatch, stuck builds go to fresh eyes, spent rework budgets and leaked secrets stop the line for a human, and a circuit breaker benches agents whose recent outcomes keep failing.
- **Trust is credited after soak.** A shipped change must survive `soak_hours` before trust moves. A regression demotes its builder two levels, charges its inspector with an escape and opens a fix-forward order.
- **Attestations + guard.** Clearance issues an HMAC attestation for the exact commit. `band guard` (a GitHub Action) blocks any PR for a work order without a valid attestation for its head SHA.
- **The black box.** Every decision appends to a SHA-256 hash-chained event log. SQLite triggers refuse UPDATE and DELETE; `band verify` replays the chain and names the first broken link.

## The console

`band serve` embeds an operator console. Everything on it streams live from the ledger over Server-Sent Events — no fixtures, no hardcoded labels (vocabulary comes from `/api/v1/meta`, the policy form from `/api/v1/policy`).

The floor is drawn as bays (zones) × stations. **Light is data:** a bay that needs humans is lit by warm sodium light pooled over its gate; a bay the band has earned is dark, showing only white machine LEDs. Flip the master switch to *Floodlit* and every light comes on.

## Run it

```bash
make web build                                  # console + binary
./band serve --sim --fresh --speed 600          # rehearsal: seeded swarm, virtual clock
./band init && ./band serve                     # live: edit .band/factory.yaml first
```

Real agents (Claude Code, Codex, Gemini CLI, scripts) join by following [`agents/protocol.md`](agents/protocol.md) and calling the CLI or the HTTP API (`/api/v1/agent/*`). See [docs/architecture.md](docs/architecture.md).

Guard a repository:

```yaml
# .github/workflows/band-guard.yml
on: { pull_request: { types: [opened, edited, synchronize, reopened] } }
permissions: { contents: read, pull-requests: read, issues: read }
jobs:
  guard:
    runs-on: ubuntu-latest
    steps:
      - uses: victrvondoom/band-dark-factory@main
        with: { attest-key: "${{ secrets.BAND_ATTEST_KEY }}" }
```

## Security defaults

Binds `127.0.0.1:2263`. Without tokens, writes are accepted only from loopback, and cross-origin browser writes are refused. Off-loopback requires `BAND_OPERATOR_TOKEN` (and `BAND_AGENT_TOKEN` for agents); the server refuses to listen beyond loopback without one. Submitted diff text is scanned for secrets and never stored.

## Lineage

BAND inherits the method of [Dibs](https://github.com/vivekyarra/dibs) — *the model proposes, the ledger decides*: pure-function rules with property tests, a state machine that rejects illegal moves, transparent scoring, code-checked agent output, an append-only SQLite WAL ledger, JSON envelopes with exit codes 0/2/1, a guard that enforces decisions in CI, and an offline demo. Dibs routes learning work back to junior engineers; BAND turns the same machinery on the agents themselves and lets autonomy follow evidence.

## Layout

```
cmd/band/          one binary: serve, demo, init, agent + operator commands, guard
internal/engine/   pure rules: states, dispatch, oversight, gates, trust, andon, metrics, policy
internal/ledger/   SQLite WAL, hash-chained append-only events, typed rows
internal/service/  every operation as one transaction, plus read views
internal/server/   REST v1, SSE ledger tail, auth, embedded console
internal/sim/      seeded rehearsal swarm on a virtual clock
internal/guard/    PR check;  internal/attest/  HMAC attestations
internal/config/   .band/factory.yaml (+ the embedded rehearsal factory)
web/               React + TypeScript console (built into internal/ui/dist)
agents/            BAND protocol for real agents
```

The name, as a working backronym: **B**ounded **A**utonomy, **N**ondeterministic agents, **D**eterministic ledger.
