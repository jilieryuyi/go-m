# P10-115 — Mixed terminal propagation and DAG fuzzing

Date: 2026-12-06

## Scope

Extend incremental scheduler verification from one failing root to overlapping terminal propagation across multiple independent roots, then expose the same failure-closure invariant to Go's native fuzzing engine.

## Randomized differential test

`TestIncrementalExecutionTrackerRandomDAGMixedFailureCancellationUnion` generates 100 deterministic DAGs. It starts two distinct independent roots, fails the first, then cancels the second. An independent visited-set traversal computes each root's dependent closure.

Assertions cover:

- Both root terminal states remain distinct (failed versus canceled).
- Every node in the union of both closures is blocked.
- Nodes in the overlap retain the first propagation's failure provenance.
- Nodes outside both closures remain unblocked.

## Native fuzz target

`FuzzIncrementalExecutionTrackerFailureClosure` accepts a seed, graph size selector, and root selector. It creates deterministic acyclic graphs and compares the tracker's blocked set against an independent reference traversal. Seed corpus includes small, medium, and larger graph configurations.

Run locally with:

```sh
go test ./runtime
go test ./runtime -run '^$' -fuzz '^FuzzIncrementalExecutionTrackerFailureClosure$' -fuzztime 30s
go test -race ./runtime
```

## Validation status

The tests and fuzz target are committed. They have not been executed in this environment. CI runs for recent commits have reported immediate failures without usable step logs; passing test or race-detector status is not claimed.

## Constraints

Direct commits to main; pure Go and standard library only; no external dependencies; preserve public APIs and Power Query M semantics.
