# P26 — Deeply nested generic constraint evidence

## Scope

Generic constraint collection traverses structural types recursively. This change adds regression coverage for a generic variable nested through a record field, table row, another record field, and a list item.

## Coverage

- A concrete `number` type is collected for `T` through `record -> table row -> record -> list item`.
- The resulting substitution is `T = number`.
- Structural provenance is preserved as `argument.field.Payload.row.field.Items.item`.
- Conflicting `number` and `text` evidence at the same nested location produces a `GenericConstraintError` with mismatch path `Payload.row.Items.item` and retains both original evidence paths.

## Implementation note

The collector and solver already implement the recursive traversal and nested mismatch-path construction. The gap was regression coverage across the combined container/record path. This milestone deliberately adds tests without duplicating or rewriting the established traversal implementation.

## Validation

The tests are committed but have not been executed on this HEAD. GitHub Actions jobs in this repository currently fail before runner allocation (`runner_id = 0`, no steps), so execution remains unverified.
