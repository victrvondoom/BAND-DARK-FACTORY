# BAND API contract (v1)

Source of truth for the JSON shapes is `web/src/api/types.ts` (TypeScript) mirrored by Go structs
with identical JSON tags. If you need a change, write it in `.agent/findings.md`; the lead updates both sides.

Base: `http://127.0.0.1:2263/api/v1`. All bodies JSON. Timestamps RFC3339 UTC strings; empty string = unset.

## Reads

| Method | Path | Returns |
|---|---|---|
| GET | `/meta` | `Vocab` — labels for states, stations, darkness levels, trust levels, kinds, roles. Fetch once; never hardcode labels in the UI. |
| GET | `/snapshot` | `Snapshot` — everything the floor needs, with `factory.last_event_id` |
| GET | `/orders?state=&zone=&q=&limit=` | `{ orders: Order[] }` (newest first) |
| GET | `/orders/{id}` | `OrderDetail` |
| GET | `/agents` | `{ agents: Agent[] }` |
| GET | `/agents/{id}` | `AgentDetail` |
| GET | `/zones` | `{ zones: Zone[] }` |
| GET | `/ledger?after=&before=&limit=&kind=&actor=&wo=` | `{ events: LedgerEvent[] }` ascending by id |
| GET | `/ledger/verify` | `ChainReport` |
| GET | `/metrics?window_hours=24&bucket_minutes=60` | `Metrics` |
| GET | `/policy` | `{ policy: Policy, fields: PolicyField[] }` — the UI renders the form from `fields` |
| GET | `/stream?after=<id>` | Server-Sent Events (see below) |
| GET | `/health` | `{ ok: true, version, mode }` |

## Writes (operator)

All return `Envelope`. Rule refusal → HTTP 409 with `error.code`. Body fields in braces.

| Method | Path | Body |
|---|---|---|
| POST | `/orders` | `{ title, spec, kind, priority, paths?: string[], est_hours?, due_at? }` |
| POST | `/orders/{id}/approve` | `{ by? }` |
| POST | `/orders/{id}/changes` | `{ by?, note }` |
| POST | `/orders/{id}/andon` | `{ by?, reason }` |
| POST | `/orders/{id}/resume` | `{ by? }` |
| POST | `/orders/{id}/cancel` | `{ by?, reason? }` |
| POST | `/orders/{id}/regression` | `{ by?, note }` |
| POST | `/agents/{id}/bench` | `{ by?, reason?, hours? }` |
| POST | `/agents/{id}/unbench` | `{ by? }` |
| POST | `/factory/halt` | `{ by?, reason }` |
| POST | `/factory/resume` | `{ by? }` |
| POST | `/factory/lights` | `{ by?, max_darkness: 0..4 }` — the master light switch |
| PUT | `/policy` | `{ by?, policy: Partial<Policy> }` |
| GET/POST | `/sim` | GET → bare `SimStatus`; POST `{ running?: boolean, speed?: number }` → `Envelope<SimStatus>` (rehearsal only) |

## Writes (agents)

| Method | Path | Body |
|---|---|---|
| POST | `/agent/claim` | `{ agent, role: 'architect'|'builder'|'inspector' }` → Envelope with `order` + `data.lease_id` or `order` null |
| POST | `/agent/heartbeat` | `{ agent, wo, lease_id }` → `data: { lease_expires_at, halt }` |
| POST | `/agent/plan` | `{ agent, wo, lease_id, paths, est_hours, kind? }` |
| POST | `/agent/submit` | `{ agent, wo, lease_id, sha, branch?, pr_url?, touched_paths, lines_added, lines_removed, tests_run, tests_passed, evidence_hash, summary, diff_excerpt? }` |
| POST | `/agent/inspect` | `{ agent, wo, lease_id, verdict: 'pass'|'fail', scenarios_run, scenarios_passed, findings: string[] }` |
| POST | `/agent/ship` | `{ agent, wo, sha, pr_url? }` |

## Server-Sent Events: `/stream`

```
event: ledger
id: 1234
data: { "event": LedgerEvent, "order": Order | null }

event: pulse            (every second)
data: FactoryStatus
```
Client flow: GET `/snapshot` → open `/stream?after=<snapshot.factory.last_event_id>` → merge `order` by id,
append `event` to the tape, throttle-refetch agents/zones/metrics (≤ once per 1.5 s) when ledger events arrive.
On reconnect the browser sends `Last-Event-ID`; the server replays missed events.

## Envelope

```json
{ "ok": true, "action": "approve", "order": {…}, "messages": [{"channel":"floor","text":"…"}],
  "agent_tasks": [], "data": {}, "error": null }
```
Refusal: `{ "ok": false, "error": { "code": "bad_state", "message": "WO-7 is BUILDING; only AWAITING_HUMAN can be approved", "violations": [] } }`
