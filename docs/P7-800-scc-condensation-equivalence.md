# P7-800 — SCC condensation equivalence checks

## Work completed

Added `semantic/generic_constraint_condensation_equivalence_test.go`.

The generated differential test builds 40 deterministic directed graphs with 64 vertices each. Every vertex is explicitly registered, including isolated vertices. For every start vertex, it compares:

- Reachability computed directly from the original subtype graph.
- Reachability computed by traversing the SCC condensation DAG and expanding visited components back to their members.

This validates that SCC contraction preserves directed reachability, including cycles, cross-component edges, and disconnected or isolated vertices.

A separate regression verifies that the condensation graph's topological order contains every component exactly once and respects every condensed edge.

## Solver architecture decision

The SCC graph remains an analysis representation and is not yet used to schedule production propagation. The new test checks graph-theoretic equivalence only; it does not claim semantic equivalence for bound merging, provenance aggregation, conflict selection, or diagnostic route selection.

## Validation status

Changes are committed, but GitHub Actions has continued to fail and its job-log endpoint has returned a missing log blob. No local Go toolchain is available in this workflow to independently run the test suite. Test success is therefore not claimed.
