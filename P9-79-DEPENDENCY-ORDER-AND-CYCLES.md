# P9-79 — Dependency-first ordering and cycle components

## Problem

The Section dependency graph could identify affected Sections, but consumers still had to implement their own evaluation ordering and cycle detection. That duplicated graph traversal logic and risked inconsistent ordering across the runtime, diagnostics, and future editor tooling.

## Implementation

- Added `Resolution.DependencyOrder`, using a stable Kahn topological sort with dependencies emitted before their dependents.
- Ready nodes are selected in source order, and newly available nodes are inserted in source order to keep results deterministic.
- Sections blocked by a dependency cycle are omitted from the executable order rather than being presented in an invalid order.
- Added deterministic strongly connected component detection with Tarjan's algorithm; only components that actually contain a cycle are returned.
- Cycle members and cycle components are sorted by source position, independent of map iteration order.

## Regression coverage

- A multi-hop dependency chain is emitted target-first, with independent Sections retained deterministically.
- A cycle is reported as one strongly connected component; dependent Sections blocked by that cycle are excluded from the order.
- Multiple independent cycles are reported separately and in source order.

## Validation

The implementation and focused tests are committed to `main`. The repository's CI formats Go sources before running tests, but Actions runner provisioning has repeatedly failed before job execution (`runner_id=0`, zero steps). Test, race, and vet results remain unverified.
