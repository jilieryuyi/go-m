# P7-79 — Lazy table column operations

## Scope

Add three core M table transformations as composable, repeatable lazy operators.

## Implemented

### Table.RenameColumns
- Accepts pairs of old and new names.
- Preserves column order and existing column type metadata.
- Supports MissingField.Error and MissingField.Ignore behavior for absent source names.
- Rejects malformed pairs, duplicate source mappings, duplicate targets, and collisions with retained columns.

### Table.RemoveColumns
- Accepts a single column name or a list of names.
- Preserves the order and metadata of retained columns.
- Supports MissingField.Error, Ignore, and UseNull policy values (missing names do not affect the output under non-Error policies).
- Rejects duplicate and empty names.

### Table.DuplicateColumn
- Uses the M argument order: table, source column name, new column name.
- Appends the duplicate at the end, retaining the source column's type metadata.
- Rejects absent source columns and output-name collisions.

All three operations construct schema-first lazy tables, create fresh iterators for each traversal, retain plan metadata, and wrap row transformation errors with operator context.

## Tests

- [x] M-source standard-library integration coverage.
- [x] Column ordering and row-value assertions.
- [x] Missing-field Ignore coverage.
- [x] Duplicate/missing/collision input validation.
- [x] Lazy repeat traversal and plan operation assertions.
- [ ] Exact-HEAD Go test, vet, race, Unicode and fuzz validation.

Validation remains pending until the exact pushed commit has a completed CI run.
