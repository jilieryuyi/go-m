# P10-17 / P10-18 — Snapshot fidelity and graph validation

P10-17 expands `CloneSnapshot` coverage to preserve nil versus non-nil empty graph-owned collections. The test covers dependency and edge slices, reverse-index values, identity maps, SCC components, and the cached dependency schedule. Existing tests continue to verify that mutable node records and adjacency/index slices are detached from the source graph.

P10-18 introduces `(*DependencyGraph).Validate() error`. It checks node keys and records, compact dependency targets and uniqueness, occurrence-edge source/target validity and consistency with compact adjacency, exact reverse-index contents, identity-index agreement, SCC partition coverage, and dependency schedule coverage/order. A nil receiver is treated as an empty graph. Validation does not re-run semantic name resolution or prove that an SCC partition is mathematically strongly connected; it validates the structural invariants represented by the graph's stored data.

Regression tests cover valid built graphs, malformed node/edge/index/component/schedule structures, dependency-before-consumer ordering, nil receivers, and snapshot nil/empty fidelity.

Suggested local validation:
- `go test ./semantic -run 'TestDependencyGraph(Validate|CloneSnapshotPreservesNilAndEmptyCollections)'`
- `go test ./semantic`
- `go test ./...`

CI execution is currently not confirmed. Do not interpret a workflow run that fails before job steps as a test failure or success.
