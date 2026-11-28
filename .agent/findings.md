
## Frontend findings (web/, frontend engineer) — 2026-11-28

Checked against the running `band serve --sim --fresh --speed 600` by walking /snapshot, every /orders/{id},
every /agents/{id}, /metrics, /ledger, /ledger/verify, /policy, /sim.

1. **MISMATCH (breaks the order detail view): `OrderDetail.inspection.findings` is `null`.**
   types.ts: `Inspection.findings: string[]`. Server sends `"findings": null` whenever there are no findings
   (168 of 168 inspections in the rehearsal). The UI calls `.length` on it and the order page crashes
   ("Cannot read properties of null (reading 'length')"). Fix: initialise to `[]` in Go (or `omitempty` is NOT ok — must be `[]`).
   Not worked around in the UI, per instructions.
2. **MISMATCH (type only, no crash): `Policy` contains a nested object.** GET /policy returns
   `policy.human_cost = { by_darkness: number[], audit, andon, changes, baseline }`, but types.ts says
   `Policy = Record<string, number | boolean | number[]>`. The UI only renders keys listed in `fields`, so nothing breaks;
   either widen the TS type or flatten the Go field.
3. **Ambiguity: POST /sim returns an `Envelope<SimStatus>`** (`{ok, action:"sim", data:{enabled,running,seed,speed}}`),
   while GET /sim returns a bare `SimStatus`. api-contract.md doesn't say which. UI accepts both; please document it.
4. **Vocabulary gaps (UI has to name these itself):** /meta has no entries for order priority (0..3) or for ledger event
   kinds (alarm vs. human vs. shipped tone is inferred from the kind string), or for dispatch filter reasons
   (`benched`, `at_capacity`, …: shown with underscores replaced). Consider adding `priorities`, `event_kinds`, `reasons` to Vocab.
5. Note: state `ANDON` maps to station `intake` in /meta, so an andon'd order jumps back to the intake column on the floor
   (its `halted_from` is where it was stopped). If you'd rather it stay where it stopped, set `order.station` from `halted_from`.

## Lead resolution
1. Fixed in Go (findings/touched_paths default to []) and UI tolerates old rows.
2. Policy TS type widened.
3. Documented in api-contract.md.
4. Open: add priorities, event kinds and dispatch reasons to /meta.
