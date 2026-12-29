# Table Runtime Continuation — 2026-12-01

This note records the next implementation batch against the current `main` branch. It is intentionally an engineering ledger, not a compatibility claim.

## Baseline inspected

- Latest main commit inspected: `44777099f820fa3f55d5ece92cf83a092e0f6d86`.
- The immediately preceding changes harden terminal cleanup for local streaming Group and streaming Join, release Join-retained state on close, and repair the corresponding lifecycle regression fixtures.
- Table plans already have deterministic logical node IDs; execution statistics include aggregate operator counters, unambiguous logical-node attribution, physical iterator descriptions, and memory-accounting fields for Group, Distinct, and Join.
- Distinct currently preserves first-seen order and uses scalar hash keys plus a semantic-equality fallback for composite rows. The public materializing operation consumes its input before deduplication; it must not be described as a bounded-memory streaming operator.
- GroupKind.Local retains one contiguous run plus lookahead; GroupKind.Global remains blocking. Incremental host accumulators are a separate API and do not rewrite arbitrary M aggregation callbacks.
- JoinLazy uses a build-side index and probes the left side lazily. NestedJoin remains a separate nested-table M operation.

## Next implementation batch

### P6-71 — Distinct accounting and lifecycle

1. Thread per-traversal statistics through the lazy Distinct iterator without introducing shared mutable counters on reusable Table values.
2. Account scalar hash entries and composite fallback row references separately, using the existing deterministic-estimate convention.
3. Preserve first-seen row order, semantic equality, duplicate-key behavior, cancellation checks, and row/byte budget failures.
4. Ensure terminal exhaustion, callback/equality errors, cancellation, budget failure, and explicit Close release retained index state and close the upstream iterator exactly once.
5. Add tests for scalar-only, composite-only, mixed-key, duplicate-heavy, cancellation, byte-budget exhaustion, early Close, repeat traversal, and concurrent independent traversals.

### P6-72 — GroupIncremental statistics

1. Separate input rows, emitted groups, accumulator calls, and accumulator state accounting.
2. Verify memory estimates for built-in fixed-state accumulators and custom accumulators implementing the memory-reporting interface.
3. Cover empty input, null-only numeric groups, cancellation, and budget failure.
4. Keep the M callback-based Group contract unchanged.

### P6-73 — Unified operator diagnostics

1. Give each traversal a detached statistics snapshot; do not store execution counters on the immutable-by-convention Table plan.
2. Keep logical node attribution conservative when multiple nodes share an operation kind or one physical iterator fuses several logical operators.
3. Report retained-state estimates separately from Go heap measurements.
4. Add deterministic ExplainAnalyze fixtures for fused and unfused pipelines, repeated operator kinds, early close, and partial failure.

### P6-74 — ExplainAnalyze resource report

1. Include row and byte budget consumption alongside operator counters where the evaluation context exposes reliable totals.
2. Clearly distinguish public-boundary rows from internal rows scanned, filtered, probed, or retained.
3. Preserve partial reports on cancellation and budget errors.
4. Avoid summing inclusive nested operator timings as if they were exclusive CPU time.

### P6-75 — Optimization correctness gate

Before broadening fusion or pushdown, add equivalence fixtures that compare optimized and deliberately unfused execution for:
- output values and row order;
- predicate and transformation invocation order;
- short-circuit behavior and visible columns;
- error identity and row-position diagnostics;
- cancellation and resource-budget behavior;
- upstream open/close counts;
- repeatability across independent traversals.

## Acceptance policy

- Pure Go and Go standard library only.
- Preserve existing exported API behavior unless a compatibility-preserving extension is possible.
- Keep Table transformations lazy where their contract permits; do not silently materialize a pipeline to simplify an optimization.
- Do not claim exact heap usage from deterministic accounting estimates.
- A milestone is complete only after tests and `go vet ./...` pass on the exact commit. A historical CI success does not validate later commits.
- Continue to distinguish M-language standard-library behavior from Go host APIs.


## Completed follow-up — Distinct retained-state cleanup

- `distinctTableIterator.Close` now drops the scalar hash index and composite semantic-equality fallback slice before closing its upstream iterator.
- `projectDistinctTableIterator.Close` uses the same idempotent state-release path, so fused Project → Distinct traversal does not retain duplicate-detection state after an early close.
- Added a regression test that verifies both retained structures are released and upstream Close is invoked exactly once across repeated Close calls.
- This change addresses explicit-close cleanup only. Terminal exhaustion, cancellation, callback/equality failure, and budget-failure cleanup still depend on the outer validating iterator's close contract and require dedicated lifecycle tests before the full P6-71 acceptance criteria can be marked complete.
- Exact-HEAD tests, race, vet, and CI must be checked after this commit; this environment did not execute Go commands.


## Completed follow-up — fused Distinct cleanup

- Follow-up inspection found that the two fused pipelines (Project → Filter → Distinct and Filter → Project → Distinct) marked the embedded Distinct iterator closed but did not release its retained hash/fallback indexes.
- Both fused iterator Close methods now call the shared releaseState cleanup before closing the upstream iterator.
- Added regression coverage for both fused shapes, including verification that retained indexes are cleared and upstream Close is called exactly once.
- This closes the explicit-close cleanup gap across all current Distinct iterator shapes. Automatic terminal/error cleanup still needs verification against the outer iterator wrapper and dedicated tests for cancellation, predicate errors, comparison errors and byte-budget failures.
- Exact-HEAD CI is pending for the latest commit; no local Go test execution was available in this workflow.


## Lifecycle verification extension — automatic exhaustion

- Added end-to-end iterator-wrapper tests for both fused Distinct pipeline shapes. They consume the final row, request the next row, and verify the validating wrapper's terminal Close releases the embedded Distinct indexes.
- The wrapper already funnels EOF, upstream errors, cancellation and row-validation failures through its Close path. The new tests specifically verify EOF cleanup; cancellation/error-path retained-state tests remain in the acceptance list.


## Completed follow-up — materialized Group and slice iterator cleanup

- `sliceTableIterator.Close` now drops its own row-slice references and resets its cursor. This matters for materialized operator outputs: a no-op Close previously left the iterator retaining every row until the iterator itself became unreachable.
- `groupLazyIterator.Close` is now idempotent, caches the close error, stops subsequent reads, closes and detaches its materialized result iterator, and clears source/key/aggregation references.
- Added regression tests for explicit and repeated Group Close, Next-after-Close, and slice iterator row-reference release.
- Join already has explicit terminal-error cleanup and releases its right-side build rows, buckets, fallback indexes, match bitmap, candidates and current probe row. Local streaming Group already clears its pending lookahead row and closes its source on terminal errors. These paths remain candidates for broader cross-operator lifecycle acceptance tests.
- CI must be checked against the latest commit before treating the new tests as passing.


## Completed follow-up — Window iterator lifecycle

- Window Close is now idempotent, caches and returns the upstream close error, detaches the upstream iterator, and makes subsequent Next calls terminal.
- Window now closes its source when it reaches EOF or completes its configured limit. Upstream errors are preserved and combined with close errors using `errors.Join`.
- Added regression tests for repeated Close, source detachment, EOF cleanup and close-error propagation.
- This extends lifecycle handling across Slice, Window, Group and Distinct. Cancellation and budget failures still need broader tests across the full operator composition matrix; Join's build/probe lifecycle remains a separate acceptance target.
- Exact-HEAD CI: queued at the time this note was written; no test pass is claimed.


## Completed follow-up — cross-operator upstream detachment

- Window Close now closes and detaches its upstream iterator, caches close errors, and terminates on EOF/limit. Window error paths preserve the original error and join any cleanup error.
- Local streaming Group and streaming Join now detach their upstream iterators after Close; Join regression coverage asserts the probe source reference is cleared.
- These changes complement the prior Distinct, blocking Group and Slice cleanup work. They do not claim complete lifecycle coverage: we still need systematic cancellation/budget/error tests across each operator and fused composition, and we must validate behavior under race and full package tests.
- Latest exact-HEAD CI run is pending/queued; no test success is claimed until it completes.


## Completed follow-up — GroupIncremental terminal-path acceptance

- Added end-to-end source-lifecycle tests for GroupIncremental source read errors, accumulator Add errors, accumulator Result errors, cancellation, and row-budget exhaustion.
- Each case verifies the upstream iterator is closed exactly once. Error cases also verify that the primary execution failure and upstream close failure both remain discoverable through `errors.Is`.
- Existing coverage already exercises scalar/composite key lookup, global/local grouping, lazy single-pass source consumption, accumulator statistics, deterministic retained-state estimates, and numeric accumulator behavior.
- This improves terminal-path verification but does not complete GroupIncremental acceptance: custom accumulator memory-reporting edge cases, byte-budget cleanup, overflow boundaries, and broader M-compatible aggregate semantics remain open.
- No CI success is claimed until the workflow for the latest commit completes.


## Completed follow-up — initial accumulator memory accounting

- GroupIncremental now samples `TableAccumulatorMemory.RetainedBytes()` immediately after each accumulator factory returns, not only after the first Add. Custom accumulators that allocate retained state during construction are therefore included in the deterministic estimate and byte-budget checks.
- Negative initial estimates are rejected consistently with negative estimates observed after Add.
- Added regression tests for factory-time retained memory and invalid negative initial estimates.
- The estimate remains an opt-in host contract; it is not a Go heap measurement. A custom accumulator that does not implement `TableAccumulatorMemory` is covered only by the fixed per-aggregation descriptor allowance.


## CI regression found and corrected — GroupIncremental

- The CI run for `9f9ddb9` exposed three invalid/incorrectly handled cases in the new acceptance tests and implementation: `Result` error shadowed the named return error and was lost when deferred Close ran; cancellation test used Global grouping, whose initial resource charge correctly failed before iterator creation; row-limit test configured zero, which means no local row cap in this API.
- Fixed the `Result` error shadowing so the aggregation failure remains visible while deferred cleanup still joins a close error. Adjusted lifecycle tests to use Local grouping for cancellation (so iterator creation precedes the cancellation check) and a one-row limit to exercise the output-row budget failure.
- The original CI run failed; these corrections are now committed and require a fresh exact-HEAD CI run. No green status is claimed yet.


## Incremental aggregation expansion and regression-test correction

- Added `CountDistinctColumnAccumulator` with evaluation-context-aware M equality instead of Go map-key comparability. It handles composite values and counts null once; it reports a deterministic retained-state estimate through `TableAccumulatorMemory`.
- Added tests for numeric equality across equivalent rational representations, duplicate nulls, composite list values, retained-byte estimates, and invalid/missing column names.
- Corrected the prior Result-failure test: the validating table iterator closes its source when EOF is observed, so a source Close error is surfaced during the final Next call before aggregation Result runs. The Result-error case now isolates the Result failure; source-close propagation remains covered by dedicated read/Add/close lifecycle cases.
- CI on `d31dc6e` failed because the prior test combined mutually exclusive terminal paths. The new commits have a fresh CI run pending; verify the exact latest HEAD before marking this acceptance batch green.
- The distinct-count implementation uses a linear equality scan. This preserves M equality semantics for composite values but has O(n²) worst-case comparison cost per group; a future hash/equality contract can optimize this without changing observable semantics.


## Table.Column lazy-list implementation

- Added `Table.Column(table, column)` to the standard library and incremented `StandardLibraryVersion` to 15.
- The returned M list is lazy and memoized: construction does not open the source iterator, item access reads only as far as requested, and a separate call creates an independent traversal over the repeatable table.
- Missing/empty column names are rejected against the declared schema. Row field evaluation errors, source iteration errors, and source Close errors are propagated through list item evaluation.
- Added integration tests for lazy construction, null preservation, incremental item access, independent repeat traversal, invalid columns, and close-error propagation.
- Fixed the earlier GroupIncremental Result-failure test to remove its injected source Close error. The prior test accidentally configured that close error, so the validating iterator correctly surfaced it at EOF before the accumulator Result stage.
- CI run for the current batch is pending; no pass is claimed until the exact latest HEAD finishes.


## CI regression follow-up: GroupIncremental Result error case

- The first CI run after the Table.Column batch exposed a stale expectation in `TestGroupIncrementalClosesSourceOnReadAndAccumulatorFailures`: the Result-failure subcase no longer injects a source Close error, but still expected that error to be present.
- Corrected the subcase to assert only the accumulator Result error. Source Close propagation remains independently covered by the dedicated source-close test; read and Add failures continue to verify joined read/Add plus Close errors.
- The new Table.Column tests compiled and passed in that run; the runtime package failed only on this stale GroupIncremental expectation.
- Re-run the full workflow against the new HEAD before treating the batch as verified.


## Completed follow-up — lazy Table.Column budget recovery

- Unified `listGeneratorData` transient failure handling with `isTransientEvaluationError`, so row-budget failures are not memoized as permanent dynamic-list source errors.
- `Table.Column` now closes an interrupted iterator without poisoning the list state for transient cancellation, deadline, row-budget, or byte-budget failures. On the next demand it opens a fresh repeatable iterator, replays the cached prefix using the new consumer context, and resumes at the requested row.
- Permanent source/field errors still terminate the list. Iterator close failures are joined with the primary error and remain terminal rather than being retried.
- Added regression tests for row-budget recovery in both the generic dynamic-list cache and the `Table.Column` adapter. The Table.Column test deliberately reuses one EvaluationContext across item requests to exhaust its shared row budget, then retries with a larger context.
- Commits: `5d6756b` (implementation and tests), `2ef8630` (shared-context test correction). Exact-HEAD CI is running; no test pass is claimed yet.


## P7-25 — Join / streaming Group composition acceptance

- Added `runtime/table_join_group_pipeline_test.go` with a complete `JoinLazy → GroupLocalStreaming → aggregation` chain.
- Coverage asserts stable joined/grouped output, correct per-group aggregation, expected plan ancestry, source close exactly once after full consumption, and propagation of early consumer close through Group and Join to both input iterators.
- CI for implementation commit `f3624dd`: formatting, unit tests, and pinned Unicode verification passed; lexer fuzz was still running at last inspection. No claim yet for static analysis or race detector.


## P7-26 — Window / Filter / Project / Distinct composition acceptance

- Added an end-to-end lazy pipeline test for `Window → Filter → Project → Distinct`, including output ordering, plan ancestry, demand-free construction, and exactly-once upstream cleanup.
- Added cancellation propagation coverage across `Window → Filter`; the test asserts the original context cancellation is returned and the source iterator is closed.
- The prior P7-25 workflow `46652690443` completed as **cancelled** after formatting, unit tests, and pinned Unicode verification had succeeded; fuzz was cancelled and static analysis/race were skipped. This must not be reported as a fully green CI run.
- Exact-HEAD workflow for this batch is pending.


## P7-27 — Join / Filter / Project / Group / Aggregate

- Extended the existing Join/Group lifecycle fixture with a longer composition chain: `JoinLazy → SelectRowsLazy → SelectColumnsLazy → GroupLocalStreaming → aggregation`.
- The test verifies logical-plan ancestry, the expected filtered aggregation result, and closure of both underlying join sources exactly once.
- Current exact source commit: `bc510498682f0db27db993549a023f42e29cc01a`. CI run is pending. Previous run `46653869947` was superseded before its completion and must not be treated as a full pass.


## P7-27 CI failure analysis and P7-28 cancellation lifecycle

- Workflow 46654213731 for exact HEAD b74bd17f2e1104d72f1bc89104eb3dbd76e837e2 failed at runtime package compilation because math/big was imported but unused in runtime/table_join_group_pipeline_test.go. Formatting passed; unit tests failed to build the runtime package; all later workflow steps were skipped.
- Removed the unused import in the follow-up and added a deeper cancellation test across JoinLazy → SelectRowsLazy → SelectColumnsLazy → GroupLocalStreaming. The predicate cancels the host context after the first joined row, forcing cancellation during group lookahead after the Join has initialized its build side.
- Acceptance assertions require the original cancellation error to remain discoverable and both left/probe and right/build source iterators to close exactly once.
- The new exact-HEAD CI result must be checked before this batch is marked green. This test adds lifecycle coverage only; it does not justify increasing the overall M compatibility estimate.


## P7-29 Join build-budget failure and cleanup

- New test exercises a failure after the Join build input has been materialized but before the hash index can be allocated: the budget is 63 bytes and the initial reservation is 64 bytes.
- The terminal error must remain visible on later Next calls, both source iterators must close once, repeated explicit Close must be harmless, and the failed charge must not increment BytesConsumed.
- This complements P7-28 cancellation coverage with a deterministic resource-budget failure path. Do not mark it accepted until exact-HEAD CI completes.


## P7-30 GroupIncremental accumulator growth budget

- Covered the custom accumulator memory contract at both allocation boundaries: factory-time retained bytes and incremental growth after Add.
- In the growth scenario, the group descriptor (152 bytes) plus the first 16-byte increment fits; the second 16-byte increment fails. Successful charges remain recorded, the rejected increment is not charged, and the aborted accumulator is not returned to the caller.
- Verified source iterator closure exactly once in both failure cases. Exact-HEAD CI must pass before acceptance.


## P7-51 — Fused iterator retry safety

- Fixed row loss in consecutive fused filters: the iterator retains its current row and predicate cursor when a later predicate fails transiently. Earlier successful predicates are not repeated on retry.
- Fixed the same row-loss boundary in Project → Filter fusion. The projected record is retained and reused when a predicate must be retried, preserving the rule that predicates cannot observe columns removed by projection.
- Added runtime/table_iterator_retry_test.go with transient-cancellation fixtures for both chains. Assertions cover callback counts, output row identity/order and source-open count.
- Not yet covered: Filter → Project, transform callbacks, Distinct equality/hash accounting, Group accumulators, Join build/probe, and lazy Table.Column/list composition. These remain explicit follow-up work rather than implied guarantees.
- Validation status: exact-HEAD CI and local Go execution have not yet been confirmed. Do not mark P7-51 accepted until formatting, all tests, Unicode generation check, fuzz, vet and race checks complete on the final commit.


### P7-51 follow-up — M-source and close-path coverage

- Added an integration regression that evaluates an M expression using Table.SelectColumns followed by Table.SelectRows with a host predicate that fails transiently once. Retrying the same iterator returns the original first row and invokes the predicate exactly twice.
- Fused Filter and Project → Filter Close methods now clear retained row/projection state before closing upstream, preventing an explicitly closed iterator from retaining pending records.
- The M-source test extends the evidence beyond direct Go adapter tests. Exact-HEAD CI remains the acceptance gate; no local test execution is claimed.
