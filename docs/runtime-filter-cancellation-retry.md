# Lazy filter cancellation and retry invariant

## Problem

A filter predicate can finish successfully and cancel the caller's host context before the iterator publishes its row. The canceled evaluation must not receive the row, but a later retry must reuse the completed predicate result instead of invoking user code again.

## Regression coverage

`TestFilterIteratorRetainsCompletedPredicateAcrossCancellation` exercises both the ordinary `filterTableIterator` and the fused `fusedFilterTableIterator`. `TestFusedFilterIteratorResumesAtNextPredicateAfterCancellation` additionally verifies cursor advancement when a fused chain contains multiple predicates:

- The predicate returns logical true and cancels the active host context.
- The canceled call returns `context.Canceled` without publishing the row.
- A later call with a fresh EvaluationContext publishes the retained row.
- The predicate and upstream source are each invoked exactly once.
- In a multi-predicate fused chain, a completed predicate is not repeated and the next predicate is not run until a fresh evaluation retries.

## Invariants

- Completed predicate results survive cancellation between callback completion and row publication.
- Retrying with a fresh EvaluationContext does not repeat user callback side effects.
- A retained row does not cause the upstream iterator to advance twice.
- Ordinary and fused filter execution preserve the same retry semantics.

## Scope

Test-only change. No runtime behavior, public API, dependencies, or M language compatibility semantics are changed.

## Validation

- The regression test is committed on an isolated branch.
- `gofmt`, focused tests, full tests, race tests, `go vet`, fuzz campaigns, and pinned Unicode validation have not been executed in this environment.
- Keep the change unverified until all mandatory repository quality gates pass on the exact pull-request head.
