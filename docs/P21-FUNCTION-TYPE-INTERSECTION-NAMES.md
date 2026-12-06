# P21 — Function type intersection ignores formal parameter names

## Finding

`IsAssignable` and the type fingerprint encoder already follow the M function-type rule that formal parameter names do not participate in function-type conformance. The callable-value intersection helper was inconsistent: it rejected two otherwise compatible function contracts whenever corresponding parameter names differed.

## Change

- Remove formal-name equality as a precondition for function parameter-domain intersection.
- Preserve a parameter name only when both contracts use the same name; otherwise emit an unnamed structural parameter slot.
- Keep parameter order, optionality, argument-domain joining, and covariant return intersection unchanged.

## Regression coverage

- Different formal names with the same parameter and return types intersect successfully.
- The resulting intersection remains assignable to both source function contracts.
- Matching formal names remain available in the resulting type.

## Validation

Implementation and tests are committed. Exact-HEAD CI must run successfully before acceptance; recent Actions failures occurred before runner allocation.
