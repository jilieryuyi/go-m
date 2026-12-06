# P7-81 — Table.TransformColumns missing-field semantics

## Scope

Adds the optional fourth M argument `missingField` to the existing lazy `Table.TransformColumns` intrinsic. The third argument remains the optional default transformation.

## Behavior

- `MissingField.Error` (default): reject a transformation whose source column is absent.
- `MissingField.Ignore`: omit absent-column operations; existing columns and transformations are unchanged.
- `MissingField.UseNull`: append an optional `any` column for each absent operation and run that operation against a synthesized null value for every row.
- A third element in a transformation tuple must be an M type value. The declared type is retained in the output schema.
- Duplicate operation names and invalid functions/modes are rejected before opening the source iterator.
- Row execution remains lazy and repeatable. Errors identify the column and are wrapped with row position by the shared transform iterator.
- The resulting table plan reports the operator and missing-field mode.

## Validation

Parser-to-runtime tests cover all missing-field modes, default transformations, explicit output types, invalid inputs, repeat traversal, and plan metadata. CI must validate the exact commit; no local Go test execution is claimed.
