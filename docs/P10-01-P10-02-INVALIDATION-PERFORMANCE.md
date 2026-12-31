# P10-01 / P10-02 — Invalidation traversal performance

## Change

`invalidationPathsForGraph` now builds a deterministic reverse-adjacency view once per graph snapshot and reuses it across all changed roots. The BFS no longer calls `DependentsOf` (which returns a copied slice) or sorts the same dependent list for every root.

For graph values assembled manually without the reverse index, the adjacency view is reconstructed from forward dependency edges. This preserves the prior fallback behavior.

## Coverage and measurement

- Added a regression test for manual graphs without `reverseDependencies`.
- Added `BenchmarkInvalidationPaths` with chain sizes 100 and 250 and sparse/dense changed-root distributions.
- Run `go test ./semantic -bench=InvalidationPaths -benchmem` to collect measurements.

No speedup is claimed until benchmark results are available. Provenance materialization itself remains output-sensitive: when many changed roots reach long chains, the API must allocate the returned root-to-member paths.

## Next

Use benchmark evidence to evaluate shared traversal indexes, compact predecessor storage, or an optional summary-only invalidation API that avoids materializing every path.
