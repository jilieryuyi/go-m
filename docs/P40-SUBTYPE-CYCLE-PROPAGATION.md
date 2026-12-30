# P40 — Subtype-cycle propagation invariants

## Objective

Lock down the existing worklist solver's behavior for cyclic subtype-relation graphs before introducing recursive concrete bounds or coinductive type solving.

## Semantics under test

For a relation `Sub <: Super`:

- Lower-bound evidence flows from `Sub` to `Super`.
- Upper-bound evidence flows in the reverse direction, from `Super` to `Sub`.
- A strongly connected relation component therefore receives reachable lower and upper evidence at every member.
- Re-entering a variable with evidence already present must not grow propagation routes indefinitely.
- Relation insertion order must not change substitutions or deterministic conflict diagnostics.

## Regression coverage

Added `semantic/generic_constraints_cycle_test.go`:

- Lower-bound propagation around a three-variable cycle.
- Reverse-direction upper-bound propagation around the same cycle.
- A lower/upper conflict that travels through the cycle, preserving original source paths and shortest propagation routes.
- Relation insertion-order independence for cyclic solves and diagnostics.

## Scope boundary

This milestone does not accept cyclic concrete lower/upper bound graphs. `ValidateAcyclicType` remains the admission boundary for those values. It also does not claim a coinductive generic-bound solver. The tests exercise cycles in the variable-relation graph, which are already part of the solver's supported model.

## Validation

- Regression tests and this design note are committed on `main`.
- Exact-HEAD Go test execution remains pending while GitHub Actions jobs fail before runner allocation. No test pass is claimed.
