# P43 — SCC adjacency construction and graph-shape benchmarks

## Implementation

The SCC builder previously deduplicated each adjacency list by scanning the list for every inserted relation. A high-outdegree vertex could therefore spend quadratic time building its adjacency list.

The builder now maintains per-vertex membership sets while constructing forward and reverse adjacency lists. Each relation is checked for membership in expected constant time, and adjacency lists are sorted once after construction to preserve deterministic traversal.

## Coverage and measurement

Added `semantic/generic_constraint_component_graph_benchmark_test.go`:

- SCC condensation graph benchmarks for chain, star, and cycle shapes.
- Sizes 64, 256, and 1024.
- A deterministic high-fanout regression test with 512 outgoing relations.

The benchmark setup is excluded from timed sections; measurements cover graph construction and SCC/topological decomposition.

## Validation

Changes are committed on `main`. GitHub Actions runner allocation has repeatedly failed before test execution. No benchmark numbers or passing test results are claimed until a Go runner executes them.

## Follow-up

Use benchmark results to decide whether the component graph should be cached within a constraint-set lifecycle. Any cache must be invalidated by relation mutation and must not alias mutable public graph results.
