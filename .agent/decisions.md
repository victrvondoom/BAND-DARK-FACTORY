# BAND Dark Factory — architecture decisions

Shared state for every agent working on this repo. Read this before touching code.
Owner of this file: the lead (orchestrator). Workers append to `.agent/findings.md`, not here.

## What we are building

**BAND** is a lights-out software factory run by a band (swarm) of AI agents.
Work orders go in (issues, specs); verified, shipped changes come out. A deterministic
ledger makes every decision. The factory goes "dark" (ships without a human) zone by zone,
only where the ledger holds evidence that the agents have earned it.

The name, as a working backronym: **B**ounded **A**utonomy, **N**ondeterministic agents,
**D**eterministic ledger.

### The problem

Teams running coding agents pick autonomy by configuration ("auto-approve on", "YOLO mode"),
not by evidence. Either a human reviews every change (the bottleneck the agents were meant to
remove) or nobody does (and unverified code ships into payments, auth, migrations). Nothing
deterministic and auditable says: *this agent may ship changes to `api/` without review,
because it has 6 clean, regression-free deliveries there, and the zone allows it.*

### The answer: graduated darkness

Every code area is a **zone** with a **ceiling** (the darkest it may ever go). Every agent earns
**trust per zone** from verified outcomes. When a change clears its gates, the ledger computes
its **darkness**:

```
darkness = clamp( min(builder trust in every touched zone,
                      ceiling of every touched zone,
                      master light switch)
                  − risk points,  0, 4 )
```

| darkness | name     | what a human does                                   |
|---------:|----------|-----------------------------------------------------|
| 0        | Floodlit | reviews the change and approves                     |
| 1        | Lit      | reads the summary and approves                      |
| 2        | Dim      | one-tap spot check                                  |
| 3        | Dusk     | nothing; a deterministic sample is audited later    |
| 4        | Dark     | nothing; automated gates alone ship it              |

Trust levels per (agent, zone) use the same 0..4 scale:
Unproven · Supervised · Trusted · Autonomous · Lights-out.

## Methodology inherited from Dibs (and what we changed)

| Dibs | BAND |
|---|---|
| The model proposes, the ledger decides | Same. The swarm proposes; `internal/engine` decides with pure functions |
| Ticket state machine, illegal moves rejected | Work-order state machine (`engine/states.go`), illegal moves rejected |
| Scoring with a transparent breakdown (`why N`) | Dispatch scoring picks builder and inspector; `why` shows every candidate's arithmetic and filter reason |
| Hint ladder checked by code before posting | Gates check every submission by code: scope, size, evidence, secrets, two-key, holdout |
| Skill map Unseen→Fluent from evidence | Trust map Unproven→Lights-out per agent per zone, credited only after a soak window |
| Learning reps routed to juniors | Trust-building reps: low-risk work is routed to agents that still need evidence (explore bonus) |
| Release rules: deadline at risk, stuck | Andon rules: rework budget, dropped leases, stuck builds, circuit breaker, secrets → stop the line |
| dibs-guard blocks PRs closing reserved tickets | `band guard` blocks PRs without a valid HMAC attestation for the exact head SHA |
| Append-only events table | Append-only, **hash-chained** events; SQLite triggers forbid UPDATE/DELETE; `band verify` replays the chain |
| JSON out with `messages`; exit 0/2/1 | Same envelope; `channel` instead of Switch room; 2 = rule refusal |
| Single SQLite file, WAL, immediate tx | Same, plus an HTTP API so agents on other machines can join (Dibs left this out of scope) |
| `dibs demo` offline story | `band demo` offline deterministic run; `band serve --sim` runs a live seeded swarm the UI watches |
| Server-rendered static dashboard | Live operator console: React UI, every number streamed from the ledger over SSE |

## System shape

```
                    ┌────────────── band (one Go binary) ──────────────┐
 agents (CLI) ─────▶│ cmd/band ─▶ service ─▶ engine (pure rules)        │
 agents (HTTP) ────▶│ server  ─▶ service ─▶ ledger (SQLite WAL, chain)  │
 operator UI ◀─SSE─▶│ server  (REST v1, SSE tail, embedded SPA)         │
 GitHub Action ────▶│ guard   (attestation check, no ledger needed)     │
 simulator ────────▶│ sim     (seeded swarm, virtual clock) ─▶ service  │
                    └───────────────────────────────────────────────────┘
```

- `internal/engine` — pure functions. No I/O, no clock reads, no randomness. Takes facts + `now`, returns decisions.
- `internal/ledger` — SQLite (`modernc.org/sqlite`, pure Go, no cgo). WAL, `_txlock=immediate`, busy retries.
  Tables: meta, zones, agents, trust, orders, outcomes, zone_light, events. Events are hash-chained.
- `internal/config` — loads `.band/factory.yaml` (factory + policy), `.band/zones.yaml`, `.band/band.yaml` (agents, humans).
- `internal/service` — every operation is one transaction: read facts, ask engine, write state, append events, return `Result`.
- `internal/server` — `net/http` (Go 1.22 patterns). REST under `/api/v1`. SSE at `/api/v1/stream`.
  The stream **tails the events table** (poll `id > last` every 150ms), so writes from any process
  (CLI, other servers, sim) reach the UI. Snapshot carries `last_event_id`; clients resume with `?after=` or `Last-Event-ID`.
- `internal/sim` — deterministic seeded swarm (math/rand/v2 PCG). Virtual clock. Agents act only through `service`, exactly like real agents.
- `internal/guard` — PR check for GitHub Actions. Verifies attestation HMAC + head SHA.
- `internal/ui` — `//go:embed all:dist`; Vite builds `web/` into `internal/ui/dist`.

## Key decisions

1. **Go backend, single binary.** Same reasoning as Dibs: every agent shell can run one executable; pure-Go SQLite; cross-compiles.
   Go 1.24 (what the toolchain here has). Module: `github.com/victrvondoom/band-dark-factory`.
2. **React + TypeScript + Vite UI, embedded.** The UI is part of the binary; no CDN at runtime (factories run air-gapped). Fonts self-hosted via @fontsource.
3. **Tail-based streaming.** The server does not trust in-process notifications alone; it tails the event log. One code path for every writer.
4. **Leases with tokens.** `claim` returns a `lease_id`; heartbeat/submit/inspect must present it. A stale agent cannot submit after re-dispatch (split-brain prevented structurally).
5. **Paths decide zones.** Architects propose paths; the ledger maps paths → zones with globs. An agent cannot talk its way into a darker zone.
6. **Trust is credited after soak.** SHIPPED → RECORDED only after `soak_hours` without a regression. Regressions demote by 2 levels; agent-caused andons by 1.
7. **Two-key rule.** Inspector vendor ≠ builder vendor (policy `two_key`). Correlated model failures are the dark factory's biggest risk.
8. **Secrets stop the line.** A secret in a submission sends the order to ANDON immediately.
9. **Exit codes / HTTP codes.** CLI: 0 ok, 2 rule refusal, 1 failure. HTTP: 200 ok, 409 rule refusal (`error.code`), 400 bad input, 401/403 auth, 404, 500.
10. **Auth.** `band serve` binds 127.0.0.1 by default. Writes require `Authorization: Bearer <token>` matching `BAND_OPERATOR_TOKEN` (operator routes) or `BAND_AGENT_TOKEN` (agent routes); when the token is unset, writes are accepted only from loopback. GETs are open on loopback; on a non-loopback bind they require a token.
11. **Rehearsal vs live.** `band serve --sim` uses a separate ledger file and a virtual clock; everything is marked `sample` and the UI says "Rehearsal". Never mix simulated and real orders in one ledger.
12. **Estimates are labelled.** Human-minute numbers are estimates from policy `human_cost`; the UI and docs say so.

## Ports and paths

- Default listen: `127.0.0.1:2263` (B-A-N-D on a phone keypad).
- Vite dev server: `5173`, proxies `/api` → `http://127.0.0.1:2263`.
- Ledger: `.band/ledger.sqlite` for live; `.band/rehearsal.sqlite` for `--sim` (override `BAND_DB`).
