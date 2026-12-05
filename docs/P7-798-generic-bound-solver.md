# P7-798 — Generic bound and relation solver

## Model

For each generic variable `T`, the solver stores lower bounds (`L <: T`) and upper bounds (`T <: U`). It also accepts subtype relations between variables (`T <: U`).

## Propagation

For a relation `T <: U`, lower bounds on `T` flow to `U`; upper bounds on `U` flow back to `T`. Propagation repeats until no new distinct bounds are added. Deduplication makes cycles converge.

## Solving

All lower evidence for a variable is merged using the existing structural generic evidence merger. The resulting candidate must be assignable to every upper bound. A variable with only upper bounds is intentionally omitted from the substitution map because an upper bound does not uniquely determine its type.

The solver operates on detached copies and does not mutate the collected evidence during solving. It does not execute code or change runtime values.

## Regression coverage

Tests cover lower/upper success, conflicting lower evidence, violations of one of multiple upper bounds, lower and upper propagation across subtype relations, unresolved upper-only variables, invalid names, and detached solution results.

## Verification

Implementation and tests are committed to `main`. Exact-HEAD formatting, semantic package tests, full test suite, race detector, vet, and CI remain pending.
