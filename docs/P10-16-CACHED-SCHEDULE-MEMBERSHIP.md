# P10-16 — Cached dependency schedule membership validation

`DependencyOrder` previously trusted any non-nil precomputed schedule. If callers mutate the exported `Nodes` map after graph construction, the cached schedule can continue returning removed members or omit newly inserted members. The schedule reader now validates that cached components contain every valid current graph member exactly once and contain no nil, dangling, duplicate, or empty component entries. Invalid cached schedules fall back to recomputation.

`computeDependencyOrder` applies the same membership check to cached SCC components before using them. If the cached partition no longer covers the current graph, SCCs are rebuilt from the current valid nodes.

The coverage checks deliberately validate membership, not strong-connectivity correctness. The graph contract continues to treat topology as immutable after construction; the checks defend against stale membership after exposed-map edits, not arbitrary concurrent mutation or a full semantic re-analysis.

Regression coverage verifies that removing a node after graph construction does not leak it from `DependencyOrder`, and that duplicate, dangling, missing, and empty schedule components are rejected.

Validation remains pending a working CI runner. No passing test result is claimed.
