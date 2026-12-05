# P7-797 — Variance-aware nested generic unification

## Problem

The general generic unifier recursively processed function parameter domains in the same direction as record/list fields. That allowed a generic variable appearing in a nested callback parameter to be bound from a contravariant position, even though the callback-specific inference path intentionally collects evidence only from callback results.

## Change

Function-type unification now validates arity, optionality, and return presence, but does not collect generic evidence from callback parameter domains. It recursively unifies the return position through the covariant evidence unifier. This applies even when the callback is nested inside a record or list argument type.

## Regression coverage

- A generic variable appearing only in a nested callback parameter remains unresolved.
- A generic variable in a nested callback return is inferred from the actual callback result.

## Verification

Source and regression tests are committed to main. Exact-HEAD formatting, semantic package tests, full test suite, race detector, vet, and CI have not yet been verified.
