# P49 — Reuse SCC propagation queue membership

Date: 2026-12-05

## Change

The generic-constraint solver previously allocated a `map[int]bool` for every SCC and each propagation polarity to track queued relation arcs.

Arc indexes are dense, stable integers for the duration of one `Solve` call. The solver now allocates one `[]bool` bitmap for the complete arc set and reuses it across SCCs and both polarities. A bit is cleared as soon as its arc is removed from the queue, preserving the ability to enqueue that arc again after downstream evidence changes.

The local queue capacity is now based on the number of arcs matching the active polarity, rather than all internal arcs. Components with no internal arcs for the current polarity skip queue construction entirely.

## Invariants

- Queue membership remains scoped to a single active SCC and polarity.
- An arc can be re-enqueued after it is popped.
- Opposite-polarity arcs never enter the current queue.
- Cross-component arcs remain consumed once in condensation order.
- Fixed-point propagation and deterministic arc ordering are unchanged.

## Validation

The change is committed to `main`. This session did not execute `gofmt`, `go test ./...`, `go test -race ./...`, or benchmarks. Exact-HEAD CI must be checked before treating the optimization as validated.
