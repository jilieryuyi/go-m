# P10-122 — Bind incremental diff metadata to the current graph

Date: 2026-12-06

## Finding

The session-bound incremental-plan validator checked the current graph partition and each scheduled member's dependency list, but diff edge metadata was only checked for internal consistency. A forged AddedEdges entry could name a dependency that did not exist in the current graph, and a RemovedEdges entry could describe an edge that remained present.

## Changes

- Require Added and Modified diff identities to exist in the current session graph.
- Require DependenciesChanged consumers to exist in the current session graph.
- Require every added edge's consumer and target to exist and the edge itself to be present.
- Require every removed edge's consumer to survive in the current graph and the removed edge to be absent.
- Keep removed dependency targets allowed to be absent, because a dependency may itself have been removed.

## Tests

Added regression coverage for a forged added edge, a removed edge that remains in the graph, and an added diff identity absent from the graph. The unmodified generated plan is also validated first.

## Compatibility and validation

No public API or evaluation behavior changes; validation only rejects inconsistent metadata. No third-party dependencies added. CI/test execution must be checked against this exact commit before claiming a passing test suite.
