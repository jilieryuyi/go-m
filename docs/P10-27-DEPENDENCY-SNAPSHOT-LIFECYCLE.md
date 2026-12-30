# P10-27 — Dependency snapshot ownership and lifecycle

## Ownership model

`BuildDependencyGraph` produces a semantic snapshot over one parsed AST and one name-resolution result. The graph owns its maps, dependency/edge slices, node records, reverse and identity indexes, SCC components, and cached dependency schedule. The AST declaration pointers and edge-source AST pointers are externally owned and shared.

`CloneSnapshot` copies graph-owned containers and node records. It deliberately preserves AST pointer identity; it is not an AST deep clone. The source AST must remain alive and read-only for as long as either graph snapshot is used. Callers must not mutate declaration names, values, attributes, or expression nodes behind a graph's back.

## Mutation rules

- Treat a built graph's dependency topology as immutable while using its derived indexes.
- `Nodes` and `Components` are exported for compatibility, so Go cannot enforce this rule at compile time.
- `Validate` is diagnostic. It detects inconsistent forward/reverse edges, identity indexes, SCC partitions, and schedules; it does not repair stale reverse or identity indexes.
- `DependencyOrder` and `CyclicComponents` can refresh topology-derived SCC/schedule caches, but this does not make arbitrary in-place topology edits safe for reverse-index or identity-index queries.
- After an AST edit or graph topology edit, rebuild the graph from the new AST/resolution pair. Use `CloneSnapshot` only to isolate graph-owned containers, not as a mutation workspace over shared AST nodes.

## Regression coverage

Tests assert that graph-owned node records and slices are detached, while declaration and edge-source AST pointers remain shared. A topology edit that leaves derived indexes stale must be rejected by `Validate`.

This contract intentionally favors explicit immutable snapshots over hidden partial cache repair. A future builder/editor API may provide controlled graph updates with atomic index regeneration; until then, rebuilding is the supported mutation boundary.
