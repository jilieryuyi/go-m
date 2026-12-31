# P10-128 — Worker-count invariant failure propagation

Date: 2026-12-06

## Changes

- Added a deterministic topology containing two independent failing roots, three transitive dependents, and a successful independent two-member branch.
- Runs fresh sessions with worker counts 1, 2, 4, and 8.
- Compares terminal state for every member, report results, and exported reusable cache across worker counts.
- Verifies failure and blocked branches never publish results or reusable values, while independent values remain available.

## Scope and validation

Test-only change; no runtime API or behavior changed. Local Go execution is unavailable. Exact-HEAD Actions results must be inspected; no passing test is claimed.