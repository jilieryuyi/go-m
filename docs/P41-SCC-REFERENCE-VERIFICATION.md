# P41 — SCC decomposition reference verification

## Objective

Verify the existing strongly connected component (SCC) and condensation-DAG utilities against independent graph-theory reference calculations before coupling SCC scheduling to generic-bound propagation.

## Changes

Added `semantic/generic_constraint_components_reference_test.go`:

- Deterministic randomized directed graphs (40 seeds, 18 vertices each).
- Independent transitive-closure reference using Warshall reachability.
- Pairwise equivalence check: two variables share an SCC exactly when each can reach the other.
- Condensation edge verification against the original relation set, including duplicate logical edges and edges internal to an SCC.
- Topological-order verification for every cross-component edge.
- Stable component ordering across different relation insertion orders.

The tests include variables represented by bounds as well as relation-only graph vertices, exercising both graph construction paths.

## Why SCC scheduling is not yet enabled in Solve

The current solver's arc worklist propagates both lower and upper evidence with provenance and shortest-route selection. SCC condensation can optimize scheduling, but replacing this mechanism before proving that component-level scheduling preserves provenance, deterministic conflict selection, and route semantics would risk a subtle regression.

This milestone establishes a reference oracle for SCC decomposition. A subsequent implementation can safely process the condensation DAG in topological order while retaining a local worklist inside each cyclic component.

## Validation

- Reference tests and this note are committed on `main`.
- Go test execution is still pending because recent Actions jobs fail before runner allocation. No passing test run is claimed.
