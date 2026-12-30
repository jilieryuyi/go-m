# P9-86 — Incremental invalidation path provenance

## Implementation

- Added `InvalidationPath` and graph snapshot labels (`previous` / `current`).
- Added `DependencyGraphDiff.InvalidationPaths(previous, current)`.
- Each changed identity is traced through reverse dependency edges to all reachable consumers.
- Paths are shortest paths, rooted at the changed declaration and ending at the affected consumer.
- Old and new graph paths remain separate so removed and added dependency relationships can be explained.
- Ambiguous declarations are skipped; traversal is cycle-safe and deterministic.

## Regression coverage

- Covers transitive old-graph paths, current-graph roots, branches, and removed edges.
- Covers cycles, repeat-call determinism, detached path slices, nil graphs, and ambiguous identities.

## Validation

GitHub Actions has historically failed before runner assignment. This change is committed, but Go formatting, compilation, tests, race, vet, and exact-HEAD CI must be confirmed by an actual runner.
