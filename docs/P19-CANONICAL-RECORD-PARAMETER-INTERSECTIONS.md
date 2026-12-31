# P19 — Canonical ordering for structural parameter intersections

## Problem

Record field order is not semantically significant, but structural parameter
intersection previously retained the order in which fields happened to be
visited. Reversing the two input record types could therefore produce
structurally equivalent intersections with different serialized forms.

That instability can leak into type fingerprints, cache keys, diagnostics,
and tests that compare normalized semantic types.

## Change

`narrowerRecordParameterType` now sorts the resulting field list by field
name after computing the intersection. The rule applies recursively because
nested record intersections use the same helper.

The change does not alter field presence, optionality, openness, or field
type semantics. It only canonicalizes representation order.

## Regression coverage

- Verify that nested structural record intersections are identical when
  operands are reversed.
- Verify deterministic alphabetical ordering at both outer and nested record
  levels.
- Verify that function-type merging inherits the same canonical parameter
  representation.

## Validation

The implementation and regression tests are committed to `main`. CI is
triggered by the test commit; acceptance is pending the exact-HEAD workflow
result.
