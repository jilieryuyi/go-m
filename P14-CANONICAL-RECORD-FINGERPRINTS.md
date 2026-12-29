# P14 — Canonical record type fingerprints

## Problem

Record field declaration order is not semantically significant for structural
type compatibility, but the type fingerprint encoder previously serialized
fields in source-slice order. As a result, equivalent record types could
produce different fingerprints and miss generic inference cache entries.

## Change

The fingerprint encoder now builds a temporary index list and serializes
record fields in ascending field-name order. The original Type value is not
mutated. Function parameter names remain excluded from fingerprints as before.

## Regression coverage

- Equivalent record types with reordered declarations encode identically.
- Generic constraint sets containing those record bounds have identical
  fingerprints.
- The generic inference cache reuses the entry for reordered equivalent
  record evidence.

The test fixtures preserve identical optionality, openness, field names, and
field types so the tests isolate declaration-order canonicalization.

## Validation

The code and regression tests are committed. They have not yet been confirmed
by a successful Go test run; recent Actions runs failed before runner execution.
