# P7-80 — Table.SelectColumns missing-field semantics

## Scope

Implement the optional third argument of `Table.SelectColumns(table, columns, optional missingField)` without materializing the source table.

## Behavior

- `MissingField.Error` (default): fail during operator construction if any requested column is absent.
- `MissingField.Ignore`: omit absent requested names while preserving the order of names that exist.
- `MissingField.UseNull`: add absent requested names to the output schema as `any` columns and synthesize null for each row.
- Duplicate and empty requested names are rejected.
- Existing columns retain their complete schema metadata.
- Row iteration remains lazy and repeatable; the plan records a SelectColumns node and its source.

## Validation added

M-source tests cover requested ordering, Ignore, UseNull, default Error, invalid modes, duplicate names, repeatable traversal, null synthesis, and plan metadata.

## Compatibility boundary

This batch implements the MissingField behavior and lazy row projection. It does not claim complete Power Query conformance for all table type/nullability propagation rules.
