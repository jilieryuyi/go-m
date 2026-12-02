# P7-77 — Lazy Table.SplitColumn feature chain

## Scope

Complete the table-column splitting path after the delimiter splitter and table/list conversion work. The operation is exposed as the M intrinsic `Table.SplitColumn` and remains lazy: construction validates schema and options without consuming source rows; each traversal invokes the supplied splitter for each source row.

## Implemented behavior

- Replace the source column in-place with the requested output columns.
- Accept a splitter function, including `Splitter.SplitByDelimiter`, `Splitter.SplitTextByDelimiter`, and custom M functions.
- Generate default output names when names are omitted.
- Apply `ExtraValues.List`, `ExtraValues.Error`, and `ExtraValues.Ignore` to excess split values.
- Pad missing split values with the optional default (null when omitted).
- Preserve other column metadata and source row order.
- Reject missing source columns, invalid splitter values, duplicate/conflicting output names, invalid policies, and non-list splitter results.
- Keep row transformation lazy and repeatable, with row-contextual errors and an explicit plan node.

## Acceptance and validation

- [x] Add M-source integration coverage for delimiter splitting, quoted CSV fields, default padding and excess-value policies.
- [x] Add repeatable traversal and plan visibility coverage.
- [x] Add invalid-input regression coverage.
- [ ] Run exact-HEAD `go test ./...`, `go vet ./...`, `go test -race ./...`, Unicode verification and configured fuzzing.
- [ ] Confirm GitHub Actions completion for the final commit.

Validation status is deliberately pending until the workflow for the exact commit completes.
