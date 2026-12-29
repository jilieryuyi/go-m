# P10-20 / P10-21 — Invalidation oracle and bidirectional edge integrity

P10-20 adds a test-only full-scan invalidation oracle. For a graph containing a fan-out diamond, a transitive chain, and a cycle, indexed multi-root invalidation is compared against the oracle for every pair of roots, including duplicate and nil roots. The manually assembled graph fallback is also compared with the same oracle.

The tests establish that the reverse-index fast path and the forward-adjacency fallback return the same deterministic closure for valid graph snapshots.

P10-21 tightens DependencyGraph.Validate in two directions. First, reverse adjacency is compared with an index rebuilt from forward dependencies, detecting omitted keys, missing consumers, wrong consumers, and extra reverse edges. Second, compact dependency adjacency and occurrence-level edges must represent the same target set: every occurrence edge must map to a compact dependency, and every compact dependency must have at least one occurrence edge. Repeated source occurrences remain valid and are not collapsed in Edges.

Suggested validation:
- go test ./semantic -run 'TestDependencyGraph(IndexedInvalidationMatchesForwardScanOracle|ValidateRejectsReverseIndexOmissionsAndExtras|ManualFallbackMatchesForwardScanOracle|ValidateRejectsMalformedGraphStructures)'
- go test ./semantic
- go test ./...

No test pass is claimed until a runner executes these commands.
