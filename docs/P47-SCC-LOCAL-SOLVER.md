# P47 — SCC-local fixed-point constraint solving

## Implementation

Replaced the global propagation heap with a component-oriented solver in `GenericConstraintSet.Solve`.

For lower evidence, components are visited in condensation-DAG topological order. For upper evidence, the order is reversed. At each component:

1. consume cross-component arcs from predecessor components that have already reached a fixed point;
2. seed a local work queue with evidence-bearing arcs whose source and target are both inside this SCC;
3. propagate only within that SCC until no bound, provenance, or preferred route improves;
4. leave outgoing cross-component arcs for the destination component's turn.

Cross-component incoming arcs and internal arcs are indexed by destination/source SCC, avoiding a full edge scan for every component. Each cross-component arc is therefore consumed once per bound polarity. Cyclic components still iterate locally, while acyclic singleton components do not need a global fixed-point revisit.

The transfer operation remains shared for local and cross-component edges. It preserves structural bound deduplication, provenance merging, canonical type representatives, and shortest-then-lexical route selection.

## Correctness model

The processing order follows the direction of evidence:

- lower: `Sub -> Super`, forward topological order;
- upper: `Super -> Sub`, reverse topological order.

A component is processed only after all components that can send evidence to it in that polarity have been finalized. Its internal queue then reaches a local fixed point before any successor consumes its output.

Existing generated-graph full-scan reference tests and the P46 multi-SCC diamond diagnostic test exercise reachability, conflict selection, route choice, and insertion-order independence against an independent oracle.

## Validation

No test result is claimed until the Go test suite runs. Required commands:

```sh
go test ./...
go test ./semantic -run 'TestGenericConstraint(SolveLongSCCChainsLocally|SCCScheduleMatchesReferenceAcrossComponentDAG|SCCLocalSolverMatchesGeneratedCondensationDAGReference|BidirectionalWorklistMatchesGeneratedCyclicReferenceGraphs|GeneratedGraphDiagnosticsMatchShortestPathReference)'
go test ./semantic -run '^$' -bench 'BenchmarkGenericConstraintSolve(SCCDiamond)?$' -benchmem
```

The SCC-diamond benchmark added in P46 is intended to compare the component-local solver across increasing condensation-DAG sizes. Do not infer a speedup from the algorithmic change alone.


## P48 — Generated condensation-DAG differential coverage

Added `TestGenericConstraintSCCLocalSolverMatchesGeneratedCondensationDAGReference`:

- 60 deterministic random seeds;
- nine guaranteed three-variable cyclic SCCs per graph;
- random cross-component edges restricted to forward component order, preserving the intended condensation DAG;
- independently computed lower/upper reachability and shortest lexical propagation routes;
- checks both relation insertion orders, conflict variable, provenance, and no-conflict cases.

This supplements the existing generated cyclic-graph tests: those permit random edges to merge SCCs, while this test deliberately keeps SCC boundaries stable and varies the DAG between them.


P48 also tightened the hot path: only internal arcs are kept in the per-variable local adjacency index, and components with no internal arcs skip local queue/map allocation entirely. This is especially relevant to long condensation chains, where most SCCs are singletons.
