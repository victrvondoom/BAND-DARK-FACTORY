# BAND operator console — design spec

Audience: the engineers who supervise an agent swarm. Primary job: see at a glance what the swarm is
building, **where humans are needed (where the lights are on)**, and why every decision was made —
then intervene (approve, request changes, pull the andon, flip the master light switch).

## The one memorable thing: light is data

The factory floor is drawn as a top-down plan of bays (one per zone) × stations (the line). Each bay's
**floor lighting equals its oversight level**: a zone that needs humans is lit by warm sodium-vapor light
pooled over its gate; a zone that has earned lights-out autonomy is dark, showing only pinpoint white
machine LEDs where agents work. As the swarm earns trust, the floor literally gets darker.
Amber is never decoration — it only ever means "a human is needed / watching here".

## Tokens

| token | hex | role |
|---|---|---|
| `--console` | `#202328` | UI chrome background (slate) |
| `--panel` | `#282C32` | raised panels, drawers |
| `--seam` | `#3A3F46` | 1px lines, bay boundaries |
| `--floor-dark` | `#121417` | a fully dark bay (darker than the console on purpose) |
| `--chalk` | `#EDE9E1` | primary text |
| `--dust` | `#9096A0` | secondary text (≥4.5:1 on console) |
| `--sodium` | `#FFB24A` | light: human oversight, AWAITING_HUMAN |
| `--andon` | `#FF5A47` | alarm: ANDON, REGRESSED, failed gates, halted |
| `--led` | `#EFFAFF` | machine activity pinpoints, shipped |

Bay lighting by level (floor color + sodium pool alpha): 0 Floodlit `#3B3328`/0.55 · 1 Lit `#322C25`/0.38 ·
2 Dim `#29261F`/0.22 · 3 Dusk `#1A1B1D`/0.07 · 4 Dark `#121417`/0. Pools are radial gradients with soft
physical falloff centred over the gate column. ISA-101 rule: normal states are grey; colour is for light and alarms.

## Type

- **Big Shoulders Display** (variable, `@fontsource-variable/big-shoulders-display`): page titles, readout numerals. Chicago industrial signage.
- **Big Shoulders Stencil Display** (`@fontsource-variable/big-shoulders-stencil-display`): ONLY the zone names painted on the floor of each bay (large, low-contrast, uppercase like real floor stencils). Nowhere else.
- **Atkinson Hyperlegible Next** (`@fontsource-variable/atkinson-hyperlegible-next`): all UI text — chosen because operators read IDs fast (no 1/l/I, 0/O confusion).
- **Atkinson Hyperlegible Mono**: only real machine identifiers (hashes, SHAs, lease ids). Not for labels.
- Scale (px): 12 / 14 / 16 (body) / 20 / 28 / 40 / 64. Line-height 1.45 body, 1.1 display. Tabular numerals in tables.
- Sentence case everywhere. No all-caps labels, no eyebrows above headings, no "A · B · C" meta strings, no "→" in buttons.

## Layout

```
┌ shift bar: wordmark │ Floor Orders Band Zones Ledger Metrics Policy │ status · factory clock · master lights · live dot ┐
├───────────────────────────────────────────────────────────────┬──────────────────────┤
│  light meter (share of shipped changes per darkness level)    │ Needs a human        │
│  FLOOR: rows = zone bays, columns = stations                  │  (approve / changes) │
│   intake  plan  dispatch  build  inspect  gate  ship          │                      │
│   [PAYMENTS painted stencil, lit warm]  ▪WO-12 ▪WO-19 ●oboe   │ Black box tape       │
│   [DOCS dark, LEDs only]                ▪WO-7                 │  (live events)       │
└───────────────────────────────────────────────────────────────┴──────────────────────┘
```
- Left-aligned text; numbers right-aligned with tabular figures.
- Radius by hierarchy: bays 2px, panels 4px, tokens/chips 999px, dialogs/drawers 10px. No drop shadows (only light glow).
- Mobile (<760px): bays stack as vertical blocks; each bay shows a compact horizontal station strip; right rail moves below.

## Motion

- One orchestrated moment: on first load the floor "powers up" — lit bays' sodium lamps warm up (900ms ramp with two quick flicker dips), dark bays' LEDs blink on staggered 20ms. Once per session.
- Responsive motion only: tokens glide between stations on state change (layout animation ~400ms); andon pulses slowly red.
- `prefers-reduced-motion`: no flicker, no glide, instant.

## Views (all data live from API/SSE — no fixtures, no hardcoded labels; vocabulary comes from GET /meta)

1. **Floor** `/` — light meter, bay×station floor, needs-a-human queue with one-tap approve / request changes, black-box tape.
2. **Orders** `/orders`, `/orders/:id` — filterable live table; detail: line progress with timestamps, oversight formula, dispatch "why" table (every candidate, score parts, filter reason), gates, submission evidence, inspection, attestation, hash-chained event timeline, actions.
3. **Band** `/band`, `/band/:id` — roster (vendor, roles, status, WIP, FPY), trust heatmap agent×zone shaded on the light scale (higher trust = darker cell), detail with progress to next level and recent outcomes; bench/unbench.
4. **Zones** `/zones` — each zone: paths, ceiling, achievable darkness, step chart of the lights going out over time.
5. **Ledger** `/ledger` — the black box: live event stream, filters, hash prefix per row, "Verify chain" button.
6. **Metrics** `/metrics` — throughput, FPY trend, darkness distribution over time (stacked: the lights going out), cycle-time histogram, human minutes vs baseline (labelled as estimates).
7. **Policy** `/policy` — form generated from `fields`; master light switch; halt/resume factory; rehearsal controls (play/pause/speed) when `mode = rehearsal`.

Copy: plain verbs. Buttons say what happens: "Approve", "Request changes", "Pull the andon", "Turn the lights on".
Empty states direct action ("No one needs you right now. The swarm is working.").
