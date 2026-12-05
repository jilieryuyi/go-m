# P7-786 — Recursive generic binding prevention

## Problem

Unification must not bind a generic variable to a type tree that contains that same variable. For example, accepting `T = list<T>` creates an infinite recursive type. Recursive substitutions can make later substitution, formatting, compatibility checks, and diagnostics non-terminating or unsafe.

## Change

- Add a recursive type-tree occurs check before creating a new generic binding.
- Traverse nullable/list item types, table rows, record fields, function parameters, and function returns.
- Keep unification atomic so rejected recursive bindings do not alter the caller's existing substitution map.

## Regression coverage

- Reject direct `T = list<T>`.
- Reject nested `T = record{Items: list<T>}`.
- Verify the occurs check descends through table rows and function return types.
- Verify failed attempts do not leak partial bindings.

## Verification

The code and tests are committed to main. CI status is reported separately; no local test pass is claimed.
