# P7-798 — Generic constraint solver baselines

## Scope

This step establishes repeatable workload shapes and correctness guards before changing the production propagation strategy.

## Benchmarks

`semantic/generic_constraints_benchmark_test.go` adds solver benchmarks for:

- long directed chains (64, 512, and 2048 variables);
- layered diamond-shaped dependency graphs (64 and 256 layers);
- directed cycles (64 and 512 variables).

Constraint construction occurs before the benchmark timer starts. The measured operation is `GenericConstraintSet.Solve`, with allocation reporting enabled.

Run locally with:

```sh
go test ./semantic -run '^$' -bench BenchmarkGenericConstraintSolve -benchmem
```

## Correctness guards

The new SCC/equivalence tests verify:

- every condensation edge points forward in the returned topological order;
- each component occurs exactly once in that order;
- solver substitutions do not depend on the insertion order of equivalent subtype relations;
- a generated graph with chains, cross edges, a recursive region, and a disconnected component produces exactly the substitutions predicted by directed reachability.

Existing tests continue to cover cycle convergence, diamond provenance merging, and deterministic shortest propagation routes.

## Implementation decision

The production solver remains the existing worklist implementation. The SCC condensation graph is not yet used to schedule propagation. We need benchmark measurements and a broader equivalence corpus before adopting component-local fixed-point scheduling; otherwise the optimization would add complexity without demonstrated benefit.

## Validation status

The repository's GitHub Actions job has been reporting failures without exposing step logs through the available run-job API. These benchmarks and tests are committed as source, but no successful CI result is claimed in this record.
