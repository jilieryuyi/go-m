# P10-30 — Rebuild equivalence against independent full builds

Added transition coverage for declaration addition/removal, dependency rewiring, cycle introduction, and cycle removal. Each case uses `RebuildDependencyGraph` to produce a candidate snapshot, then independently parses the same current source and calls `BuildDependencyGraph` to produce an oracle snapshot.

Both graphs must pass `Validate`, and `CompareDependencyGraphs(candidate, oracle)` must report no declaration, edge, ambiguity, or dependency differences. The previous snapshot is also validated after each rebuild to detect accidental mutation.

This verifies the controlled rebuild API returns the same semantic graph as an independent full build across representative topology transitions. It does not establish partial-update correctness or performance; no partial mutation is implemented.
