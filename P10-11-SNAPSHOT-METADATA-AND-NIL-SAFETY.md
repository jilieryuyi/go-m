# P10-11 — Snapshot metadata fidelity and malformed-node safety

`DependencyGraph.CloneSnapshot` must preserve the complete graph-owned node record, including the node's `Member` field. The map key and `DependencyNode.Member` are normally identical for graphs built by the semantic pipeline, but manually assembled or partially recovered graphs may contain inconsistent metadata. A snapshot must copy what the source record actually contains rather than silently normalizing it.

`CyclicComponents` now tolerates a nil node record in a manually assembled graph. A one-member component is classified as cyclic only when a present node record explicitly contains a self-dependency; missing node data is not evidence of a cycle.

Regression tests cover node metadata fidelity, independent dependency slices, nil node records, and preservation of genuine self-cycle detection.

Validation:
- `go test ./semantic -run 'TestDependencyGraph(CloneSnapshotPreservesNodeMetadata|CyclicComponentsToleratesNilNodeRecords)'`
- Full formatting, unit tests, race, vet, fuzz, and benchmark validation remain pending a functioning GitHub Actions runner. No passing test result is claimed.
