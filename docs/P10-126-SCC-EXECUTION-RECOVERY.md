# P10-126 — Incremental SCC execution and recovery

Date: 2026-12-06

## Changes

- Added an execution-level three-revision regression: acyclic baseline, A/B cycle introduced by an edit, then cycle removal.
- Validates the incremental plan against each current graph snapshot.
- Requires the cycle to execute as one failed two-member SCC while independent D can still complete.
- Executes the repaired revision incrementally and compares A/B/C/D against a fresh full-evaluation session.
- Checks repaired values explicitly to catch stale cycle failures or incorrect inherited values.

## Scope and validation

Test-only change; no runtime API or behavior changed. The test has been committed but has not been executed in this environment. Exact-HEAD CI status must be checked separately.
