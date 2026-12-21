# Table Runtime Continuation — 2026-12-02

## Baseline

This continuation starts from the main-branch snapshot whose latest observed commit is
`8b0269b2739a5c1c9ca79be8d524a8b285a77b6e`. The standard-library inventory is at
version 68. The immediately preceding slice added `Table.Pivot`, `Table.Contains`,
`Table.ContainsAny`, and `Table.ContainsAll`.

This document is an implementation and acceptance plan. Items below are not considered
implemented merely because they are listed here. Each item must land with source-level
tests and exact-HEAD validation.

## P7-115 — Equation criteria and comparer semantics

### Scope

Complete the optional `equationCriteria` behavior for table membership and matching-row
operations, starting with:

- `Table.Contains`
- `Table.ContainsAny`
- `Table.ContainsAll`
- `Table.RemoveMatchingRows`
- `Table.ReplaceMatchingRows`

Support the specification-defined forms that can be represented by this runtime:
- omitted criteria: compare the fields supplied by the lookup record;
- text column name: compare one named column;
- list of column names: compare a composite key in the supplied order;
- function criteria: derive a key from a row/lookup record, with errors propagated
  through the active evaluation context;
- comparer functions where the relevant M signature permits them.

Do not conflate a key-selector function with a binary comparer. Validate arity and return
shape explicitly. Preserve M equality semantics for nested values; do not use Go interface
comparability as a substitute.

### Acceptance

- Parser-to-runtime tests for every supported criteria shape.
- Positive and negative tests for partial records, composite keys, nulls, nested records,
  lists, and numeric values represented by equivalent exact rationals.
- Tests for missing columns, duplicate criteria, invalid function results, and callback
  errors.
- Empty-list truth table remains: ContainsAny = false and ContainsAll = true.
- Input tables remain unchanged.
- Cancellation, deadline, row-budget, byte-budget, and iterator-close failures must remain
  observable and must not be silently converted to a non-match.
- Update `StandardLibraryVersion` only when the public intrinsic behavior changes.

## P7-116 — Pivot conformance and resource safety

### Scope

Harden `Table.Pivot` before adding more pivot variants:

- Verify the exact behavior for explicit pivot values, duplicate attribute values, null
  attributes, null values, keyless tables, and empty inputs.
- Define and test deterministic output-column ordering from the supplied pivot-value list.
- Preserve key-column schema metadata and make pivot-column type behavior explicit.
- Ensure aggregation functions receive the expected list of values in source encounter
  order.
- Validate aggregation output and duplicate pivot values before exposing a result.
- Charge materialized rows and retained bytes through the active `EvaluationContext`.

### Acceptance

- A specification-derived behavior matrix, not only happy-path examples.
- Tests for duplicate pivot headers, unknown attributes, duplicate values, nulls, empty
  tables, aggregation errors, and budget exhaustion.
- Verify that failed materialization does not return a partially valid table.
- Verify source immutability and deterministic output across repeated runs.

## P7-117 — Table operator lifecycle matrix

Build a reusable test matrix for all iterator-backed operators, including:

- normal exhaustion;
- explicit early Close;
- repeated Close;
- Next after Close;
- upstream read error;
- downstream callback error;
- cancellation and deadline;
- row and byte budget exhaustion;
- transient failure followed by retry;
- source Close error combined with the primary error.

Apply the matrix to the current operator families: Filter, Project, AddColumn,
TransformColumns, Window/Range, AlternateRows, Distinct, Join, local Group, lazy
Table.Column, FromRecords, Combine, Unpivot, and SplitAt-derived windows.

The test suite must assert exactly-once upstream closure, retained-state release, stable
row ordering, and retry behavior. A test for one operator must not be treated as evidence
for every composed pipeline.

## P7-118 — Table schema and type enforcement

Audit schema behavior consistently across construction and transformation:

- required versus optional fields;
- nullability and declared M types;
- type propagation through projection, rename, expand, combine, group, join, pivot,
  unpivot, transpose, and row insertion/replacement;
- unknown and missing fields;
- schema-only operations that must not open row iterators.

Add a table-driven schema conformance suite. Keep descriptive legacy `TypeName` behavior
separate from semantic type enforcement.

## P7-119 — Differential M compatibility fixtures

Establish a fixture format that records:

- M source expression;
- expected value or structured error;
- expected table schema and row order;
- relevant evaluation/resource limits;
- specification citation or independently recorded reference result;
- known implementation boundary.

Prioritize the Table functions implemented so far. Fixtures must distinguish a verified
compatibility result from an implementation-specific expectation. Do not label a fixture
as Microsoft-compatible without a trustworthy reference result.

## Delivery rules for this continuation

1. Work directly on `main`; do not create a feature branch unless explicitly requested.
2. Implement coherent batches, but keep each commit reviewable.
3. Add tests with the implementation; do not defer tests to a later batch.
4. Run gofmt, `go test ./...`, `go vet ./...`, race tests, and the configured fuzz
   campaign when a Go execution environment is available.
5. Report exact commit and exact validation status. Distinguish passed, pending, failed,
   and not run; never infer a green CI result from a queued or inaccessible workflow.
6. Do not raise the overall compatibility estimate solely because the intrinsic count grew.
7. Keep the pure-Go / standard-library-only constraint and the separation between the M
   runtime and external data connectors.

## Immediate next implementation batch

Start with P7-115. First inspect the existing membership and matching-row helpers and
their tests; share one criteria-normalization/equality path only where the M semantics
actually match. Avoid a broad refactor that changes established behavior of the current
text/list criteria forms.
