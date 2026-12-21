# Table Runtime Continuation — 2026-12-03

## Baseline

Continue from the current `main` branch. The project remains pure Go with no external
runtime or parser dependencies. Every semantic or lifecycle correction requires
regression coverage; compatibility claims remain limited to tested behavior.

## P7-144 — Table schema propagation audit

The expansion operators now share eager/lazy semantics through lazy operators plus
materialization adapters. The schema audit must compare semantic M types, legacy
TypeName metadata, Optional, nullability, and field ordering for both populated and
zero-row inputs. Continue with TransformColumns/Rows, Combine, Group, Join, Pivot,
Unpivot, Transpose, and row insertion/replacement. Do not widen APIs without a
demonstrated missing contract.

## P7-145 — Differential table fixtures

Add a reusable fixture format for M source, expected values/errors, declared schema,
row order, resource limits, and provenance. Distinguish specification-derived,
independently reference-verified, and implementation-regression-only fixtures.

## P7-143 lifecycle follow-up — close error composition (implemented)

- `expandTableColumnIterator.Close` previously returned both nested and outer close
  failures in a formatted string where only the outer error was wrapped with `%w`.
  This meant callers could not use `errors.Is` to inspect the nested close failure.
- The close path now wraps each error and combines them with `errors.Join`, preserving
  both causes for programmatic inspection.
- The close method also tolerates a nil outer iterator defensively.
- Added a regression test that forces both nested and outer close failures, verifies
  that `errors.Is` finds both, and verifies that repeated Close calls do not close
  either iterator more than once.
- Existing nested read-plus-close failure coverage remains in place.
- Implementation commit: `50e39e97f54a580d947a8bf0b8eec48c3947596f`.
- Regression test commit: `f1db9d2cb6a2ceb06c9fe2e82f222db9bc431224`.

## Validation

The source and regression test changes are committed to `main`. Exact-HEAD Go tests,
race tests, vet, and GitHub Actions must be checked before marking this batch as
validated. A queued, absent, or stale workflow run is not a pass.

## Next execution

Continue P7-144 by building a table-driven schema contract suite. Start with
`Table.TransformColumns` and `Table.TransformRows`, then trace schema metadata
through relational operators. Prefer shared assertion helpers that compare field
order, semantic type, TypeName, Optional, and nullability. Keep each correction
small enough to tie directly to a regression fixture.


## P7-144 — Zero-row TransformColumns schema contract

- Added `runtime/table_transform_columns_zero_row_schema_test.go` to verify that a lazy `Table.TransformColumns` result preserves schema even when its source contains no rows.
- The contract checks output column order, explicit transformed type, untouched semantic types, legacy `TypeName` synchronization, Optional metadata, and schema stability after materialization.
- This test closes a gap where row-based assertions alone cannot detect schema loss on empty tables.
- Commit: `38b7f4fa958a2f03e05ff4bf8c48d8ed6bb5a87c`.
- Validation is pending. No local Go test execution is available in this session; exact-commit CI must determine whether the fixture matches current runtime behavior before the contract is treated as accepted.
- Next: extend the same contract matrix to TransformColumnNames, SelectColumns, RenameColumns, ExpandTableColumn, and the relational operators listed in P7-144. A repository search did not find a `Table.TransformRows` implementation, so it must not be described as implemented until an API and tests are added.

- Follow-up schema coverage: `runtime/table_relational_zero_row_schema_test.go` adds zero-row metadata checks for SelectColumns, RenameColumns, and RemoveColumns, including field order, semantic type, legacy TypeName, Optional, and post-materialization stability. Commit: `e430ffba04563ed580663f4de89ad3b33bccbf53`.
- CI for the first schema fixture commit (`38b7f4f`) completed with failure, but GitHub returned no job steps and the job-log download returned 404. The failure is therefore classified as undiagnosed infrastructure/workflow failure, not a confirmed test failure. The follow-up commit will receive its own exact-HEAD run.

## P7-145 — ExpandTableColumn optional-field contract

- Added `runtime/table_expand_table_column_optional_fields_test.go`.
- Verifies that a nested row field declared Optional may be absent at runtime and expands to null.
- Verifies that a missing required nested field is rejected during lazy result consumption rather than silently becoming null.
- Commit: `4aa83afc50447f9ad8f19fbdd713af156ec67fb6`.
- Validation: pending exact-commit GitHub Actions. These are committed regression tests, not yet reported as passing.

- Follow-up assertion added: the expanded optional output column must retain its declared `number` type and `Optional=true` metadata (commit `e71bb5024b1fbd5466b5afb28d18b478c6ca6189`).
- CI for commit `4aa83af` completed as failure in approximately three seconds. The job endpoint returned a failed job but no steps; the log endpoint returned 404. This is not enough evidence to attribute the failure to the new tests. The workflow includes formatting, unit tests, Unicode table verification, a five-minute lexer fuzz campaign, vet, and race tests; the available metadata does not identify which step failed.
- Local execution is unavailable through the connected GitHub interface. Do not mark these tests as passing until a runner with logs or a local Go toolchain validates them.

## P7-146 — Fix per-column Optional inference in Table.FromColumns

- Found a runtime metadata defect in `tableFromColumns`: when an explicit column-name schema was supplied and any source column was shorter than the maximum row count, the implementation marked every output column Optional.
- Changed inference to mark only the source columns that are actually padded with synthesized null values.
- Added M-expression regression coverage for a padded second column, a padded first column, and equal-length columns.
- Commits: `11b0d5875eff3651f048cd02a87f2c98a17f7969` (fix), `2eaa5be6f7783d11e10c6e28594d1d0ed248d87b` (tests).
- Validation: no push workflow run or commit status was returned for the exact test commit at the time of inspection. Tests are committed but not yet confirmed passing. Previous Actions attempts on the ExpandTableColumn test commit failed without usable step logs; those failures remain undiagnosed.
- Next: audit the same Optional/null synthesis contract across Table.FromRows, Table.FromRecords, joins, and expansion; then run the complete `go test ./...`, `go vet ./...`, and race suite in a runner with accessible logs.

## P7-147 — Preserve explicit Table.FromRecords schema optionality

- Fixed `TableFromRecordsValueWithSchema`: `MissingField.UseNull` previously rewrote every explicitly declared column to `Optional=true`.
- Explicit schema metadata is now preserved. Missing values are still materialized as M `null` according to `MissingField.UseNull`; field optionality remains the contract declared by the caller.
- The name-list convenience API continues to mark columns optional for `MissingField.UseNull`, because that API has no richer declared field contract.
- Added a regression test covering both required and optional explicit fields and confirming that missing values are emitted as null without mutating schema metadata.
- Commits: `d66fc7e98871ab1c3128e616c6b284f5af136dae` (fix), `8499bfa29efb12d20e4d776d8b7ee203a5a80c59` (test).
- Validation: source and tests are committed; CI status is not yet confirmed. Earlier Go workflow runs failed without exposed job steps/logs, so no pass claim is made.

## P7-148 — Infer FromColumns optionality per column without an explicit schema

- Follow-up audit found the inferred-schema branch still marked every column Optional, even when all source columns had equal lengths. The earlier P7-146 correction covered explicit name-list schemas only.
- Updated inferred columns so only a source list shorter than the maximum row count is marked Optional; equal-length and empty columns remain required.
- Added expression-level regression cases for equal-length columns, one padded column, and two empty columns.
- Commits: `17af439a1cc4bd5135689445affb0837115312a8` (fix), `ac0358cc0bf3b37378bf7c85fab74a464ded849d` (tests).
- Validation: committed; GitHub Actions status has not yet been confirmed. The most recent prior workflow runs failed within seconds with no runner assignment or exposed job steps/logs, suggesting an infrastructure/startup failure but not proving its cause.

## P7-149 — Separate Optional field absence from Nullable values

- Corrected the table schema conformance boundary: an explicitly present `null` must conform to the declared semantic type even when the record field is Optional. Optional only permits the field to be absent; Nullable permits an explicit null value.
- `NewTable` continues to normalize an omitted Optional field to the runtime's null representation, but no longer bypasses type validation for a present null.
- Updated `Table.FromColumns` padding: when a typed output column is Optional, a short source column now omits that field in the constructed row instead of explicitly supplying null. The table boundary then performs the normal Optional-field normalization. Non-Optional columns still receive the synthesized null and must have a nullable-compatible type.
- Added conformance tests for present-null rejection on Optional non-nullable fields, absent Optional field acceptance, and explicit null acceptance on required Nullable fields. Existing typed FromColumns coverage exercises optional padding.
- Commits: `bfc45f8811b85d52285edbf1284d827ad13bcacd` (schema validation), `97c4601038c600572ce2d097dfc7b87f0de2e844` (FromColumns omission), `f179dac07de1a40e991dedc8e26897c696e70273` (tests).
- Validation: changes committed; no successful Go test run has been observed in the connected GitHub Actions environment. Prior workflow jobs failed without exposing step logs, so the behavior remains unverified by CI.

## P7-150 — Carry Optional semantics through record construction and expansion

- Updated the lazy `Table.FromRecords` row adapter for `MissingField.UseNull`: missing Optional fields remain absent until the table schema boundary normalizes them; missing Required fields still receive an explicit null and therefore must satisfy their declared type. This preserves the distinction between absence and an explicit nullable value.
- Updated `Table.ExpandRecordColumn` to preserve absent Optional nested fields instead of emitting an explicit null into a non-nullable output column. Since the current table row representation normalizes absent Optional fields to null, expansion uses the declared nested field type to distinguish Optional non-nullable normalized absence from a genuinely Nullable field.
- Added coverage by applying an explicit structural non-nullable type to an Optional field in the existing `MissingField.UseNull` test.
- Commits: `671b0825bca84fd8deb58de84672c0a30941a935` (FromRecords initial handling), `05b050fdea65956715d0d7f52004a59afda537b8` (record expansion), `74b9c9f600ffe26fd30872ed963036441c03f7a0` (Required UseNull correction), `ed6172a89ddea03c2238220f94b952d6d20289e4` (expansion normalization handling), `d5b857347ca0b7a165ec90834c8cabc42a29605f` (typed regression coverage).
- Validation: committed; no successful test run has been confirmed. CI runner diagnostics have repeatedly been unavailable.

## P7-151 — Correct Required/Nullable metadata on outer-join output

- Fixed `nullableJoinColumns`: columns on the synthesized side of an outer/anti join are materialized in every output record. Their output contract is therefore Required + Nullable, even if the corresponding input column was Optional.
- The helper now clears `Optional` while wrapping structural types as Nullable (and while preserving legacy TypeName-only metadata). It works on a cloned schema, so source table metadata is unchanged.
- Extended `TestJoinOuterSchemaMarksNullableTypesAndTypeNames` with an Optional right-side input column. The test asserts the left-outer output is nullable but no longer Optional, and that the source schema remains Optional.
- Commits: `93c9b42f00152242a8e6690a08dba826c112fd9e` (implementation), `04e0e3237d750102ee17e2f17937b36e37b88967` (regression test).
- Validation: committed; CI result has not yet been checked for this test commit. No local Go test execution is available in this workflow.

## P7-152 — Correct flat LeftAnti / RightAnti projection

- Audited the flat `Table.Join` stream implementation against anti-join semantics.
- Previously, LeftAnti and RightAnti exposed both input schemas and synthesized null fields for the opposite side. This was incorrect: a left anti join returns only unmatched left rows; a right anti join returns only unmatched right rows.
- `JoinLazy` now selects only the preserved side's schema for anti joins. The iterator emits the unmatched source record directly instead of creating a record padded with nulls.
- Outer-join nullability handling is now limited to LeftOuter, RightOuter, and FullOuter. Anti joins preserve the original side's schema metadata.
- Updated `TestTableJoinFlatOutputAndKinds` to assert exact output columns and verify the unmatched key values for both anti kinds.
- Commits: `d5f77d138d86fe7153565255053c08c0426bed8a` (implementation), `d1425b10513a9b3fecc50bf250562d1eeff9d341` (regression tests).
- Validation: CI status pending; local Go tests are not available in this workflow. NestedJoin anti behavior is intentionally unchanged because it returns the left-side rows with a nested match table, a different operation contract.

## P7-153 — NestedJoin outer-side nullability

- Audited `Table.NestedJoin` output construction for RightOuter, FullOuter, and RightAnti.
- These join kinds synthesize left-side fields with M null for right-only rows. Previously, NestedJoin reused the left input columns unchanged, so its output schema could incorrectly retain a non-nullable type and Optional metadata even though the emitted record contained null.
- The output left-side schema now passes through `nullableJoinColumns` for RightOuter, FullOuter, and RightAnti. This produces Required + Nullable metadata and does not mutate the input schema.
- Added `TestNestedJoinMarksSynthesizedLeftColumnsNullable`, covering all three join kinds, structural and legacy type names, Optional-to-Required transition, and the actual null value in the right-only output row.
- Commits: `129272c5540408d865a013c508e24b13c16ca06f` (implementation), `02ba7371e3240d58469ba426809334e233278989` (regression test).
- Validation: pending CI; no local Go test execution is available in this workflow.


## P7-154 — NestedJoin zero-row schema contract

- Added `runtime/table_nested_join_zero_row_schema_test.go` to cover all six nested join kinds when both inputs contain zero rows.
- The fixture verifies that output schema remains available independently of row materialization, including nested-table row field order, semantic types, legacy `TypeName`, and Optional metadata.
- It also checks the Required + Nullable contract for synthesized left-side columns in RightOuter, FullOuter, and RightAnti results.
- Test commit: `e965036b6d233b84289543e630eda2dbcc57d92e`.
- Validation: the test is committed, but has not been executed in this session. Do not treat it as passing until the exact-HEAD workflow or a local Go toolchain confirms it.
- Next: continue the P7-144 schema matrix with zero-row ExpandTableColumn and table-producing transformations; then reconcile the table schema fixtures with a single reusable assertion helper.

- CI follow-up for `e965036`: GitHub Actions run [47079891707](https://github.com/jilieryuyi/go-m/actions/runs/47079891707) failed before a runner was assigned (`runner_id=0`, empty step list, 2-second job); the job-log artifact endpoint returned 404. This is an infrastructure/startup failure signal, not evidence that the Go test failed or passed. Exact-HEAD validation remains pending.

## P7-145 — ExpandTableColumn validates declared nested fields before iteration

- Fixed a schema-validation hole in `Table.ExpandTableColumn`: when the source column declares a nested `table<record<...>>` schema, every requested expansion field must exist in that declared row type.
- The check happens while constructing the lazy result, so an empty outer table can no longer hide a misspelled/nonexistent nested field.
- Optionality for selected fields continues to come from the declared nested row schema; unknown nested schemas retain runtime validation behavior.
- Added a regression test for an empty outer table with a known nested schema and an undeclared requested field.
- Commits: `a04459e7637988d221c29fd008b6f66c3a69a89e` (fix), `0bc3218265a197b53950b43e9445fef405df15cb` (test).
- Validation: the exact-HEAD Actions run is queued as [47080158729](https://github.com/jilieryuyi/go-m/actions/runs/47080158729). Earlier jobs still failed before runner allocation; no Go test pass is claimed until this run completes with an assigned runner.


## P7-146 — Table.Combine preserves absent fields (2026-12-03)

- Fixed `tableCombineIterator` to omit fields that are absent from an input row instead of eagerly emitting explicit `null` values.
- The shared table-schema validation boundary now performs the canonical normalization of absent Optional fields. This preserves the semantic distinction between an omitted Optional field and a present Nullable field.
- Added a regression test for disjoint input schemas. It asserts that the inferred union columns remain `Optional number` / `Optional text` (not nullable types), that materialization succeeds, and that omitted values are normalized to null in the resulting table rows.
- Commits: `1a3b7de0c7019c3f28cf4a31a8e8db7abfec7318`, `45020f250458117181c170ac5e169e270b8f68a3`, `47f430bf546839fba07ae21ff805574cbd1eb9f4`.
- Validation: exact-HEAD CI is pending; no local Go test execution is available in this session.


## P7-147 — Table.Combine iterator cleanup (2026-12-03)

- Made explicit `tableCombineIterator.Close` idempotent while retaining the first upstream close error for repeated callers.
- On natural source exhaustion, detach the current iterator before invoking its `Close` method. This prevents an outer terminal-error cleanup from closing the same exhausted iterator twice.
- Advance the input index before returning a natural-exhaustion close error, so the combine iterator does not reopen the already exhausted source if an internal caller retries.
- Added tests for repeated explicit Close with error identity preservation and for natural-exhaustion close failures being invoked exactly once.
- Commits: `fbd382485ec028e8a074f974c9f4637b6745ef06`, `2c7b84f920254b88db0c0ce264ff3c858d5dd6ac`, `2ff302af623d7ac1a830d0b336f9072366601d14`.
- Validation: no local Go test execution is available; exact-HEAD CI status will be checked.


## P7-148 — TransformColumns typed MissingField.UseNull contract (2026-12-03)

- Added a typed `MissingField.UseNull` regression in which the generated Optional column declares a non-nullable `number` output type, receives an inserted explicit null as callback input, and produces a valid number.
- Asserted that the resulting schema remains `Optional number`, not `Nullable number`, and that the callback is invoked only when rows are consumed.
- Added the complementary negative case: an identity callback returning the inserted null must fail the declared non-nullable output type during consumption.
- Implementation behavior already satisfied these contracts; this increment locks the boundary down with tests rather than changing runtime semantics.
- Commit: `a7a2de0c1b3f5edf454f0ad70368e8dce2fcac2f`.
- Validation: no local Go test execution is available; exact-HEAD CI will be checked after the status update.


## P7-149 — Semantic type merge: Any absorbs nullable (2026-12-03)

- Fixed a type-join ordering defect in `mergeSemanticTypes`: `any` or `unknown` combined with a nullable concrete type previously produced `any?`.
- Since the top/unknown type already admits null and arbitrary values, the correct conservative result is `any`; nullable lifting now occurs only after this absorbing case.
- Added regression coverage for both operand orders, unknown/nullable combinations, genuine nullability, and recursive nested-record merging including optional fields.
- Commits: `915f7a546a12a7ea22da7939365707c5005fcc92`, `2a643e591e1541be4c8e875d3908e8bfafa2e598`.
- Validation: pending exact-HEAD CI; local Go tests were not run in this session.


### P7-149 follow-up — normalize redundant nullable top types

- Extended the correction to normalize pre-existing `nullable any` and `nullable unknown` inputs before joining them with concrete types. Without this, a nullable wrapper already present on an input could still leak into the merged result.
- Added regression cases for both wrappers joined with a concrete number type.
- Commits: `7c8e019b58463e6e72706e355134195a79ea6273`, `359606beaf5e7ad9c4c8f3ecd0222ba819137d2b`.

## P7-149 — Table.Combine schema contribution from zero-row inputs

- Added a regression fixture with two zero-row inputs surrounding one populated input.
- The fixture verifies first-seen column ordering, type metadata contributed by empty inputs, nullable and Optional metadata, and stable schema after materialization.
- It also verifies that absent optional fields are normalized to null in the materialized row without widening their declared semantic types to nullable.
- Test commit: `25882fa594b2b4d0d2d21c49c3b9af2098e39f2a`.
- Validation remains pending exact-HEAD CI; no test pass is claimed.
- The recent GitHub Actions failures still show `runner_id=0` and no executed steps. The workflow itself runs checkout/setup-go before tests, so these results currently indicate a runner/provisioning failure rather than evidence of a source-level failure. Continue to distinguish infrastructure failures from Go test failures.


## P7-150 — Flat Join zero-row schema conformance

- Added an all-JoinKind regression matrix for zero-row left and right inputs: Inner, LeftOuter, RightOuter, FullOuter, LeftAnti and RightAnti.
- Verifies output column membership and order for each join kind, including anti-join projection behavior.
- Verifies outer-side nullability is represented in structural semantic types and that synthesized fields become Required rather than retaining input Optional metadata.
- Verifies Optional and Nullable remain distinct on sides that are not synthesized, and that already-nullable input columns remain nullable.
- Materialization of a zero-row join must preserve the complete declared schema and must not mutate either input table.
- Test commit: `bd74dd88c03a9563f718fbda1fe5f6df3876d34a`.
- Validation: pending GitHub Actions for the exact commit; no test pass is claimed.



## P7-152 — Anti Join schema projection and ExpandTableColumn metadata matrix

- Corrected `TestTypedOuterJoinWidensNullableSide`: Anti Join results intentionally expose only the retained side, so the previous test's unconditional access to the right-side column index was invalid and could panic before asserting behavior.
- Replaced it with a schema contract matrix that checks exact output column membership/order for all six JoinKind values, then checks nullability only for columns present in that projection.
- Added ExpandTableColumn coverage proving that a required Nullable field, an Optional non-nullable field, and an Optional Nullable field retain independent metadata through expansion and materialization.
- This explicitly guards the distinction between field absence (`Optional`) and explicit null acceptance (`Nullable`).
- Commits: `02a5d6edbc4654eeac53a0fb2c3e1560839a92d7` (Anti Join projection assertions), `546b13c2f461e4a852f2097468acca9927b2088e` (expansion metadata matrix).
- Validation: awaiting exact-HEAD GitHub Actions. No successful test run is claimed.


## P7-153 — ExpandTableColumn transient retry correctness

- Fixed a row-loss bug in lazy expansion: when the nested table iterator returns a context-scoped transient error (cancellation, deadline, or evaluation budget), `expandTableColumnIterator` previously closed that nested iterator unconditionally. A subsequent `Next` therefore advanced to the next outer row and silently skipped the interrupted nested row.
- Transient nested-iterator errors now preserve the active nested iterator for retry; permanent errors still close it and retain both read and close errors.
- The iterator also retains a nested row after a successful read while outer-record or nested-field evaluation is pending, so a transient field-evaluation failure cannot advance past that row.
- Added a lifecycle regression test that cancels the first nested read, retries with a fresh evaluation context, confirms the same nested row is emitted exactly once, and checks the iterator is closed exactly once at exhaustion.
- Commits: `825b7e9f9b374735588f6a63b6365321affb0199` and `9e71a37932140e9a0716d04d9f1d8ee50cd43f7a` (runtime fix); `87b63bf757098a348ccad244cfaa71f55bfbd0e6` (regression test).
- Validation: GitHub Actions pending; no successful test run is claimed.


## P7-154 — ExpandTableColumn retains the outer row across lazy-field retries

- Found a second cursor-loss boundary in `ExpandTableColumn`: the outer iterator advances before the nested-table column is forced. If that lazy field evaluation returns a transient context error, the previous implementation discarded the already-read outer row; retrying would move to the next row.
- Added explicit pending-source-row state. The row is retained until the nested-table field is evaluated and its nested iterator is opened, and is cleared only for a null nested value or after successful iterator setup.
- Added a regression test using a lazy record field whose thunk first returns `context.Canceled` and then yields a nested table. The retry must expand the same outer row without advancing the source iterator a second time.
- Commits: `89b9634dd85d9c2b409ac4ae8d61817cbc6c3245` (runtime fix); `031c08193bd1da87c9fe720656f5dc1d944ef321` (regression test).
- Validation: GitHub Actions status checked after push; runner provisioning remains an external blocker, so no successful test execution is claimed.


## P7-155 — Join output construction is context-aware and cursor-transactional

- Found that the streaming Join iterator used non-contextual `Value.Fields()` while constructing joined records. That rejected lazy records instead of evaluating them in the active EvaluationContext, preventing context-scoped cancellation/budget failures from participating in the runtime's retry contract.
- Switched matched, left-unmatched, and right-unmatched output construction to `FieldsWithContext`.
- Made cursor advancement transactional: a matching candidate is not committed (candidate index, match bitmap, and matched flag) until the output record has been constructed successfully. Likewise, left-outer and right-outer tail cursors advance only after their output row has been built.
- Added a regression test where a lazy non-key field returns a transient byte-budget error on the first output construction and succeeds on retry. It verifies the same left row and candidate are retained, output is emitted once, and the source is not pulled twice.
- Commits: `f8c7ae898d4672512d9d1ea0bb9adf7f9c98ec23` (transactional cursor commits); `c0336123f5af27ee6c7cae572cf034d9d4e589b4` (context-aware row construction); `860d46ee312f3edc738f8f5f1cec38dd1fd472c7` (regression test).
- Validation: source-level review completed; GitHub Actions runner provisioning is still unavailable, so no passing test run is claimed.


## P7-156 — NestedJoin preserves and reports lazy left-row fields

- Found a silent data-loss defect in eager `Table.NestedJoin`: when constructing an output row it called `leftRow.Fields()` and discarded the boolean result. Lazy records therefore produced an empty field list, and the resulting row could lose every original left-side field without returning an error.
- Changed output construction to `FieldsWithContext(context)`, using the operation's active EvaluationContext. Errors are now returned with the left row index instead of being ignored.
- Added regression coverage for successful lazy payload preservation and for propagation of a lazy output-field error.
- Commit: `d2105cc801bac27ab271d42fa827e98ccc8fa8f1` (implementation); `c78ae3709b13886b8e84015a68e290d1aac98588` (tests).
- Validation: code and test source reviewed. GitHub Actions runner provisioning remains unavailable; no passing Go test run is claimed.


## P7-157 — Verify NestedJoin → Expand lazy payload preservation

- Extended the NestedJoin lazy-record regression coverage to the full composition path: a lazy right-side key is forced for matching, while a separate lazy payload remains unevaluated in the nested result.
- The test then expands that nested table and verifies the right payload is materialized correctly exactly once. This protects the intended boundary: join keys may be evaluated to establish matches, but unrelated nested payload fields remain deferred until expansion requests them.
- Commit: `e84d5933a0d77d0a0f90de46dc7f0ca9f4ad602f`.
- Validation: test source added and reviewed; Actions runner provisioning has not yet produced an executable test job.


## P7-158 — NestedJoin duplicate-key ordering and isolation

- Added a duplicate-key regression with two left rows and three right rows sharing the same key.
- Verifies each left row receives all three right matches in stable source order, with no duplicate loss or cross-row nested-table instance reuse.
- This covers both hash-bucket candidate ordering and the materialized nested-result boundary.
- Test commit: `255eaaccf1140562489ebfe459f1a4ab6bf963a5`.
- Validation remains pending execution by a GitHub Actions runner; source-level assertions are not reported as an executed test pass.

## P7-159 — Table.Combine terminal-error cleanup

### Runtime change

- Added a single terminal cleanup path for permanent failures in source reads, row-field conversion, and output record construction.
- Permanent errors now close the active upstream iterator immediately.
- If cleanup also fails, `errors.Join` preserves both the primary operation error and the close error for `errors.Is` inspection.
- The terminal error is retained: repeated `Next` calls return the same failure instead of silently converting a failed iterator into EOF.
- Context-scoped transient errors continue to preserve the active source iterator and pending row so callers can retry with a fresh evaluation context.

### Regression coverage

- A permanent upstream read failure plus a failing Close must expose both error causes and close exactly once.
- A permanent lazy field failure must not be re-evaluated on subsequent Next calls; the iterator closes once and retains the original terminal failure.
- Existing transient lazy-field retry coverage remains in place.

### Validation

- Runtime commit: `7761764ae862cc4f939424dc40c1e02e8736b314`.
- Error-joining import commit: `54ec9c103d9748ffa6d554911796a0dd531c7f4c`.
- Regression test commit: `40578170dd513684bfe6cc536e701505226139f7`.
- GitHub Actions reports failed jobs with no steps and no runner execution details for these commits. Job logs are unavailable (the log endpoint returns BlobNotFound). This is not evidence of a Go test failure, but neither is it a test pass. Exact-HEAD execution remains unverified.

## Next batch

- Apply the same terminal/transient error contract to adjacent Table iterator adapters.
- Prioritize Table.FromRecords and Table.ToRecords source ownership, pending-row checkpoints, and idempotent cleanup.
- Add a reusable iterator lifecycle test matrix to reduce duplicated one-off test fixtures.

## P7-161 — Table.Column and Table.FromRecords error-state consistency

### Runtime changes

- `tableColumnListState` now retains terminal iterator read errors and cleanup errors. Repeated requests for the same failed list item return the retained error instead of silently appearing as end-of-list.
- The Table.Column adapter continues to recover from transient evaluation failures only when its source iterator closes successfully; cached list prefixes are replayed against a fresh repeatable table iterator.
- `Table.FromRecords` now materializes `MissingField.UseNull` as an explicit null for optional fields as well as required fields. Optionality describes whether a field may be omitted; it does not change the selected missing-field policy.

### Regression coverage

- Added a Table.Column test where a permanent source read error and a source Close error must both remain observable on repeated access, with Close called exactly once.
- Existing Table.FromRecords typed-schema coverage checks that missing optional and required fields both produce explicit null values under UseNull.
- Existing Table.Column lifecycle tests continue to cover transient retry, replay of cached prefixes, EOF cleanup, and close failures.

### Commits

- `0a0882f` — retain terminal Table.Column errors.
- `13bfe46` — synthesize null for optional Table.FromRecords fields.
- `ca0aba7` — add terminal Table.Column regression test.

### Validation

- GitHub Actions run `47111425594` failed before exposing any job steps. The job has no step summaries and its log artifact is unavailable (BlobNotFound); this does not establish a Go test failure or a pass.
- A local checkout/test run was also unavailable because the execution environment could not resolve github.com. Exact-commit compilation and tests remain unverified.

### Next batch

- Audit eager conversion helpers (`Table.ToRows`, `Table.ToColumns`, `Table.ToList`) for primary-error/Close-error preservation and transient retry behavior.
- Consolidate repeated iterator cleanup logic only where a shared abstraction preserves the distinct operator semantics.
- Re-run the full workflow once Actions can provision a runner and publish logs.

## P7-162 — Eager table conversion cleanup error preservation

### Runtime changes

- `Table.ToRows`, `Table.ToColumns`, and `Table.ToList` now preserve the primary conversion/read error and iterator cleanup error as a joined error chain.
- Cleanup errors retain operation context while remaining discoverable through `errors.Is`.
- A successful conversion followed by a failed iterator Close still returns the close failure.
- The Table.Column lifecycle tests now assert that terminal failures remain observable on subsequent reads, including the original cancellation and cleanup errors.

### Regression coverage

- Added one shared test matrix that injects a source read failure and a Close failure into all three eager conversion functions.
- Each conversion must preserve both errors and close the source exactly once.
- Updated Table.Column terminal-state tests to assert retained errors rather than treating terminal state as silent EOF.

### Commits

- `52f9222` — Table.ToList cleanup error joining.
- `e727430` — Table.ToRows / Table.ToColumns cleanup error joining.
- `7648098` — Table.Column terminal error assertions.
- `cd6c6dd` — eager conversion cleanup regression matrix.

### Validation

- Actions run `47111912320` failed without job step summaries; the job log artifact is unavailable. This is not evidence that Go tests ran or failed.
- Exact-HEAD test execution remains unverified. Formatting and full test/race/vet validation must be confirmed by a functioning runner.

### Next batch

- Audit conversion byte accounting and cancellation boundaries for `Table.ToRows`, `Table.ToColumns`, and `Table.ToList`.
- Verify that errors raised while materializing lazy row fields preserve retry semantics where the API permits retry.
- Extend the same error-chain tests to Table.FromRows / Table.FromColumns input-list evaluation and schema validation.

- Additional regression: all three eager conversions must also return a source Close error when row conversion itself succeeds; the iterator must still close exactly once.
- Test commit: `232054a`.
- No Actions run was returned for this test commit at the time of inspection.

## P7-163 — Incremental Table.FromRows allocation budgeting

### Runtime changes

- Removed the full intermediate row-value matrix from `tableFromRows`.
- Each input row is now validated and converted directly into its output record.
- Output bytes are reserved one row at a time before allocating the row's `RecordField` slice and record.
- The output record slice no longer preallocates capacity from the untrusted input row count before budget approval.
- Preserved empty-input schema behavior, explicit table-type width checks, row-width consistency checks, and rejection of non-empty zero-column rows.

### Regression coverage

- Added `TestTableFromRowsReservesOutputIncrementally`: with a 150-byte output budget and two two-column rows, the first row reserves 112 bytes and the second row is rejected before its output record is allocated.
- Existing constructor tests continue to cover empty typed tables, width mismatch, invalid rows, and schema conformance.

### Commits

- `c68b4ec` — stream row validation and record construction.
- `864b105` — retain zero-column rejection.
- `c993b2f` — incremental budget regression.
- `b8c77f3` — defer record-slice allocation until per-row reservation.

### Validation

- Actions run `47112488081` completed as failure, but the job exposes no steps and no log URL. This does not establish whether Go tests ran or failed.
- Exact-HEAD Go test execution remains unverified.

### Next batch

- Audit Table.FromColumns input materialization and byte-budget timing.
- Review whether ListWithContext's temporary materialization is charged consistently for eager constructor inputs.
- Add tests for cancellation and row-budget interruption during constructor materialization.

## P7-164 — Incremental Table.FromColumns allocation budgeting

### Runtime changes

- Replaced the single up-front reservation for all output rows with a per-row reservation.
- Each row's byte budget is checked before allocating its RecordField slice and record.
- The output row slice now grows incrementally rather than preallocating capacity for the complete row count before budget approval.
- Preserved unequal-column null padding and per-column Optional inference/explicit schema behavior.

### Regression coverage

- Added `TestTableFromColumnsReservesOutputIncrementally`.
- With two two-value columns and a 150-byte output budget, the first row reserves 112 bytes and the second row is rejected; the consumed-byte counter must remain at 112.
- Existing tests continue to cover ragged columns, optionality per column, typed schemas, and empty shapes.

### Commits

- `f43f37a` — incremental per-row reservation and construction.
- `16aafea` — incremental budget regression.

### Validation

- Actions run `47112807894` was queued at inspection time; its final result is not yet known.
- Exact-HEAD Go test execution remains unverified until the workflow completes with accessible job steps/logs.

### Remaining limitation

- Source column lists are still materialized before output construction because the current Value list API exposes them as slices. This change bounds output-record allocation, but does not yet eliminate the temporary source-column slices. A later iterator-backed list API can remove that copy without changing FromColumns semantics.

## P7-165 — Remove Table.FromColumns source matrix materialization

### Runtime changes

- Replaced the eager outer-list and per-column `ListWithContext` copies with indexed list access.
- Retain only one source `Value` and one length per input column; no `[][]Value` staging matrix is created.
- Known-length lists are read cell-by-cell during row construction. Generated lists are completed through `ListLengthWithContext` first, then read from their memoized indexed values.
- Preserve row-budget accounting: known-length outer/column items are charged as accessed; generated lists are charged by their length traversal and are not charged twice.
- Output rows continue to reserve byte budget before RecordField/Record allocation.

### Regression coverage

- Added round-trip cases with generated outer and inner lists using `List.Select`.
- Existing coverage continues to exercise ragged columns, schema optionality, typed schemas, empty shapes, and incremental byte reservations.

### Commits

- `b66da39` — indexed source-list access and removal of the source matrix.
- `9edb4a3` — generated-list FromColumns regression cases.

### Validation

- No Actions run was associated with the regression-test commit at the time of the initial query. The run state must be checked again after the documentation commits.
- Go test execution is not claimed until Actions exposes a completed test job with usable logs.

### Remaining limitation

- Dynamic list length discovery still fully consumes and memoizes generated items because the current table constructor must know the maximum column length before it can infer Optional metadata and construct a rectangular table. Known-length lists no longer incur a second full cell matrix copy.

### Follow-up hardening

- Restored explicit host-context cancellation checks around indexed outer-column access, each output row, and each output cell. This preserves the cancellation responsiveness previously provided by `ListIterator.Next` when switching to direct `ListItem` access.
- Commit: `859db09`.

## P7-166 — Remove constructor input staging for FromRows and FromList

### Runtime changes

- `Table.FromRows` now obtains the outer row count and accesses each row by index instead of copying the entire outer list through `ListWithContext`.
- Each row is length-checked and accessed by index; known-length row cells are consumed only while constructing the output record. Generated rows are traversed once to establish their width and then read from the generator memoization cache.
- `Table.FromList` now follows the same indexed-source pattern for its outer list and splitter result, avoiding full `items` and `values` staging slices.
- Preserved row-budget accounting for known and generated lists, ExtraValues.Error/Ignore/List behavior, default-value padding, and host cancellation checks.
- All three eager table constructors now reserve output record storage before allocating each row's fields; FromColumns and FromRows no longer create full input staging matrices.

### Regression coverage

- Added generated outer-list and generated row-list round trips for FromRows.
- Added generated outer-list and generated splitter-result cases for FromList, plus ExtraValues.List and ExtraValues.Ignore coverage.
- Added `TestTableFromListReservesOutputIncrementally`, asserting that a 150-byte budget admits one two-column row (112 bytes) and rejects the next before allocation.

### Commits

- `bc2e554` — remove FromRows source staging copies.
- `f886130` — generated FromRows regression coverage.
- `c79f793` — remove FromList input staging copies.
- `8ecccac` — generated FromList and ExtraValues regression coverage.
- `3578fbe` — incremental FromList byte-budget regression.

### Validation

- No Actions run was returned for the latest test commit at the time of inspection. Local Go tests were not run in this environment; no passing test claim is made.

### Remaining limitations

- Dynamic list length discovery still consumes and memoizes generated items when a complete length is required to validate row widths or infer schema shape. This is necessary with the current finite-list table constructor contract.
- CSV default splitting still creates its parser output before the row's RecordField allocation; this is a separate bounded per-item allocation and can be optimized independently.

## P7-167 — Account for nested overflow storage in Table.FromList

- `ExtraValues.List` creates a nested list containing splitter values beyond the declared column count. That retained slice was not separately charged to the evaluation byte budget.
- Added a reservation for the nested list before allocating its backing slice, with overflow checks delegated to the shared table-conversion reservation helper.
- Construct the nested `Value` directly from the newly allocated slice to avoid `ListValue` making a second defensive copy.
- Added cancellation checks while reading retained overflow values.
- Added `TestTableFromListExtraValuesListChargesRetainedOverflow`: with a 200-byte limit, the 2-column output Record reserves 112 bytes, then the nested overflow allocation is rejected before allocation.
- Commits: `0597ff0` (runtime fix), `523830c` (regression test).
- Actions did not return a run for the latest test commit; local tests were not executed. Test status remains unverified.

### P7-167 follow-up — default splitter allocation

- Removed an avoidable second copy in the default `Table.FromList` splitter path. CSV split values are now placed directly into a newly owned List backing slice instead of passing the slice through `ListValue`, which defensively copies it. The non-text one-cell path likewise constructs its owned one-item list directly.
- Commit: `66c536d`.

### CI infrastructure observation

- The latest push workflow (`47114559893`) failed in approximately two seconds before any job step ran. Its job reports `runner_id: 0`, an empty runner name, and `steps: []`; the job-log endpoint returns BlobNotFound. This is consistent with a runner/provisioning failure, not evidence of a Go test failure. No code test result can be inferred from this run.


## P7-178 — Budget normalized table schema structures before allocation

- Audited the P7-177 normalized-row adoption helper after the initial adoption and found that it allocated its schema lookup map and detached schema snapshot without reserving both structures first.
- Added separate schema-budget reservations for the lookup index and detached schema snapshot, both before allocation. This now matches the accounting contract of `newTableWithContext`.
- Retained per-row validation-bitmap reservation and the no-duplicate-row-slot/Record-charge adoption contract.
- Tightened the exact-budget regression: a one-column table requires 128 bytes for the lookup and schema reservations, then one additional byte for the validation bitmap (129 bytes total).
- Commits: `ab27bdd` (runtime), `67ee4c1` (regression), `302c3d7` (P7-178 record).
- Validation: no local Go test execution is available in this workflow. The exact-HEAD Actions result must be inspected; source-level tests are not described as a passing run.

### Next batch

- Audit all internal table constructors and schema-transforming operators for the same reserve-before-allocation invariant, including nested structural Type snapshots.
- Add shared boundary tests for schema lookup, schema clone, validation scratch, and retained row ownership so each constructor follows one explicit accounting model.
- Continue from the remaining eager-to-lazy operator conversions only after constructor accounting is consistent.


## P7-179 — Enforce materialization limits before advancing the source

- Moved the `maxRows` check in `Table.Materialize` to the top of the consumption loop, before `iterator.Next`.
- This prevents a materialization request capped at N rows from evaluating or advancing row N+1 merely to discover that the cap has been reached.
- Added a counting iterator regression test that asserts a one-row cap performs exactly one source `Next` call and closes the iterator after returning `ErrTableMaterializationLimit`.
- Commits: `977916e` (runtime), `1138f79` (test).
- Validation: changes are committed; a passing Go test run is not claimed until CI executes and reports a result.

### Next batch

- Audit all limit/cap checks in table consumers for the same read-before-check pattern (`Take`, `FirstN`, materialization, buffering, and conversion paths).
- Add cancellation and close-error tests at the exact boundary, including source factories that return partially initialized iterators.
- Review byte-budget reservations around materialization's growing output slice and nested schema Type copies.


## P7-180 — Preserve cleanup failures at the materialization boundary

- Added a regression for a source iterator whose `Close` fails after `maxRows` is reached.
- Asserted that the returned error preserves both `ErrTableMaterializationLimit` and the source cleanup error via `errors.Is`.
- Hardened the P7-179 regression fixture to construct Records with the public `RecordValue` constructor rather than relying on a nonexistent test helper.
- Commits: `aad9332` (fixture correction), `88d7e10` (close-error regression).
- Validation: committed tests are not represented as passing until CI executes them.

### Next batch

- Exercise the same close-error composition for source read errors, cancellation, and materialization byte-budget failures.
- Check whether iterator wrappers consistently preserve both primary and cleanup errors when closing nested pipelines.
- Add reusable lifecycle assertions for close-once behavior across fused and non-fused operators.


## P7-181 — Idempotent cleanup for lazy iterator wrappers

- Added a shared close-once helper that caches and replays the first upstream cleanup error.
- Applied it to filter, fused-filter, project-filter, filter-project, and transform wrappers.
- Updated Distinct and Project-Distinct wrappers so repeated Close calls replay the original cleanup error instead of returning nil.
- Added a table-driven regression covering all seven wrappers: two Close calls must preserve the same upstream error while invoking upstream Close exactly once.
- Direct Next calls after Close now return clean exhaustion and never advance the already-closed upstream iterator.
- Commits: `040459e` (runtime), `cb382d6` (tests).
- CI status must be checked on the final documentation commit; no local test execution is claimed.

### Follow-up

- Audit Next-after-Close behavior for direct wrapper use, not only through the validating outer iterator.
- Ensure EOF and terminal source errors consistently close nested wrappers and preserve cleanup errors.
- Inspect the current CI failure before broadening lifecycle changes.


## P7-182 — Cancellation cleanup regression

- Added a deterministic cancellation test for the validating iterator: the source returns one row and cancels the host context; the next read must stop before advancing the source, close it exactly once, and preserve both `context.Canceled` and the source Close error.
- The test retries the terminal read to ensure the joined error remains stable.
- Existing lifecycle coverage already exercises EOF cleanup, terminal read errors, validation errors, and repeated Close; this addition closes the cancellation-specific gap.
- Commit: `a85c8b5`.
- CI result for the previous P7-181 head remains failed; the failure cause is not available from the job-log endpoint. The new test has not yet been confirmed by CI.


## P7-183 — Nested lazy iterator cleanup

- Added a three-layer transform-iterator chain above the validating iterator.
- Covered both normal EOF and a terminal source read error.
- Asserted that EOF preserves an upstream Close failure, while a read failure preserves both the primary read error and the cleanup error.
- Repeated terminal reads must replay the stable terminal result and must not close the physical source more than once.
- Regression test commit: `c8a7825`.


## P7-184 — Fused pipeline close-error replay

- Audited the two fused Project/Filter/Distinct iterator implementations. Unlike the ordinary lazy wrappers, their Close methods returned nil on repeated calls after an upstream Close failure.
- Added cached close-error state to both fused wrappers. Close remains idempotent, releases pending projection/filter state once, and replays the original upstream cleanup error on subsequent calls.
- Added regression coverage for both fusion orders, including exactly-once upstream Close and no reads after Close.
- Runtime fix: `4cb131c`; regression test: `4ec2219`.
- CI has not yet been confirmed for these commits.


## P7-185 — Retry-safe Project input accounting in Filter → Project → Distinct

- Found a retry accounting defect in the fused Filter → Project → Distinct iterator: Project.RowsIn was incremented every time a pending row re-entered projection after a projection-stage error.
- Added per-row `pendingProjectCounted` state so Project.RowsIn is committed once and reset with the pending row.
- Added a regression test that retries a missing-column projection error and asserts Project.RowsIn remains one while Project.RowsOut remains zero.
- Runtime fix: `5999cd3`; regression test: `8bd023a`; test stats initialization correction: `42360bf`.
- CI has not yet been confirmed for this change.


## P7-186 — Filter → Project → Distinct retry invariants

- Extended the budget-retry regression to the Filter → Project → Distinct fusion order. A Distinct index allocation failure must retain the already-filtered/projected row, avoid rereading the source, and commit Filter/Project/Distinct row counters exactly once after retry.
- Added a multi-predicate retry test proving that when the second predicate fails transiently, the first successful predicate is not invoked again and each predicate's source-row index advances only after its own successful result.
- Regression tests: `1ae3dbf`, `f30edb3`.
- These changes add coverage; no runtime behavior was changed in this slice.
- CI has not yet been confirmed.


## P7-187 — Fused pipeline semantic equivalence

- Added direct differential coverage for both supported three-stage fusion orders:
  - Project → Filter → Distinct compared with composed projection, filter, and distinct iterators.
  - Filter → Project → Distinct compared with composed filter, projection, and distinct iterators.
- Both fixtures include a duplicate key, a rejected row, and a later surviving row. Assertions verify stable first-seen output order and exact record equality, not only matching row counts.
- Regression test file: `runtime/table_pipeline_fusion_equivalence_test.go`.
- This slice adds differential tests only; no runtime implementation was changed.
- Tests have not been executed locally; CI status is checked against the resulting main HEAD.


## P7-188 — Expand fused Filter/Project/Distinct differential matrix (2026-12-03)

- Added `runtime/table_pipeline_fusion_differential_matrix_test.go` with a larger mixed input fixture: repeated keys, rejected rows, and non-adjacent duplicates.
- Both optimized execution orders are checked against their unfused iterator compositions:
  - Project → Filter → Distinct, where the predicate observes projected rows.
  - Filter → Project → Distinct, where the predicate observes source rows.
- The fixture also asserts stable first-occurrence order and verifies Distinct keys are based on the projected output key (`id`), not incidental source-row content.
- Commit: `15e8e8c41d498a94f5674e0555c5d8ba463c73d5`.
- Validation: committed to `main`; GitHub Actions run discovery has not yet returned a run for this exact commit. Do not claim the test passes until CI executes it.
- Next: add retry/error-injection coverage at projection field evaluation and distinct-key construction boundaries, then run the full package and race suites when a runner is available.


## P7-189 — Composite Distinct fallback budget retry (2026-12-03)

- Added `runtime/table_distinct_fallback_budget_retry_test.go`.
- Exercises the semantic-equality fallback path for composite/list-valued keys, not only the scalar hash index.
- Forces the fallback retention charge to exceed the first evaluation byte budget after Distinct initialization, then retries the same iterator with a fresh larger-budget context.
- Asserts the upstream row is consumed exactly once, failed retention does not advance the Distinct index or append fallback state, and the successful retry records exactly one retained fallback entry and one 72-byte fallback charge.
- Commit: `0f3463777932fdcc5190672547331afa329090bf`.
- Validation: test committed; CI status must be checked independently. Previous Actions failures report `runner_id=0` and no executed steps, so they are runner-start failures rather than evidence of a Go assertion failure.


## P7-190 — Fused composite Distinct retry (2026-12-03)

- Added `runtime/table_pipeline_fusion_fallback_retry_test.go`.
- Exercises both fused execution orders: Project → Filter → Distinct and Filter → Project → Distinct.
- Forces the composite-key fallback retention charge to fail after the source row, projection, and predicate have already been processed.
- Verifies retry retains the same projected row, does not reread the source or rerun the committed predicate, and records the fallback retention exactly once.
- Commits: `7e784238` (initial fixture), `7292ae89` (stats wiring correction).
- Validation remains pending because the repository's Actions runner has repeatedly failed to initialize (`runner_id=0`, no job steps). No test-pass claim is made.


## P7-191 — Fused multi-field projection cursor recovery (2026-12-03)

- Added `runtime/table_pipeline_fusion_projection_retry_test.go`.
- Exercises both fused operator orders with a lazy source record whose first projected field succeeds and whose second field fails once with `context.Canceled`.
- Verifies the iterator resumes at the failing field: the earlier field thunk is evaluated once, the failing field thunk twice, and the source row is consumed once.
- Confirms the complete projected record is returned after retry.
- Commit: `541b510409d00f2457b29d42664c0e1b212a90fa`.
- Validation: pending; Actions runner initialization remains unavailable on recent runs (`runner_id=0`, no steps).


## P7-192 — Distinct cleanup releases uncommitted row state (2026-12-04)

- Fixed `distinctTableIterator.releaseState` to clear its pending row and pending flag in addition to the hash and fallback indexes.
- This makes the shared cleanup path release the full retained state after Close, including a row retained across a transient key/index failure.
- Added `runtime/table_distinct_cleanup_test.go` to verify pending-row/index release, idempotent source Close, and replay of the original close error.
- Commits: `564842ad7dfa382862dbdd9f44d3308942196baa`, `1abde8c18bc95b56a76f0ddd30e4181c294217f9`.
- Validation: pending GitHub Actions execution.


## P7-193 — Fused iterator retained-state cleanup coverage (2026-12-04)

- Added `runtime/table_pipeline_fusion_cleanup_test.go`.
- Covers both fused orders: Project → Filter → Distinct and Filter → Project → Distinct.
- Seeds each iterator with an uncommitted source row, projected value, projection-field buffer, predicate/projection cursors, and Distinct hash/fallback state.
- Verifies Close clears all retained references, closes the source exactly once, replays the original close error, and prevents any later source read.
- Commit: `9da83e32784ea0724616192a09438fdabf006037`.
- Validation: pending GitHub Actions; previous runs failed before runner allocation (`runner_id=0`, no steps).


## P7-194 — Fused Distinct permanent-error termination (2026-12-04)

- Updated both fused pipelines: Project → Filter → Distinct and Filter → Project → Distinct.
- Transient evaluation errors remain retryable and retain the pending row/stage cursor.
- Permanent source, projection, predicate, type, and Distinct errors now terminate the fused iterator, release retained state, close the upstream iterator once, and cache the complete terminal error.
- Cleanup failures are joined with the original evaluation error; subsequent Next calls replay the cached terminal result.
- Added `runtime/table_pipeline_fusion_terminal_error_test.go` covering permanent predicate failure and cleanup-error propagation for both pipeline orders.
- Commits: `78ec534`, `6c11e01`, `f49b2dd`, `976a37c`, `321cd9b`, `139a664`.
- Validation remains blocked by GitHub Actions runner allocation failures; no test execution is claimed.

- Follow-up correction: both fused implementations now apply the same terminal/retryable classification to Distinct initialization, projection construction, and Distinct acceptance. Commit: `4f9da469830176a7161f8d724be4896a35fb41df`.


## P7-195 — Standalone Distinct terminal-error lifecycle (2026-12-04)

- Updated `distinctTableIterator` to distinguish retryable evaluation errors from permanent failures.
- Retryable errors preserve the pending row and index state. Permanent errors close the upstream iterator, release Distinct state, join any cleanup error with the original error, and cache the complete terminal result for subsequent `Next` calls.
- Added `runtime/table_distinct_terminal_error_test.go` to cover permanent key-evaluation failure, upstream close-error propagation, and stable terminal replay.
- Commits: `d1e83c4`, `b36aad7`, `0f0e668`.
- Validation: GitHub Actions continues to fail before runner allocation; no Go test execution has been confirmed.


## P7-196 — Filter terminal-error lifecycle parity (2026-12-04)

- Updated standalone `filterTableIterator` and fused `fusedFilterTableIterator` to cache terminal failures and close their upstream iterator on permanent source/predicate/type errors.
- Retryable predicate/source failures preserve the current row and predicate cursor; permanent failures clear retained state, join cleanup errors, and replay the same terminal error on subsequent `Next` calls.
- Added tests for standalone Filter retry semantics, standalone and fused permanent predicate failures, upstream close-error propagation, and terminal replay. Tightened the standalone Distinct test to assert its original type-error cause as well as cleanup failure.
- Commits: `758e702`, `f1556ce`, `50cd0f4`, `acde191`, `252e935`.
- Validation: latest GitHub Actions job has `runner_id=0` and `steps=0`; the runner failed before executing Go tests.


## P7-197 — Projection transform terminal-error lifecycle (2026-12-04)

- Applied the same retry/terminal contract to the generic `transformTableIterator` used by lazy projection and other row transforms.
- Transient source or transform errors remain retryable; the current source row is retained after a transient transform failure. Permanent failures close the upstream iterator, clear retained row state, combine cleanup errors, and replay the cached terminal error.
- Added a projection-transform regression test for permanent transform failure, close-error propagation, and terminal replay.
- Commits: `675ae8c` and the accompanying test commit.
- Validation remains blocked by GitHub Actions runner allocation (`runner_id=0`, zero steps); tests have not executed in CI.


### P7-197 follow-up review

- Reviewed the committed iterator lifecycle helpers and corrected escaped indentation/newline artifacts in the generated Go source before continuing.
- Normalized nil evaluation-context handling in standalone Filter.
- Final source commit for this review pass: `cd1e6f0`.
- CI remains unavailable because the hosted job terminates with `runner_id=0` and `steps=0`.
