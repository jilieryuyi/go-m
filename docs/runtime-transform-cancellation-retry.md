# Lazy transform cancellation and retry invariant

## Problem

A lazy transform may complete its callback and produce a result just as the caller's host context is canceled. The iterator must not publish that result to the canceled evaluation, but it must also avoid re-running a completed callback when a later evaluation retries the same iterator. Re-running can duplicate callback side effects and may produce a different result.

## Regression coverage

`TestTransformIteratorRetainsCompletedResultAcrossCancellation` drives the transform iterator directly:

- The callback computes a result and cancels the active host context before returning.
- The canceled call returns `context.Canceled` without publishing the row.
- A later call with a fresh EvaluationContext publishes the retained result.
- The callback and upstream source are each invoked exactly once.

The production state machine already retains `pendingResult` and releases its working set before publishing on retry; this test locks that behavior down.

## Invariants

- A result computed during a canceled evaluation is not published to that evaluation.
- A completed callback is not re-executed solely because publication was interrupted by cancellation.
- Retry with a fresh EvaluationContext publishes the exact completed result once.
- The upstream iterator is advanced only once for the retained row.

## Scope

Test-only change. No runtime behavior, public API, dependency, or M language compatibility semantics are changed.

## Validation

- The regression test is committed on an isolated draft branch.
- `gofmt`, focused tests, full tests, race tests, `go vet`, fuzz campaigns, and pinned Unicode validation have not been executed in this environment.
- Keep the change unverified until all mandatory repository quality gates pass on the exact PR head.
