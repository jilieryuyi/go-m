# P45 — SCC-priority propagation worklist

## Change

The generic constraint solver now uses a min-heap worklist over deterministic propagation-arc indexes. Arc indexes are assigned after sorting by:

1. lower-bound propagation before upper-bound propagation;
2. SCC condensation topological rank (reverse rank for upper-bound flow);
3. source and target variable names.

When a target changes, its outgoing arcs are inserted into the same priority queue. This keeps newly enabled downstream work ordered by the condensation DAG instead of appending it behind unrelated pending arcs in a FIFO queue.

The worklist still revisits arcs when evidence or provenance improves. Cycles therefore continue to converge through the existing in-queue guard and route-quality rules; this is not a one-pass solver and does not assume SCCs are acyclic internally.

## Correctness coverage

Added tests for:
- 32 consecutive two-variable SCCs, with relations inserted in reverse component order;
- lower evidence flowing forward through the SCC chain;
- upper evidence flowing backward through the same chain;
- deterministic min-heap ordering.

Existing insertion-order, SCC-cycle, provenance, and conflict-diagnostic tests remain part of the required regression suite.

## Complexity notes

The priority queue adds logarithmic scheduling cost per enqueue/dequeue. It is intended to reduce avoidable downstream revisits and improve ordering, not to guarantee a speedup for every graph shape. The existing Solve benchmarks cover chains, layered DAGs, cycles, fanout, and sparse graphs. Benchmark execution is still pending a functioning CI runner.

## Validation

No Go test or benchmark result is claimed in this change. Run:

```sh
go test ./...
go test ./semantic -run 'TestGenericConstraintSolvePrioritizesLongSCCChains|TestGenericPropagationArcHeapUsesStableArcPriority|TestGenericConstraintSolve'
go test ./semantic -run '^$' -bench '^BenchmarkGenericConstraintSolve$' -benchmem
```
