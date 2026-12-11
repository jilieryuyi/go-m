# Project-then-filter rejection across cancellation

## Problem

The fused Project-then-Filter iterator can finish a predicate with a rejection decision and observe host cancellation before it advances to the next source row. A retry must consume that retained rejection decision rather than invoke the predicate again or return the rejected row.

## Regression coverage

`TestProjectFilterCancellationAfterRejectedPredicateDoesNotRepeatDecision` covers the boundary:

- The first projected row is rejected by the predicate, which cancels the host context before the iterator can continue.
- The canceled call returns `context.Canceled` and retains the rejection decision.
- A retry with a fresh EvaluationContext skips the already-rejected row and evaluates the next row.
- Predicate calls are exactly once per source row, and the source advances exactly once per row.
- Explicit Close still closes the source exactly once.

## Scope

Test-only change. Runtime implementation, public API, dependencies, and M language semantics are unchanged.

## Validation

This regression is committed on an isolated branch. Formatting, focused and full Go tests, race detection, vet, fuzz campaigns, and pinned Unicode validation have not been run in this environment. Keep the pull request in Draft until those gates pass on its exact head.
