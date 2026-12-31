# P10-24 — Topology-aware cache refresh

DependencyGraph keeps exported Nodes and cached SCC/schedule data for compatibility. Although graph snapshots are intended to be treated as immutable, callers can currently mutate exported node adjacency after construction. The previous cache membership checks could not detect a same-membership topology change: a dependency could be removed, added, or rewired while all cached member lists remained complete.

P10-24 makes the read APIs defensive against this class of stale cache. DependencyOrder now recomputes the SCC partition from current forward adjacency, validates that the cached schedule has the same partition, and checks dependency-before-consumer ordering. If the cache is stale, it refreshes Components and the cached schedule. CyclicComponents similarly refreshes the SCC partition when the graph topology no longer matches it. computeDependencyOrder now rejects stale partitions even when their membership is complete.

Regression tests mutate only adjacency while preserving node membership, verifying both dependency-order refresh after edge removal and cycle detection after adding a cycle.

Suggested commands:
- go test ./semantic -run 'Test(DependencyOrderRebuildsCacheAfterSameMembershipTopologyChange|CyclicComponentsRefreshesAfterCycleIntroduction|DependencyGraphValidate)'
- go test ./semantic
- go test ./...

These tests have been committed but not executed in a Go runner. No passing test result is claimed.
