# P28 — Concurrent generic instantiation cache lifecycle

## Finding

`GenericInstantiationCache.Get` previously deep-cloned the cached type graph while holding the cache-wide mutex. Large nested type graphs therefore extended the critical section and serialized unrelated stores, deletes, clears, and stats reads.

## Change

`Get` now captures the stored snapshot while holding the mutex, increments hit statistics, unlocks, and only then clones the graph for the caller.

This is safe under the cache's existing ownership model:

- `Store` deep-clones caller-owned values before publishing them.
- Published values are never mutated in place by cache methods.
- Replacing an entry swaps the map value while holding the mutex.
- A local copy of the stored `Type` value remains reachable after unlocking, even if another goroutine deletes, clears, or replaces the map entry.

Added a concurrent lifecycle stress test with 24 workers performing stores, gets, deletes, clears, and stats snapshots. It also mutates returned values and verifies that caller changes do not leak into the cached snapshot.

## Validation

The test and optimization are committed. GitHub Actions has not provided an execution result for this revision yet; previous runs in this repository have failed before runner allocation. No passing-test claim is made.
