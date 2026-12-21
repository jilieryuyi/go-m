# P9-78 — Section dependency graph and invalidation queries

## Problem

Canonical symbol and reverse-reference indexes made it possible to identify individual references, but incremental analysis still had to reconstruct which sections depend on which other sections. It also lacked a safe, deterministic way to find all sections affected by a changed declaration container.

## Implementation

- Added `Scope.OwnerSection` so nested lexical scopes retain their owning section without reverse-scanning a map.
- Registered first-wins section symbols in the declaration index even when a section has no references.
- Added direct dependency and reverse-dependent indexes to `Resolution`.
- Recorded cross-section dependencies for explicit `Section!Member` accesses and unqualified references to shared members; same-section references do not create graph edges.
- Deduplicated edges while preserving first-seen AST traversal order and retained the reference sites that justify each edge.
- Added `DependenciesOf` and `DependentsOf` query APIs with defensive copies.
- Added `AffectedSections`, a deterministic breadth-first traversal returning the changed section and all transitive dependents, with cycle protection.

## Regression coverage

- Multiple explicit accesses create one edge with multiple reference sites.
- Bare shared and explicit references both contribute to the same dependency edge.
- Direct and reverse dependency queries are consistent and return defensive copies.
- Section declarations are indexed even when never referenced.
- Transitive invalidation order is stable, independent sections are excluded, and cycles terminate without duplicates.

## Validation

Changes and focused tests are committed to `main`. The repository workflow formats Go files before running tests. Runner provisioning has repeatedly failed before any job steps (`runner_id=0`); no local test, race, or vet pass is claimed.
