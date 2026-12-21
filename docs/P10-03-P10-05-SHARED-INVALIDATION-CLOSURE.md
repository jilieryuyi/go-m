# P10-03 / P10-04 / P10-05 — Shared invalidation closure

## Summary API

`DependencyGraphDiff.InvalidationMembers(previous, current)` returns the sorted identity union of the invalidation closure in both graph snapshots. It uses a multi-source BFS per snapshot and visits each member at most once. It is intended for worklist and summary consumers that do not need root-specific explanation paths.

## Detailed provenance memory

The detailed `InvalidationPaths` API still returns one shortest deterministic path for each root/member pair. Its BFS queue now stores a member identity and predecessor index rather than a copied full path. A path is reconstructed only when its result record is emitted. This lowers traversal queue retention from the sum of all intermediate path lengths to O(V) predecessor records; the returned path payload remains output-sensitive.

## Compatibility

- Stable dependent ordering is preserved.
- Cycles remain safe through per-root visited sets (detailed paths) and per-snapshot visited sets (summary closure).
- Manually assembled dependency graphs without a reverse index are supported by rebuilding adjacency from forward edges.
- Summary closure is checked against the union of detailed path results in regression tests.

## Benchmarks

`BenchmarkInvalidationMembers` covers 100, 250, and 1,000-member dependency chains with sparse and dense changed-root distributions. Run:

`go test ./semantic -bench='Invalidation(Members|Paths)' -benchmem`

No speedup is claimed until benchmark output is available.
