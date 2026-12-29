# P10-125 — Incremental SCC merge/split regression coverage

Date: 2026-12-06

## Changes

- Added a three-revision regression: an acyclic dependency chain, an edit that merges A/B into one cyclic SCC, and a repair that splits the SCC back into an acyclic graph.
- Validates each plan against its exact current session graph snapshot.
- Asserts that the cycle appears as exactly one two-member cyclic step and disappears after repair.
- Checks that independent member D remains unaffected through both topology transitions.
- Evaluates the baseline before edits so later sessions exercise ancestor cache reuse.

## Scope and validation

Test-only change; no runtime API or execution semantics changed. The new test is committed but has not been run in this environment. GitHub Actions validation remains pending.
