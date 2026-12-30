# P7-787 — Generic alias resolution and cycle safety

## Motivation

Generic constraints can refer to other type variables. A binding such as `T -> U` must become concrete when a later constraint binds `U -> number`. A one-level substitution leaves `T` unresolved and weakens downstream inference.

Alias chains also affect occurs checks. If `U -> list<T>`, binding `T -> U` is recursive even though the recursive variable is hidden behind an existing alias.

## Implementation

- Resolve generic aliases transitively during type substitution.
- Track active aliases so malformed cyclic maps terminate conservatively as `unknown`.
- Follow existing aliases during occurs checks without erasing unresolved variable identity.
- Preserve atomic unification: a rejected indirect recursive binding does not modify prior substitutions.

## Regression coverage

- Resolve `T -> U -> number` inside a list type.
- Reject `T -> U` when `U -> list<T>`.
- Ensure cyclic alias maps terminate and produce `unknown`.

## Verification

Implementation, regression tests, and this note are committed to `main`. GitHub Actions has recently failed before allocating a runner and exposing steps/logs. No passing test result is claimed until an actual test job runs.
