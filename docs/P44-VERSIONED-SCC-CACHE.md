# P44 — Versioned SCC condensation cache

## Design

The relation graph is derived only from subtype relations, not from lower/upper bound evidence. The constraint set now tracks a relation version and lazily caches its SCC condensation graph.

- A genuinely new subtype relation increments `relationVersion` and invalidates the cached graph.
- Duplicate and self-relations remain no-ops and do not invalidate it.
- Adding lower or upper evidence does not invalidate topology.
- `Solve` reads the internal cached snapshot.
- The public `RelationComponentGraph` method returns a deep detached copy, so callers cannot mutate cached slices.
- Clones copy the relation version but intentionally rebuild their own cache lazily.
- Merge continues to stage through Clone and AddSubtypeRelation, so only newly merged relations invalidate the staged graph before the atomic receiver replacement.

## Tests and benchmarks

Added cache lifecycle tests covering reuse, public-result detachment, bound-only changes, relation invalidation, clone isolation, and merge updates.

The SCC graph benchmark now compares cached access with forced rebuilds across chain, star, and cycle graph shapes. Existing Solve benchmarks also exercise repeated solves against a stable relation graph.

## Concurrency contract

`GenericConstraintSet` remains a mutable builder and is not safe for concurrent mutation or concurrent cache population. Callers must synchronize access when sharing one set between goroutines. This cache does not claim to add thread safety.

## Validation

Source and tests are committed. The repository's GitHub Actions environment has continued failing before runner allocation; no test or benchmark execution is claimed. Run:

```sh
go test ./...
go test ./semantic -run 'TestRelationComponentGraphCache|TestGenericConstraintSolve'
go test ./semantic -run '^$' -bench 'BenchmarkGenericConstraint(SCCGraph|Solve)$' -benchmem
```
