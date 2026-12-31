# P42 — SCC-topological propagation scheduling

## Implementation

The generic constraint solver now orders its existing propagation arcs using the relation graph's SCC condensation DAG:

- Lower-bound arcs are scheduled by topological component order (Sub -> Super).
- Upper-bound arcs are scheduled by reverse topological component order (Super -> Sub).
- Variables within one SCC remain handled by the existing deduplicated worklist until provenance and bound state reach a fixed point.
- Arc ordering remains deterministic: polarity, component rank, source name, then target name.

This is a scheduling change, not a change to subtype semantics or type-bound compatibility. The worklist and in-queue guard remain authoritative for propagation, including cyclic components and provenance-route improvements.

## Regression coverage

Added `semantic/generic_constraints_scc_schedule_test.go`, which builds a chain of cyclic SCCs and verifies that lower evidence propagates forward while upper evidence propagates backward across component boundaries.

The independent randomized SCC reference tests from P41 remain the graph decomposition oracle.

## Validation status

The change is committed on `main`. GitHub Actions currently fails before runner allocation, so Go tests have not been executed in CI. No successful test result is claimed.

## Next work

Measure this scheduling strategy against the prior lexical arc order on long chains, wide DAGs, and large cyclic components. If benchmarks show no consistent improvement, retain it only if the deterministic topological ordering materially simplifies solver invariants; otherwise revert the scheduling change rather than keep complexity without evidence.
