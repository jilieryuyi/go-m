# Table Runtime Continuation — 2026-12-03

## Baseline

This continuation starts from main at `9202421c515324d0a53c69f6fa96cc71b97824d9`.
The most recent implementation batch is P7-142, which routes eager
`Table.ExpandTableColumn` through the lazy implementation and materializes with
the caller's evaluation context. This removes duplicated semantics and aligns
null/empty nested-table handling, output order, and structural nested-row schema
propagation.

The repository's established constraints remain in force:

- Work directly on `main`; do not create a feature branch.
- Pure Go and Go standard library only.
- Keep the M runtime independent from connectors and external language runtimes.
- Every behavior change must include source-level regression tests.
- Do not claim compatibility beyond tested behavior.
- Report exact-HEAD validation honestly; a queued or unavailable CI runner is not a pass.

## P7-143 — Expand operator semantic parity

### Objective

Extend the P7-142 single-implementation principle to the remaining table expansion
surface, then audit the contracts shared by eager and lazy APIs.

### Work items

1. Inspect `Table.ExpandRecordColumn`, `Table.ExpandListColumn`, and any eager
   convenience methods that overlap their standard-library implementations.
2. Where both eager and lazy entry points exist, make the eager method a thin adapter
   over the lazy operator plus materialization. Do not maintain two independent
   algorithms.
3. Verify output column position and row order, including zero-to-many expansion.
4. Verify null, empty, missing-field, and wrong-kind behavior against the declared M
   operation contract. Do not infer behavior from the current implementation.
5. Preserve structural field types, optionality, and nullability when the outer table
   has zero rows; schema must not depend on observing a data row.
6. Ensure source iterator closure, close-error propagation, cancellation, row/byte
   budgets, and retry behavior remain consistent through materialization.
7. Keep the source table immutable and make repeated traversals deterministic.

### Required regression matrix

- Populated nested records/tables/lists.
- Null nested values.
- Empty nested tables and empty lists.
- Empty outer table with a declared nested structural type.
- Missing selected fields and invalid nested value kinds.
- Output-name count mismatch, empty names, duplicate names, and collisions.
- Multi-row nested values and stable outer/inner ordering.
- Early source failure, source close failure, cancellation, row budget, byte budget.
- Repeated invocation and source immutability.
- Eager result compared against materializing the lazy result, including schema metadata.

### Acceptance

- Tests exercise the public runtime API and parser-to-runtime standard-library path.
- Schema assertions compare field order, semantic type, TypeName compatibility metadata,
  Optional, and nullability—not only row values.
- Eager and lazy implementations have one semantic source of truth.
- Run gofmt, `go test ./...`, `go test -race ./...`, and `go vet ./...` when a Go
  execution environment is available.
- Run the repository CI on the exact main HEAD. Record failures and runner availability;
  never mark validation passed without the exact commit result.

## P7-144 — Table schema propagation audit

After P7-143, audit type/optionality propagation through TransformColumns,
TransformRows, ExpandRecordColumn, ExpandTableColumn, ExpandListColumn, Combine,
Group, Join, Pivot, Unpivot, Transpose, and row insertion/replacement.

Build a table-driven contract suite that distinguishes:

- semantic M type from legacy descriptive TypeName;
- required fields from optional fields;
- nullable values from absent fields;
- schema-only planning from row traversal;
- statically declared output schema from data-dependent inference.

Do not widen the public API until the audit identifies a concrete missing contract.

## P7-145 — Differential table fixtures

Create a fixture format for M source, expected value/error, declared schema, row order,
resource limits, reference provenance, and known compatibility boundary. Mark each
fixture as either specification-derived, independently reference-verified, or
implementation-regression-only. Do not describe the latter as Microsoft compatibility.

## P7-143 — Eager adapters for record/list expansion (implemented)

- Added public `Table.ExpandRecordColumn` and `Table.ExpandListColumn` convenience methods.
- Both are thin adapters over the existing lazy standard-library operators and materialize using the caller's EvaluationContext; there is no duplicate eager transformation algorithm.
- Added eager/lazy parity tests covering row values, null record/list values, empty lists, structural field types, Optional metadata, and an empty outer table with a nullable record schema.
- Together with P7-142, the three expansion operators now follow one eager/lazy adapter pattern.
- Implementation commit: `40d52a0948da4d4c268d79f4ff2ee5e09e776b0b`.
- Regression tests: `2244cecdab7ac8cad47faa17dbbb0ad102eecc66` and follow-up type-name assertion correction `67e111a38d2d49c0b5255f89bf7c85ee084b9c95`.

## Current status

P7-142 and P7-143 are implemented on main. P7-144 and P7-145 remain planned. The
latest code-test commit's GitHub Actions run was queued when last checked; no exact-HEAD
go test, race, vet, or CI pass is asserted. Earlier project records place the
capability-weighted overall estimate near 38% (33–43%, low confidence); these bounded
API adapters do not justify increasing that estimate.



## P7-143 lifecycle follow-up — nested expansion close errors

- Audited the nested iterator error path in `Table.ExpandTableColumn`.
- Fixed error composition so a nested source read failure and its iterator-close failure are both wrapped with `%w` and joined with `errors.Join`; callers can now inspect either cause with `errors.Is`.
- Added a regression test that forces both failures and asserts the nested iterator is closed exactly once.
- This is a resource-lifecycle correctness fix, not an additional M compatibility claim.
- Implementation commit: `4979bd393b40048bbfb122bdd025b619716fe8ba`.
- Regression test commits: `ecabb7a0e0fcae23cfb1b042a61a291fceab4bf9` and `05ebb3c67ea2b3e79f5e44d4a54426765de8f257`.

## Next execution

Continue P7-144 with the schema-propagation audit. Start from the public operator paths and compare declared structural types, legacy TypeName metadata, Optional, and nullability for empty and populated inputs. Add only evidence-backed corrections and regression fixtures. Exact-HEAD Go tests, race, vet, and CI must be checked before recording validation as passed.
