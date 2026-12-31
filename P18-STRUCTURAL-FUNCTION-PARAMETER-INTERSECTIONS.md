# P18 — Structural intersections in merged function types

## Problem

The common-type operation for function values must combine parameter domains
contravariantly. The previous helper accepted only directly assignable pairs.
That discarded useful representable intersections for structurally related
Record and container types, even though the inference engine already had a
recursive intersection implementation.

## Change

`intersectParameterDomains` now delegates to
`narrowerFunctionParameterType`. This keeps function-type merging aligned
with the inference engine for:
- nested Record field constraints and optionality;
- Table and List payload intersections;
- nullable and top-domain intersections;
- empty intersections represented by `never`;
- callable-valued parameter domains.

The common function contract still marks a parameter optional only when both
input function contracts permit omission.

## Regression coverage

Added tests for direct Record intersections, nested Table/Record intersections,
disjoint closed Record domains, optional parameter contracts, and the
`Nullable<T> ∩ Any` identity in both operand orders.

## Validation

Changes and tests are committed to `main`. GitHub Actions currently reports
runner allocation failures (`runner_id=0`, no executed steps); no test pass is
claimed.
