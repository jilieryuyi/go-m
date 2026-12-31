# P7-784 — Callback-aware generic inference

## Problem

Generic invocation inference previously unified callback parameter types in the same direction as ordinary input arguments. That is too restrictive for callbacks: callback parameter domains are contravariant, and callback-local annotations must not overwrite type variables already inferred from data arguments.

## Change

- Add callback-specific generic unification.
- Infer generic variables from callback return types while leaving parameter-domain compatibility to the existing variance-aware callback validator.
- Preserve per-invocation substitution isolation and atomic rollback on failed return unification.
- Add regressions proving data-derived type variables remain unchanged, callback return variables are inferred, and optional callback parameters obey substitutability.

## Verification

Regression tests are committed. CI and local test execution must be checked separately; this change is not described as locally verified.
