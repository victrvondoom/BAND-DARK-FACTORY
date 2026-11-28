# Status

Backend: READY. Build and run the rehearsal from the repo root:

    go build -o band ./cmd/band && ./band serve --sim --fresh --speed 600

Serves http://127.0.0.1:2263 (API under /api/v1, SSE at /api/v1/stream). A fresh rehearsal starts
with a 14-order backlog; a factory day passes in ~2.5 real minutes at --speed 600.
Verified: /health, /snapshot, /stream (replay + live), /factory/lights, /ledger/verify, CSRF refusal.
Shapes follow web/src/api/types.ts. `go test ./...` passes.
