# P5-29 — Streaming Join budget preflight

## Scope

This increment adds an explicit, non-mutating preflight check for the current
right/build-side streaming Join estimate. It deliberately does not select or
swap build/probe sides and does not change row order or any JoinKind behavior.

## API

- `JoinBuildMemoryEstimate.BudgetBytes()` returns only the components that
  `JoinLazy` currently charges to the shared `EvaluationContext` byte budget.
- `FitsBudget(availableBytes)` provides a boolean fit check.
- `CheckBudget(availableBytes)` returns `ErrJoinBuildMemoryBudget` when the
  estimate exceeds the caller-supplied remaining budget, and rejects negative
  budgets with `ErrInvalidJoinBuildMemoryBudget`.
- `TotalBytes()` continues to include `MaterializedRowRefs`, which describes
  retained references but is not currently charged by the Join byte budget.

## Important boundary

The estimate requires an already-materialized build table. It does not consume
lazy input, reserve bytes, mutate an `EvaluationContext`, or estimate the cost
of materializing a lazy source. The current materialization path is row-budgeted
but does not charge retained row storage to the shared byte budget. A future
materialization-accounting change must update this contract and its reconciliation
test together.

## Acceptance

- Exact-fit, one-byte-short, larger, and negative preflight budgets are covered.
- Runtime byte charges are reconciled against `BudgetBytes()`.
- The full estimate remains available separately for capacity planning.
- Adaptive build-side selection remains deferred until all six JoinKind output
  semantics and left-major ordering can be preserved explicitly.
