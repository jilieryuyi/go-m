# P7-78 — Lazy Table.ReorderColumns

## Scope

Implement the M intrinsic `Table.ReorderColumns` as a schema-first, repeatable lazy table transformation.

## Implemented behavior

- Reorder requested columns into the exact requested order.
- Preserve the relative order of all source columns omitted from the requested list, appending them after requested columns.
- Support `MissingField.Error`, `MissingField.Ignore`, and `MissingField.UseNull`.
- Reject malformed column lists, duplicate names, invalid missing-field policies, and missing columns under the Error policy.
- Preserve column type metadata for existing columns.
- Keep row traversal lazy and repeatable; use an explicit plan node.
- Under UseNull, add absent requested columns with null values and an `any` schema.

## Acceptance

- [x] M-source integration coverage for ordering and omitted-column stability.
- [x] MissingField policy coverage.
- [x] Lazy repeatable traversal and plan visibility coverage.
- [x] Invalid-input regression coverage.
- [ ] Exact-HEAD Go tests, vet, race, Unicode verification and fuzz campaign.
- [ ] Confirm GitHub Actions completion for the final commit.

Validation is pending until the exact commit's CI completes.
