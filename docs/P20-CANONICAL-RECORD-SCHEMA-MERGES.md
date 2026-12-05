# P20 — Canonical record schema merges

## Problem

The semantic parameter-intersection path now emits record fields in a stable
order, but the common-supertype path (`MergeTypes`) still preserved the input
record traversal order. Equivalent schema merges could therefore differ when
source columns arrived in a different order.

## Implementation

- Sort merged record fields by field name in `MergeTypes`.
- Apply the rule recursively through nested records and table row schemas.
- Preserve existing field-type merging, optionality, and open-record behavior.
- Add regression tests for operand reversal and nested/table row ordering.

## Compatibility boundary

This is a representation normalization only. It does not claim that all M
record semantics are order-insensitive in every runtime operation; the rule is
limited to normalized semantic type descriptions and schema reconciliation.

## Validation

Implementation and regression tests are committed. CI must execute the exact
head commit before this change can be considered fully verified.
