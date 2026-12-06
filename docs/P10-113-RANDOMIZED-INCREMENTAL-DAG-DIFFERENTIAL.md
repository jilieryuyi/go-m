# P10-113 — Randomized incremental DAG differential tests

Date: 2026-12-06

## Scope

Add deterministic randomized graph coverage for the incremental execution tracker without introducing external dependencies.

## Test design

The test helper builds acyclic graphs by considering only edges from lower step indexes to higher indexes. This guarantees a valid topological ordering while still generating sparse graphs, chains, converging paths, and dense fan-in/fan-out regions.

A separate reference traversal computes the transitive dependent closure using a visited set. It does not use the tracker's internal queue or state-transition implementation.

## Coverage

- 80 deterministic random DAGs exercise full successful scheduling.
- 120 deterministic random DAGs compare failure-blocked states against the reference closure, selecting different independent roots.
- 40 additional random DAGs verify that independent roots outside the failed root's closure remain ready.
- Each test reports its seed and step index on failure for reproducibility.

## Validation status

The tests are committed but have not been executed in a local Go environment in this workflow. GitHub Actions should provide unit-test and race-detector validation; prior recent runs have failed before exposing usable step logs, so passing status must not be assumed.

## Constraints

Direct commits to main; pure Go and standard library only; no external dependencies; preserve public APIs and Power Query M semantics.
