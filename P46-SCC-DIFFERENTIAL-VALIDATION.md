# P46 — SCC DAG differential validation and benchmark coverage

## Scope

P46 strengthens the correctness and measurement baseline for the next solver architecture change. It does not yet replace the global propagation worklist with a per-component scheduler.

## Differential regression

Extended `semantic/generic_constraints_reference_solver_test.go` with a deterministic diamond-shaped condensation graph made of three cyclic components. It checks:

- lower-bound forward reachability and upper-bound reverse reachability against a simple repeated-edge-scan reference;
- deterministic conflict-variable selection;
- shortest, lexically stable lower and upper propagation routes;
- provenance preservation;
- invariance under reversed relation insertion order.

This complements the existing generated-graph reference tests for lower reachability, upper reachability, cyclic fixed points, and diagnostic routes.

## Benchmark coverage

Added `BenchmarkGenericConstraintSolveSCCDiamond` for 8, 32, 128, and 512 cyclic components connected by multiple cross-component edges. The benchmark records allocations and solve time using the existing Go benchmark harness.

No performance conclusion is drawn until the benchmark is actually run.

## Next architectural step

The solver still uses one global priority heap. A true component-local algorithm must:

1. process SCCs in topological order for lower evidence and reverse order for upper evidence;
2. reach a local fixed point using only internal SCC arcs;
3. publish completed evidence across outgoing condensation edges;
4. guarantee that all predecessor components have completed before a component is finalized;
5. preserve best-route and source-path improvements as well as bound additions.

That refactor is intentionally deferred until the new differential and benchmark coverage can run in CI.

## Validation

No Go test or benchmark result is claimed. Run:

```sh
go test ./...
go test ./semantic -run 'TestGenericConstraintSCCScheduleMatchesReferenceAcrossComponentDAG|TestGenericConstraintWorklist|TestGenericConstraintUpperWorklist'
go test ./semantic -run '^$' -bench '^BenchmarkGenericConstraintSolveSCCDiamond$' -benchmem
```
