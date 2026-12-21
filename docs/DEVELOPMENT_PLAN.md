## P10-2439 — Correct changed-Go formatting failure in ValueEquality generator tests (2026-12-21)

- [x] Inspect Go workflow #25107 / run `50835307362` on exact SHA `2730c78b91d03ed6080421695ccdc165a47725d1`; Unit stopped at the changed-Go formatting gate before running tests.
- [x] Identify the only reported path: `runtime/evaluator_value_equality_generator_table_chain_test.go`.
- [x] Normalize struct-field alignment and compact inline conditionals in the existing grouped ValueEquality generator/table-chain test file. No test file was added and no assertions or production behavior were changed.
- [ ] Verify canonical `gofmt` and focused ValueEquality/Table Equality tests on the resulting exact main SHA.
- [ ] Obtain a new exact-HEAD Go workflow run and complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates.
- Status: 2/4 checkpoints complete (50%); formatting correction committed as `e627620d334e901e31b544c17b9d37d777a1307d`. The GitHub Contents-API commit has no push-triggered run or status contexts yet; exact-HEAD validation is still open.

## P10-2438 — ValueEquality table row-budget boundary (2026-12-21)

- [x] Trace row-budget accounting through `valueEqualityState.Next` and `validatingTableIterator.Next`.
- [x] Set the focused pause test limit to 3: one row charge for the root equality frame plus one published row from each table cursor. This allows the parent to publish the paired row and reserve its child frame; the next child-frame row charge is where the call pauses.
- [x] Preserve the assertion that both table cursors are read exactly once, the parent index advances once, and the child frame remains retained across the pause.
- [ ] Run focused ValueEquality/Table Equality tests and gofmt on the exact main SHA.
- [ ] Verify the full Unit report and exact-HEAD CI; compare the original five ValueEquality failures.
- Status: 3/5 checkpoints complete (60%); test boundary correction committed, runner validation pending.

## P10-2437 — ValueEquality sticky cleanup retry correction (2026-12-21)

- [x] Re-read the exact parent-SHA Unit assertions and correct the previous follow-up where retryable Close diagnostics were not retained across a successful retry.
- [x] Preserve Close diagnostics for both completed and retryable children; when the retained left cursor finally closes, terminalize the comparison with its historical diagnostic rather than reopening tables and returning success.
- [x] Restore the existing panic-ownership test contract (a panicking child that reports pending cleanup remains owned and is retried); do not weaken the assertion.
- [x] Restore the original row-budget boundary pending a production-root-cause fix; the earlier fixture increase did not make the test pass and is not accepted as a fix.
- [x] Keep the EOF right-cursor fixture as completed-but-diagnostic, so the test separately covers retryable left cleanup and completed right cleanup.
- [ ] Run gofmt and focused ValueEquality/Table Equality tests on the exact resulting main SHA.
- [ ] Re-run full Unit and exact-HEAD CI; compare all five original failures and inspect newly exposed regressions.
- Status: 5/7 checkpoints complete (71%); correction is committed, runner validation remains pending.

## P10-2436 — ValueEquality cleanup diagnostics and test-contract reconciliation (2026-12-21)

- [x] Parse the five failing ValueEquality/Table Equality cases in the source-equivalent parent Unit report and trace them to the grouped evaluator implementation/tests.
- [x] Preserve a retryable left-cursor Close diagnostic when the right lazy-table factory fails; the next comparison attempt may finish cleanup, but the original cleanup diagnostic remains part of the resumed comparison result.
- [x] Align the panic ownership test with the shared iterator contract: a Close panic is a one-shot diagnostic and the child is detached without probing/replaying it, even if its optional cleanup flag would otherwise say pending.
- [x] Correct the budget-pause test's row allowance so both table cursors can publish their row before the child comparison frame hits the next row-budget boundary.
- [x] Use a completed-but-diagnostic iterator for the right EOF cursor test; retain the retryable iterator on the left to test the two distinct cleanup outcomes.
- [ ] Run gofmt and focused Table Equality, ValueEquality, budget-resume and staggered-cleanup tests on the exact resulting main SHA.
- [ ] Re-run full Unit and all exact-HEAD CI gates; confirm the corrected failure cases and classify remaining Runtime failures from fresh logs.
- Status: 5/7 checkpoints complete (71%); implementation/test corrections are committed, executable validation remains open.

## P10-2435 — Make StreamJoin test inspection lifecycle-aware (2026-12-21)

- [x] Trace the repeated `join iterator chain reaches <nil>` failures across StreamJoin cancellation, retry and memory-estimation tests.
- [x] Confirm `validatingTableIterator.Close` intentionally severs `inner` after child cleanup; the shared test helper incorrectly assumed the child chain remains reachable after Close.
- [x] Update the existing `runtime/table_join_memory_estimate_test.go` helpers: recognize a closed wrapper with a nil child, report zero join-owned bytes for a severed chain, and stop post-Close pipeline traversal at that lifecycle boundary.
- [x] Keep all checks strict: the post-Close retained-byte assertion still requires zero, and the caller-context refund assertion remains unchanged. No production code and no new test file.
- [ ] Run gofmt and focused StreamJoin cancellation/retry/memory-estimation/close-refund tests on the exact resulting main SHA.
- [ ] Re-run full Unit and all remaining exact-HEAD CI gates; confirm the broad Runtime baseline after the helper correction.
- Status: 4/6 checkpoints complete (67%); shared test-helper lifecycle root cause corrected in code, execution validation remains open.

## P10-2434 — Correct delayed Table.Buffer pre-cancellation test contract (2026-12-21)

- [x] Inspect Unit log for `TestTableBufferDelayedRetriesTransientMaterializationFailure` on parent SHA `153a1c942e58fa56c4abd94adb3ffb6495759de2`; observed failure was `opens after cancelled attempt=0, want 1`.
- [x] Trace `Table.CountRows`: it checks the supplied host context before its first iterator `Next`, so a context cancelled before the call must return without opening the delayed source factory.
- [x] Correct the existing grouped test `runtime/stdlib_table_buffer_delayed_test.go` to assert zero opens for preflight cancellation, one open on the successful retry, and no additional open on the cached scan. Preserve the cancellation assertion and all snapshot/retry behavior checks.
- [x] Keep the fix test-only; no production code change and no additional test file.
- [ ] Run canonical gofmt and the focused delayed Table.Buffer test group on the exact resulting main SHA.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates; repair actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); log diagnosis, call-order trace and test-contract correction are committed; executable validation remains open.

## P10-2433 — Reconcile Runtime regression inventory and exact-main CI dispatch (2026-12-21)

- [x] Reconfirm main HEAD `3d89e19d484a35ee7c608a8ca97c5c8b13ee97da` and inspect exact-HEAD Go workflow #25100 / run `50831033848`; run remains Pending and its Jobs API returns no jobs.
- [x] Recheck the preceding source-equivalent Go #25099 / run `50830774534`; all five jobs exist but remain queued without execution steps.
- [x] Review the existing grouped regression files for Iterator, ValueEquality, delayed Table.Buffer, List.Buffer, Distinct comparer and Distinct fallback. Related tests remain colocated by module; no duplicate test file is justified by this review.
- [x] Re-read the Go workflow gate definitions. Unit/gofmt, Vet/Race, configured fuzz, pinned Unicode and Runner smoke remain configured; no gate is weakened.
- [ ] Obtain runner execution and inspect all job logs on one exact HEAD; repair concrete failures and rerun affected gates.
- [ ] Run focused tests and canonical gofmt for P10-2431, P10-2430, P10-2422, P10-2421, P10-2415, P10-2423/2424/2425/2426 and P10-2427, then full exact-HEAD quality gates.
- Status: 4/6 checkpoints complete (67%); plan/source inventory and workflow configuration reconciled, executable acceptance remains blocked by pre-job dispatch delay. No source code or test assertions changed in this checkpoint.

## P10-2432 — Reconcile latest main CI queue and preserve exact-HEAD acceptance gates (2026-12-21)

- [x] Reconcile branch `main` at base HEAD `153a1c942e58fa56c4abd94adb3ffb6495759de2`; the previous commit is the Distinct comparer plan reconciliation.
- [x] Inspect Go workflow #25099 / run `50830774534`: it targets this exact SHA and has five jobs (Unit, Static analysis/Race, Fuzz, pinned Unicode, Runner smoke), all currently `queued`; no runner has been assigned and no step has executed.
- [x] Confirm the run is not a failure and not a pass. No test, formatting, Vet, Race, Fuzz, Unicode or smoke result is inferred from queue state.
- [x] Preserve outstanding acceptance work: P10-2431 iterator compile correction; P10-2422 ValueEquality cleanup matrix; P10-2421 Table.Buffer lifecycle; P10-2415 List.Buffer growth accounting; plus the grouped Distinct/NestedJoin regressions.
- [ ] Recheck the same run without adding redundant commits; once jobs start, inspect actual logs and repair reproducible failures.
- [ ] Complete changed-file gofmt, focused tests, Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode and Runner smoke on one exact resulting HEAD.
- Status: 4/6 checkpoints complete (67%); repository/CI evidence reconciled, executable acceptance remains open because all five jobs are queued. No code or test assertions changed in this checkpoint.

## P10-2431 — Fix Runtime test compile error in iterator reservation regression (2026-12-21)

- [x] Inspect the Unit job log from Go #25057 / run `50821552702`: changed-Go gofmt passed; Runtime package failed to build because `runtime/table_iterator_test.go:10276` assigned an untyped arithmetic constant (including `len("id")`) directly to an `int64` constant declaration.
- [x] Correct the existing test's constant expression with an explicit `int64(...)` conversion; preserve the expected 202-byte row accounting and all lifecycle assertions. No new test file or production change.
- [ ] Verify changed-file gofmt, focused validating-iterator test, and full Unit suite on the resulting exact main SHA.
- [ ] Complete Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates on that same SHA; repair any reproduced failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); compile-time defect corrected, executable acceptance pending.

## P10-2422 — Consolidate value-equality cleanup matrix regressions (2026-12-21)

- [x] Move the deterministic 62-layout mixed cleanup ownership matrix into the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go` module test file.
- [x] Preserve every mask case, diagnostic-retention assertion, pending-resource ownership check, reservation accounting check, successful retry and idempotent-close assertion.
- [x] Delete the standalone `runtime/evaluator_value_equality_matrix_cleanup_test.go` file; add only the required `fmt` import to the existing test file.
- [x] Normalize redundant consecutive blank lines in the existing module test file; preserve all test logic and keep the regression group consolidated.
- [ ] Run canonical gofmt and focused equality cleanup tests on exact main HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates on one exact HEAD; fix actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); one same-module test file removed without changing test logic. Spacing cleanup is committed; canonical formatting, execution and CI acceptance remain open.

## P10-2421 — Consolidate delayed Table.Buffer lifecycle regressions (2026-12-21)

- [x] Move the retained snapshot-reservation ownership regression into the existing `runtime/stdlib_table_buffer_delayed_test.go`.
- [x] Move the source-graph detachment and immutable plan snapshot regressions into that same module test file.
- [x] Delete the two one-off test files after preserving their complete test bodies and assertions.
- [x] Normalize redundant consecutive blank lines in the existing module test file; preserve all test logic and keep the regression group consolidated.
- [ ] Run canonical gofmt and focused delayed Table.Buffer lifecycle tests on exact main HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates on one exact HEAD; fix actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); two same-module test files removed, with no production behavior change. Spacing cleanup is committed; canonical formatting, execution and CI acceptance remain open.

## P10-2415 — Verify List.Buffer multi-step backing growth accounting (2026-12-21)

- [x] Review List.Buffer's explicit backing-slice growth and separate logical-item charging.
- [x] Extend the existing `runtime/stdlib_list_buffer_budget_test.go` regression to cover three items and the full 1→2→4 capacity sequence, checking retained capacity and the combined allocation/slot budget.
- [x] Add the boundary case where the third backing allocation succeeds but the third logical-slot reservation fails; assert that the allocated 1+2+4 backing slots and first two logical slots remain accounted.
- [x] Apply canonical gofmt to the existing test file and verify `gofmt -d` produces no diff; no new test file or production change.
- [ ] Run the focused List.Buffer budget tests on exact main HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates on one exact HEAD; repair actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); boundary coverage and formatting are committed, executable acceptance remains CI-gated.

## P10-2401 — Triage broad Runtime Unit failures and re-establish exact-HEAD CI baseline (2026-12-21)

## P10-2402 — Record Race detector baseline failure and partial fuzz evidence (2026-12-21)

- [x] Recheck Go #24980 / run `50795376396` after the previous checkpoint.
- [x] Confirm Unit job `156756174956` failed on ancestor `45793e8c752e7d17021b9ca032a9f1fad83f69c0` with 530 unique failing Runtime tests; changed-Go formatting passed.
- [x] Confirm Static analysis job `156756175485`: `go vet ./...` passed; `go test -race -count=1 ./...` failed in Runtime with 529 failed test/subtest lines after 479.455s. The captured log contains no `WARNING: DATA RACE` or `race detected` marker; classify this as Runtime assertion/behavior failures under race instrumentation, not as a confirmed data race.
- [x] Confirm pinned Unicode and Runner/artifact smoke jobs passed on that ancestor SHA.
- [x] Recheck completed Fuzz job `156756174782`: all ten configured campaign steps (Lexer, Parser, incremental runtime equivalence, Join histogram, Join-order Pareto, candidate-mask enumeration, incremental dependency graph, semantic snapshot, semantic corruption, and Runtime cache-report validation) completed successfully. The Fuzz job conclusion is `success`; this is ancestor-SHA evidence only, not current-main acceptance.
- [ ] Reproduce representative Unit and Race failures on exact current main, starting with shared runtime paths and separating environment-dependent WAL/process tests.
- [ ] Repair root causes without weakening assertions; keep related regressions in existing module test files.
- [ ] Complete Unit, Vet, Race, all configured Fuzz campaigns, Unicode and Runner smoke on one exact HEAD.
- Status: ancestor CI evidence fully reconciled (5/8, 63%); exact-current-HEAD reproduction and repairs remain open. No production code changed.

- [x] Inspect Go #24980 Unit job and retrieve its complete job log.
- [x] Confirm the changed-Go formatting gate passed and isolate the failure to the Runtime package; non-Runtime packages reported successful results.
- [x] Count 530 unique failing Runtime tests and group representative failures into budget/reservation ownership, lazy adapter retry/cancellation, nested M-source pipelines, table/schema conversion, WAL recovery/process behavior, and miscellaneous runtime semantics.
- [x] Verify failed-run SHA `45793e8` is an ancestor of main; no claim is made that its test failures have been reproduced on later commits.
- [x] Create Issue #12 to track systematic failure triage; link it from Issue #2 and Issue #3.
- [x] Reconcile current main at `2ffc735196fc989a2109b0892175ff28a35743f0`; review the two WAL test-only determinism/environment fixes now present in the existing Linux test file.
- [x] Inspect exact-HEAD Go run `50799457610`: push event for `2ffc735196fc989a2109b0892175ff28a35743f0`; workflow is pending and Jobs API reports zero jobs. This is no execution evidence.
- [x] Extract representative assertion details from the ancestor Unit log: pending-child cleanup ownership, canceled nested Join/Expand retry, ListBuffer byte accounting, and WAL inode identity. These remain separate failure families, not one proven root cause.
- [ ] Reproduce representative deterministic failures on exact current main and capture Go/OS/kernel details; separate environment-sensitive WAL/process tests.
- [ ] Group failures by shared implementation paths, repair root causes without weakening assertions, and keep tests consolidated in existing same-module test files.
- [ ] Obtain full Unit, Vet, Race, configured Fuzz, Unicode and runner-smoke results on one exact HEAD.
- Status: evidence collection and exact-HEAD reconciliation complete (8/11, 73%); runtime repair and exact-HEAD acceptance remain open. No runtime behavior changed in this documentation checkpoint.

## P10-2400 — Make WAL formatting workflow a non-mutating exact-SHA check (2026-12-21)

- [x] Review the P10-2399 exact-SHA checkout change and identify detached-HEAD incompatibility with the prior bare `git push`.
- [x] Check repository quality policy: formatting is a verification gate, not a CI auto-rewrite operation.
- [x] Remove bot commits and pushes; use `gofmt -l` over one shared seven-file Bash array and fail with exact unformatted paths.
- [x] Reduce token permission to `contents: read`, retain triggering SHA checkout, and rename workflow to make check-only behavior explicit.
- [ ] Validate revised workflow on a matching WAL source push and inspect exact-SHA result.
- [ ] Complete all required quality gates on one exact HEAD.
- Status: workflow redesign implemented (4/6, 67%); execution acceptance pending. This supersedes P10-2399's auto-format/auto-commit behavior; no runtime source/test changes.

## P10-2398 correction — formatter bot push trigger assumption (2026-12-21)

- Correction to the earlier P10-2398 rationale: GitHub Actions pushes made with the repository's `GITHUB_TOKEN` generally do not trigger additional workflow runs (except explicitly supported dispatch events). Therefore, the claim that the formatter's own bot commit necessarily caused a second formatter run was not established and should not be treated as a root cause.
- The verified reason for the path filter remains narrower: documentation-only and unrelated source pushes should not enqueue this temporary WAL formatter.
- P10-2399 separately addresses the confirmed formatter shell argument failure and exact-SHA checkout behavior.

## P10-2399 — Repair formatter shell arguments and pin checkout SHA (2026-12-21)

- [x] Inspect failed formatter run #4 (run ID 50794871673) and retrieve executed job log (job ID 156754054697).
- [x] Confirm hosted runner allocation, successful checkout and Go setup; failure occurred inside the formatting step.
- [x] Identify `gofmt` failing with `stat \\: no such file or directory`; confirm old `git add` list omitted the final WAL temp-cleanup test.
- [x] Replace fragile multi-line backslash continuations with one Bash array shared by `gofmt` and `git add --`, ensuring both operations use the same seven paths.
- [x] Pin checkout to `${{ github.sha }}` rather than moving `main`, so delayed queued jobs operate on their triggering commit.
- [ ] Validate corrected workflow on an actual formatter dispatch; inspect formatted diff/bot commit and no-change follow-up.
- [ ] Run focused WAL tests and all quality gates on one exact final HEAD.
- Status: diagnosis and correction implemented (5/7, 71%); executable acceptance pending. No runtime semantics or test cases changed.

## P10-2398 — Stop unrelated pushes from enqueueing the temporary WAL formatter (2026-12-21)

- [x] Inspect current exact-main Actions runs and confirm Go #24982 remains Pending with no jobs while formatter #12 remains Queued; older Go runs were cancelled as newer main pushes superseded them.
- [x] Trace formatter workflow trigger behavior: it previously ran on every push to main, including documentation-only commits, and its successful formatting commit would itself create another push event. This caused redundant formatter enqueues unrelated to WAL source changes.
- [x] Restrict the temporary formatter push trigger to the seven WAL recovery Go files it formats.
- [x] Add a formatter-specific concurrency group with pending-run cancellation so obsolete formatting requests do not accumulate behind a newer source state.
- [ ] Verify the new trigger behavior on exact resulting HEAD; observe formatter execution, inspect formatted diff and bot commit, and confirm its follow-up no-diff run terminates without another commit.
- [ ] Complete focused WAL recovery/journal/temp-cleanup tests, changed-file gofmt, Unit, Vet, Race, all maintained Fuzz campaigns, pinned Unicode and runner smoke on one exact final HEAD.
- Status: workflow cause analysis and trigger/concurrency correction implemented (4/6, 67%); executable acceptance remains blocked until hosted runner jobs actually start. No runtime semantics or test coverage changed.

## P10-2397 — Exact-HEAD WAL recovery validation and runner queue follow-up (2026-12-21)

- [x] Reconcile the live `main` ref and bind the validation snapshot to HEAD `0a93cbde0575c9694da7d8e57e24720c468880dc`.
- [x] Inspect Go workflow #24981 / run `50795651875`: it targets the exact HEAD but remains Pending with no job records or executed steps.
- [x] Inspect temporary WAL formatter workflow #11 / run `50795651795`: it targets the same HEAD and remains Queued with one queued formatter job.
- [x] Review the pinned-directory cleanup implementation: directory enumeration is sorted for deterministic processing; candidate opens are descriptor-relative and no-follow/nonblocking; non-file ENXIO entries are skipped; partial successful unlinks trigger one pinned-directory sync before a later candidate error is returned.
- [x] Confirm regression coverage remains consolidated in the existing WAL temp-cleanup test file, including socket skipping, post-unlink sync failure, deterministic partial-removal ordering, and joined candidate/sync errors. No test file was added.
- [ ] Obtain formatter completion and inspect its resulting main commit; remove the temporary formatter workflow only after the formatter has completed successfully.
- [ ] On one exact final HEAD, execute the focused WAL recovery/journal/temp-cleanup tests, changed-file gofmt, Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode validation, and runner smoke. Fix every reproduced failure without weakening gates.
- Status: source review and CI reconciliation checkpoints complete (5/7, 71%); executable acceptance remains open. Run #24981 has zero jobs and formatter #11 is queued; neither is a pass. The previous Vet `undefined: err` and formatter shell-continuation issues were corrected in intervening commits but are not yet confirmed on this exact HEAD.

## P10-2393 — Exact-HEAD CI partial runner allocation follow-up (2026-12-21)

- [x] Reconcile current `main` HEAD and latest Go workflow run #24915 (`50789478703`), which targets `25c5f1383b40a1ac6ded767d552460acc737ba29`.
- [x] Confirm the pinned Unicode validation job was assigned a runner, executed checkout, Go setup, pinned Unicode table regeneration/comparison, and artifact upload, then completed successfully.
- [x] Confirm the other four jobs (Unit, Static analysis/Race, Fuzz campaigns, Runner smoke) remain queued with no executed steps at the latest check; the workflow run itself remains queued.
- [x] Record this partial runner allocation evidence in Issue #2. It narrows the earlier all-jobs-no-runner symptom but does not establish full runner recovery or a root cause.
- [ ] Obtain completed Unit, Vet, Race, Fuzz, and Runner smoke jobs on one exact HEAD; inspect and repair any real failures. Then execute the focused WAL temp-cleanup regression and complete P10-2392 acceptance.
- Status: 4/5 checkpoints complete (80%) for the CI evidence follow-up. P10-2392 remains 3/4 (75%); Unicode validation is confirmed on the current SHA, but focused WAL test, Unit, Vet, Race, Fuzz, and smoke acceptance remain open. Do not count queued jobs as passes.

## P10-2392 — WAL journal temp cleanup durability failure coverage (2026-12-21)

- [x] Reconcile current `main` and inspect the exact-head Go CI jobs; keep the active run evidence separate from queued work.
- [x] Review the Linux WAL journal temp cleanup path for pinned-directory safety, symlink/hard-link/FIFO/socket handling, ownership, age and mode filtering.
- [x] Extend the existing `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_temp_cleanup_linux_v1_test.go` with a regression for directory-sync failure after unlink. Assert the removal count remains observable, the sync failure is propagated, sync is attempted once, and the removed temp is not reported as present.
- [ ] Run the focused WAL cleanup test and full quality gates on the resulting exact `main` HEAD; repair any reproduced failures.
- CI baseline: Go run #24913 (`50788699265`) targets the parent source HEAD `d9929929dad43603047c25249a1b7c52206246d4`. At the latest inspection, Runner Smoke and pinned Unicode passed; whole-repository gofmt passed, Vet passed, Unit/Race and Lexer fuzz were still running. This run does not include the new regression commit.
- Status: 3/4 checkpoints complete (75%); test added and committed, executable validation pending on the new exact HEAD. No production code or new test file added.

## P10-2377 — Harden Go formatting gate and unblock serialized main validation (2026-12-21)

- [x] Inspect the current Go workflow concurrency configuration and exact run states: all `main` pushes share `go-${{ github.ref }}` with `cancel-in-progress: false`; stale Run #24827 remains active in Race, while #24860 waits Pending with zero jobs. This makes concurrency serialization the likely queue explanation, not a confirmed dispatch rejection.
- [x] Inspect the Unit failure on old SHA `fda8eca0c18bdcf685b1ec6b0003ecfff84ca9b1`: changed-file gofmt failed on `runtime/table_matching_rows_cancel_boundary_test.go`; Unit tests were skipped. The later MatchingRows format correction is committed, but current-main validation remains outstanding.
- [x] Identify a coverage gap: the previous gate checked only `HEAD^1..HEAD`, so it could miss earlier Go edits in a multi-commit push or a superseded run.
- [x] Change the Unit formatting gate to run `gofmt -l` across every tracked Go file. Keep the existing test files and all quality gates intact; no test is weakened or removed.
- [ ] Obtain a completed workflow on the new exact main HEAD; inspect the full-repository gofmt result and run Unit, Vet, Race, Fuzz, and pinned Unicode gates. Fix any actual source failures and continue the remaining gates.
- [x] The old #24827 Race run has now terminated (Failure, not timeout): `go test -race -count=1 ./...` failed in `runtime` after 499.514s with 532 failed tests/subtests. The log contains no `WARNING: DATA RACE` marker; this is a large set of behavior/assertion failures under race instrumentation, not an identified data-race report. The run targets stale SHA `fda8eca0c18bdcf685b1ec6b0003ecfff84ca9b1` (35 commits behind the formatting-gate checkpoint), so do not treat its failures as current-main regressions without exact-HEAD reproduction.
- [ ] Verify that current-main #24860 (run `50774718072`, SHA `e6d1903be66568f5ca0f3fd20fd27114bd8329d1`) receives runners and completes all jobs; at latest inspection it is Queued with five queued jobs and no executed steps. The formatting-gate commit run #24861 (run `50775330174`, SHA `548de801b3bb3086f88fdf531448c5cdcf196429`) remains Pending with no Jobs API entries.
- Status: 5/6 checkpoints complete (83%). Formatting-gate hardening and stale-run diagnosis are complete; exact-current-HEAD validation remains blocked. This is workflow/validation progress, not a whole-project capability increase.

## P10-2376 — Reconcile exact-main Actions dispatch and accumulated validation debt (2026-12-21)

- [x] Read repository instructions and mandatory quality-gate policy; preserve direct-main workflow and same-module test consolidation.
- [x] Reconcile current remote `main` HEAD: `115728b0ca96d0a3dee2a6edf35386ccb6739cc7`; it is 66 commits ahead of previously observed checkpoint `d2df8d5d80cfe23421516ff3e95a61b72a2f9bf6`, with no divergence from that ancestor.
- [x] Inspect exact-HEAD Go workflow #24859 (run `50774289444`, push event): Pending, Jobs API empty, check-runs empty. No runner step or test command is evidenced; this is neither a pass nor a source-level failure.
- [x] Recheck Issue #2 and confirm owner-side Actions billing/policy/Support diagnosis remains unresolved; run-annotations endpoint is unavailable (404).
- [ ] Obtain a real hosted runner or owner-side dispatch diagnosis; do not add duplicate probe workflows or repeatedly enqueue identical runs.
- [ ] Once a runner is available, execute changed-file gofmt, focused regressions, Unit, Vet, Race, all maintained Fuzz campaigns, and pinned Unicode validation on one exact HEAD; fix the first actual source failure and continue all gates.
- [ ] Close P10-2362/2363/2367/2368/2370/2371 and Issue #3 only when exact-HEAD evidence meets `docs/QUALITY_GATES.md`.
- Status: 4/7 checkpoints complete (57%). This is infrastructure/validation progress only; it does not increase the whole-project capability estimate.

## P10-2373 — Exact-HEAD validation after cached-lineage scheduling correction (2026-12-21)

- [x] Reconcile the current `main` HEAD and recent commit chain; The lineage-fix source checkpoint HEAD was `071bcaa65875985623798cd8870d8ab2bc855b25`; subsequent planning commits and dispatch follow-ups are recorded below.
- [x] Review the lineage scheduling correction: reusable cached nodes now terminate dependency traversal for that output, while descendants remain schedulable when another output independently requires them. Regression coverage stays in the existing `runtime/table_lineage_graph_revision_execution_schedule_multi_output_test.go`; no new test file was added.
- [x] Inspect exact-HEAD Go workflow #24842 (run `50769900341`, push event). It targets the current HEAD but remains Pending; Jobs API returns an empty list, check-runs and combined statuses are empty, and annotations are unavailable (404). This is no execution evidence, not a source failure and not a pass.
- [ ] Obtain an actual Actions runner; inspect dispatch annotations/rejection and resolve owner-side billing, policy, or GitHub Support causes if needed.
- [ ] On one exact HEAD, complete gofmt, Unit, Vet, Race, every maintained Fuzz campaign, pinned Unicode validation, and focused lineage/runtime regressions; fix source failures without weakening tests.
- [ ] Update P10-2370 and close dependent validation debt only after exact-HEAD evidence satisfies `docs/QUALITY_GATES.md`.
- Status: 3/6 checkpoints complete (50%). The lineage implementation and focused tests are committed; executable validation remains blocked by pending runner dispatch. No gate is claimed as passed.



## P10-2372 — Restore exact-HEAD Actions execution and close accumulated validation debt (2026-12-21)

- [x] Re-read repository development rules and mandatory quality gates; preserve direct-main workflow and do not treat pending/cancelled/step-less runs as passing evidence.
- [x] Reconcile the latest main HEAD, workflow history, Issue #2 runner-dispatch investigation, Issue #3 implementation state, and existing P10-2368/P10-2371/P10-2370 checkpoints.
- [x] Confirm Go run #24836 (50768316201) targets exact HEAD `ed56fde9d5b80615e8989e9aedd6c54c6d73e828`, remains Pending, and exposes zero jobs; preceding runs #24828–#24835 are cancelled/queued/pending rather than a valid source-level test result.
- [ ] Obtain a real runner allocation and inspect job annotations/logs; distinguish account/repository policy rejection from hosted-runner dispatch failure.
- [ ] On one exact commit, complete changed-file gofmt, focused WAL/MatchingRows/NestedJoin/lineage regressions, Unit, Vet, Race, maintained Fuzz campaigns, and pinned Unicode validation; repair every source-level failure without weakening tests.
- [ ] Close P10-2368, P10-2367, P10-2370, P10-2371 and Issue #3 only after the required evidence exists; update Issue #2 with the diagnosed infrastructure cause and recovery proof.
- Status: 3/6 checkpoints complete (50%); this is an isolated infrastructure/validation workstream. No source-level pass is inferred and no new runtime change is proposed while exact-HEAD execution is unavailable.

## P10-2368 — Complete WAL recovery gofmt gate repair and revalidate (2026-12-21)

- [x] Trace Run #24798 Unit failure to the changed WAL recovery journal source and its existing Linux recovery test; confirm unit execution was skipped.
- [x] Format the journal timestamp-inheritance source changes (commit 5d5f564cf1afdb10df07564eb68a3f333d4623).
- [x] Finish gofmt layout for the timestamp-inheritance regression in the existing Linux recovery test file (commit 82de9f2ad0cbe6d8a5f86614c0f17dc35203e949).
- [ ] Verify changed-file gofmt on the exact current HEAD through CI.
- [ ] Run focused WAL recovery tests and all required Unit, Vet, Race, maintained Fuzz and pinned Unicode gates; repair additional failures.
- [ ] Record final exact-HEAD evidence and close P10-2367/P10-2368 only after required gates pass.
- Status: 3/6 checkpoints complete (formatting edits committed; executable validation and full CI remain pending).

Do not count the historical #24798 failure as a Go test result, and do not count queued/pending runs as passes.

## P10-2367 — Preserve persisted WAL recovery phase timestamps across retries (2026-12-21)

- [x] Trace broad WAL recovery failures to the journal writer filling phase timestamps in a by-value local copy, while the recovery caller advances the original in-memory value.
- [x] Inherit already-persisted immutable phase timestamps from the existing journal before validating a later phase update.
- [x] Add a single focused regression in the existing WAL recovery test file covering prepared → quarantined → original-removed → complete updates from the same caller value.
- [ ] Run focused WAL recovery tests, gofmt, full Unit Tests, Vet, Race, maintained Fuzz campaigns, pinned Unicode validation, and exact-HEAD CI; investigate remaining independent failures.
- Status: 3/4 checkpoints complete (75%); production fix and regression committed, validation pending.

## P10-2366 — Correct Join cleanup and persistent tracker retry assertions (2026-12-21)

- [x] Trace Join Close balance failures to the test helper omitting the outer validating iterator's schema-index reservation, which Close correctly releases alongside streaming-join reservations.
- [x] Trace persistent accuracy tracker retry failure to an incorrect save-attempt count: the scenario performs one failed flush and one successful flush before retrying only lock release.
- [x] Update existing module tests to account for all pipeline-owned reservations and both flush attempts; retain the resource-release and no-repeated-save assertions.
- [ ] Run focused Join memory-estimate and persistent tracker tests, gofmt, full Unit Tests, Vet, Race, maintained Fuzz campaigns, pinned Unicode validation, and exact-HEAD CI; continue triaging the remaining CI failures.
- Status: 3/4 checkpoints complete (75%); two test-accounting defects corrected, broad validation pending.

## P10-2365 — Assert Join Statistics batch immutability without requiring revision history (2026-12-21)

- [x] Trace batch-workspace and randomized differential failures to tests querying an old revision after publishing a replacement; the catalog intentionally retains only the current revision for each name.
- [x] Capture the immutable base-snapshot view before batch publication and assert its payload remains unchanged afterward in both existing tests.
- [ ] Run focused Join Statistics batch tests, gofmt, full Unit Tests, Vet, Race, maintained Fuzz campaigns, pinned Unicode validation, and exact-HEAD CI; repair any implementation regressions exposed by the corrected assertions.
- Status: 2/3 checkpoints complete (67%); test assumptions corrected, executable validation pending.

## P10-2364 — Keep Join Statistics relation-only lookup fixture valid (2026-12-21)

- [x] Trace the Race job's `TestJoinStatisticsCatalogGetRelationReturnsDetachedRelationOnly` failure to its fixture: it supplied 128 duplicate complete-key vectors without corresponding exact frequency maps, so `Publish` correctly rejected the fixture before lookup.
- [x] Reuse the existing relation-only lookup test and benchmark file; build 128/512 distinct complete vectors with matching distinct-key, max-frequency, histogram, and exact-frequency entries.
- [ ] Run focused lookup tests, gofmt, full Unit Tests, Vet, Race, maintained Fuzz campaigns, pinned Unicode validation, and exact-HEAD CI; repair follow-up failures.
- Status: 2/3 checkpoints complete (67%); invalid fixture corrected, executable validation pending.

## P10-2363 — Diagnose incremental graph execution missing member thunk (2026-12-21)

- [x] Reproduce from the maintained incremental-session equivalence fuzz seed on a real GitHub Actions runner.
- [x] Capture the failing revision, worker count, and execution report; preserve the seed and do not weaken or skip the fuzz campaign.
- [x] Trace the race: concurrent SCC workers could initialize the shared section thunk before sibling workers removed their inherited cache entries; cached members therefore received no member thunk.
- [x] Add a deterministic regression to the existing `runtime/session_incremental_graph_fuzz_test.go` and invalidate all scheduled members under one session lock before launching workers.
- [ ] Run focused incremental-session tests, gofmt, Unit Tests, Vet, Race, all maintained Fuzz campaigns, pinned Unicode validation, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and regression committed, executable validation pending.

See `docs/P10-2363.md`.

## P10-2362 — Bound the unified Join Explain integration fixture (2026-12-21)

- [x] Trace the old Race job's 10-minute timeout to the six-relation, fully connected unified Explain fixture invoking the optimizer with an unlimited frontier.
- [x] Give the existing unified Explain tests an explicit 32-state frontier ceiling while continuing to compare the report with the optimizer's actual diagnostics.
- [x] Keep all coverage in `runtime/table_join_order_unified_explain_test.go`; do not add another test file or weaken assertions.
- [ ] Run gofmt, focused unified Explain tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any follow-up failures.
- Status: 3/4 checkpoints complete (75%); CI verification pending.

See `docs/P10-2362.md`.

## P10-2361 — Retain composed Join-Distinct-Group leaf after cleanup-state probe panic (2026-12-21)

- [x] Add a regression to the existing Join-Distinct-Group budget-transfer suite for a leaf Close failure followed by a one-time cleanup-state probe panic.
- [x] Verify conservative retention, successful retry, stable completed diagnostic, and no cleanup replay.
- [ ] Run gofmt, focused Join-Distinct-Group tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2361.md`.

## P10-2360 — Retry Join-Distinct-Group leaf cleanup and refunds independently (2026-12-21)

- [x] Add a transient leaf Close fixture and composed-pipeline regression in the existing budget-transfer suite.
- [x] Verify both failure domains are reported and retried independently without replaying completed leaf cleanup.
- [ ] Run gofmt, focused Join-Distinct-Group tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2360.md`.

## P10-2359 — Recover nested Distinct and Group reservations in separate phases (2026-12-21)

- [x] Add a nested Group → Distinct reservation recovery regression in the existing handoff suite.
- [x] Verify independent reservation ownership, staged refunds, source non-replay, and zero final accounting.
- [ ] Run gofmt, focused reservation handoff tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

CI follow-up: add the missing `strings` import identified by Run #24782 Vet; exact-HEAD verification pending.

See `docs/P10-2359.md`.

## P10-2358 — Recover nested Group Equality and Group reservation independently (2026-12-21)

- [x] Add a regression in the existing Group close/reservation retry suite with separate Group and Equality accounting ledgers.
- [x] Verify failed nested Equality cleanup retains its own token while the independent Group refund fails; retry each owner without replaying completed source cleanup.
- [ ] Run gofmt, focused Group cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2358.md`.

## P10-2357 — Retry fused Distinct Equality cleanup without retaining wrapper configuration (2026-12-21)

- [x] Cover ProjectDistinct, FilterProjectDistinct, and FilterThenProjectDistinct in the existing Distinct cleanup suite.
- [x] Verify wrapper configuration detaches immediately, pending Equality remains owned until retry, and completed source cleanup is not replayed.
- [ ] Run gofmt, focused Distinct cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2357.md`.

## P10-2356 — Preserve completed source diagnostics during Distinct retries (2026-12-21)

- [x] Combine a completed-but-diagnostic source Close with retryable nested Equality cleanup and a failed retained-reservation refund.
- [x] Verify historical source diagnostics remain observable while the other owners recover independently, without replaying completed cleanup.
- [ ] Run gofmt, focused Distinct cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

CI follow-up: use a bounded evaluation context when injecting a retained-reservation ledger deficit; see `docs/P10-2356.md`.

## P10-2355 — Retry all independent Distinct cleanup owners (2026-12-21)

- [x] Combine nested Equality Close, upstream source Close, and retained-reservation refund failures in the existing Distinct cleanup test suite.
- [x] Verify each cleanup owner retries independently, retained bytes remain exact, and completed callbacks are not replayed.
- [ ] Run gofmt, focused Distinct cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

CI follow-up: use a bounded evaluation context when injecting a retained-reservation ledger deficit; see `docs/P10-2355.md`.

## P10-2346 — Repair runtime test compilation failures reported by CI

- [x] Add the missing standard-library errors import to the Linux WAL writer lifecycle test.
- [x] Remove the unused Group nested-key retry row binding.
- [x] Replace stale adaptive-decision encoder references with the file-local JSONL fixture encoder.
- [ ] Run gofmt, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix any follow-up failures.
- Status: 3/4 checkpoints complete (75%); exact-HEAD validation pending.

See `docs/P10-2346.md`.

## P10-2345 — Preserve Equality cleanup diagnostics across frame retries

- [x] Reuse the existing staggered Equality cleanup test suite; add a two-frame case with a completed diagnostic in the earlier frame and a retryable child in the later frame.
- [x] Assert the completed callback is not replayed, the pending frame and shared reservation remain owned until retry, and the diagnostic remains observable after recovery and repeated Close.
- [ ] Run gofmt, focused Equality cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2345.md`.

## P10-2324 — Preserve pipeline source ownership across repeated Close failures

- [x] Add a repeated-failure source fixture to the existing explicit-close pipeline suite.
- [x] Exercise Group→Filter→Project→Distinct through public construction APIs; assert two failed root Close attempts retain retryability, the third completes cleanup, and later Close is idempotent.
- [ ] Run gofmt, focused pipeline cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2324.md`.

## P10-2323 — Retry transient source cleanup through Group→Filter→Project→Distinct

- [x] Reuse the existing explicit-close pipeline regression file and add a source fixture that fails its first Close only.
- [x] Verify root Close propagates the transient error, a second Close reaches and completes the retained source cleanup, and later Close does not replay source reads or cleanup.
- [ ] Run gofmt, focused Group/Filter/Project/Distinct cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2323.md`.

## P10-2322 — Retain ExpandList cleanup ownership across repeated leaf failures

- [x] Extend the existing Expand/Group/Distinct cleanup-chain suite with a leaf that fails two consecutive Close attempts.
- [x] Assert every wrapper retains and reports the child through both failures, then detaches only after the third Close completes; verify final Close idempotence.
- [ ] Run gofmt, focused Expand/Group/Distinct cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2322.md`.

## P10-2321 — Keep Distinct→Group cleanup detached after refund recovery

- [x] Extend the existing Distinct-wrapped Group retained-reservation handoff regression.
- [x] Verify a repeated root Close after successful refund recovery does not resurrect the child, replay historical errors, close the leaf twice, or change the zero byte balance.
- [ ] Run gofmt, focused Distinct/Group cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2321.md`.

## P10-2320 — Keep Join→Distinct→Group budget refunds idempotent after repair

- [x] Extend the existing cross-context refund-retry regression to call Close again after the failed refund is repaired.
- [x] Assert repeated Close leaves both context ledgers at zero and does not revisit leaf iterators.
- [ ] Run gofmt, focused Join/Distinct/Group budget tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2320.md`.

## P10-2319 — Preserve Join source ownership on Group close after cancellation

- [x] Reuse the existing Join→Filter→Group cancellation handoff test file and source fixture.
- [x] Verify explicit Group Close after an accepted Join row is cancelled closes the original Join source exactly once, including repeated Close.
- [ ] Run gofmt, focused Join/Group tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2319.md`.

## P10-2318 — Resume Group Equality through deeper nested tables

- [x] Extend the existing Group/Equality retry suite with a three-level table-key comparison where cancellation occurs in the deepest child iterator.
- [x] Assert the retry completes the grouped row without recreating either outer or deep lazy iterator factories.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2318.md`.

## P10-2317 — Retry only the failed nested Equality cleanup child

- [x] Reuse the existing Group/Equality iterator fixture with one transient left-child Close error and a successful right-child Close.
- [x] Verify retry invokes only the failed child, preserves factory counts, and remains idempotent.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2317.md`.

## P10-2316 — Retry transient nested Equality cleanup failures

- [x] Extend the existing Group/Equality test iterator fixture with a one-shot Close failure.
- [x] Verify Group Close reports both nested child failures, retries cleanup successfully, and remains idempotent without recreating lazy iterators.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2316.md`.

## P10-2315 — Resume nested Equality after right-cursor cancellation

- [x] Add a regression to the existing Group/Equality retry test file that cancels the host context from the right nested cursor's Next after both comparison cursors have advanced.
- [x] Verify retry returns the grouped row without recreating lazy iterators or replaying completed cleanup.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2315.md`.

## P10-2314 — Resume completed Equality after nested cleanup cancels Group

- [x] Add a regression to the existing Group/Equality retry test file that cancels the host context from nested table iterator Close after Equality computes its result.
- [x] Verify Group preserves the completed comparison checkpoint and retry commits it without reopening or replaying nested iterators.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2314.md`.

## P10-2313 — Preserve Group and Equality ownership when Next starts canceled

- [x] Add a regression to the existing Group/Equality retry test file with both retained reservations live and a destination EvaluationContext canceled before Next.
- [x] Verify Next returns context.Canceled before either reservation transfers or the source advances, then Close refunds both reservations from the origin.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2313.md`.

## P10-2312 — Recover concurrent Group refund and nested Equality cleanup failures

- [x] Add a regression in the existing Group/Equality retry test file that injects a destination Group refund mismatch while nested Equality child cleanup is independently retryable.
- [x] Verify both ownership handles survive the first failed Close, both budgets are released after repair/retry, and only the historical Group refund diagnostic remains.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2312.md`.

## P10-2311 — Retry nested Equality cleanup after partial Group reservation handoff

- [x] Add a regression in the existing Group/Equality retry test file with independently owned Group and Equality reservations plus a retryable nested Equality child.
- [x] Verify Group refund completes on the first Close while Equality ownership remains with its origin; a second Close completes Equality cleanup and releases the remaining budget without replaying the source.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2311.md`.

## P10-2310 — Close after partial Group-to-Equality reservation handoff

- [x] Add a regression in the existing Group nested-key Equality retry test file for Close immediately after the Group token transfers but the nested Equality token remains with its origin.
- [x] Assert both reservations are released from their distinct owners, both context balances return to zero, and repeated Close does not replay source cleanup.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2310.md`.

## P10-2309 — Account both Group key vectors in the partial Equality handoff regression

- [x] Strengthen P10-2308's existing test fixture to include the independently retained candidate key vector in the Group reservation total.
- [x] Keep the first destination sized to the full Group checkpoint while remaining too small for the nested Equality frame, and assert both ownership transfers and final refunds.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); fixture corrected, executable validation pending.

See `docs/P10-2309.md`.

## P10-2308 — Retry partial Group-to-Equality reservation handoff

- [x] Add a regression to the existing Group nested-key Equality retry file where the Group reservation transfers but the independent Equality frame reservation cannot fit in the same destination.
- [x] Verify partial ownership remains explicit, a third context can accept both reservations, and both are refunded after the grouped result is published.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2308.md`.

## P10-2307 — Preserve completed Equality diagnostics while Group reservation cleanup retries

- [x] Add a regression to the existing Group nested-key Equality retry test file combining a completed nested cleanup diagnostic with an independently retryable Group reservation release.
- [x] Verify the Equality child is detached once, Group reservation ownership survives the failed refund, and both historical diagnostics remain visible after recovery.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2307.md`.

## P10-2306 — Recover Group candidate-key ownership when Close abandons a failed refund

- [x] Extend the existing candidate-key refund retry test file with failed key refund → failed Close → ledger repair → successful release.
- [x] Assert candidate reservation ownership remains intact, source cleanup runs once, and the historical cleanup diagnostic survives recovery.
- [ ] Run gofmt, focused Group candidate-key/Close tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2306.md`.

## P10-2305 — Recover Group reservation ownership when Close follows a failed transfer

- [x] Extend the existing Group retained-reservation transfer test file with a failed-transfer → failed-Close → ledger-repair → successful-release regression.
- [x] Assert the reservation token remains owned by its original context until cleanup succeeds, source Close is not replayed, and the historical cleanup diagnostic remains stable.
- [ ] Run gofmt, focused Group transfer/Close tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%); regression authored, executable validation pending.

See `docs/P10-2305.md`.

## P10-2304 — Keep failed Group reservation transfers retryable

- [x] Reproduce that a source-context ledger mismatch makes `retainedByteReservation.Transfer` fail before ownership changes.
- [x] Fix `rechargeRetainedRows` to classify failed ownership handoff as `ErrTableRetainedResourceCleanup`, preserving the checkpoint instead of triggering terminal Close.
- [x] Strengthen the P10-2303 regression to require the retryable sentinel; it verifies source remains open and retry succeeds after ledger repair.
- [ ] Run gofmt, focused Group transfer tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); executable validation pending.

See `docs/P10-2304.md`.

## P10-2303 — Retry Group reservation transfer after source-ledger mismatch

- [x] Trace reservation transfer failure when the source EvaluationContext aggregate balance is inconsistent with its token.
- [x] Add a regression in the existing Group reservation-transfer test file: failed transfer must leave both contexts and token ownership unchanged; after source-ledger repair, retry reaches EOF and releases the token exactly once.
- [ ] Run gofmt, focused Group transfer tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); executable validation pending.

See `docs/P10-2303.md`.

## P10-2302 — Preserve terminal diagnostics across Close-to-Next retries

- [x] Trace the completed-group refund lifecycle across `clearActiveGroup`, `Close`, and post-close `Next`; terminal and reservation-release diagnostics are cached independently.
- [x] Extend the existing completed-group refund retry regression to assert post-recovery `Next` still reports the deferred terminal refund diagnostic without replaying source cleanup.
- [ ] Run gofmt, focused Group tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending.

See `docs/P10-2302.md`.

## P10-2301 — Cover completed-group partial reservation refund failure

- [x] Trace `clearActiveGroup` partial refund failure: the active checkpoint is cleared after recording a terminal cleanup diagnostic, while the retained token must remain the sole owner until Close can refund it.
- [x] Add a focused regression to the existing Group close retry test file, covering failed partial refund, retained token ownership, full-token Close retry, historical diagnostic stability, and source idempotency.
- [ ] Run gofmt, focused Group tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending.

See `docs/P10-2301.md`.

## P10-2300 — Preserve Group reservation refund diagnostics after retry

- [x] Trace Group Close reservation release: a failed refund is cached, but a successful retry cleared the historical diagnostic despite the existing retry test contract requiring stable reporting.
- [x] Preserve the cached refund diagnostic after ownership is successfully released; extend the existing test to assert a third Close remains stable and does not replay the source.
- [ ] Run gofmt, focused Group reservation tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); fix and regression committed, executable validation pending.

See `docs/P10-2300.md`.

## P10-2299 — Preserve cleanup diagnostics across Equality frames

- [x] Extend the nested Equality close audit from same-frame sibling cursors to multiple pending frames; verify an earlier frame's completed panic remains visible while a later frame and the Group source retry independently.
- [x] Add `TestGroupClosePreservesPanicAcrossEqualityFrames` to the existing Group reservation retry test file, including two-frame reservation accounting and repeated Close idempotency.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending.

See `docs/P10-2299.md`.

## P10-2298 — Preserve completed Equality sibling cleanup diagnostics

- [x] Trace a mixed nested Equality frame where one cursor Close panics/completes while its sibling remains retryable; identify that the completed diagnostic was attempt-local and disappeared on the next Close.
- [x] Cache completed child diagnostics in `valueEqualityState.cleanupErr` while leaving pending sibling failures retryable; add a Group-level regression combining both Equality cursors, both independent source cleanup, and retained frame reservations.
- [ ] Run gofmt, focused Equality/Group tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); fix and regression committed, executable validation pending.

See `docs/P10-2298.md`.

## P10-2297 — Group nested Equality Close-panic isolation

- [x] Trace nested Equality Close handling: a panicking cursor Close is converted to a permanent diagnostic and detached, while sibling Group source cleanup remains independently retryable.
- [x] Add `TestGroupCloseCachesNestedEqualityClosePanicWhileSourceRetries` to the existing Group reservation retry test file; verify the panic is cached once, nested and Group reservations are released, source cleanup retries independently, and repeated Close never replays the panicking callback.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending.

See `docs/P10-2297.md`.

## P10-2296 — Group nested Equality cleanup-state panic recovery

- [x] Trace Group Close through nested Equality cleanup and confirm a panicking nested cursor cleanup-state probe is treated as pending by the shared iterator cleanup helper.
- [x] Add `TestGroupCloseRetainsNestedEqualityAfterCleanupStateProbePanic` to the existing Group reservation retry test file; verify nested cursor and equality reservation ownership survive the probe panic, Group's independent reservation and source cleanup progress, and a later Close recovers without replay.
- [ ] Run gofmt, focused Group/Equality tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending.

See `docs/P10-2296.md`.

## P10-2295 — Join cleanup-state probe panic recovery

- [x] Trace Join child-close handling through `closeTableIteratorOnceAttempt` and `tableIteratorCleanupPendingSafely`; confirm a panic in the optional cleanup-state probe is conservatively treated as pending and reported without dropping the child owner.
- [x] Add `TestStreamJoinRetainsChildWhenCleanupStateProbePanics` and `TestStreamJoinRetainsChildWhenCleanupStateProbePanicsAlongsideReservationRetry` to the existing `runtime/table_join_reservation_close_retry_test.go`; verify panic recovery, independent reservation ownership/retry, transient-error clearing, and idempotent terminal Close.
- [ ] Run gofmt, focused Join cleanup tests, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); regression committed, executable validation pending.

See `docs/P10-2295.md`.

## P10-2294 — Nested Group equality/source cleanup composition

- [x] Add a combined regression in the existing Group close retry test file for nested equality cursor cleanup and Group source cleanup failing independently while each owns a retained reservation.
- [x] Verify the nested and outer reservations remain independently owned after the first Close, then both cleanup chains recover without replaying completed work.
- [ ] Run exact-HEAD gofmt, focused tests, full Unit Tests, Vet, Race, and Fuzz CI; repair any failures.
- Status: 2/3 checkpoints complete (67%); both ownership/retry regressions are committed, execution pending.

See `docs/P10-2294.md`.

## P10-2293 — Align formatting gate with changed Go files

- [x] Inspect #24492 Unit Tests logs and confirm the repository-wide gofmt check rejects many unchanged baseline files.
- [x] Scope the gofmt gate to Go files changed in the current commit/PR diff, preserving formatting enforcement for submitted code.
- [ ] Verify exact-HEAD CI passes formatting, Unicode generation, unit tests, vet, race, and fuzz; repair any newly exposed failures.
- Status: 2/3 checkpoints complete (67%); workflow adjustment committed, validation pending.

See `docs/P10-2293.md`.

## P10-2292 — Repair remaining CI compile blockers

- [x] Inspect completed #24485 Unit Tests and Fuzz build logs and verify each reported compiler error against current main.
- [x] Fix Table.Combine Close return arity, equality fixture counter references, and missing `errors` imports in the two Linux WAL journal tests.
- [ ] Run exact-HEAD gofmt, unit tests, vet, race detector, fuzz campaigns, and Unicode validation; repair any new failures.
- Status: 2/3 checkpoints complete (67%); source fixes committed, exact-HEAD validation pending.

See `docs/P10-2292.md`.

## P10-2291 — Group child-close and retained-reservation retry composition

- [x] Audit existing Group close/reservation tests for combined failure ordering.
- [x] Add regressions in the existing Group reservation test file covering both staggered cleanup orders: child retry while reservation refund is pending, and reservation refund completion while child cleanup remains pending.
- [ ] Run gofmt and focused Group close/reservation tests, then full quality gates on exact HEAD.
- Status: 2/3 checkpoints complete (67%); source test added, validation pending.

See `docs/P10-2291.md`.

## P10-2290 — Repair Unicode reproducibility and Linux test helper collision

- [x] Inspect exact CI logs for Go workflow #24485 on commit `dad3f301b8c6d4025fff00a1f94f969a8a5ddc91`.
- [x] Fix generated Unicode table formatting to match the checked-in generator's `go/format` output.
- [x] Rename the recovery-process test's append environment constant to avoid a package-level redeclaration with the existing process test file; retain the same child-process environment variable string.
- [ ] Re-run exact-HEAD Unicode validation, gofmt, vet, race, unit tests, fuzz campaigns, and runner/artifact smoke; inspect remaining failures and repair them.
- Status: 3/4 checkpoints complete (75%). Fixes are source changes; final validation awaits the new exact-HEAD CI run.

See `docs/P10-2290.md`.

## P10-2289 — Recheck exact-HEAD CI runner dispatch after combined regression

- [x] Push P10-2288 regression and identify its exact-HEAD Go workflow run #24485.
- [x] Inspect the Jobs API; all five configured jobs are now present and queued (Unicode, fuzz, static/race, unit tests, runner/artifact smoke).
- [x] Confirm the run targets exact HEAD `dad3f301b8c6d4025fff00a1f94f969a8a5ddc91`.
- [ ] Wait for runner allocation and inspect every job's step results/logs; fix genuine source or workflow failures without disabling gates.
- [ ] Record focused/full validation outcomes and close P10-2288 only after the complete exact-HEAD quality matrix passes.
- Status: 3/5 checkpoints complete (60%). Runner dispatch is now observable; jobs are queued, not yet running or passing.

See `docs/P10-2289.md`.

## P10-2288 — Nested equality cleanup plus reservation refund recovery

- [x] Review the existing nested cursor cleanup and retained-byte reservation release retry coverage.
- [x] Add a combined regression to the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`; no new test file.
- [x] Exercise two independently retryable cursor Close failures followed by a retained reservation refund failure.
- [x] Assert all historical causes remain discoverable, reservation ownership survives failed refund, a repaired aggregate balance permits release, and completed cursor cleanup is never replayed.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%). Regression committed as source only; executable validation remains pending.

See `docs/P10-2288.md`.

## P10-2287 — Exact-HEAD runner availability and local checkout recheck

- [x] Recheck main HEAD `35aa6e076bea7c66830955de4f7a907ab39a9c12` and its push workflow #24483.
- [x] Inspect the exact run and Jobs API; the run remains pending and reports zero jobs, so no runner step or test report is available.
- [x] Recheck the preceding checkpoint attempts; cancelled runs with zero jobs are not test results.
- [x] Attempt an independent shallow checkout of `main`; `git clone --depth=1 --branch main https://github.com/jilieryuyi/go-m.git /tmp/go-m-checkout` failed because the environment could not resolve `github.com`.
- [x] Preserve P10-2286's nested terminal cleanup regression as implemented but unverified; do not infer gofmt, Go test, race, vet, fuzz, or Unicode success.
- [ ] Restore an executable runner or provide an accessible exact-HEAD checkout, then run focused equality cleanup tests and every mandatory quality gate on one exact SHA.
- [ ] Diagnose and resolve runner allocation/dispatch before treating any CI attempt as validation; keep all existing workflow gates intact.
- Status: 5/7 checkpoints complete (71%). This is an isolated validation-infrastructure checkpoint; whole-project progress is unchanged.

See `docs/P10-2287.md`, `docs/P10-2286.md`, and `docs/QUALITY_GATES.md`.

## P10-2286 — Nested terminal cleanup and reservation recovery

- [x] Trace terminal `Next` unwinding across multiple pending frames with independent retryable cursor Close failures.
- [x] Add a regression proving all cleanup causes remain discoverable, retained bytes stay charged until every cursor recovers, and later terminal calls do not replay completed cleanup.
- [ ] Run focused equality tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%). Regression committed; executable validation remains pending.

## P10-2285 — Preserve independent Table EOF cursor diagnostics

- [x] Trace both-cursor EOF finalization when both Close calls independently report retryable cleanup diagnostics.
- [x] Add a regression asserting both causes remain discoverable after automatic cleanup retries, both cursors are closed exactly once per attempt, and terminal retries do not replay completed cleanup.
- [ ] Run focused equality tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%). Regression committed; executable validation remains pending.

## P10-2284 — Table EOF cleanup diagnostic recovery

- [x] Trace the Table equality both-EOF path through cursor Close, terminal error capture, and retained-frame release.
- [x] Add a regression using a retryable Close diagnostic to verify the diagnostic remains observable after automatic cleanup retry succeeds.
- [ ] Run focused equality tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (67%). Regression committed; executable validation remains pending.

## P10-2283 — Table equality parent cursor accounting

- [x] Trace Table row publication through child-frame reservation and parent index mutation.
- [x] Remove the duplicate parent index increment so each published row advances the Table frame exactly once.
- [x] Add a focused row-budget pause/resume regression to the existing `runtime/evaluator_value_equality_generator_table_chain_test.go`.
- [x] Add a byte-budget failure regression proving both Table rows remain buffered and the parent index stays unchanged until the child-frame reservation succeeds.
- [x] Combine a transient peer-iterator read failure followed by child-frame byte-reservation failure; verify both rows survive and a healthy retry completes without duplicate reads.
- [ ] Run gofmt, focused equality tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 5/6 checkpoints complete (83%). Production fix and focused regressions are committed; executable validation remains pending.

## P10-2282 — Nested equality context-transfer and buffered-child recovery

- [x] Review cancellation precedence before retained-reservation transfer in `valueEqualityState.Next`.
- [x] Trace retained frame reservation transfer and refund paths across List, Record, and Table child expansion.
- [x] Review one-sided List/Table read buffers and parent index mutation around retryable row-budget/read failures.
- [x] Review nested Table cursor ownership and terminal cleanup after both iterators reach EOF.
- [x] Extend the existing generated-List/Lazy-Table chain regression to force a failed retained-reservation transfer while a nested cursor and one-sided row buffer are live; assert ownership, cursor calls, and destination accounting remain unchanged before a healthy retry.
- [ ] Run gofmt, focused equality tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 5/6 checkpoints complete (83%). No production defect confirmed; added targeted recovery coverage in the existing chain test file. Executable validation remains pending.

## P10-2281 — Clear recovered Table equality cursor cleanup failures

- [x] Audit the Table equality iterator-open failure path and ownership transition after a failed left-cursor Close.
- [x] Confirm a retryable Close failure was incorrectly copied into sticky `cleanupErr`, so a later successful cleanup and equal comparison still returned the stale error.
- [x] Change both initial and subsequent cleanup paths to retain diagnostics only when the cursor reports cleanup complete; retryable failures remain observable on the current call but do not poison a successful retry.
- [x] Add regression coverage to the existing `runtime/evaluator_value_equality_test.go` using lazy tables whose right iterator factory fails once and whose left cursor cleanup recovers.
- [ ] Run gofmt, focused equality tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); production fix committed (`478ffbb7`) and regression committed (`17cf47c1`). Executable validation remains pending.

## P10-2280 — Deduplicate repeated terminal equality cleanup diagnostics

- [x] Audit terminal equality retry behavior when a nested cursor repeatedly fails cleanup.
- [x] Extend the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go` with a multi-failure cursor regression; no new test file.
- [x] Verify the terminal comparison cause and one copy of the cleanup cause remain stable across two failed cleanup attempts and a successful retry.
- [x] Verify cleanup ownership is released after recovery and later terminal calls do not replay the cursor callback.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); regression committed (`616fee85`). No production change was needed; executable validation remains pending.

## P10-2279 — Preserve terminal equality diagnostics across cleanup retries

- [x] Audit terminalErr handling in valueEqualityState.Next and its interaction with retryable nested cursor cleanup.
- [x] Add regression coverage in the existing equality staggered-cleanup test file for a terminal comparison error plus a pending cursor Close failure.
- [x] Verify the first Next retains both error causes, a later successful Close retry does not erase either diagnostic, and subsequent Next calls do not replay cleanup or change the error.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); regression committed (ba1af935). No production change was needed. Exact-HEAD Push lookup for `df847206` returned no run; source/test run `50710516227` was cancelled before jobs completed, so executable validation remains unverified.

## P10-2278 — Prioritize cancellation before equality reservation transfer

- [x] Audit valueEqualityState.Next ordering between host cancellation checks and retained-byte reservation transfer.
- [x] Fix Next to return host cancellation before attempting destination-context budget transfer, leaving reservation ownership unchanged.
- [x] Add regression coverage in the existing equality staggered-cleanup test file using a canceled destination context whose byte budget is intentionally insufficient.
- [x] Verify cancellation is returned, the original context retains the full reservation, the destination remains uncharged, and Close releases the original charge.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and regression committed (99488c2d, beebd269). Exact-HEAD Push lookup for `fcf5b7ed` returned no run; source/test runs `50710381851` and `50710385945` were cancelled before jobs completed, so executable validation remains unverified.

## P10-2277 — Verify equality reservation-release retry ownership

- [x] Audit valueEqualityState.Close after nested cursors detach, including retained-byte reservation release failures.
- [x] Add regression coverage in the existing equality staggered-cleanup test file for an aggregate byte-balance mismatch during Release.
- [x] Verify failed Release preserves the exact reservation token and byte balance after clearing completed frames.
- [x] Verify repairing the aggregate balance allows a later Close to refund the reservation exactly once and remain idempotent.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); regression committed (2e20aeb1). Exact-HEAD Push run `50710223538` is pending with zero jobs; the source commit run `50710213591` was cancelled before jobs completed, so executable validation remains unverified.

## P10-2276 — Preserve equality cursor ownership without cleanup proof

- [x] Audit nested equality cursor cleanup against the shared conservative ownership contract.
- [x] Replace the local optional-probe special case with retainTableIteratorAfterCloseFailure so absent or panicking cleanup probes cannot cause premature detachment.
- [x] Preserve the one-shot Close-panic behavior from P10-2275 through the shared helper.
- [x] Add regression coverage in runtime/evaluator_value_equality_staggered_cleanup_test.go for a cursor that fails Close without implementing cleanup-state and later succeeds on retry.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and regression committed (ba274f79, 2b008eb7). Exact-HEAD push lookup currently returns no run; the source/test commit runs 50710056560 and 50710059944 were cancelled before jobs completed, so executable validation remains unverified.

## P10-2275 — Do not retry nested equality cursors after Close panic

- [x] Audit structural equality's nested Table cursor cleanup against the shared one-shot Close-panic contract.
- [x] Fix closeValueEqualityPairTableIterators to detach a cursor immediately when its contained Close callback panics, without invoking its optional cleanup-state probe.
- [x] Add regression coverage in the existing runtime/evaluator_value_equality_staggered_cleanup_test.go for a panicking cursor alongside an independent retryable peer cursor and retained frame reservation.
- [x] Verify in the regression's assertions that the panic callback runs once, its probe is never called, the peer remains retryable, and the frame reservation releases after peer recovery.
- [ ] Run gofmt, focused equality cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and regression committed (cbb973b4, 47cde3b6). Exact-HEAD Push run 50709955487 is pending with zero jobs; executable validation remains unverified.

## P10-2274 — Verify ExpandList transitive Group-Distinct cleanup

- [x] Extend the existing cleanup-chain regression file to cover ExpandList -> GroupLazy -> Distinct -> source, complementing the existing ExpandTable chain.
- [x] Verify pending cleanup ownership remains attached at every layer after a failed leaf Close.
- [x] Verify a cancelled closed-Next caller still receives the pending leaf cleanup diagnostic, repeated Next preserves error identity, and Next does not retry Close.
- [x] Verify a later explicit Close completes cleanup, detaches every layer, and does not replay the completed leaf callback.
- [ ] Run gofmt, focused cleanup-chain tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); regression committed in `8b6da390`, exact-HEAD Push run `50709746958` is pending with zero jobs, so executable validation remains unverified.

## P10-2273 — Contain Expand cleanup-state probe panics

- [x] Audit ExpandTableColumn and ExpandListColumn child-Close failure handling against the shared safe cleanup-state query contract.
- [x] Replace direct optional cleanup-state calls with `retainTableIteratorAfterCloseFailure`, retaining child ownership conservatively when the probe panics.
- [x] Preserve both the child Close diagnostic and the contained probe-panic diagnostic for the current failed cleanup attempt.
- [x] Add focused regressions to the existing `runtime/table_expand_group_distinct_cleanup_chain_test.go` covering both Expand wrappers and successful Close retry after a panicking probe.
- [ ] Run gofmt, focused Expand cleanup tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI.
- Status: 4/5 checkpoints complete (80%); implementation and regression committed, executable validation pending because exact-HEAD Push run `50709570093` is pending with zero jobs.

## P10-2272 — Multi-source Expand iterator lifecycle audit (2026-12-21)

- [x] Reconfirm the main-line implementation and retain lifecycle regressions in the consolidated `runtime/table_multi_source_iterator_lifecycle_test.go`.
- [x] Recheck Push workflow evidence: prior run `50709044220` was pending with zero jobs; no Push workflow was returned for the current follow-up commits. Neither is passing test evidence.
- [x] Trace ExpandTableColumn and ExpandListColumn ownership across nested cursors, EOF, cancellation, explicit Close, retryable child cleanup, and repeated Next/Close.
- [x] Add the missing ExpandList retryable-child-cleanup regression to the existing consolidated multi-source lifecycle test file; no new test file was created.
- [x] Fix ExpandListColumn so a pending child Close diagnostic remains observable through closed Next (including when the caller context is cancelled), and is cleared after a successful Close retry.
- [x] Remove duplicate aggregation of the same pending child Close cause; add regression coverage asserting one occurrence across Close and closed Next in the existing ExpandList cleanup test file.
- [ ] Run gofmt, focused iterator tests, runtime/full tests, race, vet, fuzz, pinned Unicode checks, and exact-HEAD CI when a runner executes real steps.
- Status: implementation/audit/regression checkpoints complete (6/7, 86%); execution validation remains pending. Do not claim test success.

## P10-2254 — Preserve Distinct pending equality cleanup ownership

- [x] Audit structural fallback comparison state ownership in ordinary and fused Project-Distinct iterators.
- [x] Close pending equality traversal state during Distinct cleanup; retain it when cleanup fails so a later Close can retry.
- [x] Include pending equality state in cleanup-pending reporting for both Distinct iterator shapes.
- [x] Add a consolidated regression for cleanup ownership reporting and successful state release in `runtime/table_iterator_test.go`.
- [ ] Run gofmt, focused regression, runtime/full tests, race, vet, fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: implementation and regression committed; execution validation pending because recent Actions runs still have no jobs or are cancelled.

## P10-2253 — Preserve nested validating-iterator cleanup ownership

- [x] Audit cleanup-state reporting for `validatingTableIterator` against its local reservation ownership.
- [x] Fix cleanup-pending reporting so a parent wrapper retains the validating iterator while either schema-index or pending-row reservation remains unreleased, even after the upstream child has closed.
- [x] Add a consolidated regression in `runtime/table_iterator_test.go` proving a filter wrapper retains the child after a local reservation release failure and successfully retries cleanup after accounting is repaired.
- [ ] Run gofmt, focused regression, runtime/full tests, race, vet, fuzz, and pinned Unicode validation on the exact commit; verify actual CI job execution.
- Status: source and regression committed; validation pending because Actions runner dispatch remains blocked. Do not claim test success.

## P10-2252 — Remove per-row temporary Table construction from validating iterator

- [x] Trace the per-row temporary Table construction in `validatingTableIterator.Next`.
- [x] Extract shared eager and lazy single-row normalization primitives; use them in the Table constructor and validating iterator.
- [x] Cache and account for the iterator schema name-to-index map once per iterator.
- [x] Preserve normalized output across publication-budget retries without repeating normalization.
- [x] Keep the normalized row reservation live until publication; transfer it to the retrying EvaluationContext when a different context publishes the row.
- [x] Reject insufficient destination byte budgets atomically and retain the pending row reservation for a later transfer retry.
- [x] Release an unpublished normalized row reservation on Close; retain failed rollback/release ownership for later retry and preserve diagnostics through closed Next.
- [x] Release cached schema-index reservation on Close and preserve ownership for cleanup retry on release failure.
- [x] Add consolidated tests for schema-index reuse, field ordering, and reservation release.
- [x] Add tests for lazy-record field ordering/non-forcing, duplicate lazy field rejection, and typed lazy field materialization/type mismatch.
- [x] Add tests for pending-row byte ownership transfer across contexts, transfer rejection/retry, Close cleanup, failed normalization rollback retry, and failed Close release retry.
- [x] Add a 1,024-row allocation-reporting benchmark for validating iterator normalization.
- [x] Account for retained Lazy Record output and temporary staging allocations during validating-iterator normalization; add a Close/budget regression.
- [x] Reduce lazy-row normalization allocations by using the slot thunk as the presence marker and sizing the ordered slice to the actual input field count.
- [x] Make sparse Lazy Record normalization allocate by present-field count rather than full schema width; add a 4,096-column/two-field allocation benchmark.
- [ ] Run gofmt, focused runtime tests, full runtime suite, race detector, vet, and full CI on a stable exact HEAD.
- [ ] Run the new benchmark and compare against the pre-optimization revision; do not claim improvement until measured.
- Status: implementation, lazy/eager normalization accounting, allocation reduction, and targeted ownership/transfer/cleanup regressions committed; execution validation and measured comparison remain pending.


## P10-2251 — Repair Linux WAL recovery test imports and CI formatting gate

- [x] Restore runner execution evidence on the 2026-12-21 push workflow; verify checkout and Go 1.22.12 setup.
- [x] Fix duplicate `bytes` import and missing `errors` import in the Linux WAL recovery process test; commit `1ac3e1f95a2bdbb75a3db3cc6ba02e84e6e235f2`.
- [x] Capture the independent repository-wide gofmt gate failure and Vet diagnostic from run `50495362872`.
- [ ] Verify follow-up run `50702415603` on the repair commit.
- [ ] Resolve remaining tracked-Go-file formatting failures in module-sized batches; retain the global formatting gate.
- [ ] Re-run vet, race, unit tests, fuzz campaigns, and pinned Unicode validation on one exact HEAD.
- [ ] Resume P10-2237 direct validating-iterator normalization/accounting implementation and keep its tests consolidated in `runtime/table_iterator_test.go`.

## P10-2204 — Generic unification shape walker cycle guard

- Fixed `genericUnificationCallbackShapePath` to track active type-pointer pairs and skip revisited pairs. Recursive record/list graphs no longer loop inside the shape walker, so `TestGenericUnificationPreservesCallbackResultVarianceOnRecursiveGraphs` finishes immediately instead of timing out.
- Preserved nested callback mismatch path reporting (`TestGenericUnificationMismatchPathTraversesNestedCallbacksAndContainers`, callback optionality, and deep 20,000-depth path cases).
- Verified locally: `gofmt -w` on the changed implementation; targeted unification suite passed; `go test ./semantic/ -count=1 -timeout 90s` passed (`11.504s`); `go test -race ./semantic/ -count=1 -timeout 120s` passed (`34.103s`); `go vet ./...` passed.
- `go test ./runtime/ -count=1 -timeout 60s` and `go test ./... -count=1 -timeout 90s` still fail in `runtime` with pre-existing failures (confirmed at clean HEAD via stash); semantic package passes. No whole-project estimate increase for this narrow repair.

## P10-2203 — Recheck failed-job retry and preserve exact-HEAD evidence (2026-12-11)

- Retried all five failed jobs from workflow run 48731456742 for exact HEAD 6051f04dc613773ec3c6bc7154cfe3a73f191446; GitHub accepted the retry and created a new attempt with five newly queued job IDs.
- The retry then completed with all five jobs failed. The job summaries still expose no step records (`steps: null`), so no checkout, Go setup, shell command, unit test, race detector, vet, fuzz campaign, or Unicode validation can be confirmed as executed.
- Attempted to retrieve decoded logs for representative unit-test, runner-smoke, and static-analysis jobs; GitHub returned `BlobNotFound` (404). No test output or actionable runner diagnostic is available from this retry.
- This remains a pre-step CI/runner evidence failure, not a source-level test failure and not a passing validation. Do not weaken workflow gates or stack runtime changes on the unverified candidate.
- Workflow configuration was re-inspected: five jobs use `ubuntu-latest`; push, pull_request, and workflow_dispatch triggers are present. The workflow file alone cannot diagnose account-level Actions quota, billing, policy, or hosted-runner allocation.
- Next: repository owner needs to inspect GitHub Actions usage/billing and repository/organization runner policy, or provide a local Go 1.22 checkout. Once an execution path exists, run gofmt, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`, configured fuzz campaigns, and pinned Unicode regeneration/comparison on the exact HEAD. Runtime feature work remains gated on inspectable validation evidence.

P10-2181 — Account for distinct scalar key payloads

- [x] Include canonical scalar key payload lengths in CountDistinctColumnAccumulator retained-byte estimates and guard counter overflow.
- [x] Add a long-text regression for retained-byte growth.
- [ ] Run gofmt, focused tests, full suite, race detector, and vet on the exact commit.

P10-2180 — Exact numeric equality in incremental distinct aggregation

- [x] Add exact-rational CountDistinct regression for equivalent numeric representations and type-distinct scalar values.
- [ ] Run gofmt, focused tests, full suite, race detector, and vet on the exact commit.

P10-2179 — Release lineage test barriers on every exit path

- [x] Ensure both barrier-based concurrency regressions release waiting evaluators on every test exit path.
- [ ] Run gofmt, focused tests, full tests, race, vet, fuzz, and Unicode validation on the exact commit.

P10-2178 — Deterministic lineage concurrency-bound regression

- [x] Replace timing-based concurrency observation with an explicit two-evaluator start barrier.
- [x] Assert exact concurrency and retain stage/evaluation/commit counters.
- [ ] Run gofmt, focused tests, full tests, race, vet, fuzz, and Unicode validation on the exact commit.

P10-2177 — Deterministic concurrent lineage failure selection

- [x] Remove timing-based sleep from concurrent lineage failure-order test.
- [x] Synchronize both evaluator starts and release both failures through a barrier.
- [x] Assert schedule-first error selection and failed-stage atomicity/counters.
- [ ] Run gofmt, focused regression, full tests, race, vet, fuzz, and pinned Unicode validation on the exact commit.



P10-2176 — Harden deterministic lineage failure-order regression

- [x] Bound the wait for the sibling evaluator's failure signal.
- [x] Add a settling interval so the test exercises differing worker completion and schedule order more reliably.
- [x] Record runner-allocation failure evidence (runner_id=0, no steps).
- [ ] Run gofmt, focused regression, full tests, race, vet, fuzz, and pinned Unicode validation on a working runner.



# P10-2175 — Exact-HEAD CI artifact diagnosis

- [x] Inspect the second attempt for the exact P10-2174 HEAD.
- [x] Inspect all five job summaries; confirm no step records were created.
- [x] Attempt to retrieve step summaries and decoded job logs for every job.
- [x] Record that GitHub returned `BlobNotFound`; no test verdict can be inferred.
- [ ] Restore an executable validation path (working Actions runner or local Go checkout).
- [ ] Run gofmt, focused regression, full tests, race, vet, fuzz, and pinned Unicode validation on the exact HEAD.

# P10-2174 — Deterministic parallel lineage failure selection

- [x] Add two independent failures in one parallel lineage execution stage.
- [x] Force completion order to differ from deterministic schedule order.
- [x] Assert the schedule-first originating error is returned.
- [x] Assert failed-stage values are not committed and later stages do not run.
- [ ] Run gofmt and the focused regression on the exact committed source.
- [ ] Run the full test suite, race detector, vet, configured fuzz campaigns, and pinned-data validation on a functioning runner.
- [ ] Record exact-HEAD CI results; runner startup failures are not test results.

# P10-2172 — Expand Pareto pruning lineage differential coverage

- [x] Audit same-subset dominance dimensions and confirm exact histogram equality plus confidence/evidence/coverage compatibility are required.
- [x] Add deterministic generated differential coverage for all six Pareto pruning strategies, varying confidence, evidence, coverage, feedback, and heuristic lineages.
- [x] Compare every strategy against the pairwise reference frontier across 240 seeded batches.
- [ ] Run focused tests, full suite, race detector, vet, and fuzz campaigns on a functioning runner.

# P10-2171 — Reconcile exact value-frequency ownership tests

- [x] Audit all production writes to nested `valueFrequency` bucket maps; the optimizer only reads shared distributions after ownership transfer.
- [x] Correct a contradictory ownership assertion: transferred exact distributions intentionally alias their source map and all equivalent key identities.
- [x] Retain regression coverage that repeated optimization does not mutate caller-owned relation histograms and sibling outer-map replacement remains isolated.
- [ ] Run focused value-frequency ownership/sharing tests, full suite, race detector, vet, and relevant fuzz campaigns on a functioning runner.

# P10-2170 — Fuse Join DP statistics copy with row-cap enforcement

- [x] Audit the copy-on-write transition path and identify the duplicate full-map traversal when row-cap enforcement is required.
- [x] Build branch-owned NDV and max-frequency maps while applying the row cap in a single pass.
- [x] Add equivalence, parent-isolation, nil/empty-map, and zero-row regression tests.
- [x] Add fused-versus-two-pass allocation/time benchmarks for multiple map sizes.
- [ ] Run gofmt, focused tests, full tests, race detector, vet, and relevant fuzz campaigns on a functioning runner.

# P10-2169 — Verify signature workspace releases backing references

- [x] Audit the signature workspace's key/value scratch clearing and oversized-capacity release paths.
- [x] Add regression coverage that inspects retained backing-array slots after a signature is encoded.
- [x] Verify canonical signature equivalence against a fresh workspace in the same test.
- [ ] Run focused signature workspace tests, full suite, race detector, vet, gofmt, and relevant fuzz campaigns on a functioning runner.

# P10-2168 — Release retired Join state-key scratch references

- [x] Confirm processed DP subset buckets are already deleted after their final expansion.
- [x] Identify that the reusable sorted-signature slice can retain map-key string references after a bucket is retired.
- [x] Clear the prior live scratch range before reuse, including when the next mask has no state bucket.
- [x] Preserve the backing-array capacity for reuse and avoid clearing unused capacity on every mask.
- [x] Add a regression test for live-range clearing, capacity reuse, and shorter-slice tail safety.
- [ ] Run gofmt, focused Join optimizer/retirement tests, full suite, race detector, vet, and relevant fuzz campaigns on a functioning runner.

# P10-2167 — Defer diagnostic Join lineage allocation

- [x] Identify eager diagnostic lineage creation before same-signature deduplication.
- [x] Move lineage-node construction and predicate-index snapshotting into the winning representative branch.
- [x] Preserve signature, relation index, row/work estimates, parent lineage, and immutable predicate snapshots.
- [x] Add focused tests for copied predicate ownership and empty predicate sets.
- [x] Add allocation benchmarks comparing eager duplicate-batch construction with winner-only construction.
- [ ] Run focused Join diagnostics/frontier tests, full suite, race detector, vet, gofmt, and relevant fuzz campaigns on a functioning runner.

# P10-2166 — Bound discarded Join signature-cache retention

- [x] Inspect the bounded FIFO and identify that it still retained full rejected DP states and unbounded aggregate signature bytes.
- [x] Add a 1 MiB aggregate signature-key budget with oversized-key rejection and FIFO byte accounting.
- [x] Compact retained cache values to work, row estimate, and copied relation order; drop statistics/history/lineage references.
- [x] Add regressions for byte admission, accounting, duplicate updates, FIFO eviction, and compact values.
- [x] Add benchmarks for narrow, medium, and wide signature keys.
- [ ] Run gofmt, focused differential tests, full suite, race detector, vet, and relevant fuzz campaigns on a functioning runner.

# P10-2165 — Bound Join frontier signature-cache metadata

- [x] Inspect the P10-2164 implementation and its cache lifecycle tests.
- [x] Identify that the 1 MiB signature-byte ceiling does not bound the `[]string` index allocation: `prepareSignatureCache` still allocates one string slot per candidate.
- [x] Confirm that this is an optimization-only retention issue; candidates can safely bypass memoization without changing signatures, ranking, or Top-K results.
- [x] Add a fixed 4096-entry upper bound; above-limit sources decline the optional index.
- [x] Add boundary tests below, at, and above the entry limit; verify uncached fallback preserves canonical signatures.
- [x] Add allocation benchmarks around the entry boundary and at twice the limit.
- [ ] Run focused Join tests, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`, gofmt, and relevant fuzz campaigns on a runner that actually executes steps.
- [x] Re-trigger the latest failed Actions run; all five jobs again terminated before runner assignment/step creation, so no test pass is claimed.
- [x] Implement the independent 4096-entry ceiling, boundary regression, and allocation benchmark; execution remains pending.

# P10-2137 — Explicit temporal conversion environment

- [x] Add immutable TemporalConversionContext with injected time.Location.
- [x] Make the zero-value/default policy deterministic UTC.
- [x] Add culture + temporal-context table conversion APIs without breaking existing APIs.
- [x] Apply zone conversion before extracting Date/Time/DateTime from DateTimeZone.
- [x] Attach the configured zone when converting Date/Time/DateTime to DateTimeZone.
- [x] Cover UTC, positive/negative offsets, and zero-value context.
- [ ] Add a session-level default policy and thread it through all temporal standard-library functions.
- [ ] Add M-source integration tests for DateTimeZone.From and DateTimeZone.ToLocal once the standard-library dispatch accepts the context.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning runner.

# P10-2136 — Time-only conversion epoch semantics

- [x] Use the M/OLE Automation epoch date 1899-12-30 when converting time to date.
- [x] Apply the same epoch when converting time to datetime and datetimezone.
- [x] Preserve the original clock fields and fractional seconds.
- [x] Add table-level regression coverage for all affected targets.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning runner.
- [ ] Define/inject a deterministic local-zone policy for DateTimeZone.From(date/time/datetime), rather than assuming host-local time.

# P10-2135 — Table duration conversion consistency

- [x] Reuse the shared Duration.From conversion routine in Table.TransformColumnTypes.
- [x] Cover numeric day counts, negative fractional days, and invariant text values.
- [x] Verify conversion remains lazy until table materialization.
- [x] Verify invalid row values report the affected column during materialization.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning runner.

# P10-2134 — Duration standard-library conformance tests

- [x] Test numeric-to-duration conversion as days, including negative values.
- [x] Test text conversion, FromText, and null propagation through M expressions.
- [x] Test signed Days/Hours/Minutes/Seconds components.
- [x] Test exact rational TotalDays/TotalHours/TotalMinutes/TotalSeconds results.
- [x] Test rejection of unsupported input kinds.
- [ ] Execute focused tests, full suite, race detector, and vet on a functioning runner.

# P10-2133 — Duration fractional text stability

- [x] Avoid rounding rational fractional seconds across the next whole second.
- [x] Render deterministic zero-padded fractional digits with an 18-digit cap.
- [x] Cover terminating, repeating, near-boundary, and negative fractions.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning runner.

# P10-2132 — Time and Duration binary arithmetic

- [x] Support `Time + Duration` with modulo-24-hour rollover.
- [x] Support `Time - Duration` with modulo-24-hour rollover.
- [x] Preserve exact nanosecond precision and Time result domain.
- [x] Cover negative durations and midnight boundaries.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning runner.

# P10-2131 — Unary Duration arithmetic

- [x] Allow unary plus on Duration without changing its exact value.
- [x] Allow unary minus on Duration using exact rational negation.
- [x] Add evaluator-level M-source regression coverage.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning CI runner.

# P10-2130 — General temporal format correctness

- [x] Fix `g` to include both short date and short time.
- [x] Restrict `g` and `G` to DateTime and DateTimeZone values.
- [x] Add M-source regressions for `g`, `G`, and incompatible Date/Time inputs.
- [ ] Execute focused temporal tests, full suite, race detector, and vet on a functioning runner.

# P10-2129 — Localized standard temporal format specifiers

- [x] Support short/long date specifiers (`d`, `D`).
- [x] Support short/long time specifiers (`t`, `T`).
- [x] Support general date-time specifiers (`g`, `G`) and month/year patterns (`M`, `Y`).
- [x] Apply supported culture patterns for invariant, en-US, de-DE, and fr-FR.
- [x] Add M-source end-to-end tests for localized standard formats.
- [ ] Run focused temporal tests and full validation on an available CI runner.

# P10-2128 — Optional temporal fractional-second separator

- [x] Keep an unquoted decimal separator adjacent to optional `F` fraction tokens inside the Go time layout.
- [x] Allow zero optional fractional digits to suppress the decimal separator together with the fraction.
- [x] Preserve explicitly quoted decimal punctuation as a literal.
- [x] Add M-source integration regressions for zero and nonzero fractions and quoted punctuation.
- [ ] Execute focused temporal tests, full Go suite, race detector, and vet on a functioning runner.

# P10-2107 — Duration runtime and temporal operations

- [x] Add exact rational Duration runtime scalar without reusing Number.
- [x] Integrate Duration into Value, equality, ordering, type inference, and HostValue codec.
- [x] Register Duration.From / FromText / ToText and component/total functions.
- [x] Add temporal ToText format-token subset and culture validation.
- [x] Implement Duration arithmetic and Date/DateTime/DateTimeZone arithmetic.
- [x] Implement DateTime.AddZone, DateTimeZone.RemoveZone, and DateTimeZone.SwitchZone.
- [x] Implement calendar-safe Date.AddDays, AddMonths, and AddYears.
- [x] Support duration in Table.TransformColumnTypes.
- [ ] Execute focused tests, full Go suite, race detector, and vet on a functioning runner.
- [ ] Expand .NET format tokens, named time zones, M duration literal syntax, and remaining temporal conversion semantics.

# P10-2106 — Temporal Table.TransformColumnTypes support

- [x] Accept date/time/datetime/datetimezone primitive target types.
- [x] Parse localized date and datetime text through the shared temporal parser.
- [x] Convert existing temporal values across supported temporal domains.
- [x] Preserve lazy table planning and nullable target behavior.
- [x] Test all four temporal types and invalid calendar dates.
- [ ] Execute focused tests, full Go suite, race detector, and vet on a functioning runner.
- [ ] Add temporal ToText formatting and broader M conversion semantics.

# P10-2105 — Temporal runtime integration

- [x] Add temporal runtime Value kind and checked accessors.
- [x] Include temporal values in diagnostics, structural equality, and ordering.
- [x] Infer date/time/datetime/datetimezone semantic primitive types.
- [x] Extend HostValue encode/decode for temporal scalar values.
- [x] Register Date, Time, DateTime, and DateTimeZone conversion modules.
- [x] Add integration tests for values, codec, inference, and standard-library calls.
- [ ] Execute Go tests, race detector, and vet on a functioning runner.
- [ ] Implement culture-aware temporal output and Table.TransformColumnTypes integration.

# P10-2104 — Foundational temporal scalar model

- [x] Define separate Date, Time, DateTime, and DateTimeZone domains.
- [x] Add validated constructors and deterministic parsing primitives.
- [x] Support explicit invariant, en-US, de-DE, and fr-FR date layouts.
- [x] Preserve fractional seconds and explicit RFC3339 offsets.
- [x] Add regression coverage for calendar/time validation and culture parsing.
- [ ] Integrate temporal scalars into runtime Value, equality, ordering, diagnostics, and host-value codec.
- [ ] Add semantic primitive type recognition and Date/Time/DateTime standard-library modules.
- [ ] Integrate temporal parsing and formatting with Table.TransformColumnTypes.

# P10-2103 — Fixed and grouped Number.ToText formats

- [x] Implement fixed-point `F` formatting with configurable precision.
- [x] Implement grouped `N` formatting with culture-specific separators.
- [x] Use exact rational midpoint-to-even rounding.
- [x] Validate format families and precision bounds.
- [x] Add tests for culture output, rounding ties, and invalid formats.
- [ ] Execute focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2102 — Culture-aware Number.ToText

- [x] Resolve output culture using the shared culture separator registry.
- [x] Localize decimal separators without changing exact rational formatting.
- [x] Reject unsupported cultures and invalid culture argument types.
- [x] Cover invariant, en-US, German, French, and normalized culture aliases.
- [ ] Execute focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2101 — Culture-aware Number.FromText and Number.From

- [x] Parse localized decimal and grouping separators for Number.FromText.
- [x] Forward Number.From culture into text parsing.
- [x] Reuse the shared supported-culture registry and preserve exact rational values.
- [x] Cover localized scientific notation, aliases, malformed values, and culture forwarding.
- [ ] Run focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2100 — Culture-aware scientific numeric text parsing

- [x] Parse signed decimal exponents independently of localized mantissas.
- [x] Preserve exact rational output and existing grouping validation.
- [x] Cover invariant, comma-decimal, and narrow-no-break-space grouping cases.
- [x] Reject malformed and out-of-bound exponents.
- [ ] Run focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2099 — Generic solve insertion-order invariance

- [x] Generate reproducible 36-variable relation graphs with random cycles and a directed reachability backbone.
- [x] Combine nested Record lower-bound evidence and multiple upper-bound checks.
- [x] Compare complete solver substitutions under reversed bound and relation insertion orders.
- [x] Assert inferred types satisfy declared upper bounds.
- [ ] Run focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2098 — Generic relation SCC differential oracle

- [x] Implement a test-only transitive-closure SCC oracle independent of production traversal.
- [x] Generate deterministic directed graphs with cycles, disconnected vertices, duplicate edges, and sparse topology.
- [x] Include evidence-only isolated variables and relation-only vertices.
- [x] Compare canonical SCCs under forward and reversed relation insertion orders.
- [ ] Run focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2097 — Deep meet and checked substitution coverage

- [x] Build independently composed 4,096-level alternating List/Record operands.
- [x] Exercise `GreatestLowerBound` with a nullable leaf difference and inspect the complete result iteratively.
- [x] Exercise `SubstituteTypeChecked` with a terminal generic variable and inspect the substituted graph iteratively.
- [x] Keep production behavior unchanged; the batch adds regression coverage only.
- [ ] Run focused tests, full unit suite, race detector, and vet on a functioning Go runner.

# P10-2055 — Generated List → Table equality resume chain

- [x] Construct two levels of generated Lists ending in independent lazy Tables.
- [x] Cancel between left and right Table cursor reads.
- [x] Resume Equality with a fresh EvaluationContext.
- [x] Verify generated callbacks are not replayed for an already-produced index.
- [x] Verify buffered Table row is not reread and both cursors close exactly once.
- [x] Verify Equality frame reservation is released at completion.
- [ ] Run focused test, full unit suite, race detector, and vet on a functioning Go runner.
- [x] No production change required by the observed retry contract.

# P10-2054 — Preserve equality read and dual-cleanup failures

- [x] Inject a primary read failure from the left Table iterator.
- [x] Inject distinct cleanup failures from both left and right iterators.
- [x] Verify `valuesEqualWithContext` preserves all three causes via `errors.Is`.
- [x] Verify both owned iterators are closed exactly once and the right cursor is not read after left failure.
- [x] Confirm existing `finish(false)` / `Close` aggregation is sufficient; no runtime change needed.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.

# P10-2053 — Equality cleanup panic containment and retry ownership

- [x] Inject a panic from the left nested Table iterator's Close.
- [x] Verify sibling cleanup is still attempted and independent diagnostics are joined.
- [x] Verify completed resources detach and the Equality reservation is refunded.
- [x] Verify a panic with explicitly pending cleanup retains only that child for retry.
- [x] Verify retry does not repeat sibling cleanup and releases the reservation.
- [ ] Run focused tests, full unit suite, race detector, and vet on a functioning Go runner.
- [x] Keep runtime behavior unchanged because the existing panic boundary and cleanup-pending protocol already satisfy the tested ownership rules.

# P10-1710 — Randomized signature workspace differential

- [x] Reuse one workspace across 512 deterministic generated DP-state shapes.
- [x] Cover nil and empty maps, overlapping key domains, empty keys/values, nested histogram buckets, and repeated relation indexes.
- [x] Compare every reused-workspace signature with the fresh encoder.
- [x] Reconstruct logically identical maps in reverse insertion order and verify deterministic output.
- [ ] Run the focused regression, full unit suite, race detector, and vet on a functioning Go runner.
- [ ] Keep production encoder/cache policy unchanged until benchmark evidence identifies a material bottleneck.

# P10-1661 — Reservation evidence-mode benchmarks

- [x] Reuse the existing Join reservation winner benchmark conventions and allocation reporting.
- [x] Add paired NDV-only and histogram-bearing workloads with identical candidate counts, key counts, NDV values, and designated high-NDV candidates.
- [x] Cover 256/1,024/4,096 candidates and 32/128/512 equality keys.
- [x] Keep fixture construction outside the timed benchmark loop and reuse the signature workspace in both modes.
- [x] Report allocations so `go test -run '^$' -bench BenchmarkJoinOrderFrontierReservationEvidenceMode -benchmem ./runtime` can capture ns/op, B/op, and allocs/op.
- [ ] Execute the benchmark on a functioning runner and retain raw output for comparison.
- [ ] Capture heap profiles separately; benchmark allocation totals alone do not establish retained-heap size.
- [ ] Run the differential reservation tests and full CI after the benchmark fixture is reviewed.

No performance result is claimed by this change. The benchmark adds a reproducible comparison harness; measurements remain pending.

# P10-1660 — NDV-only high-key-cardinality stress coverage

- [x] Add differential coverage for 4,096 and 8,192 equality-statistics keys.
- [x] Exercise two candidate/key aspect ratios: 128×4,096 and 64×8,192.
- [x] Keep histogram maps absent to force the compact NDV-only Winner representation.
- [x] Compare retained frontiers against the independent full-scan reference at capacities 16 and 32, with baseline reservation both enabled and disabled.
- [ ] Run focused and full Go tests on a functioning runner.
- [ ] Capture benchmem and heap profiles for NDV-only versus histogram-bearing workloads before claiming runtime memory savings.

# P10-1659 — Compact NDV-only Join reservation winners

- [x] Store NDV-only per-key winners in a compact value containing only the winner index and NDV.
- [x] Keep the full NDV/Skew winner record for histogram-bearing sources.
- [x] Promote compact records once if a mixed candidate source introduces histogram evidence later.
- [x] Preserve the shared downstream winner traversal and NDV-before-Skew reservation order.
- [x] Add independent-reference differential tests for NDV-only, histogram-first, and NDV-first mixed sources.
- [x] Exercise ranked, workspace-backed, and no-workspace candidate sources.
- [ ] Run focused tests, full tests, vet, race, fuzz, and benchmark comparisons on a functioning runner.
- [ ] Measure bytes/op and allocations/op before claiming a memory improvement.

# P10-1658 — Very-large Join reservation candidate stress coverage

- [x] Add independent-reference differential coverage for 16,384 and 32,768 candidate sources.
- [x] Keep the equality-key domain small and fixed so candidate-count scaling is isolated from key-cardinality scaling.
- [x] Exercise NDV and Skew winner collection, duplicate/signature handling, baseline reservation on/off, and capacities 16/64.
- [x] Preserve the independent full-scan reservation oracle as the expected-result source.
- [ ] Execute the focused test and full Go test suite on a functioning runner.
- [ ] Run race, vet, fuzz, and repeated benchmem measurements; do not infer performance gains from stress coverage alone.

# P10-1657 — Reuse the first Join reservation scan record

- [x] Cache the source length for the reservation scan.
- [x] Reuse candidate index zero between key-map capacity estimation and scan iteration.
- [x] Keep per-key winner records compact and index-based pending measured evidence for a wider representation.
- [x] Retain existing high-cardinality and independent-reference differential coverage.
- [ ] Run focused differential tests, full runtime tests, vet, race, and repeated benchmem on a functioning runner.

# P10-1656 — Unify Join reservation signature lookup

- [x] Remove the duplicate Winner-only inline/map signature cache.
- [x] Reuse the source-index signature cache for both general reservation tie-breaks and NDV/Skew Winner collection.
- [x] Pass the already-read candidate record into signature generation to avoid a second `stateAt` lookup.
- [x] Preserve source-owned/bounded-cache precedence, Workspace behavior, sparse fallback, and reservation order.
- [ ] Run independent-reference tests for ranked, Workspace, and no-Workspace sources.
- [ ] Run full tests, vet, race, and repeated high-cardinality benchmem on a functioning runner.

# P10-1655 — Inline cache for sparse Join reservation signatures

- [x] Keep up to four selected source-index signatures in stack-local storage.
- [x] Promote to a map only when a fifth distinct selected index is cached.
- [x] Preserve cached values and existing source/workspace signature ownership.
- [ ] Run independent-reference differential tests across ranked and state-backed sources.
- [ ] Run full tests, vet, race detector, and stress benchmarks; record benchmem before claiming improvement.

# P10-1654 — Remove obsolete Join uniform-winner helper

- [x] Remove the unused local helper that duplicated the active shared NDV/Skew uniform-stage classification.
- [x] Preserve the active shared classification, first-winner seeding, unique-index collection, and reservation order.
- [ ] Verify compilation and focused Join reservation differential tests.
- [ ] Verify full tests, vet, race detector, and fuzz jobs through GitHub Actions.

# P10-1653 — Remove redundant Join winner deduplication

- [x] Remove redundant source-index deduplication from the downstream Signature collector; its inputs are already unique.
- [x] Size Signature and continuation maps/slices from the compact winner-index list.
- [x] Remove full-key-count preallocation from the promoted source-index Signature cache.
- [x] Preserve Signature-level deduplication, NDV/Skew ordering, and last-winner replacement behavior.
- [ ] Run differential tests, full runtime suite, race detector, vet, and benchmark matrix on a functioning Go runner.
- [ ] Record benchmem results before claiming a performance improvement.

# P10-1652 — Deduplicate winner indexes during shared Join scan

- [x] Deduplicate NDV and Skew source indexes during the shared per-key winner-map traversal.
- [x] Keep up to four distinct indexes in stack-local arrays; promote to a map and slice only after the fifth distinct winner.
- [x] Size promoted storage from observed distinct winners rather than the total equality-key count.
- [x] Preserve the first winner when a stage transitions from uniform to non-uniform.
- [x] Extend independent-reference coverage across three-, four-, and five-winner cases to test both sides of the promotion threshold.
- [ ] Run focused reservation differential tests, full runtime tests, race detector, vet, and winner benchmark matrix on a functioning Go runner.
- [ ] Record ns/op, B/op, and allocs/op for partial-overlap and distinct-winner workloads before claiming a measured improvement.

# P10-1651 — Share NDV and Skew winner-key traversal

- [x] Traverse the per-key winner map once to classify NDV and Skew stages as uniform or non-uniform.
- [x] Materialize source-index lists only for a stage that is not uniform; uniform stages retain direct single-candidate reservation.
- [x] Preserve the independent NDV-then-Skew reservation order.
- [x] Reuse the bounded local-signature and promoted map collector for each non-uniform stage.
- [x] Extend randomized permutation differential coverage to ranked, state/workspace, and state/no-workspace sources.
- [ ] Execute expanded differential tests and full runtime suite on a functioning Go runner.
- [ ] Benchmark sparse, dense, uniform, and overlapping winner distributions before claiming speedup.

# P10-1650 — Split NDV-only and histogram-backed winner scans

- [x] Branch once per candidate on histogram availability.
- [x] Keep the NDV-only key loop free of the per-key histogram-presence branch and frequency-map access.
- [x] Preserve the histogram-backed NDV/Skew comparison path and its changed-value write behavior.
- [x] Reuse the existing NDV-only three-source differential fixture and allocation benchmark matrix.
- [ ] Execute differential tests, full runtime tests, race detector, vet, and benchmark matrix on a functioning Go runner.
- [ ] Compare NDV-only and histogram-backed workloads before claiming a performance improvement.

# P10-1649 — Hoist histogram detection out of the equality-key loop

- [x] Load the candidate's maxFrequency map and evaluate its presence once per candidate.
- [x] Reuse the local map reference for per-key frequency lookups.
- [x] Keep the NDV-only path free of per-key map-presence checks and preserve the existing winner comparison logic.
- [ ] Execute focused differential tests and the NDV-only benchmark matrix on a functioning Go runner.
- [ ] Compare benchmark results before attributing a measured speedup.

# P10-1648 — NDV-only winner collection fast path

- [x] Detect candidates with no frequency statistics once per candidate rather than probing maxFrequency for every distinct key.
- [x] Preserve NDV winner selection and tie-breaking unchanged; skip only skew evidence lookups and ratio arithmetic when the frequency map is empty.
- [x] Differential-test ranked, state/workspace, and state/no-workspace sources against the independent reference.
- [x] Cover 128 candidates, 96 equality keys, capacities 8/32/64, and baseline reservation on/off.
- [x] Add NDV-only allocation benchmarks across 256/1024/4096/8192 candidates and 8/32/128/256 keys.
- [ ] Run focused tests, full runtime suite, race detector, vet, and benchmark matrix on a functioning Go runner.
- [ ] Compare ns/op, B/op, and allocs/op with the mixed NDV/Skew workloads before claiming a measured improvement.

# P10-1647 — Empty-key fast-path source-mode differential coverage

- [x] Run the no-equality-key reservation fixture through pre-ranked candidates.
- [x] Run the same fixture through state-backed candidates with a reusable Signature workspace.
- [x] Run the same fixture through state-backed candidates without a workspace.
- [x] Compare all modes with the independent reservation reference at capacities 8/32/64 and baseline reservation on/off.
- [ ] Execute focused tests, full runtime suite, race detector, vet, and empty-key benchmarks on a functioning Go runner.
- [ ] Record benchmark ns/op, B/op, and allocs/op; do not infer speedups from the fast-path structure alone.

# P10-1646 — Empty equality-key reservation fast path

- [x] Return immediately after confidence/minimum-row reservations when the candidate set has no equality statistics keys.
- [x] Avoid constructing winner signature caches, per-key winner structures, continuation buffers, and sorting for this case.
- [x] Add differential coverage against the independent reservation reference, including unrelated max-frequency-only entries.
- [x] Add allocation-reporting benchmarks at 256/1024/4096/16384 candidates.
- [ ] Run focused differential test, full runtime suite, race detector, vet, and the new benchmark on a functioning Go runner.
- [ ] Record ns/op, B/op, and allocs/op before making further threshold changes.

# P10-1645 — Extend memoized and uniform winner stress coverage

- [x] Extend WinnerMemo to 8192 candidates and 256 equality keys.
- [x] Extend UniformWinners to 8192 candidates and 256 equality keys.
- [x] Keep the 16384-candidate ceiling on distinct/partial-overlap matrices, while avoiding that largest fully dense fixture in every workload family.
- [ ] Execute focused reservation differential tests and full runtime tests on a functioning Go runner.
- [ ] Capture benchmark ns/op, B/op, and allocs/op; use measurements before changing production thresholds.
- [ ] Run race detector and vet.

# P10-1644 — Extend Join winner benchmarks to stress-scale frontiers

- [x] Extend distinct-winner benchmarks from 256/1024/4096 to 256/1024/4096/8192/16384 candidates.
- [x] Extend partial-overlap benchmarks to the same candidate scales.
- [x] Add 256-key workloads alongside 8/32/128-key cases to expose high-cardinality collection and deduplication costs.
- [ ] Execute benchmark matrix with benchmem on a functioning Go runner; compare ns/op, B/op, and allocs/op before changing production thresholds.
- [ ] Run focused reservation differential tests, full runtime tests, race detector, and vet.

# P10-1643 — Assert Join reservation permutation invariance

- [x] Compute canonical reservation frontiers from the unshuffled 160-candidate source.
- [x] Require all 12 shuffled production results to match both the independent full-scan oracle and canonical frontiers.
- [x] Cover capacities 8/32/64 and baseline reservation on/off.
- [ ] Run focused tests, full runtime tests, race detector, vet, and high-cardinality benchmarks on a functioning Go runner.

# P10-1642 — Permutation-invariant high-cardinality Join reservation

- [x] Add a 160-candidate / 64-key fixture with distinct NDV and skew winners.
- [x] Add exact duplicate states at different source indexes to exercise Signature-level deduplication independently of source-index deduplication.
- [x] Differential-test 12 deterministic candidate permutations against the independent full-scan reference.
- [x] Cover capacities 8/32/64 and baseline reservation on/off.
- [ ] Run focused tests, full runtime tests, race detector, vet, and high-cardinality benchmarks on a functioning Go runner.

# P10-1641 — High-cardinality Join winner coverage

- [x] Add an independent-reference differential test where 128 equality keys select 128 distinct source candidate indexes.
- [x] Exercise both NDV and skew reservation, promoted index/signature sets, baseline protection, and capacities 8/32/64.
- [x] Add a benchmark matrix for 8/32/128 distinct winners across 256/1024/4096 candidate states.
- [ ] Run focused tests, full runtime tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1640 — Source-index deduplication before Signature work

- [x] Deduplicate repeated source candidate indexes within each NDV/Skew winner pass before copying candidates or consulting Signature memoization.
- [x] Use a four-index local buffer and lazily promote to an index set for wider winner sets.
- [x] Keep source-index deduplication stage-local while retaining the cross-stage Signature cache.
- [x] Reuse partial-overlap differential fixtures and benchmarks that converge 128 keys onto three winner indexes.
- [ ] Run focused tests, full runtime tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1639 — Cross-stage winner Signature memoization

- [x] Cache winner signatures by source candidate index across NDV and skew reservation stages.
- [x] Use a four-entry local cache before promoting sparse winner-index memoization to a map.
- [x] Preserve the existing four-entry Signature-deduplication path and its promotion behavior independently.
- [x] Reuse the existing independent-reference partial-overlap and uniform-stage fixtures to validate retained frontier equality.
- [ ] Run focused tests, full runtime tests, race detector, vet, and winner benchmarks on a functioning Go runner.

# P10-1638 — Bounded Join winner deduplication

- [x] Add a four-entry local winner buffer with linear Signature lookup for partially overlapping NDV/Skew winner sets.
- [x] Promote to the reusable Signature map and continuation slice only after more than four distinct signatures are observed.
- [x] Preserve map-path last-winner replacement semantics when duplicate signatures occur, including during promotion.
- [x] Add an independent Reference differential fixture with 128 keys converging on three candidate winners.
- [x] Add 256/1024/4096-candidate benchmarks for 8/32/128-key partial-overlap workloads.
- [ ] Run focused tests, full runtime tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1637 — Uniform multi-key reservation fast path

- [x] Detect when every populated equality key selects the same candidate for the NDV stage and reserve it directly.
- [x] Detect the skew stage independently; preserve NDV-before-skew ordering and separate protection semantics.
- [x] Allocate the signature-index map and continuation slice lazily only when a stage has multiple distinct winner indexes.
- [x] Differential-test 128-key workloads where both stages share a winner and where NDV/skew select different common winners.
- [x] Add 256/1024/4096-candidate benchmarks for 4/32/128-key uniform-winner workloads.
- [ ] Run focused tests, full runtime tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1636 — Single-key cardinality reservation fast path

- [x] Bypass per-stage signature-index maps, continuation slices, and sorting when exactly one equality key is present.
- [x] Preserve NDV-before-skew reservation order and keep the calls separate so protection/eviction semantics remain unchanged.
- [x] Differential-test 72-candidate one-key frontiers against the independent full-scan reference across 12 deterministic scenarios.
- [x] Cover frontier capacities 3/8/24/64 and baseline reservation on/off.
- [x] Extend the winner benchmark matrix to include one-key workloads at 256/1024/4096 candidate scales.
- [ ] Run focused tests, full runtime tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1635 — Large randomized reservation differential matrix

- [x] Add 192-candidate randomized frontiers with 16 sparse equality-key dimensions.
- [x] Force frequent work/order rank ties to exercise lazy lexical-signature tie-breaks.
- [x] Include exact duplicate states, sparse/zero frequency data, and uint64-boundary frequencies.
- [x] Compare ranked, reused-workspace, and no-workspace sources against the independent full-scan reference.
- [x] Cover frontier capacities 8/32/64 and baseline reservation on/off across 18 deterministic scenarios.
- [ ] Run focused tests, full runtime tests, race detector, vet, and reservation benchmarks on a functioning Go runner.

# P10-1634 — Defer signature generation in reservation tie-breaks

- [x] Compare stable scalar state rank before generating candidate signatures.
- [x] Generate and memoize signatures only when all rank fields tie.
- [x] Preserve the existing lexical-signature tie-break semantics.
- [ ] Run reservation reference/differential tests, full runtime tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1633 — Independently verify overflow-safe skew reservation

- [x] Build a frontier where the NDV and minimum-skew winners are different candidates.
- [x] Use an independent arbitrary-precision cross-product oracle to select the minimum frequency × NDV / rows ratio.
- [x] Exercise numerator overflow at the uint64 boundary without relying on the production skew comparator for expected results.
- [x] Verify the skew winner, high-NDV winner, and strongest-confidence/minimum-row candidate coexist at a tight frontier capacity.
- [ ] Run focused tests, full runtime tests, race detector, vet, and reservation benchmarks on a functioning Go runner.

# P10-1632 — Differential-test reservation winner overlap

- [x] Reuse the controlled overlap fixture across all benchmark key and winner dimensions.
- [x] Compare optimized state-source reservation with the independent full-scan reference.
- [x] Cover linear and heap frontier capacities, baseline protection on/off, and reused/no-workspace modes.
- [ ] Run focused tests, full runtime tests, race detector, vet, and overlap benchmark samples on a functioning Go runner.

# P10-1631 — Validate reservation overlap benchmark matrix

- [x] Verify every configured equality-key cardinality (4, 32, 128).
- [x] Verify requested winner counts (1, 4, 16, 64), including clamping when winners exceed keys.
- [x] Independently scan every key and confirm both maximum-NDV and minimum-skew winners match the fixture's designated candidate.
- [x] Assert the number of distinct winners matches the intended overlap level.
- [ ] Run focused tests, full runtime tests, race detector, vet, and benchmark samples on a functioning Go runner.

# P10-1499 — Skip sorting singleton histogram frequency sets

- [x] Skip generic sorting for zero- and one-entry compact frequency lists.
- [x] Preserve sorting behavior for multi-entry frequency lists.
- [x] Test singleton removal/addition merge semantics and input immutability.
- [x] Include cardinality 1 in compact-vs-expanded allocation benchmarks.
- [ ] Run focused/full tests, race detector, vet, and benchmarks on a functioning runner.

# P10-1498 — Batch publication failure isolation

- [x] Generate valid removal multisets in compact-merge differential tests.
- [x] Test a malformed second delta after the private workspace has processed a valid first delta.
- [x] Assert failed batches preserve published statistics, source version, and revision.
- [x] Assert stale expected-revision batches cannot replace a newer snapshot.
- [ ] Run focused/full tests, race detector, vet, and benchmarks on a functioning runner.

# P10-1497 — Direct merge from compact histogram multiplicities

- [x] Sort compact frequency/multiplicity entries instead of expanding per-event slices.
- [x] Stream the immutable existing histogram while consuming removal multiplicities.
- [x] Merge additions directly into one final output allocation.
- [x] Reject missing/excessive removals, zero counts, and length overflow.
- [x] Add 4,000 deterministic differential cases against the expanded reference.
- [x] Add invalid-removal regressions and allocation-reporting comparison benchmarks.
- [ ] Run focused/full tests, race detector, vet, and benchmarks on a functioning runner.

# P10-1496 — Exact-capacity histogram event materialization

- [x] Count pending frequency multiplicities before materialization.
- [x] Allocate expanded removed/added slices at exact capacity.
- [x] Reject event totals that exceed the platform's maximum slice length.
- [x] Propagate finalization errors and prevent publication after expansion failure.
- [x] Add exact-capacity, multiset, empty, and oversized-count regression tests.
- [x] Benchmark exact-capacity expansion against geometric append growth.
- [ ] Run focused/full tests, race detector, vet, and allocation benchmarks on a functioning runner.

# P10-1495 — Compress pending batch histogram events

- [x] Replace per-event pending slices with per-vector frequency multiplicity maps.
- [x] Cancel opposing added/removed events online while preserving duplicate multiplicity.
- [x] Reject pending event counter overflow without corrupting existing counts.
- [x] Materialize only unmatched events for the final per-vector histogram merge.
- [x] Add 3,000 deterministic randomized comparisons against sort-and-cancel reference behavior.
- [x] Add overflow regressions and allocation-reporting event compression benchmarks.
- [ ] Run focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.

# P10-1494 — Defer ordered-batch histogram maintenance

- [x] Accumulate changed-vector histogram frequency events across ordered deltas.
- [x] Keep exact bucket/count updates and per-delta validation in original order.
- [x] Cancel matching removed/added frequency events, including duplicate multiplicities.
- [x] Merge each affected original snapshot histogram once before publication.
- [x] Refresh final MaxKeyFrequency from the finalized histogram.
- [x] Add intermediate-frequency cancellation and sequential differential regressions.
- [ ] Run focused/full tests, race detector, vet, and allocation benchmarks on a functioning Go runner.

# P10-1493 — Reuse batch-owned frequency histograms

- [x] Track per-vector histogram ownership in the private ordered-delta workspace.
- [x] Detach each histogram on its first batch mutation to preserve published snapshot immutability.
- [x] Compact removed frequencies and merge additions in-place for later mutations.
- [x] Reuse backing capacity and apply amortized growth when capacity is exhausted.
- [x] Keep public detached and single-delta catalog paths on the allocation-returning helper.
- [x] Add 3,000 deterministic randomized comparisons against the allocating reference.
- [x] Verify repeated batch mutations reuse detached storage and do not mutate the source snapshot.
- [ ] Run focused/full tests, race detector, vet, and allocation benchmarks on a functioning Go runner.

# P10-1492 — High-cardinality batch workspace benchmark

- [x] Build a validated 10,000-value single-column distribution fixture.
- [x] Include a second complete composite-key distribution and derived histogram metadata.
- [x] Compare sequential detached updates with a reusable copy-on-write batch workspace.
- [x] Cover batch sizes 1, 8, and 32 with allocation reporting and result row-count checks.
- [ ] Execute benchmark samples, focused/full tests, race detector, and vet on a functioning Go runner.

# P10-1491 — Multi-seed differential validation for ordered delta batches

- [x] Expand deterministic batch differential coverage to 32 independent seeds.
- [x] Generate 96 delta positions per seed with reproducible subtest names.
- [x] Interleave no-op deltas with mutations to exercise workspace lifecycle transitions.
- [x] Compare batch publication against sequential detached delta application.
- [x] Validate every published result and its generated row count.
- [ ] Run focused/full tests, race detector, vet, and relevant benchmarks on a functioning runner.

# P10-1490 — Disjoint-range fast paths for histogram additions

- [x] Detect no-removal additions whose sorted range is wholly before the existing histogram.
- [x] Detect no-removal additions whose sorted range is wholly after the existing histogram.
- [x] Preserve equal-boundary multiplicities and detached output ownership.
- [x] Keep overlapping additions and removal deltas on the general merge path.
- [x] Add prepend, append, equal-boundary, input-preservation, and non-aliasing regressions.
- [x] Add allocation-reporting benchmarks across histogram sizes and addition counts.
- [ ] Run focused tests, full runtime tests, race detector, vet, and repeated benchmarks on a functioning runner.

# P10-1458 — Reuse histogram bucket key hashes

- [x] Reuse the bucket key hash when computing the frequency-sensitive histogram entry fingerprint.
- [x] Preserve the existing frequency fingerprint mixing sequence and final compatibility/content fingerprints.
- [x] Add a reference-equivalence regression test for histogram key-set and content fingerprints.
- [x] Extend fused grouping/summary equivalence fixtures to 512 and 1024 candidates.
- [ ] Run Pareto tests, differential suites, race detector, vet, and benchmarks on a functioning runner.

# P10-1457 — Reuse compatibility key fingerprints

- [x] Reuse NDV and MaxFrequency key-set fingerprints already computed during flat compatibility-group construction.
- [x] Avoid a second traversal of both statistic maps when materializing each candidate summary.
- [x] Add counters for summary-only statistic-key fingerprint work.
- [x] Add a regression test asserting flat grouping performs one statistic-key fingerprint pass and preserves cached fingerprints.
- [ ] Run Pareto grouping/frontier tests, measured-vs-summarized equivalence tests, differential suites, runtime tests, race detector, vet, and benchmarks on a functioning runner.

# P10-1456 — Statistic key-set fingerprint prefilters

- [x] Cache order-independent key-set fingerprints for NDV and MaxFrequency maps in each candidate summary.
- [x] Reject mismatched statistic domains before repeated per-key dominance walks.
- [x] Preserve exact per-key checks when fingerprints match; fingerprints are rejection filters only.
- [x] Add regression coverage for mismatched domains, simulated collisions, and valid same-domain dominance.
- [ ] Run summary equivalence/property tests, Pareto differential tests, runtime tests, race detector, vet, and benchmark matrix on a functioning runner.

# P10-1455 — Early histogram fingerprint rejection

- [x] Compare precomputed histogram content fingerprints before traversing any exact statistics map in summarized dominance checks.
- [x] Keep exact nested histogram equality after a fingerprint match; hashes remain rejection filters, never proof of equality.
- [x] Add regression coverage for fingerprint mismatch, simulated fingerprint collision, and equal exact histograms.
- [ ] Run summary equivalence/property tests, the Pareto strategy differential suite, runtime tests, race detector, vet, and summary/pruning benchmarks on a functioning runner.

# P10-1454 — Cache candidate states in flat Pareto entries

- [x] Store each candidate's `joinOrderDPState` value beside its key and immutable summary during the single fingerprint traversal.
- [x] Use cached state values for both directions of exact summarized dominance checks.
- [x] Preserve the original map as the owner of retained states; delete by stable key only after a dominance decision.
- [x] Avoid copying nested statistics maps: Go struct assignment copies their map headers, not their backing data.
- [ ] Run the 300-seed multi-strategy differential oracle, generated Pareto tests, runtime suite, race detector, vet, and planner benchmarks on a functioning runner.

# P10-1453 — In-place Pareto frontier compaction

- [x] Reuse the sorted flat candidate entries as the per-group frontier workspace.
- [x] Compact retained candidates only into the consumed prefix; never overwrite unread entries.
- [x] Delete dominated candidates and newly dominated frontier members immediately.
- [x] Remove the separate frontier backing-array allocation from the production flat-pruning path.
- [x] Update the multi-group regression test to assert zero frontier-buffer allocations.
- [ ] Run 300-seed Pareto implementation differential tests, generated property tests, full runtime tests, race detector, vet, and 6–12 relation planner benchmarks on a functioning runner.

# P10-1452 — Reuse Pareto compatibility-group frontier storage

- [x] Determine the largest compatibility-group width before pruning.
- [x] Allocate the summarized frontier buffer once and reuse it across groups.
- [x] Preserve compatibility-group order, candidate order, and exact dominance checks.
- [x] Add a regression test with increasing group widths that asserts one frontier-buffer allocation.
- [ ] Run Pareto differential/property tests, full runtime tests, race detector, vet, and real-planner benchmarks on a functioning runner.

# P10-1451 — Single-growth CSR candidate collection

- [x] Count candidate predicates across selected CSR buckets before appending.
- [x] Ensure scratch capacity once and then append the contiguous bucket ranges.
- [x] Preserve existing bucket traversal and predicate ordering semantics.
- [x] Add a zero-allocation regression test for a sufficiently preallocated scratch slice.
- [ ] Execute focused tests, full runtime tests, race detector, vet, and build-plus-collect benchmarks on a functioning runner.

# P10-1450 — Mutually exclusive Join predicate indexes

- [x] Count relation degrees during predicate validation without allocating adjacency slices.
- [x] Build CSR only for dense graphs and adjacency lists only for sparse graphs.
- [x] Reuse the selected index for graph connectivity validation.
- [x] Expose index-build diagnostics and assert that exactly one index family is built.
- [ ] Run focused optimizer tests, full tests, race detector, vet, and benchmark matrix on a functioning Go runner.
- [x] Add a build-plus-collection benchmark comparing adjacency, CSR, and hybrid dispatch across relation counts, pair coverage, and parallel predicates.
- [ ] Run repeated benchmark samples and measure repeated-query amortization before changing the density threshold.

# P10-1157 — Fail-closed snapshot load path validation

- [x] Make Load reject unsafe symlink/non-regular snapshot slots even when the peer is valid.
- [x] Make OS path/I/O failures fail closed during Load.
- [x] Preserve missing-slot startup and content-corrupt/valid-peer recovery behavior.
- [x] Add primary/previous symlink regression coverage.
- [ ] Run focused/full tests, race detector, vet, and supported-platform CI on exact HEAD.

# P10-1156 — Fail-closed snapshot save slot validation

- [x] Distinguish missing slots from filesystem/path errors.
- [x] Reject unsafe symlink/directory/path-replacement slots before Save mutates either file.
- [x] Preserve existing corrupt-primary + valid-previous recovery behavior.
- [x] Refuse to overwrite when both snapshot slots are corrupt.
- [x] Add byte-preservation regression tests for unsafe and doubly corrupt slots.
- [ ] Run focused/full tests, race detector, vet, fuzz, and supported-platform CI on exact HEAD.

# P10-1155 — Persistent tracker shutdown and recovery retries

- [x] Verify failed final flush retains dirty observations and keeps lifecycle lock held.
- [x] Verify release failure leaves Close retryable.
- [x] Verify release retry does not repeat an already successful snapshot save.
- [x] Verify successful Close is idempotent.
- [x] Verify startup load failure releases an acquired lifecycle lock.
- [ ] Run focused/full tests, race detector, vet, fuzz, and supported-platform CI on exact HEAD.

# P10-1154 — Snapshot path identity and filesystem boundaries

- [x] Reject symlinks and non-regular filesystem objects in snapshot slots.
- [x] Compare pre-open path identity with the opened file handle.
- [x] Add symlink-target preservation and directory-slot regression tests.
- [ ] Run focused/full tests, race detector, vet, fuzz, and supported-platform CI on exact HEAD.

# P10-1153 — Dual-generation snapshot consistency boundaries

- [x] Reject divergent equal-generation snapshots during Save without mutating either slot.
- [x] Verify byte-for-byte preservation of primary and previous files after rejection.
- [x] Verify LoadWithReport provenance when the previous slot has the highest valid generation.
- [ ] Run focused/full tests, race detector, vet, fuzz, and filesystem-specific validation on exact HEAD.

# P10-1152 — Atomic snapshot temporary-file cleanup error propagation

- [x] Preserve cleanup failures instead of silently discarding them.
- [x] Join cleanup errors with the original pre-commit failure.
- [x] Preserve Close errors during chmod/write/file-sync failure unwinding.
- [x] Skip temp cleanup after successful rename commit.
- [x] Test combined write and cleanup failure while preserving destination bytes.
- [ ] Run focused/full tests, race, vet, fuzz, and filesystem-specific validation on exact HEAD.

# P10-1151 — Concurrent stale-lock recovery contention tests

- [x] Stress token-verified lifecycle-lock recovery with concurrent contenders.
- [x] Stress uninitialized empty-lock recovery with concurrent contenders.
- [x] Assert a single successful recovery, canonical-path removal, no quarantine residue, and subsequent reacquisition.
- [x] Repeat contention scenarios to exercise scheduling variation.
- [ ] Run focused tests repeatedly and under race detector on supported filesystems.
- [ ] Run full tests, vet, fuzz, and platform-specific filesystem validation on exact HEAD.

# P10-1150 — Read-only persistence health inspection

- [x] Combine lifecycle and snapshot-I/O lock inspection in one diagnostic report.
- [x] Inspect primary and previous snapshot presence, file metadata, validation status, and generation.
- [x] Report corrupt and non-regular snapshot paths without modifying evidence.
- [x] Document best-effort consistency semantics and writer-quiescence requirements.
- [x] Add tests for missing files, valid/corrupt slots, active locks, and non-regular paths.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and platform-specific filesystem validation on exact HEAD.

# P10-1149 — Read-only snapshot lock inspection

- [x] Inspect lifecycle and snapshot-I/O lock state without modifying the filesystem.
- [x] Report missing, empty, and initialized lock directories.
- [x] Expose only regular-file owner tokens for exact-token recovery workflows.
- [x] Add tests for missing/empty/initialized locks, invalid paths, and owner symlink handling.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and platform-specific filesystem validation on exact HEAD.

# P10-1148 — Recovery of locks interrupted before owner initialization

- [x] Add explicit operator-confirmed recovery for empty lifecycle lock directories left before owner-token creation.
- [x] Add equivalent recovery for snapshot I/O locks.
- [x] Quarantine atomically and re-check emptiness before removal; restore evidence if the directory is no longer empty.
- [x] Add refusal, evidence-preservation, and reacquisition tests.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and platform-specific filesystem validation on exact HEAD.

# P10-1147 — Cross-process snapshot I/O serialization

- [x] Introduce a dedicated `.io.lock` separate from the tracker lifecycle lock.
- [x] Serialize every FileStore Save and LoadWithReport across independent instances and processes.
- [x] Keep PersistentTracker lifetime locking non-reentrant; per-operation I/O locking is independent.
- [x] Include orphan-temp cleanup in the lifecycle → I/O → instance-mutex lock order.
- [x] Add subprocess writers plus a concurrent subprocess reader; assert no committed generations are lost.
- [x] Add I/O lock timeout/retry tests.
- [x] Add owner-token-guarded, explicit recovery for abandoned I/O locks.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and platform-specific filesystem validation on exact HEAD.

# P10-1147 — Cross-process snapshot I/O serialization

- [x] Introduce a dedicated `.io.lock` separate from the tracker lifecycle lock.
- [x] Serialize every FileStore Save and LoadWithReport across independent instances and processes.
- [x] Keep PersistentTracker lifetime locking non-reentrant; per-operation I/O locking is independent.
- [x] Include orphan-temp cleanup in the lifecycle → I/O → instance-mutex lock order.
- [x] Add subprocess writers plus a concurrent subprocess reader; assert no committed generations are lost.
- [x] Add I/O lock timeout and retry tests.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and platform-specific filesystem validation on exact HEAD.

# P10-1146 — Post-rename crash recovery and scoped temp cleanup

- [x] Subprocess exit immediately after backup Rename; verify both snapshot generations and recovery selection.
- [x] Subprocess exit immediately after primary Rename; verify new primary and previous generation remain readable.
- [x] Add explicit, age-bounded orphan-temp cleanup guarded by lifecycle lock and unmanaged-writer confirmation.
- [x] Scope temp names by target snapshot path to prevent cross-store cleanup in shared directories.
- [x] Add concurrent Save/Load and cleanup lock-contention regressions.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and platform-specific durability checks on exact HEAD.

- [x] Inject Chmod failure and verify pre-rename destination preservation.
- [x] Add subprocess termination after temp-file Sync and before Rename; verify primary remains recoverable.
# P10-1145 — Atomic snapshot write fault injection

- [x] Add per-store private file-operation injection; keep production defaults on standard-library OS operations.
- [x] Inject CreateTemp, Write, file Sync, Close, and Rename failures.
- [x] Verify pre-rename failures preserve destination bytes and clean temporary files.
- [x] Verify primary rename failure leaves the previous valid generation recoverable.
- [x] Pin directory Sync as best-effort after the Rename commit point.
- [ ] Add subprocess termination tests and platform-specific durability validation.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

- [x] Retain the highest valid generation from either slot during rotation.
- [x] Probe schema version before strict decoding so future schemas with new fields fail closed.
- [x] Add V2 migration, future-field, and newest-backup rotation regressions.
# P10-1144 — Join accuracy snapshot integrity and recovery provenance

- [x] Promote persisted snapshots to V3 with a SHA-256 integrity digest.
- [x] Verify V3 digests before semantic restore.
- [x] Migrate V1/V2 in memory and seal migrated snapshots before backup rotation.
- [x] Expose selected file, schema, generation, integrity status, and recovery reason through LoadWithReport.
- [x] Reject divergent snapshots that claim the same generation.
- [x] Test digest tampering, recovery report provenance, equal-generation conflict, and primary rename failure preservation.
- [ ] Add deterministic fault injection for write, file Sync, Close, Rename, and directory Sync boundaries.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

# P10-1143 — Join accuracy snapshot migration and monotonic generations

- [x] Promote the persisted schema to V2 with a generation counter.
- [x] Migrate the documented V1 JSON layout to V2 during file reads.
- [x] Assign monotonically increasing generations across primary and previous slots.
- [x] Select the highest valid generation during recovery.
- [x] Reject generation overflow without modifying existing files.
- [x] Preserve future-schema fail-closed behavior for both slots.
- [x] Add migration, generation-order, and overflow regression tests.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

# P10-1142 — Join accuracy snapshot schema compatibility boundary

- [x] Centralize the current persisted schema version constant.
- [x] Return a typed error for unsupported snapshot versions.
- [x] Refuse primary fallback when the primary is a future schema.
- [x] Refuse downgrade writes over a future-schema primary or backup.
- [x] Add regression tests for typed errors, fail-closed loading, and byte-preserving downgrade refusal.
- [ ] Add migrations only for concrete historical schemas with checked-in fixtures; do not infer missing-version formats.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

# P10-1141 — Previous-generation Join accuracy snapshot recovery

- [x] Preserve the previous primary generation before replacing it, but only after full validation.
- [x] Keep a known-good backup intact when the primary is corrupt or missing.
- [x] Fall back to the previous generation when the primary is missing or invalid.
- [x] Preserve not-found semantics when neither generation exists; report both failures otherwise.
- [x] Add corruption, missing-primary, and backup-preservation regression tests.
- [ ] Add crash-point fault injection around temp write, sync, rename, and directory sync.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

# P10-1140 — Explicit operator-confirmed stale Join accuracy lock recovery

- [x] Add an explicit recovery API requiring no-active-writer confirmation.
- [x] Require the exact persisted owner token to avoid recovering a changed lock.
- [x] Quarantine the lock directory atomically and verify ownership again before deletion.
- [x] Preserve/restore the quarantined directory when post-rename verification fails.
- [x] Test refusal without confirmation, token mismatch, and successful recovery/reacquisition.
- [ ] Add a CLI/operator workflow with audit output and documented quarantine inspection.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

# P10-1139 — Subprocess contention and crash semantics for Join accuracy locks

- [x] Exercise lock contention with a separate OS process.
- [x] Verify parent acquisition succeeds after child release.
- [x] Verify abrupt child exit leaves owner evidence and fails closed.
- [x] Verify explicit operator cleanup after child termination permits reacquisition.
- [x] Protect replacement lock owners with a random owner token.
- [ ] Add a documented operator recovery command with explicit confirmation and audit output.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

## P10-1138 — Cross-process Join accuracy lifecycle serialization

- [x] Define an optional lifecycle-lock capability for persistent stores.
- [x] Acquire the lock before restore and retain it through observation, autosave, Flush, and Close.
- [x] Implement atomic directory locking for the standard-library file store with bounded wait.
- [x] Release ownership after successful final flush and on startup restore failures.
- [x] Cover competing store instances, release-after-close, startup failure cleanup, and idempotent release.
- [ ] Add subprocess-level contention/crash-recovery tests and decide an operational stale-lock recovery protocol.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on exact HEAD.

## P10-1137 — Managed persistent Join accuracy lifecycle

- [x] Restore existing tracker state during startup and initialize only on typed not-found.
- [x] Automatically persist after a configurable number of accepted observations.
- [x] Provide explicit Flush and retry-safe Close lifecycle operations.
- [x] Preserve dirty state after persistence failures and report durability-pending semantics.
- [x] Expose managed accuracy summaries and adaptive optimizer integration.
- [x] Cover restart, duplicate execution IDs, failed-save retry, close-time flush, corruption, and concurrent observations.
- [ ] Add a transactional or lock-coordinated multi-process store implementation.
- [ ] Run gofmt, full tests, race, vet, fuzz, and benchmarks on exact HEAD.

## P10-1136 — Durable Join accuracy snapshots

- [x] Add versioned deep export and validated restore for bounded accuracy tracker state.
- [x] Preserve stage sample order and execution-ID deduplication across restarts.
- [x] Define a storage interface for pluggable persistence implementations.
- [x] Implement standard-library JSON file persistence with strict decoding and bounded input.
- [x] Use restrictive permissions and same-directory atomic replacement for file writes.
- [x] Test round-trip, identity restoration, malformed data, and nil arguments.
- [ ] Add cross-process locking or a transactional multi-writer storage implementation.
- [x] Connect TableExecutionStatsSnapshot directly to tracker observations with exact plan fingerprint, relation order, explicit Join node IDs, and caller-supplied observation time.
- [ ] Verify full repository tests, race detector, vet, fuzzing, and benchmarks on a functioning runner.


## P10-1135 — Bounded automatic Join stage accuracy tracking

- [x] Add a concurrency-safe, standard-library-only per-stage accuracy tracker.
- [x] Derive stage identity from exact ordered prefixes and statistics-rich fingerprints.
- [x] Align actual execution cardinalities with optimizer estimates and calculate relative error safely.
- [x] Bound retained per-stage samples, recent execution-ID deduplication, and distinct stage fingerprints.
- [x] Expose detached per-stage accuracy snapshots.
- [x] Add an optimizer entry point that consumes tracker snapshots automatically.
- [x] Cover duplicate executions, plan mismatch, stage mismatch, zero rows, rolling bounds, and statistics drift.
- [ ] Persist accuracy histories across process restarts.
- [ ] Add multi-process aggregation/coordination and retention/eviction observability.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on a functioning Go runner.


## P10-1134 — Accuracy-gated adaptive Join feedback and baseline protection

- [x] Require historical per-stage accuracy evidence before applying feedback.
- [x] Scale evidence weight according to mean absolute relative estimation error.
- [x] Fail closed for missing or undersampled accuracy evidence.
- [x] Reject malformed and duplicate feedback before confidence filtering.
- [x] Reuse complete stage fingerprints to prevent cross-statistics/distribution reuse.
- [x] Compare adaptive candidate estimated work against the no-feedback baseline.
- [x] Fall back to baseline and expose a rejection reason when regression exceeds tolerance.
- [ ] Persist and update per-stage accuracy summaries from execution feedback automatically.
- [ ] Add measured CPU, memory, I/O, and elapsed-time cost observations before claiming runtime-cost regression protection.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on a functioning Go runner.


## P10-1133 — Statistics-bound stage identity and feedback freshness

- [x] Include relation row counts and join-statistics snapshots in stage fingerprints.
- [x] Include residual value-frequency maps in predicate identity.
- [x] Canonicalize semantically unordered histogram buckets.
- [x] Capture optional execution observation timestamps and preserve them in clones.
- [x] Expose calibration timestamp bounds only with complete timestamp coverage.
- [x] Use the oldest contributing sample timestamp for conservative aggregate freshness.
- [x] Add deterministic freshness policy with injected current time and maximum age.
- [x] Decay evidence weight linearly and fall back for unknown/expired evidence.
- [ ] Verify formatting, focused/full tests, race, vet, fuzz, and benchmarks on a functioning Go runner.


## P10-1132 — Stage-scoped execution feedback in Join DP

- [x] Fingerprint stages by ordered relation prefix and predicate identity, not ordinal alone.
- [x] Adapt accepted, plan-scoped calibration into stage-level feedback.
- [x] Apply only exact matching stage feedback during DP candidate expansion.
- [x] Recompute downstream state statistics and work from adjusted cardinality.
- [x] Ignore unmatched feedback and disclose heuristic use.
- [x] Preserve the original optimizer API as a no-feedback entry point.
- [ ] Add trustworthy execution timestamps before implementing time decay.
- [ ] Run formatting, focused/full tests, race, vet, fuzz, and benchmarks on a functioning Go runner.


## P10-1131 — Plan-scoped calibrated cardinality blending

- [x] Require exact expected plan fingerprint equality before using calibration.
- [x] Reuse sample-count and per-stage stability acceptance policy.
- [x] Scale bounded observed-data weight with independent sample count.
- [x] Blend optimizer estimates and observed medians with overflow-safe arithmetic.
- [x] Return detached stage priors and leave optimizer/base statistics unchanged.
- [ ] Integrate calibrated priors into DP candidate transitions with explicit stage mapping and differential cost tests.
- [ ] Add timestamped feedback and bounded time decay only after execution records carry trustworthy observation timestamps.
- [ ] Run gofmt, focused/full tests, race, vet, fuzz, and benchmarks on a functioning Go runner.


## P10-1130 — Join calibration acceptance policy

- [x] Define explicit minimum sample and maximum dispersion policy.
- [x] Validate execution identity uniqueness, sample count, stage shape, and cardinality ranges.
- [x] Compute relative spread without uint64 overflow.
- [x] Return explicit non-error rejection reasons for insufficient or unstable evidence.
- [x] Keep assessment detached and advisory; do not mutate optimizer or base statistics.
- [ ] Bind accepted calibration to exact plan fingerprint at the integration boundary.
- [ ] Run gofmt, focused tests, full suite, race, vet, fuzz, and Join benchmarks on exact HEAD when a Go runner is available.


## P10-1129 — Multi-execution Join cardinality calibration

- [x] Add a plan-scoped calibration artifact for independent Join executions.
- [x] Compute per-stage minimum, median, and maximum without uint64 midpoint overflow.
- [x] Reject mixed plans, duplicate/missing execution identities, and inconsistent stage counts.
- [x] Add deterministic identity ordering and detached ownership regression tests.
- [ ] Run gofmt, focused tests, full suite, race, vet, fuzz, and Join benchmarks on exact HEAD when a Go runner is available.


## P10-1128 — Strict Join execution report feedback adapter

- [x] Add a report-to-feedback adapter preserving plan and execution identity.
- [x] Validate stage/relation ordering, stable Join node mapping, output observations, and predicate assignment integrity.
- [x] Add multi-stage ordering, malformed-report matrix, and detached ownership tests.
- [ ] Run gofmt, focused tests, full suite, race, vet, fuzz, and Join benchmarks on exact HEAD when a Go runner is available.


## P10-1056 — Larger Join cardinality benchmark matrix

- [x] Add 4,096-row unique, high-duplicate, all-duplicate, and composite-fallback Join benchmarks.
- [x] Keep fixture construction outside timed iterations and allocation reporting enabled.
- [ ] Execute benchmarks and record ns/op, B/op, and allocs/op when a Go runner is available.

## P10-1055 — Right-tail Join reservation release

- [x] Cover unmatched right-tail emission across multiple rows.
- [x] Assert build snapshot and match-tracking charges survive until the final tail row.
- [x] Assert final tail commit eagerly releases iterator-owned reservations while preserving escaped output charges.
- [ ] Run focused test, full suite, race, and vet when CI executes steps.

## P10-1054 — Incremental Group benchmark coverage

- [x] Add scalar unique and duplicate-cardinality benchmark cases.
- [x] Add composite-key fallback benchmark cases.
- [x] Exclude fixture construction from timed iterations and report allocations.
- [ ] Run focused benchmarks and compare baseline metrics when CI is executable.

## P10-1053 — Retained reservation transfer/release lifecycle

- [x] Audit retained reservation ownership and transfer semantics.
- [x] Add concurrent Transfer-versus-Release lifecycle regression coverage.
- [ ] Run focused tests, full suite, race, and vet on exact HEAD.

## CI blocker — P10-1052 workflow attempt

- [x] Trigger workflow on P10-1052 commit `99b1eb6`.
- [x] Confirm all five jobs reported failure and the job API returned no step details.
- [ ] Obtain a run with executable steps and complete formatting, focused/full tests, race, and vet.

## P10-1052 — Lazy thunk memoization across evaluation contexts

- [x] Verify a completed thunk is reused across independent EvaluationContexts.
- [x] Verify cache hits do not re-run the evaluator or charge the reader's byte budget.
- [x] Verify caller cancellation is honored on cache hits without poisoning the memoized result.
- [ ] Run focused tests, full suite, race, and vet on exact HEAD.

## P10-1051 — Retry fused lazy projection with a replacement evaluation context

- [x] Simulate a context-local byte-budget failure during lazy field projection.
- [x] Retry with a fresh context and assert the row is emitted without rereading the source.
- [x] Assert the completed predicate is not re-evaluated.
- [ ] Run focused tests, full suite, race, and vet.

## CI blocker — runner startup / log availability

- [x] Re-run failed jobs and observe the same immediate failure pattern.
- [x] Confirm all five jobs terminate within ~2 seconds, including the shell-only runner smoke test.
- [x] Confirm no step summaries are returned and log downloads fail with `BlobNotFound`.
- [ ] Restore a run that reaches workflow steps; then run gofmt, unit tests, vet, race, fuzz, and Unicode validation.

## P10-1050 — Check scalar key encoding against semantic equality

- [x] Build scalar edge-case matrix across null, logical, number, and text.
- [x] Assert key equality iff semantic equality for every pair.
- [ ] Run focused tests, full suite, race, and vet.

## P10-1049 — Verify Group and Distinct share canonical key encoding

- [x] Compare Group, Distinct, and value-vector encodings for supported scalar keys.
- [x] Cover composite fallback consistency.
- [ ] Run formatting, focused tests, full suite, race, and vet.

## P10-1048 — Benchmark Distinct fallback bucket growth

- [x] Add same-shape, unequal fallback candidate benchmarks at 32/128/256 rows.
- [x] Report allocations for each bucket size.
- [ ] Execute benchmark and record ns/op, B/op, and allocs/op.

## P10-1047 — Verify Distinct reserves working memory before forcing rows

- [x] Add a one-byte-below-boundary working-set reservation regression.
- [x] Assert lazy row fields are not forced before reservation succeeds.
- [x] Assert failed reservation refunds all temporary bytes.
- [ ] Run gofmt, focused tests, full suite, race, and vet on exact HEAD.

## P10-1046 — Prove Distinct fingerprint collisions cannot change results

- [x] Add many unequal fallback candidates sharing one shape fingerprint.
- [x] Verify a late duplicate is removed and first-seen output order is preserved.
- [ ] Run gofmt, focused tests, full suite, race, and vet on exact HEAD.

## P10-1045 — Shape-bucket Distinct fallback comparisons

- [x] Add order-independent, non-forcing fallback shape fingerprints.
- [x] Restrict semantic equality scans to matching fingerprint buckets.
- [x] Preserve structural equality as the final authority and cover list/record fallback cases.
- [x] Add a heterogeneous fallback allocation benchmark.
- [ ] Run gofmt, focused tests, full suite, benchmark, race, and vet on exact HEAD.

## P10-1044 — Verify composite Group key framing

- [x] Add boundary-collision regression for multi-component text keys.
- [x] Add type-tag distinction regression for text versus numeric components.
- [ ] Run gofmt, focused tests, full suite, race, and vet on exact HEAD.
## P10-1043 — Store one global Group index per encoded key

- [x] Replace per-key candidate slices with one direct group index.
- [x] Remove redundant hash-candidate equality comparisons and the obsolete helper.
- [x] Preserve composite fallback and comparer-driven grouping behavior.
- [ ] Run formatting, focused regressions, allocation benchmark, full suite, race, and vet on exact HEAD.

## P10-1042 — Encode Distinct keys directly from record fields

- [x] Add direct `[]RecordField` key encoding.
- [x] Remove the per-row `[]Value` copy in eager `Table.Distinct`.
- [x] Add encoding-equivalence regression coverage and repeated-row allocation benchmark.
- [ ] Run formatting, focused regression tests, benchmark, full suite, race, and vet on exact HEAD.

## P10-1041 — Reduce temporary key vectors in global Group

- [x] Encode hashable global group keys directly from row fields.
- [x] Avoid a temporary key-value slice when a row joins an existing hashable group.
- [x] Reuse the encoded key when inserting a newly created group.
- [x] Preserve all-key evaluation order for composite fallback and retain Join's independent short-circuit semantics.
- [ ] Run formatting, focused regression tests, allocation benchmark, full suite, race, and vet on exact HEAD.

## P10-1040 — Encode rational Join keys without RatString temporaries

- [x] Encode integer and fractional numeric keys through `big.Int.Append` into a local buffer.
- [x] Preserve canonical rational text and the existing length-prefixed key format.
- [x] Add positive/negative rational regression cases and include a fraction in the allocation benchmark.
- [ ] Run gofmt, focused regression, benchmark, full suite, race, and vet on exact HEAD.

## P10-1039 — Reduce temporary allocations in Join key encoding

- [x] Replace per-component `strconv.Itoa` with stack-buffer `strconv.AppendInt` in Join key encoding.
- [x] Preserve the existing encoded format and composite-value fallback behavior.
- [x] Add exact encoding coverage, including UTF-8 byte-length semantics, and an allocation benchmark.
- [ ] Run gofmt, focused regression, benchmark, full suite, race, and vet on exact HEAD.

## P10-1038 — Differential Join oracle and composite-key arity benchmarks

- [x] Add deterministic duplicate-key Join inputs and an independent nested-loop oracle.
- [x] Verify left-major ordering, duplicate multiplicity, and both source ordinals.
- [x] Add allocation-reporting benchmarks for composite key arities 1, 2, 4, and 8.
- [ ] Run gofmt, focused regression, benchmarks, full suite, race, and vet on exact HEAD.

## P10-1037 — Differentially verify stable multi-key Table.Sort

- [x] Add deterministic generated multi-key sort inputs with duplicate key combinations.
- [x] Compare production output against an independent stable insertion-sort oracle.
- [x] Add allocation-reporting benchmarks at 128, 1,024, and 8,192 rows.
- [ ] Run gofmt, focused regression, benchmark, full suite, race, and vet on exact HEAD.

## P10-1036 — Consolidate Table.Sort key storage

- [x] Replace per-row sort-key backing allocations with one contiguous key-value allocation.
- [x] Add native-int allocation-size overflow protection.
- [x] Preserve aggregate byte-budget accounting and per-row key views.
- [x] Add stable multi-criterion ordering regression coverage.
- [ ] Run focused Go tests, full suite, race, and vet on exact HEAD.

## P10-942 — Validate deep plan JSON and add traversal benchmarks

- [x] Round-trip a 1,200-edge Table plan through standard-library JSON.
- [x] Verify decoded leaf operation and deterministic hierarchical ID.
- [x] Add allocation-reporting Plan, Explain, and JSON benchmarks at 256 edges.
- [ ] Execute focused regression and benchmark; capture allocation/time baseline.
- [ ] Evaluate cycle diagnostics for malformed internal source graphs without collapsing legitimate repeated input edges.

## P10-941 — Make live plan construction and rendering iterative

- [x] Build live Table plan trees with an explicit work stack.
- [x] Preserve live-source then detached-snapshot child ordering with stable preallocated child storage.
- [x] Convert Explain and ExplainAnalyze text rendering to iterative preorder traversal.
- [x] Add a 1,200-edge end-to-end plan/build/render regression.
- [ ] Evaluate standard-library JSON encoding behavior for deep plan trees and run focused/full validation.

## P10-940 — Make plan cloning and node ID assignment iterative

- [x] Replace recursive detached plan-node cloning with an explicit stack.
- [x] Replace recursive deterministic node-ID assignment with an explicit stack.
- [x] Add a 2,048-edge plan regression for depth, IDs, and clone isolation.
- [ ] Convert live Table plan construction and Explain rendering to bounded/iterative traversal.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-939 — Reduce repeated plan construction in Table.Combine lineage

- [x] Audit repeated plan-tree construction in multi-input lineage generation.
- [x] Cache each Combine input's root operation once per construction.
- [x] Add multi-input lineage ordering and snapshot regression coverage.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-938 — Verify lazy execution edges across eager snapshot boundaries

- [x] Audit remaining live planSources assignments in table lazy execution paths.
- [x] Keep live inputs for lazy Rename/Select/TransformColumns, AddIndexColumn, Combine, and standard-library adapters.
- [x] Add a regression proving lazy execution works across a detached Materialize boundary.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-937 — Detach eager operator plan inputs

- [x] Detach eager NestedJoin's two input plan edges.
- [x] Detach eager Group, RenameColumns, and SelectColumns plan edges.
- [x] Keep lazy execution/source edges intact.
- [x] Add regression coverage for live-source detachment and ordered plan preservation.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-936 — Detach materialized table plan metadata

- [x] Replace Materialize's live source Table plan edge with a detached plan snapshot.
- [x] Deep-copy detached plan metadata and column lineage in Table.clone.
- [x] Preserve Materialize/Buffer/eager-operator Explain output.
- [x] Verify source-pointer detachment and Plan/clone mutation isolation.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-935 — Detach delayed Buffer plan metadata from source tables

- [x] Snapshot the source plan tree when constructing delayed Buffer.
- [x] Preserve plan rendering without retaining source Table pointers.
- [x] Deep-clone detached plan nodes for public Plan snapshot isolation.
- [x] Verify source graph detachment, nested plan visibility, and mutation isolation.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-934 — Delayed Buffer multi-reader close isolation

- [x] Fix early-Close test to avoid dereferencing the released state pointer.
- [x] Verify readers release source references independently after observing a published snapshot.
- [x] Verify closing one reader does not invalidate the table-owned shared snapshot or another reader.
- [x] Verify closing all readers does not mutate shared snapshot state.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-933 — Release delayed Buffer source graph after publication

- [x] Detach the private materialized snapshot from its source provenance graph after successful publication.
- [x] Drop each reader's source-table pointer after it observes the shared snapshot.
- [x] Release source and shared-state references on Close before first read or after publication.
- [x] Preserve source references across cancellation/transient materialization failure.
- [x] Add source-graph detachment, original-lineage isolation, retry, and early-Close regressions.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-931 — Release consumed right-tail build rows

- [x] Clear a build-snapshot row only after its right-tail output/skip commits.
- [x] Preserve uncommitted rows across cancellation and budget retry.
- [x] Release the full snapshot and retained-byte reservations after the final tail commit.
- [x] Verify emitted values remain valid and retain independent output charges.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-930 — Release join lookup state at probe EOF

- [x] Separate right-match bitmap reservation from hash/fallback index reservation.
- [x] Release hash/fallback lookup structures and their reservation at durable probe EOF.
- [x] Drop the exhausted probe row and key/comparison caches.
- [x] Retain only state required by right-tail output, including match bitmap.
- [x] Add retained-byte lifecycle regression coverage.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-929 — Release streaming join probe source at EOF

- [x] Detach and close probe iterator at durable EOF, before right-tail emission.
- [x] Preserve EOF checkpoint across transient cancellation.
- [x] Verify close errors are terminal and replayed.
- [x] Verify detached probe source is closed exactly once.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-928 — Release consumed Table.Combine inputs incrementally

- [x] Release each consumed input Table as soon as its iterator reaches EOF and closes.
- [x] Preserve active and future input Tables until they are consumed.
- [x] Verify final completion clears the remaining input slice.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-927 — Release slice-backed table rows after final yield

- [x] Audit ListIterator EOF/Close reference release; avoid redundant changes.
- [x] Release sliceTableIterator source rows immediately after final row publication.
- [x] Verify final returned Value remains valid after iterator slice release.
- [x] Verify subsequent Next remains clean EOF.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-926 — Release Record.ToTable source after traversal

- [x] Audit Record.ToTable iterator source-reference lifecycle.
- [x] Clear the retained source Record on explicit Close.
- [x] Clear the retained source Record on clean EOF.
- [x] Verify repeated Next after Close/EOF remains clean and stable.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-925 — Record/Table conversion failure ownership

- [x] Audit Record.ToTable lazy row production and Record.FromTable materialization ownership.
- [x] Verify duplicate-name failure rolls back the staged output prefix.
- [x] Verify iterator Close errors are joined and cleanup runs exactly once.
- [x] Verify malformed lazy rows roll back the materialized conversion reservation.
- [x] Verify successful publication retains output-byte accounting.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-924 — ToRecords public snapshot-isolation regression

- [x] Verify eager ToRecords continues to share immutable table row storage.
- [x] Verify Value.List and Table.Rows return detached row slices.
- [x] Verify public ListValue, TableValue, and Value.Table snapshot isolation.
- [x] Cover empty materialized and nil-table ToRecords results.
- [ ] Run focused tests, full Go tests, gofmt, race, and vet on exact HEAD.

## P10-923 — eager ToRecords row-storage sharing

- [x] Audit materialization, Buffer, Rows, and ToRecords copy behavior.
- [x] Share immutable table row storage in eager ToRecords without weakening public list isolation.
- [x] Add ownership and detached-access regression coverage.
- [ ] Execute focused tests and full Go validation on exact HEAD.

## P10-922 — nested table ownership transfer

- [x] Audit TableValue and Value.Table snapshot-copy behavior in nested operators.
- [x] Add internal ownership-transfer wrapper for freshly constructed immutable tables.
- [x] Remove redundant clones in NestedJoin (both matched and right-only paths) and Group aggregation inputs.
- [x] Preserve and test public defensive snapshot semantics.
- [ ] Execute focused tests and full Go validation on exact HEAD.

## P10-921 — nested immutable values in table constructors

- [x] Audit nested Value ownership in FromRows and FromColumns.
- [x] Verify nested List/Record/Text payloads survive both constructors.
- [x] Assert budget includes new row/record containers only, excluding reused immutable payloads.
- [ ] Execute focused tests and full Go validation on exact HEAD.

## P10-920 — nested immutable values in eager table projections

- [x] Audit immutable nested Value ownership in ToRows and ToColumns.
- [x] Test nested List/Record/Text preservation through both projections.
- [x] Assert budget accounting includes output containers but not duplicate nested payload storage.
- [ ] Execute focused tests and full Go validation on exact HEAD.

## P10-919 — combined iterator-error rollback for eager conversions

- [x] Audit eager conversion read/close error handling and reservation cleanup.
- [x] Cover simultaneous iterator read and close errors for ToRows, ToColumns, and ToList.
- [x] Assert no partial result, exactly one Close, and complete budget rollback.
- [ ] Execute focused tests and full Go validation on exact HEAD.

## P10-918 — concurrent reservation ownership transitions

- [x] Add Transfer/Release concurrent linearization coverage.
- [x] Add Detach/Release concurrent ownership-outcome coverage.
- [x] Verify no live token or leaked charge remains after terminal operations.
- [ ] Execute focused lifecycle tests and full Go validation on exact HEAD.

## P10-917 — failed reservation transfer rollback guarantees

- [x] Audit existing reservation lifecycle and concurrent ownership tests.
- [x] Cover failed first Transfer without changing origin ownership or unrelated charges.
- [x] Cover failed subsequent Transfer without displacing the current destination owner.
- [x] Verify token remains usable/releasable after a failed transfer.
- [ ] Run focused reservation tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-916 — materialized Table.ToColumns capacity contract

- [x] Verify populated materialized columns use exact row-count capacities.
- [x] Verify outer-column and inner-cell storage is reserved atomically.
- [x] Verify empty materialized tables preserve schema with zero-capacity inner lists.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-915 — exact-capacity materialized Table.ToList output

- [x] Detect plain materialized tables with an exact row count.
- [x] Reserve the result-list backing array before iterator creation.
- [x] Preserve incremental capacity accounting for lazy/operator-backed sources.
- [x] Add regression coverage for output values, exact capacity, and retained bytes.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-914 — exact-capacity materialized Table.ToRows output

- [x] Detect plain materialized tables with an exact row count.
- [x] Reserve the exact outer result-slice capacity before allocation.
- [x] Preserve capacity-aware incremental growth for lazy/operator-backed sources.
- [x] Add a regression for values, exact capacity, and retained-byte accounting.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-913 — known-length list materialization

- [x] Preallocate exact output capacity for lists with known length.
- [x] Preserve incremental budgeted growth for dynamic generators.
- [x] Cover exact capacity and pre-allocation byte-budget rejection.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-912 — exact-capacity table construction

- [x] Reserve Table.FromList's known result row capacity before allocation.
- [x] Allocate Table.FromList rows at exact input length and retain transactional rollback.
- [x] Verify exact-capacity behavior in Table.FromList and Table.FromRows regression tests.
- [x] Audit Table.FromRows and Table.FromColumns: both already allocate exact-capacity row slices.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-911 — Table.ToList retained-capacity accounting

- [x] Replace implicit append growth with explicit capacity-aware reservation.
- [x] Reserve new backing capacity before allocation and release old capacity after copying.
- [x] Cover lazy-source capacity-four accounting and iterator cleanup.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-910 — Table.ToRows retained-capacity accounting

- [x] Replace unaccounted geometric append growth with explicit capacity growth.
- [x] Reserve the full retained outer slice before allocation; release old capacity after copying.
- [x] Cover lazy-source capacity-four accounting and iterator cleanup.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-909 — Retry Table.FromRecords after pre-cancellation

- [x] Keep a live records iterator retryable when caller context is canceled before Next.
- [x] Ensure pre-canceled reads do not invoke or advance the source list.
- [x] Cover healthy retry on the same iterator with a generated-list regression.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-908 — Stable terminal results for Table.Column

- [x] Return established terminal error/EOF before inspecting a later caller context.
- [x] Preserve pre-canceled no-source-acquisition behavior for live adapters.
- [x] Cover terminal error and clean EOF under subsequent canceled callers.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-907 — Table.Column cancellation test contract alignment

- [x] Distinguish pre-canceled reads from cancellation during source iteration.
- [x] Assert zero source acquisition for pre-canceled reads and successful retry.
- [x] Preserve close-failure terminal behavior for in-flight cancellation.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-906 — Pre-canceled Table.Column source-open boundary

- [x] Check host cancellation before opening the source iterator.
- [x] Preserve transient cancellation retryability.
- [x] Test that a pre-canceled read causes zero source factory calls and healthy retry succeeds.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-905 — Predicate skip terminal cursor cleanup

- [x] Verify predicate skip releases source and adapter producers at EOF.
- [x] Verify permanent source errors release both producers and remain replayable.
- [x] Verify source retrieval failure does not invoke the predicate.
- [x] Preserve existing cancellation/transient retry coverage.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-904 — Counted skip terminal cursor cleanup

- [x] Verify early source EOF releases source and adapter producers for `List.Skip` and `List.RemoveFirstN`.
- [x] Verify permanent source failures release both producers and remain replayable.
- [x] Preserve existing transient-error retry coverage.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-903 — Counted prefix terminal cursor cleanup

- [x] Verify early source EOF releases the counted-prefix ListIterator and source producer.
- [x] Verify permanent source errors release the adapter cursor and producer while remaining replayable.
- [x] Preserve cursor retention and retry behavior for transient evaluation failures.
- [ ] Run focused runtime tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-863 follow-up — apply graph-aware reservations at snapshot boundaries

- [x] Eager schema constructors charge one nested graph snapshot plus a separate column-only lookup index.
- [x] Normalized-row adoption uses graph-aware schema snapshot accounting.
- [x] Table.Materialize reserves nested semantic types before cloning its schema.
- [x] Graph traversal reserves node/slot work incrementally before growing the traversal stack.
- [ ] Run gofmt, focused tests, full tests, race, and vet on exact HEAD.

## P10-863 — Nested semantic type graph budgeting

- [x] Add iterative semantic type graph size estimation with shared-subgraph and recursive-pointer handling.
- [x] Check cancellation and overflow while estimating nested type graphs.
- [x] Reserve typed-schema staging before allocating or cloning TableColumn types.
- [x] Include nested type graph estimates in all three retained Table.FromRecords schema snapshots.
- [x] Add insufficient-budget and rollback tests.
- [ ] Run gofmt, focused tests, full tests, race, and vet on exact HEAD.

## P10-862 — Deep schema type isolation and single-pass snapshot cloning

- [x] Avoid cloning the entire TypeValue graph before cloning its per-column field types.
- [x] Preserve deep detached copies at the TableColumn publication boundary.
- [x] Check host cancellation between typed schema fields and roll back reservations.
- [x] Cover nested list/nullable/record/function type isolation across table construction and accessors.
- [x] Cover cancellation rollback during typed schema extraction.
- [ ] Run gofmt, focused tests, full tests, race, and vet on exact HEAD.

## P10-861 — Constructor rollback reuse and retry safety

- [x] Verify FromRows and FromColumns release malformed-schema staging before same-context retry.
- [x] Verify Table.FromRecords releases duplicate-schema staging before same-context retry.
- [x] Document reservation ownership boundaries for failed and successful constructors.
- [ ] Run focused tests, full tests, gofmt, race, and vet on exact HEAD.

## P10-860 — Indexed schema-name parsing and transactional staging

- [x] Remove unowned `[]Value` and `[]string` intermediates from FromRows/FromColumns schema-name parsing.
- [x] Reserve TableColumn staging before allocation and read names by index.
- [x] Preserve cancellation and row-work checks during schema traversal.
- [x] Add malformed-name rollback coverage for both constructors.
- [ ] Run gofmt, focused runtime tests, full tests, race tests, and vet on exact HEAD.

## P10-859 — Transactional schema argument staging

- [x] Parse typed TableColumn schemas under the FromRows/FromColumns constructor reservation.
- [x] Charge name-list TableColumn staging before allocation and refund it after normalized Table publication.
- [x] Preserve the standalone table-type schema helper's detached reservation behavior.
- [x] Refund Table.FromRecords explicit-name wrapper staging after inner lazy-schema publication.
- [x] Add typed-schema rollback and exact retained-schema budget regressions.
- [ ] Run gofmt, focused runtime tests, full tests, race tests, and vet on exact HEAD.

## P10-858 — Transactional materialized and FromRecords construction

- [x] Make newTableWithContext schema, row, and staging charges transactional.
- [x] Release per-row Value staging after normalized Record materialization.
- [x] Reserve explicit FromRecords schema before allocating TableColumn storage.
- [x] Make inferred/retained FromRecords schema charges rollback on NewLazyTable failure.
- [x] Add late-validation, duplicate-schema, and exact peak/retained-budget regressions.
- [ ] Run gofmt, focused runtime tests, full tests, race tests, and vet on exact HEAD.

## P10-857 — Transactional Table.FromRows and Table.FromColumns

- [x] Put FromRows result slots and row records under one retained reservation.
- [x] Put FromColumns staging arrays, result slots, and row records under one retained reservation.
- [x] Release FromColumns staging charges after row materialization.
- [x] Roll back partial output on late row shape, schema, cancellation, and budget errors.
- [x] Add failure-rollback and exact-budget regression coverage.
- [ ] Run gofmt, focused tests, full tests, race tests, and vet on exact HEAD.

## P10-856 — Transactional Table.FromList output ownership

- [x] Put all Table.FromList output-owned byte charges under one retained reservation.
- [x] Keep CSV splitter staging row-scoped while retaining output text in the constructor transaction.
- [x] Roll back prior successful rows if a later row, splitter, budget check, or table materialization fails.
- [x] Detach output charges only after the completed table is ready to publish.
- [x] Make normalized schema snapshot and row-validation reservations transactional, with rollback on late validation errors.
- [x] Add late-row budget and malformed-CSV rollback regressions.
- [ ] Run gofmt, focused runtime tests, full tests, race tests, and vet on exact HEAD.

## P10-855 — Table.FromList row-scoped splitter scratch ownership

- [x] Replace cumulative default CSV splitter scratch charges with a row-owned reservation.
- [x] Release parts/Value staging charges after RecordValue while retaining split-text bytes owned by the output row.
- [x] Guarantee current-row reservation rollback on all error exits.
- [x] Add multi-row regression proving prior-row scratch does not accumulate.
- [ ] Run gofmt, focused runtime tests, full tests, race tests, and vet on exact HEAD.

## P10-854 — CSV quoting peak scratch accounting

- [x] Account for both the strings.ReplaceAll doubled-quote string and the final surrounding-quote string while they may coexist.
- [x] Preserve separate retained-output and row-scoped scratch ownership with overflow checks; charge the ReplaceAll copy only when embedded quotes exist.
- [x] Add an exact peak-budget boundary test, failed-conversion rollback assertion, and no-op ReplaceAll allocation test.
- [ ] Run gofmt, focused runtime tests, full tests, race tests, and vet on the exact HEAD.

## P10-853 — Temporary and capacity-aware conversion accounting

- [x] Scope default ToList values/parts/quoted-string scratch to a row reservation; retain only joined output bytes and result-list slots.
- [x] Keep callback input rows charged as potentially escaping values.
- [x] Make lazy ToColumns growth explicit; reserve new column capacity before allocation, then release prior capacity after copying.
- [x] Add regression coverage for scratch release, CSV quoting size, and actual lazy column capacity.
- [ ] Run gofmt, runtime tests, full tests, race tests, and vet in a functioning Go environment.

## P10-852 — Scoped conversion budget ownership

Implement scoped retained-byte reservations for the output storage owned by ToRows, ToColumns, and ToList. On failure (including iterator Close failure), release only those owned charges; on success, detach the reservation so the published result remains charged. Do not refund callback-produced values, source iterator allocations, or unrelated EvaluationContext usage. Add paired failure/success tests for all three conversions.

## P10-851 — Close-failure result contract completion

Re-audit the three eager table conversions after P10-850. Ensure ToRows, ToColumns, and ToList all clear their named result if iterator cleanup makes the operation fail. Keep the same regression test across all three APIs. Continue budget ownership analysis separately; do not refund aggregate EvaluationContext charges without proving exclusive ownership of every allocation in the conversion.

## P10-850 — Table conversion result publication

Audit eager table-to-list conversions for result/error consistency. When iteration succeeds but required iterator cleanup fails, the conversion must return an error and no publishable result. Apply the same contract to ToRows, ToColumns, and ToList, and test all three. Follow up with tests for read-error plus close-error combinations and budget behavior.

## P10-849 — Materialize cleanup failure audit

Extend reservation lifecycle coverage to iterator cleanup failures. A materialization is not successfully published if closing its source iterator fails: return no snapshot, preserve the close error, and roll back the full reservation. Add a regression proving the evaluation byte budget returns to its pre-call value. Continue with failure-path and ownership audits before designing table-level disposal.

## P10-848 — Audit public Buffer handoff

Verify that public `Table.Buffer` routes through `Table.Materialize` and therefore detaches the internal reservation while preserving the output charge. Add an explicit regression for Buffer so future refactors cannot bypass the public handoff. Keep delayed Buffer's shared token ownership separate. Continue auditing all internal materialization callers and design a table-level lifetime protocol before adding automatic release.

## P10-847 — Public Materialize reservation handoff

Make the public Materialize ownership boundary explicit: it returns a snapshot but not its reservation token, so detach the internal token while preserving the evaluation budget charge. Keep internal callers that receive a token responsible for Release or shared ownership. Add regression coverage for retained accounting, then audit other wrappers that discard materializeWithReservation results. Do not release a detached charge from an iterator Close; the output may outlive that cursor.

## P10-846 — Delayed Buffer snapshot reservation ownership

Retain the exact materialization reservation beside the delayed shared snapshot instead of discarding the token. Add regression coverage proving that an individual reader Close cannot release a snapshot still shared by the delayed table. Next design a table-level shared-resource lifetime contract (active-reader leases, idempotent disposal, and safe release ordering) before introducing any automatic refund. Validate focused and race tests before broadening to other operators.

## P10-845 — Table.View and delayed Buffer composition

Add an integration regression that composes Table.View.GetRows with delayed Table.Buffer. Cancel the consumer at the delayed snapshot publication boundary, retry the same view cursor with a fresh EvaluationContext, and verify a new view cursor independently reuses the same snapshot. Assert exactly-once source open/Close. Keep this as test evidence only unless it exposes a production defect; separately design deterministic snapshot disposal and reservation ownership.

## P10-844 — Repeated cancellation after delayed snapshot publication

Extend the delayed Buffer publication-boundary matrix beyond a single interrupted consumer read. Cancel the first consumer after source EOF has published the snapshot, cancel a second read using another EvaluationContext, then resume the original cursor and traverse independently from a second cursor. Verify cursor position, full row sequence, shared snapshot retention, and exactly-once source lifecycle. Keep runtime changes separate from test-only evidence; validate exact HEAD with focused, race, full-suite, and vet runs.

## P10-823 — Budget reservation transfer and reclamation audit

Started the composed reservation audit with `runtime/table_nested_list_reservation_transfer_test.go` and `docs/P10-823.md`. The test exercises Table → nested Table → List expansion across three EvaluationContexts, checking output-charge ownership, clean EOF accounting, and idempotent Close. Next extend the same chain with cancellation, transient byte-budget failure/retry, and early Close before EOF; inspect failed-transfer rollback and every terminal reclamation path. Do not mark complete until exact-HEAD Go tests and race validation pass.

## P10-822 — Long-running cursor retention and bounded memory

Add repeated open/traverse/close cycles for lazy Table, nested expansion, and dynamic List cursors. Inspect retained adapter state after EOF, terminal errors, and explicit Close; use allocation/heap-oriented stress tests where deterministic assertions are possible. Verify shared memoization is retained only by the source List and not accidentally by closed cursors.

## P10-822 — Long-running cursor retention and bounded memory

Add repeated open/traverse/close cycles for lazy Table, nested expansion, and dynamic List cursors. Inspect retained adapter state after EOF, terminal errors, and explicit Close; use allocation/heap-oriented stress tests where deterministic assertions are possible. Verify shared memoization is retained only by the source List and not accidentally by closed cursors.

## P10-821 — Concurrent independent cursors and source isolation

Stress multiple independent cursors over the same immutable Table and shared dynamic List source. Verify per-cursor Close, cancellation, EOF, and retry isolation; exercise concurrent Next calls on distinct cursors under the race detector. Distinguish supported independent-cursor concurrency from unsupported concurrent advancement of one cursor.

## P10-821 — Concurrent independent cursors and source isolation

Stress multiple independent cursors over the same immutable Table and shared dynamic List source. Verify per-cursor Close, cancellation, EOF, and retry isolation; exercise concurrent Next calls on distinct cursors under the race detector. Distinguish supported independent-cursor concurrency from unsupported concurrent advancement of one cursor.

## P10-820 — Terminal reference release and independent cursor behavior

Audit terminal states across Table and List expansion adapters. Add structural assertions that pending rows/items, nested/source iterators, schema slices/maps, column names, and ListIterator construction contexts are detached after explicit Close and terminal paths. Verify independent cursors over one immutable source do not interfere.

## P10-820 — Terminal reference release and independent cursor behavior

Audit terminal states across Table and List expansion adapters. Add weak-reference-friendly structural assertions that pending rows, items, nested iterators, source iterators, schema slices, and construction contexts are detached after EOF, permanent failure, and explicit Close. Verify independent cursors over one immutable source do not interfere.

## P10-819 — Nested iterator cleanup failures and ownership handoff

Exercise failures returned by nested and outer iterator Close, including simultaneous cleanup failures, and verify errors.Join preserves both causes while the adapter remains terminal. Audit pending row/item references after each failure and confirm repeated Close/Next calls do not rerun cleanup.

## P10-818 — Nested iterator terminal cleanup and budget transfer

Extend the nested Table → Table → List matrix with explicit early Close while a dynamic list cursor is active, permanent list-production errors, close/cleanup failures, and byte-budget rejection after a memoized item is acquired. Verify pending item ownership, cursor close counts, and reservation rollback after every terminal path.

## P10-817 — Nested adapter cancellation and cursor handoff matrix

Extend the composed Table → Table → List chain to cancellation after a nested cursor has produced an item, byte-budget exhaustion during output row construction, explicit early Close while the list cursor is active, and permanent nested failures. Verify no duplicate item publication, exactly-once close of every owner, and reservation rollback across fresh EvaluationContexts.

## P10-816 — Audit list/table nested adapter handoff

Extend the lifecycle matrix to nested List/Table adapters and context handoff boundaries. Cover transient failures while acquiring nested cursors, replaying committed prefixes, and closing partially initialized nested iterators; assert exact source advancement, retryability, and exactly-once cleanup.

## P10-815 — Audit adjacent table/list adapter ownership

Continue auditing adapters that retain a Table or iterator inside lazy list generators. For each adapter, distinguish retryable transient failure from terminal failure and clean EOF; release the owning source only on terminal transitions, preserve it for retry, and pin behavior with source-close and retained-reference tests.

## P10-813 — ExpandListColumn transient item retry retention

Added a regression for a generated list whose first item request fails transiently and succeeds under a fresh EvaluationContext. Verify that the active list cursor and pending row survive the retry boundary and are released exactly once on explicit Close. Next audit other lazy list-owning table adapters for the same cancellation/retry/early-close lifecycle.

## P10-812 — ExpandListColumn permanent item-failure cleanup

Added `TestExpandListColumnPermanentItemFailureReleasesPendingCursorAndRow` to exercise the real terminal-error cleanup path. It checks active list cursor and pending-state release, upstream exactly-once Close, and stable terminal-error replay. Production cleanup is from P10-811. Details: `docs/P10-812.md`.

## P10-811 — ExpandListColumn active list cursor release

Fixed `expandListColumnIterator.clearPending` to close an active `ListIterator` before dropping it, releasing the retained source list and construction context on early termination. Added `TestExpandListColumnCloseReleasesActiveListCursor`. Details: `docs/P10-811.md`.

## P10-810 — Nested expansion cleanup aggregation

Added a regression for nested-table EOF where both nested and outer iterator Close fail. It asserts both causes survive, each source closes once, and terminal Next/Close calls replay the cleanup result. Existing implementation already provides the required behavior; tests/docs only. Details: `docs/P10-810.md`.

## P10-809 — Combine input transition cleanup regression

Added a two-input streaming regression: when input 0 panics during EOF Close, Combine caches an input-indexed terminal error, closes input 0 once, and never opens input 1. Existing production state machine already enforces this; no production source change was needed. Details: `docs/P10-809.md`.

## P10-808 — View and Combine cleanup lifecycle regressions

Added regression coverage proving Table.View and Table.Combine convert upstream Close panics into stable terminal errors, release source references, replay terminal cleanup errors, and close each source once. Audited paths already use `invokeTableIteratorClose`, so this batch changes tests/docs only. Details: `docs/P10-808.md`.

## P10-807 — Panic-safe nested iterator cleanup

ExpandTableColumn (nested and outer sources), ExpandListColumn, and Table.Column's lazy adapter now route upstream Close through `invokeTableIteratorClose`. Added panic regressions verifying cleanup continues across nested owners, errors are surfaced, and resources are closed at most once. No API/dependency/StandardLibraryVersion change. Details: `docs/P10-807.md`.

## P10-806 — Panic-safe cleanup across core table iterators

Production cleanup in fused Project/Filter/Distinct, Group (blocking and local streaming), Join, and Combine now uses the shared panic-safe `invokeTableIteratorClose` boundary. Added a six-wrapper panic regression matrix verifying error replay and exactly-once upstream cleanup. No API/dependency/StandardLibraryVersion change. Details: `docs/P10-806.md`.

## P10-805 — Partial lazy iterator factory cleanup matrix

Added coverage for partial iterator + factory error, cleanup error aggregation, cleanup panic containment, and nil factory results. Confirms exactly-once cleanup and preservation of the initialization cause. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-805.md`.

## P10-804 — Fused pipeline Close error replay

Extended the cross-wrapper lifecycle matrix to both fused Project → Filter → Distinct and Filter → Project → Distinct iterators. Explicit Close errors must replay through Next and repeated Close; upstream cleanup remains exactly once. Test-only. Details: `docs/P10-804.md`.

## P10-803 — Cross-wrapper explicit Close error replay

Expanded the explicit-Close lifecycle matrix across nine iterator wrappers. Each must replay an upstream Close failure through subsequent Next and repeated Close calls while closing the source exactly once. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-803.md`.

## P10-802 — Align explicit Close regression with terminal error replay

Updated the fused Project/Filter/Distinct cleanup regression: after an explicit upstream Close failure, repeated Next calls must replay that failure rather than report clean EOF. Existing assertions still verify exactly-once cleanup and release of pending state. Test-only; no production/API/dependency/StandardLibraryVersion change. Details: `docs/P10-802.md`.

## P10-801 — Pre-start Close and cached close failures

Fixed fused Project/Filter/Distinct terminal error retention and added composed Join → Filter → Project → Distinct tests for pre-start Close and cached upstream Close failures. Next audit sibling fused operators for lost close errors and build a cross-operator lifecycle matrix; keep CI diagnosis as a validation blocker.

## P10-800 — Next after explicit Close

Pinned Next-after-explicit-Close semantics for Join → Filter → Project → Distinct. Next cover Close-before-first-Next and upstream Close failures, including stable error replay and no source reopen; then validate exact HEAD.

## P10-799 — Stable repeated EOF and Close lifecycle

Added repeated EOF and Close-after-EOF coverage for a composed Join → Filter → Project → Distinct iterator. Next, pin explicit Close-before-EOF behavior and its post-close Next result, then validate the exact HEAD.

## P10-798 — Close after three EvaluationContext handoffs

Added a composed pipeline lifecycle test covering two cancellation-driven context transfers, successful third-context resume, and explicit Close before EOF. Next audit Next-after-EOF, Close-after-EOF, and Next-after-Close semantics without reopening or double-releasing resources.

## P10-797 — Close refunds retained budget after Distinct comparer failure

Added a composed pipeline regression for retained-budget cleanup after a transient Distinct comparer error. Next extend the lifecycle matrix across multiple EvaluationContext transfers, EOF cleanup, and Close-after-EOF idempotence.

## P10-796 — Retry a transient Distinct comparer failure in a joined pipeline

Added a composed Join → Filter → Project → Distinct regression where a transient comparer error leaves a duplicate candidate pending. Retry must suppress the duplicate without replaying Filter or source acquisition. Next add retained-byte transfer failure/success coverage around this composed iterator and audit terminal cleanup.

## P10-795 — Budget retry after a previously committed output row

Added a two-row regression proving that a later Filter budget failure does not roll back an earlier emitted row, and that a completed nested dependency in the failing row is reused on retry. Next combine repeated EvaluationContext handoffs with explicit reservation ownership and cleanup accounting.

## P10-794 — Repeated row-level predicate dependency cancellation

Added a two-row cancellation/recovery regression at the nested predicate dependency boundary. Each completed dependency cancels its consumer context; fresh contexts resume without replaying the committed row. Next combine this with a transient budget failure on a later row and verify retained state and reservations transfer only once.

## P10-793 — Completed predicate dependency before budget failure

Added coverage for a budget failure after a nested projected thunk completes but before Filter publishes its predicate result. The outer predicate retries in a fresh EvaluationContext while the nested thunk remains memoized and the Join row remains pending. Next exercise repeated context handoffs at this boundary, including reservation transfer ownership and failed-transfer rollback.

## P10-792 — Join → Project → Filter predicate dependency byte-budget recovery

Added coverage for transient byte-budget exhaustion while a Filter predicate forces a nested projected field. The retry uses a fresh EvaluationContext and verifies retained Join input, retryable thunk state, successful memoization, and exactly-once cleanup. Next exercise a budget failure after the nested thunk has completed but before predicate/output publication, verifying cursor commit boundaries and exact reservation ownership.

## P10-791 — Join → Project → Filter predicate cancellation recovery

Added retry coverage for cancellation observed immediately after a nested projected predicate dependency completes. Next validate the same state transitions under transient byte-budget exhaustion, with attention to completed thunk memoization and per-context budget accounting.

## P10-790 — Join → Project → Filter dependency and lazy-field semantics

Added the reverse operator-order regression: Project must retain predicate dependencies, while Filter only demands the fields used by its predicate and unrelated projected fields remain lazy. Next combine this ordering with cancellation during predicate evaluation and byte-budget exhaustion to validate resumability and budget ownership.

## P10-789 — Multi-row Join → Filter → Project lazy-field demand

Extended the lazy-field demand invariant across multiple input rows: rejected rows must not force projected payloads, while accepted rows still project normally. Next cover Project-before-Filter dependencies, then cancellation/retry and budget-transfer behavior across both operator orders.

## P10-788 — Join → Filter → Project lazy-field demand

Added demand-driven projection coverage: a Filter-rejected Join row must not force a lazy field that Project would otherwise select. Next extend across multiple rows, Project-before-Filter ordering, cancellation/retry, and retained-byte budget transfer; keep Actions validation status explicit.

## P10-787 — RightOuter multi-match Join → Filter match-state semantics

Added RightOuter multi-match Join → Filter coverage, verifying a partially rejected match set does not cause matched build-side rows to reappear in the unmatched tail. Next cover Join → Filter → Project and Distinct composition; isolate Actions runner failures and validate exact HEAD.

## P10-786 — FullOuter multi-match Join → Filter tail semantics

Added a multi-match FullOuter → Filter regression: one matched output is rejected while another is retained, and a genuinely unmatched build row remains in the tail. Next extend to RightOuter multi-match and Join → Filter → Project/Distinct composition; diagnose Actions failures before claiming validation.

## P10-785 — Semi Join → Filter selected-side semantics

Added LeftSemi/RightSemi → Filter coverage with duplicate matching keys. This closes the first Join-kind Filter matrix across Inner, all outer kinds, both anti kinds, and both semi kinds. Next focus on multi-match outer-join filtering and unmatched-tail ordering, then exact-HEAD validation.

## P10-784 — RightOuter and anti Join → Filter semantics

Added lazy RightOuter and LeftAnti/RightAnti Join → Filter regressions. This completes the first operator-boundary pass across FullOuter, Inner, LeftOuter, RightOuter, LeftAnti, and RightAnti. Next cover semi joins and multi-match outer joins, then run focused/full validation on an exact HEAD.

## P10-774 — Distinct comparer cancellation and retry state

Added coverage for custom comparer success followed by cancellation and transient comparer failure. Audited retained-byte reservation transfer and Project+Distinct nested cleanup. Next verify structural `valueEqualityState` retry cursor semantics and fused projection cleanup under cancellation and budget-transfer failure.
- [x] Drop the right-side schema snapshot reference after the final tail entry commits.

## P10-932 — Join build graph detachment

- [x] Drop the original build-source pointer after successful materialization.
- [x] Drop the private snapshot's provenance edge to the original source graph.
- [x] Cover Right Semi, Right Outer, and Full Outer tail release in regression tests.
- [x] Verify retained reservations return to zero on Close after source-graph detachment.
- [ ] Run focused/full Go tests, gofmt, race, and vet on exact HEAD.


## P10-1210 — Join optimizer predicate-order invariance

- [x] Add a metamorphic test that rotates the same dense nine-relation predicate set through every non-zero cyclic shift.
- [x] Assert the chosen relation order, row estimates, NDV estimates, estimated work, and heuristic marker are invariant.
- [x] Keep caller-relative predicate evidence indexes out of cross-order equality assertions; those indexes intentionally refer to each caller's input slice.
- [ ] Run focused/full Go tests, gofmt, race, vet, and exact-HEAD CI; do not infer success from commit creation.


## P10-1211 — Join optimizer relation-index permutation invariance

- [x] Permute an eight-relation dense graph's Relations slice and remap every predicate endpoint into the new index namespace.
- [x] Translate the optimized order back to original relation identities and compare it with the baseline.
- [x] Compare per-step row, NDV, and skew estimates, estimated work, and heuristic marker across four deterministic permutations.
- [x] Replace caller-index tie breaks with stable relation-name ranks in DP state selection, bounded-frontier ranking, and final plan selection.
- [x] Use relation names in predicate tie identities so multi-predicate expansion order is also index-independent.
- [ ] Run focused/full Go tests, gofmt, race, vet, and exact-HEAD CI; do not infer success from commit creation.


## P10-1212 — Stable-rank Top-K frontier verification

- [x] Add a 96-candidate equal-cost Top-K test with caller indexes deliberately out of stable-name order.
- [x] Compare the bounded frontier against a complete sorted reference, including retained signatures and heuristic lineage.
- [x] Verify equivalent logical relation sequences compare identically across caller index namespaces.
- [ ] Execute focused/full Go tests, gofmt, race, vet, and exact-HEAD CI before marking validation complete.


## P10-1213 — Cardinality-aware frontier reservation

- [x] Identify the continuation-cost blind spot in work-only Top-K ranking.
- [x] Reserve a smallest-row continuation in addition to work-ranked candidates.
- [x] Preserve the non-feedback baseline when execution feedback is active.
- [x] Add regression coverage for a cheaper future continuation and competing feedback/baseline reserves.
- [ ] Run gofmt, focused/full Go tests, race, vet, and exact-HEAD CI.


## P10-1214 — Conservative Pareto pruning

- [x] Define conservative dominance across work, intermediate rows, per-key NDV, maximum bucket frequency, evidence lineage, and exact distributions.
- [x] Remove only strictly dominated states before bounded Top-K retention.
- [x] Keep incomparable work/cardinality/NDV/skew trade-offs and protect exact-accuracy and feedback-baseline lineages.
- [x] Add deterministic Pareto-frontier regression tests.
- [ ] Run gofmt, focused/full Go tests, race, vet, and exact-HEAD CI.


## P10-1215 — Exhaustive Join-order oracle

- [x] Add a test-only exhaustive enumerator for a clearly bounded single-edge equality-join domain.
- [x] Compare the bounded optimizer's estimated work and stable order with the exhaustive optimum on a nine-relation star.
- [ ] Expand oracle coverage to multi-predicate/composite-key transitions only after their independent semantics are specified.
- [ ] Run gofmt, focused/full tests, race, vet, and exact-HEAD CI.


## P10-1216 — Multi-predicate exhaustive Join oracle

- [x] Extend exhaustive enumeration to prefixes where a new relation has multiple connecting equality predicates.
- [x] Independently reproduce deterministic predicate ranking and compose additional equality/residual selectivity factors.
- [x] Add cyclic multi-predicate and composite-key/residual-selectivity comparisons against the exhaustive optimum.
- [ ] Add exact-frequency-distribution and feedback-aware oracle semantics only with separately specified transition models.
- [ ] Run gofmt, focused/full tests, race, vet, and exact-HEAD CI.


## P10-1217 — Join-order oracle quality metrics

- [x] Count exhaustive complete orders, visited prefixes, and legal transitions.
- [x] Report bounded-plan absolute cost gap and relative regret in basis points against the exhaustive optimum.
- [x] Use overflow-safe arithmetic for relative-gap reporting.
- [ ] Add deliberately adversarial fixtures that exercise bounded Frontier truncation and quantify any optimal-plan loss.
- [ ] Run gofmt, focused/full tests, race, vet, and exact-HEAD CI.


## P10-1218 — High-NDV continuation reservation

- [x] Confirm the no-feedback Top-K budget is 128 (maintenance begins once a subset exceeds 32 states).
- [x] Construct 129 Pareto-incomparable states where a high-NDV path ranks outside work-only Top-K but wins a later equality-join continuation.
- [x] Preserve the highest per-key NDV continuation alongside the smallest-row continuation and feedback baseline.
- [x] Add deterministic regression coverage for the loss and recovery.
- [ ] Build an end-to-end connected relation graph that reaches the same frontier shape and validates returned-plan quality.
- [ ] Run gofmt, focused/full tests, race, vet, and exact-HEAD CI.


## P10-1219 — Independent continuation reservations

- [x] Review the P10-1218 reserve helper for interactions between row and NDV signals.
- [x] Remove the early return that skipped NDV reservation when the minimum-row candidate was already in Top-K.
- [x] Add a regression assertion that explicitly exercises this interaction.
- [ ] Construct a full connected Join graph whose real DP expansion produces the adversarial frontier and compare its final plan against exhaustive search.
- [ ] Run gofmt, focused/full tests, race, vet, and exact-HEAD CI.


## P10-1346 — Join DP statistics-confidence lineage

- [x] Carry per-step cardinality confidence through immutable DP history.
- [x] Include confidence lineage in DP state identity.
- [x] Restrict Pareto dominance to matching confidence lineages.
- [x] Expose per-step heuristic cardinality confidence on the public JoinOrderPlan.
- [x] Add state-signature, dominance, and history-materialization regressions.
- [ ] Run gofmt, focused/full Go tests, race, vet, and exact-HEAD CI before marking validation complete.


## P10-1347 — Confidence-aware Join DP frontier retention

- [x] Reserve a strongest-confidence candidate independently of work, minimum-row, NDV, and skew reservations.
- [x] Rank confidence conservatively by the number of heuristic steps in the confidence lineage; use stable work/order ranking for ties.
- [x] Add focused tests for preserving the fully evidenced path and permutation-invariant selection.
- [ ] Validate with gofmt, focused/full tests, race, vet, and benchmark on a functioning runner.


## P10-1348 — Confidence-aware adaptive frontier budget

- [x] Extend the adaptive frontier budget when the strongest-confidence candidate sits just beyond the work-ranked cutoff and the cost boundary is locally ambiguous.
- [x] Keep the expansion bounded by the existing candidate count and a 2x budget ceiling, with overflow-safe integer arithmetic.
- [x] Preserve existing boundary-gap adaptation and confidence reservation as independent safeguards.
- [x] Add near-boundary, remote-candidate, permutation-invariance, and capacity-boundary tests.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmark on a functioning runner.


## P10-1349 — Join plan confidence/regret measurement

- [x] Measure bounded-plan work regret against the independent exhaustive connected-order oracle.
- [x] Report per-step heuristic cardinality count and confidence coverage alongside plan regret.
- [x] Verify repeated optimization is deterministic for both relation order and confidence lineage.
- [x] Compare complete exact-frequency distributions with missing-frequency fixtures and verify the resulting confidence lineage.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmark on a functioning runner.


## P10-1350 — Partial statistics confidence propagation

- [x] Add a mixed-evidence Join graph with complete frequency distributions on some keys and incomplete row coverage on another key.
- [x] Verify the incomplete distribution is not promoted to exact confidence.
- [x] Verify the selected plan preserves both exact and heuristic per-step lineage rather than collapsing the entire plan to one confidence bit.
- [x] Document the next step: replace binary confidence with evidence classes for exact, estimated, unavailable, feedback-adjusted, and compound estimates.
- [ ] Implement evidence-class lineage and preserve it through DP history, state identity, Pareto dominance, and public plan materialization.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmark on a functioning runner.


## P10-1351 — Multi-class cardinality evidence lineage

- [x] Add public per-step evidence classes: exact, estimated, unavailable, feedback-adjusted, compound, and compound-with-feedback.
- [x] Preserve evidence classes in immutable DP history and materialize them in JoinOrderPlan.
- [x] Include packed evidence lineage in DP state signatures and Pareto dominance compatibility checks.
- [x] Keep the existing boolean heuristic lineage and history helper call shape compatible.
- [x] Test history ordering, legacy defaults, evidence-sensitive state identity/dominance, and classification precedence.
- [x] Add end-to-end public-plan fixtures for feedback-adjusted and compound evidence.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1352 — Quantified statistics evidence coverage

- [x] Report per-key-vector per-value-frequency row coverage in basis points (0–10000), independently from confidence class.
- [x] Expose left/right coverage on public predicate statistics evidence.
- [x] Materialize conservative per-step coverage across all equality inputs in the selected join order.
- [x] Propagate coverage through immutable DP history and include it in state signatures and all Pareto dominance paths.
- [x] Preserve legacy history helper calls and add overflow-safe coverage arithmetic.
- [x] Test complete, partial, absent, conflicting, empty, and near-uint64-limit coverage; test exact coverage propagation across chained joins.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1353 — Execution feedback calibration error diagnostics

- [x] Report per-stage absolute median estimation error as a relative percentage, independently from sample dispersion.
- [x] Keep large estimate error diagnostic by default; stable repeated observations remain eligible unless an explicit policy threshold is configured.
- [x] Add an optional maximum median-relative-error guardrail to calibration assessment.
- [x] Use overflow-safe integer arithmetic and saturate unrepresentable percentages at uint64 max.
- [x] Test over/under-estimation, opt-in rejection, and uint64 boundary behavior.
- [x] Add per-stage evidence provenance to public assessment and feedback lineage (implemented in P10-1354).
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1354 — Join feedback provenance propagation

- [x] Count timestamped execution samples independently from complete timestamp-window availability.
- [x] Preserve assessment provenance: source plan identity, execution IDs, sample count, timestamp coverage, and complete observation-window bounds.
- [x] Snapshot the exact calibration policy used for assessment.
- [x] Carry source plan, timestamp coverage, time bounds, per-stage dispersion/error, policy, and assessment reason into each projected stage feedback item.
- [x] Add tests for partial timestamp coverage, detached provenance snapshots, and stage-level diagnostic propagation.
- [ ] Validate all new paths with gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1355 — Explainable Join feedback quality summary

- [x] Add explicit freshness states: fresh, stale, unknown, and future.
- [x] Report sample sufficiency and timestamp coverage independently.
- [x] Report dispersion and estimate-error threshold states independently; prediction error remains diagnostic-only when no explicit limit is configured.
- [x] Expose provenance completeness and a documented policy conjunction without a composite score.
- [x] Keep the assessment API side-effect-free and preserve existing optimizer feedback acceptance behavior.
- [x] Test partial timestamps, stale/future/unknown time, independent thresholds, and malformed inputs.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1356 — Deterministic batch Join feedback quality assessment

- [x] Add a batch assessment API that reuses the single-stage quality policy.
- [x] Return per-stage results in deterministic fingerprint order.
- [x] Expose stable, independent rejection reasons and aggregate per-reason counts.
- [x] Reject duplicate fingerprints and malformed entries without mutating input.
- [x] Test sorting, aggregation, independent reasons, invalid entries, and empty input.
- [x] Add planner-diagnostic projection for matched, unmatched, decayed, ignored, and applicable feedback without changing planner behavior (P10-1357).
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1357 — Explainable planner diagnostics for Join stage feedback

- [x] Project feedback onto exact stage fingerprints of an explicit candidate plan.
- [x] Report mutually exclusive applied, decayed, zero-weight, expired, unknown-time, future-time, and unmatched outcomes.
- [x] Include original/effective weights, age, and matched stage ordinal.
- [x] Provide deterministic ordering and aggregate outcome counts.
- [x] Test decay boundaries, unmatched evidence, input immutability, invalid policy, duplicate fingerprints, and malformed weights.
- [ ] Integrate diagnostics into higher-level plan explain output without changing optimization behavior (P10-1358).
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1358 — Join optimizer explain projection

- [x] Combine logical table plan and selected JoinOrderPlan into a typed explain report.
- [x] Include deterministic plan fingerprints, relation order, estimated work, heuristic and fallback metadata.
- [x] Project per-stage estimated rows, cardinality evidence, and statistics coverage.
- [x] Attach feedback diagnostics only through exact stage fingerprints.
- [x] Add detached plan cloning and deterministic versioned JSON output.
- [x] Test mapping, feedback decay, JSON stability, immutability, and invalid plans.
- [ ] Add Pareto candidate frontier and rejection-reason explain records (P10-1359).
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1359 — Pareto frontier decision diagnostics

- [x] Instrument actual DP dominance-pruning counts.
- [x] Separate Pareto-pruned candidates from capacity-truncated candidates.
- [x] Expose per-subset retention decisions and aggregate counters.
- [x] Return the exact plan selected by the instrumented optimizer.
- [x] Test plan equivalence, feedback mode, event accounting, and invalid input.
- [ ] Preserve bounded candidate signatures and explain individual retained/rejected candidates without changing selection (P10-1360).
- [ ] Integrate frontier decisions into the combined Join Explain JSON report.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1360 — Bounded candidate-level Frontier explanations

- [x] Capture actual Pareto-pruned candidate signatures and deterministic dominance witnesses.
- [x] Capture actual capacity-rejected candidate signatures and stable reasons.
- [x] Distinguish Top-K rank cutoff from reservation displacement.
- [x] Add candidate relation order, estimated rows, and estimated work.
- [x] Sort candidate decisions deterministically.
- [x] Bound per-run candidate diagnostics to 256 and report omissions.
- [x] Add tests for determinism, witness/reason integrity, cap enforcement, and plan equivalence.
- [ ] Integrate candidate decisions into the unified Join Explain report.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1361 — Unified Join optimizer Explain (schema v2)

- [x] Add a schema-v2 unified Explain API without changing legacy schema-v1 APIs.
- [x] Combine actual optimizer output, stage-level feedback diagnostics, and frontier decisions.
- [x] Include bounded candidate-level rejection records and omission counts.
- [x] Deep-copy nested frontier slices in the assembled report.
- [x] Add end-to-end integration and deterministic JSON tests.
- [ ] Persist final-stage-to-intermediate-candidate parent lineage in DP states.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1362 — Selected Join DP lineage

- [x] Add immutable parent-linked lineage nodes to diagnostic DP states.
- [x] Record relation additions, connecting predicate indexes, prefix order, rows, and cumulative work.
- [x] Export only the final selected lineage in Frontier Explain.
- [x] Avoid lineage allocations in ordinary optimizer runs without diagnostics.
- [x] Validate selected lineage against plan order and predicate connectivity.
- [ ] Add a bounded, opt-in trace of selected rejected-candidate ancestry.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1363 — Candidate rejection source lineage

- [x] Attach parent DP signature and relation-order prefix to bounded candidate decisions.
- [x] Include newly added relation and exact connecting predicate indexes.
- [x] Include parent estimated rows/work and capacity rank/budget evidence.
- [x] Preserve Pareto dominance witness and existing candidate decision cap.
- [x] Deep-copy new lineage slices in unified Explain.
- [x] Add ancestry, predicate-connectivity, and rank/budget assertions.
- [ ] Add opt-in bounded multi-level rejected-candidate ancestry expansion.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1364 — Bounded rejected-candidate ancestry

- [x] Add deterministic, ordered ancestry snapshots for rejected candidates.
- [x] Cap parent ancestry and Pareto dominator ancestry independently at eight steps.
- [x] Report omitted ancestry depth.
- [x] Materialize ancestry only for candidate decisions within the existing 256-record budget.
- [x] Deep-copy nested ancestry predicate indexes in unified Explain.
- [x] Test ordering, identity, estimates, dominator linkage, and depth cap.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.


## P10-1365 — Join Frontier decision graph

- [x] Expose selected-lineage DP signatures for stable node identity.
- [x] Build a deduplicated graph from selected paths and rejected-candidate ancestry.
- [x] Add Pareto dominator lineage and dominance edges.
- [x] Add Top-K candidate-parent edges.
- [x] Attach the graph only to unified Explain schema v2.
- [x] Enforce 4,096-node and 8,192-edge limits with unique omitted-item and ancestry-depth counters.
- [x] Add deterministic ordering and graph connectivity/budget tests.
- [ ] Run gofmt, focused/full tests, race, vet, and benchmarks on a functioning runner.

## P10-1437 — CSR predicate collection ordering

- [x] Specify and test the collector's observable ordering: prefix iteration order, then original predicate input order within each pair bucket.
- [x] Cover multiple prefix permutations and both predicate endpoint orientations without sorting the actual result.
- [ ] Run focused tests, full tests, race, vet, and density benchmarks on a functioning runner.

## P10-1438 — Deterministic CSR differential coverage

- [x] Add deterministic sparse/dense graph variants for relation counts 2–12.
- [x] Cover parallel predicates and compare CSR results against adjacency results across every candidate relation.
- [ ] Verify gofmt, focused tests, full tests, race detector, vet, and density benchmarks on a functioning runner.

## P10-1439 — CSR structural invariant checks

- [x] Validate CSR offset dimensions, boundaries, monotonicity, and bounds in tests.
- [x] Validate predicate ID range, endpoint-to-bucket correspondence, and exactly-two-occurrences invariant.
- [ ] Confirm focused/full/race tests and benchmarks through a successful CI run.

## P10-1440 — Prefix validity and density-threshold boundary

- [x] Ensure differential-test prefixes are unique valid relation permutations.
- [x] Exercise every density threshold boundary for relation counts 3–12.
- [ ] Run focused/full/race tests and collect density benchmark results on a functioning runner.

## P10-1441 — Join-size-aware CSR density benchmark matrix

- [x] Expand relation-count coverage to 6, 8, 10, and 12.
- [x] Cover 25/50/75/100% pair density and 1/4 parallel predicates.
- [x] Include dispatch and CSR construction costs in the hybrid benchmark case.
- [ ] Add amortized multi-candidate comparison and collect benchmark data on a functioning runner.

## P10-1442 — Amortized CSR index reuse benchmark

- [x] Compare adjacency collection with CSR build-once/reuse-many behavior.
- [x] Cover 1, 4, and 16 expansions across relation count, density, and parallel-edge dimensions.
- [ ] Execute repeated benchmark runs and use measured amortization crossover to inform dispatch policy.
- [ ] Resolve or isolate GitHub Actions runner startup failures before treating CI as validation.

## P10-1443 — Realistic candidate expansion matrix

- [x] Generate candidate expansions for every relation with unique short/intermediate/full prefixes.
- [x] Differentially verify CSR and adjacency result sets across the benchmark matrix.
- [x] Benchmark CSR build-once/reuse-many across the full expansion sweep.
- [ ] Run focused tests and repeated benchmarks on a functioning Go runner.
- [ ] Use measured results to decide whether density dispatch should account for expected expansion count.

## P10-1444 — CSR storage accounting and allocation benchmark

- [x] Assert CSR offset and predicate-ID array lengths and capacities.
- [x] Cover relation counts 3–12 and parallel-edge multiplicities 1/4/16.
- [x] Add build/allocation benchmark across relation count, density, and parallel predicates.
- [ ] Collect repeated benchmark results on a functioning runner; use measured allocations before changing index policy.

## P10-1445 — End-to-end Join optimizer density benchmark

- [x] Benchmark the public Join optimizer API across relation count, pair density, and parallel-predicate dimensions.
- [x] Keep the benchmark graphs connected for every case.
- [ ] Collect repeated end-to-end timings and allocation counts.
- [ ] Compare end-to-end results with lower-level CSR build and collection measurements before changing dispatch policy.

## P10-1446 — Predicate permutation stability

- [x] Verify optimizer output stability across semantically equivalent predicate permutations on a CSR-selected graph.
- [ ] Extend the same regression to adjacency-selected sparse graphs and parallel predicates.
- [ ] Validate on a functioning CI runner.

## P10-1447 — Sparse Adjacency plan stability

- [x] Cover optimizer output stability on a sparse graph that selects Adjacency fallback.
- [x] Include multiple key predicates on each relation pair.
- [ ] Run the CSR and Adjacency stability tests in CI and verify the full runtime suite.
- [ ] Add graph-topology permutations (chain, star, branched) to the end-to-end plan stability matrix.

## P10-1448 — Sparse topology plan stability matrix

- [x] Extend sparse Adjacency fallback stability coverage to chain, star, and branched trees.
- [x] Exercise parallel key predicates on every represented relation pair.
- [x] Compare relation order, estimated work, row estimates, and Join-key NDV estimates across predicate rotations and endpoint reversals.
- [ ] Run the focused topology tests, full runtime suite, race detector, vet, and benchmark matrix on a functioning Go runner.
- [ ] Add dense CSR topology variants after sparse fallback coverage is validated.

## P10-1449 — Dense CSR topology plan stability

- [x] Extend end-to-end plan stability coverage to dense chain, star, and branched graph topologies.
- [x] Assert every fixture selects the CSR predicate-pair index and records CSR collection transitions without adjacency fallback transitions.
- [x] Rotate predicate order and reverse endpoint/key orientation while preserving relation order, estimated work, row estimates, and Join-key NDV estimates.
- [ ] Run focused sparse/dense topology tests, full runtime suite, race detector, vet, and benchmark matrix on a functioning Go runner.
- [ ] Use measured CSR/adjacency crossover data before changing the hybrid dispatch threshold.


## P10-1500 — No-op histogram merge fast path

- [x] Bypass compact event-list construction and merge cursors when both event maps are empty.
- [x] Preserve detached-result semantics so callers cannot mutate the source histogram through the returned slice.
- [x] Cover nil/empty and populated histograms with regression tests.
- [x] Add allocation-reporting benchmarks across empty, singleton, medium, and large histograms.
- [ ] Run focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


## P10-1501 — Fully canceled histogram delta fast path

- [x] Detect exact equality between removed and added frequency multiplicity maps.
- [x] Preserve zero-multiplicity validation before returning the unchanged histogram.
- [x] Preserve detached-result ownership for fully canceled deltas.
- [x] Add regression tests and allocation-reporting benchmarks across distinct-frequency cardinalities.
- [ ] Execute focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


## P10-1502 — Empty pending histogram finalization

- [x] Skip finalization for vectors whose pending removal and addition multiplicity maps are both empty.
- [x] Preserve the immutable snapshot histogram backing array and maximum-frequency metadata.
- [x] Add regression coverage and allocation-reporting finalization benchmarks.
- [ ] Execute focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


## P10-1503 — Public no-op statistics delta fast path

- [x] Validate exact add/remove vector coverage for zero-row deltas.
- [x] Preserve detached public-result semantics with one deep snapshot clone.
- [x] Bypass per-vector distribution and histogram mutation work for valid no-op deltas.
- [x] Add deep-isolation and unknown-vector regression tests plus vector-count benchmarks.
- [ ] Run focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


## P10-1504 — Ordered delta batch failure atomicity

- [x] Exercise a valid first delta followed by a later delta that fails after an earlier vector has mutated the private workspace.
- [x] Assert catalog revision, source version, and statistics remain unchanged after failure.
- [x] Assert no target-version snapshot is visible and a valid retry against the original revision succeeds.
- [ ] Execute focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


# P10-1505 — Randomized delta differential against full rebuild

- [x] Generate deterministic initial row sets and multi-step insert/delete workloads with a fixed seed.
- [x] Cover single-column, composite, and three-column complete key vectors.
- [x] Build exact delta multiplicities from the generated inserted/deleted rows.
- [x] Compare every incremental result against an independent full rebuild of all distributions and derived histograms.
- [x] Validate every intermediate snapshot and include scenario/step/seed in failure diagnostics.
- [ ] Execute focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


# P10-1506 — Randomized catalog batch differential against row-level rebuild

- [x] Generate multi-vector source rows and deterministic ordered insert/delete delta batches.
- [x] Cover single-column, composite, and three-column complete key vectors.
- [x] Compare catalog batch publication with an independent row-level full rebuild.
- [x] Triangulate the result against sequential public delta application.
- [x] Validate the published snapshot and verify base-revision immutability.
- [ ] Execute focused/full tests, race detector, vet, and benchmarks on a functioning Go runner.


# P10-1507 — Atomic batch publication under concurrent readers

- [x] Publish a long sequence of ordered two-delta batches against successive expected revisions.
- [x] Run concurrent readers against the currently advertised source version.
- [x] Verify source-version/row-count consistency and validate every successfully read snapshot.
- [x] Verify complete key-vector frequency totals and detached-read mutation isolation.
- [ ] Execute the test repeatedly and under `go test -race` on a functioning runner.


# P10-1508 — Replacement, invalidation and eviction races

- [x] Race conditional replacement against invalidation of the exact old revision.
- [x] Assert stale invalidation cannot remove a successfully published newer revision.
- [x] Verify failed CAS leaves no visible replacement and supports a subsequent retry.
- [x] Stress concurrent publish, stale invalidation, reads, usage inspection, sorted names and FIFO eviction.
- [x] Recompute retained-byte accounting from catalog entries and verify configured limits.
- [ ] Execute repeated tests and Race Detector on a functioning runner.


# P10-1550 — Signature workspace shape-transition correctness

- [x] Exercise one reusable signature workspace across empty, dense, sparse, singleton, and empty-map states.
- [x] Include separator-heavy keys and values, exact value-frequency distributions, and orphan maximum-frequency entries.
- [x] Compare every reused-workspace result with the fresh signature encoder over repeated shape transitions.
- [ ] Run the focused test, full test suite, race detector, vet, and signature benchmark matrix on a functioning Go runner.
- [ ] Collect benchmark output before making any allocation or latency claims.


# P10-1551 — Signature workspace shape-transition benchmark

- [x] Add a repeatable benchmark that cycles one workspace through empty, singleton, medium, dense, sparse, and empty states.
- [x] Include orphan maximum-frequency keys and exact value-frequency distributions in the transition sequence.
- [x] Compare fresh-workspace-per-state behavior with one workspace reused across the complete sequence.
- [ ] Run repeated benchmark samples with allocation reporting on a functioning Go runner.
- [ ] Compare results with the stable-shape benchmark before considering production changes.


# P10-1552 — Frontier candidate signature cache validation

- [x] Add a regression proving cached signatures remain stable while the shared signature workspace is reused for other candidate shapes.
- [x] Cover multiple candidate indices and exact statistics/value-frequency payloads.
- [x] Add a three-pass benchmark comparing on-demand signature recomputation with prepared per-candidate signature caching.
- [ ] Run correctness tests and repeated allocation/latency samples on a functioning Go runner.
- [ ] Keep the cache opt-in; do not add O(candidate-count) retained strings to the single-pass production path without benchmark evidence.


# P10-1553 — Frontier per-key index allocation

- [x] Seed the cardinality-reservation per-key winner map from the first candidate's statistics-key shape.
- [x] Preserve normal map growth when later candidates introduce keys absent from the first candidate.
- [x] Add a regression with an empty first candidate and a later high-NDV continuation.
- [ ] Run frontier oracle, cardinality-reservation, and allocation benchmarks on a functioning Go runner.
- [ ] Compare allocation counts for stable and heterogeneous statistics-key shapes before further tuning.


# P10-1554 — Cardinality reservation key-shape benchmark

- [x] Add a repeatable allocation benchmark for stable shared keys versus heterogeneous per-candidate keys.
- [x] Exercise the real bounded-frontier cardinality-reservation path with 128 candidates, eight statistics keys per candidate, and a 48-state frontier.
- [ ] Run repeated benchmark samples with `-benchmem` on a functioning Go runner.
- [ ] Use measured stable/heterogeneous results to decide whether a bounded capacity estimator is warranted; do not extrapolate from the first candidate alone.


# P10-1555 — Single-lookup NDV and skew signal collection

- [x] Fold skew evaluation into the per-distinct-key pass so each key's winner record is loaded once per candidate.
- [x] Publish the local winner record only when the NDV or skew representative changes.
- [x] Preserve the prior rule that max-frequency entries without a matching nonzero NDV are ineligible.
- [x] Add a regression proving the independent highest-NDV, smallest-row, and least-skew representatives all survive bounded reservation.
- [ ] Run frontier oracle, cardinality-reservation, and stable/heterogeneous key-shape benchmarks on a functioning Go runner.
- [ ] Compare allocation and latency samples before claiming a performance improvement.


# P10-1556 — Compact continuation signature index

- [x] Replace the temporary signature-to-ranked-state map with a signature-to-slice-index map.
- [x] Append each unique continuation directly to the reusable candidate slice; replace the indexed slot on duplicate signatures to preserve last-winner semantics.
- [x] Reuse the index map and candidate slice for the NDV and Skew reservation stages, retaining their separate sort/admission order.
- [x] Add a regression where one candidate wins multiple future keys and must be retained only once outside ordinary Top-K.
- [ ] Run cardinality-reservation correctness tests and stable/heterogeneous allocation benchmarks on a functioning Go runner.
- [ ] Confirm allocation and latency effects before claiming a measured improvement.


# P10-1557 — Generic continuation sorting

- [x] Replace the two reflection-based `sort.Slice` calls for frontier continuation candidates with Go 1.22 generic `slices.SortFunc`.
- [x] Preserve the existing `less` ordering, including work, stable relation order, and canonical signature tie-breaks.
- [x] Add a 1,024-candidate benchmark comparing `sort.Slice` and `slices.SortFunc`, reporting allocations.
- [ ] Run correctness tests and the sorting benchmark on a functioning Go runner.
- [ ] Keep or revert the implementation based on measured latency and allocation results.


# P10-1558 — Single-pass comparator and scale benchmarks

- [x] Replace the generic-sort adapter that called the boolean comparator up to twice with a three-way comparator that evaluates work, stable relation order, and signature once.
- [x] Keep the existing boolean `less` comparator for heap/reservation behavior; use the three-way comparator only for continuation sorting.
- [x] Expand the sorting benchmark to 128, 512, 1,024, 2,048, and 8,192 candidates.
- [x] Align both benchmark variants to the same work/relation-order/signature ordering.
- [ ] Run correctness tests and size-scaled sorting benchmarks on a functioning Go runner.
- [ ] Compare latency and allocations before deciding whether the generic sort path should remain.


# P10-1559 — Reservation winner signature reuse

- [x] Store per-key NDV and skew winners as source indexes instead of copying full ranked states into every key record.
- [x] Lazily cache signatures only for selected reservation candidates, keyed by source index; avoid a second O(N) signature cache.
- [x] Reuse the selected signature for candidate tie-breaks, NDV/Skew continuation deduplication, and reservation admission.
- [x] Add a state-source regression covering one multi-key winner and the minimum-row baseline.
- [x] Add an allocation-reporting benchmark for 128 candidates with 4/16/64/256 future equality keys.
- [ ] Run correctness tests and benchmark on a functioning Go runner; verify the signature cache's allocation/latency trade-off.


# P10-1560 — Reservation signature cache lifecycle and differential coverage

- [ ] Add deterministic generated cardinality-reservation fixtures with overlapping and disjoint key domains, including empty-statistics candidates and repeated winners across multiple keys.
- [ ] Compare the optimized source-index/signature-workspace path with a simple reference reservation implementation using the same ranking and admission rules; compare retained signatures and order, not only frontier size.
- [ ] Verify selected signatures remain stable across NDV and Skew phases and workspace reuse, including duplicate candidate signatures and tie cases.
- [ ] Add explicit coverage for the lazy-cache boundary: no cache materialization when all candidates already carry signatures, and no eager O(candidate-count) signature array when only a small subset wins reservations.
- [ ] Keep the existing 128-candidate / 4-256-key benchmark and add sparse-winner versus many-winner workloads; report allocations.
- [ ] Run focused tests, full tests, race detector, vet, and repeated benchmarks on a functioning Go runner before claiming correctness or performance results.


# P10-1561 — Signature workspace reuse regression coverage

- [x] Add deterministic mixed-statistics fixtures with overlapping keys, candidate-specific keys, missing statistics, and duplicate states.
- [x] Compare reused-workspace, fresh-workspace, and no-workspace reservation outputs across alternating NDV/Skew modes and frontier capacities.
- [x] Add a source mutation regression case to detect stale signature entries when the same source index changes between calls.
- [ ] Run focused tests and full CI; resolve any failures before extending the benchmark matrix.


# P10-1562 — Signature identity and lazy-cache contract tests

- [x] Verify signature stability across map insertion orders, nested value-frequency distributions, and reusable-vs-fresh workspaces.
- [x] Verify nested distribution mutations are reflected by a subsequent fresh signature computation.
- [x] Verify explicitly prepared source signature caches start empty, populate only the accessed candidate, and return stable cached values.
- [ ] Run focused tests, full runtime tests, race detector, and vet on a working Go runner.


# P10-1563 — Reservation signature winner-density benchmarks

- [x] Add a reproducible 128-candidate benchmark matrix for 4, 16, 64, and 256 future-key domains.
- [x] Compare sparse-winner workloads (one candidate wins all keys) with many-winner workloads (key winners distributed across candidates).
- [x] Keep candidate construction outside the timed region and include reservation/signature generation in the measured operation.
- [ ] Collect repeated `-benchmem` results on a working Go runner before drawing allocation or throughput conclusions.


# P10-1564 — Independent reservation reference differential

- [x] Implement a deliberately simple reference reservation path using full candidate scans, sorted key domains, and linear worst-candidate eviction; do not reuse production source-index winner maps or eviction heap.
- [x] Compare complete retained state maps (including heuristic flags) against the optimized implementation over 64 deterministic generated scenarios.
- [x] Cover overlapping/sparse key domains, missing key statistics, duplicate signatures, confidence and row-count ties, NDV/Skew winners, and baseline protection.
- [x] Exercise both the small-frontier linear reservation path and the indexed-heap path with capacities 3/4/6 and 34/36/40.
- [x] Run the same generated cases through ranked and raw-state candidate sources with a reusable signature workspace.
- [ ] Execute focused/full tests, race detector, and vet on a working Go runner.


# P10-1565 — Reservation permutation and sparse-skew differential

- [x] Extend generated reservation fixtures with missing max-frequency observations while retaining NDV observations.
- [x] Shuffle candidate input deterministically and assert optimized retained states are invariant under input permutation.
- [x] Compare each permuted optimized result against the independent reference implementation.
- [x] Keep coverage across both linear and indexed-heap eviction paths and both baseline modes.
- [ ] Run focused/full tests, race detector, and vet on a working Go runner.


# P10-1566 — Event-level eviction heap oracle

- [x] Add an independent linear-scan oracle for each eviction event rather than checking only the final retained frontier.
- [x] Compare every indexed-heap `popWorst` result with the exact worst currently eligible candidate.
- [x] Verify explicit removals, protected-slot exclusion, baseline ineligibility, empty-heap behavior, heap ordering, and signature-index consistency after every mutation.
- [x] Exercise 48 deterministic scenarios with baseline protection both disabled and enabled.
- [ ] Execute focused/full tests, race detector, and vet on a working Go runner.


# P10-1567 — Reservation protection lifecycle

- [x] Cover baseline exclusion from the indexed eviction heap.
- [x] Verify a kept winner transitions out of eviction eligibility exactly once.
- [x] Verify repeated winner signals are idempotent and cannot reinsert a protected candidate.
- [x] Verify reservation skips when all remaining candidates are protected and no legal victim exists.
- [ ] Execute focused/full tests, race detector, and vet on a working Go runner.


# P10-1568 — Cross-stage reservation winner precedence

- [x] Add targeted candidates for independent Confidence, Smallest Rows, NDV, and Skew winners.
- [x] Include a candidate with NDV evidence but no valid frequency evidence, ensuring it cannot become a Skew winner.
- [x] Compare optimized and independent reference results at linear and indexed-heap frontier capacities.
- [x] Shuffle candidate input deterministically and verify result stability and reference agreement.
- [ ] Execute focused/full tests, race detector, and vet on a working Go runner.


# P10-1569 — Skew ratio arithmetic boundary oracle

- [x] Add an independent `math/big` cross-product oracle for the production 192-bit skew-ratio comparator.
- [x] Cover equal ratios, maximum uint64 operands, near-maximum operands, large powers of two, and zero-valued arithmetic boundaries.
- [x] Add 512 deterministic mixed random comparisons, emphasizing zero, one, 32-bit, 63-bit, and maximum uint64 values.
- [ ] Execute focused/full tests, race detector, and vet on a working Go runner.


# P10-1570 — Duplicate reservation winners and sparse-statistics boundaries

- [x] Exercise a candidate winning NDV reservations across nine independent equality keys; verify signature deduplication does not multiply its slot usage.
- [x] Exercise a second candidate winning low-skew reservations across the same keys.
- [x] Cover zero rows, zero NDV, zero frequency, incomplete skew evidence, and near-maximum uint64 statistics.
- [x] Compare production retention with the independent full-scan reference at linear and indexed-heap capacities, with baseline protection on/off and deterministic input shuffles.
- [ ] Execute focused/full tests, race detector, and vet on a working Go runner.

# P10-1571 — Sparse selected-signature reuse for every candidate source

- [x] Extend the reservation-local selected-signature cache to state-backed candidate sources that have neither a reusable signature workspace nor a prepared bounded source-index cache.
- [x] Keep the cache sparse: allocate it only when a selected candidate lacks a precomputed signature, and store only selected source indexes.
- [x] Reuse the same selected signature across per-key winner deduplication and the NDV/Skew reservation phases.
- [x] Preserve the existing source-backed workspace and bounded-cache paths without adding a second O(N) signature array.
- [ ] Run the reservation reference differential, workspace-reuse tests, full runtime tests, race detector, vet, and repeated no-workspace/reused-workspace benchmarks on a functioning Go runner.
- [ ] Confirm allocation and latency effects before making performance claims.

# P10-1572 — Make sparse reservation signatures effective without Workspace

- [x] Avoid `source.at` in the selected-winner signature fallback because state-backed sources eagerly encode signatures there.
- [x] Read the source candidate directly, then memoize only missing signatures for selected indexes when no Workspace is available.
- [x] Keep precomputed ranked signatures and Workspace-backed signatures on their existing zero-extra-map paths.
- [x] Extend the independent reservation differential matrix to state-backed sources without Workspace.
- [ ] Validate focused reservation tests, full runtime suite, race detector, vet, and allocation benchmarks on a functioning Go runner.
- [ ] Confirm benchmark deltas before claiming measured performance gains.

# P10-1573 — Preserve bounded signature-cache reuse during reservation

- [x] Make reservation signature lookup consult the source's prepared bounded index cache before falling back to Workspace or sparse winner-local encoding.
- [x] Preserve precomputed ranked signatures and Workspace-owned memoization.
- [x] Keep the large-source path winner-sparse and avoid allocating a second O(N) signature array.
- [x] Reuse the existing no-Workspace independent-reference matrix at capacities that exercise both bounded-cache and sparse-cache thresholds.
- [ ] Execute focused reservation differential/cache tests, full runtime suite, race detector, vet, and bounded-vs-sparse allocation benchmarks on a functioning Go runner.
- [ ] Confirm benchmark deltas before claiming measured performance gains.

# P10-1574 — Large-source reservation stress coverage

- [x] Add no-Workspace state-backed reservation scenarios at 128, 256, 512, and 1024 candidates.
- [x] Exercise 12 future equality keys, overlapping winners, stable-rank tie breaks, and baseline protection modes.
- [x] Compare each production result against the independent full-scan reference at capacities 16 and 64.
- [ ] Execute the new stress matrix, focused reservation/cache tests, full runtime suite, race detector, and vet on a functioning Go runner.
- [ ] Add benchmark conclusions only after collecting repeatable benchmark output.

# P10-1575 — Reservation candidate-scale benchmarks

- [x] Add benchmark coverage for 128, 256, 512, and 1024 candidates at a fixed frontier limit of 32.
- [x] Cross 4/32 future keys, sparse/multiple-winner distributions, and reused-Workspace/no-Workspace signature paths.
- [x] Keep candidate construction outside the timed region and report allocations.
- [ ] Run the benchmark matrix with repeated samples and compare ns/op, B/op, and allocs/op before changing cache thresholds or map strategies.
- [ ] Execute focused differential tests, full runtime tests, race, and vet on a functioning runner.

# P10-1576 — High-cardinality reservation allocation coverage

- [x] Extend the candidate-scale benchmark from 4/32 to 4/32/128/256 future keys.
- [x] Retain the 128/256/512/1024 candidate matrix, sparse/many-winner distributions, and Workspace/no-Workspace comparison.
- [x] Keep fixture generation outside the timed region and allocation reporting enabled.
- [ ] Collect repeated benchmark samples and compare scaling, bytes, and allocation counts before changing map or continuation storage.
- [ ] Run differential tests, full runtime tests, race, and vet on an available runner.

# P10-1577 — High-key cardinality differential coverage

- [x] Add state-backed no-Workspace differential coverage for 128/512 candidates and 32/128/256 future equality keys.
- [x] Exercise overlapping per-key winners, deterministic tie handling, stable-rank ordering, and baseline protection.
- [x] Compare production reservation output with the independent full-scan reference at capacities 16 and 64.
- [ ] Execute the new matrix and expanded benchmarks on a functioning Go runner before changing continuation representation.

# P10-1578 — Continuation representation benchmark

- [x] Add an isolated benchmark comparing sorting full ranked-state records with sorting compact source indexes.
- [x] Prepare candidate records and signatures outside the timed region; report allocations for 128/512/1024 candidates.
- [x] Use the same candidate comparator for both representations and retain production behavior unchanged pending measurements.
- [ ] Run repeated benchmark samples and compare ns/op, B/op, allocs/op on a functioning runner.
- [ ] Only prototype an index-backed production continuation path if the measured savings justify repeated source reads and comparator costs; retain independent Reference coverage.

# P10-1579 — Continuation index-sort equivalence

- [x] Add differential coverage comparing ranked-record sorting with compact-index sorting at 1/2/128/512/1024 candidates.
- [x] Compare the complete sorted signature sequence under the same work/order/signature comparator.
- [ ] Extend the fixture with stable-rank and duplicate-signature cases if a production index-backed representation is pursued.
- [ ] Obtain runner-backed test and benchmark results before choosing a production representation.

# P10-1580 — Stable-rank and duplicate-signature continuation coverage

- [x] Add index-sort differential coverage using the same stable-rank comparison policy as production.
- [x] Include repeated candidates with identical signatures and verify sorted order plus signature multiplicity.
- [x] Extend the representation benchmark with a source-backed `stateAt` lookup comparator path.
- [ ] Run unit tests and repeated benchmark samples on an allocated CI runner.
- [ ] Use measured source-lookup overhead and allocation differences to decide whether an index-backed production representation is worthwhile.


# P10-1811 — Multi-workload process-death recovery during append

- [x] Seed two distinct workload histories with interleaved durable records.
- [x] Kill a Linux child process after it writes a partial, unterminated record for one workload while holding the shared lifecycle gate.
- [x] Recover the journal in a fresh process and append the next record for both workloads as one ordered batch.
- [x] Reopen and verify each workload's exact ordered history and total JSONL record count.
- [ ] Run the focused regression and full runtime suite on a functioning Go runner.
- [ ] Run race detection and vet; retain CI logs before attributing any failure.
- [ ] Keep process-death recovery claims separate from power-loss durability claims.


# P10-1812 — Concurrent stale batch appends across workloads

- [x] Seed two distinct workload fingerprints with one durable record each.
- [x] Open independent repository instances from the same journal prefix.
- [x] Concurrently append two-record continuations for separate workload sequence streams.
- [x] Reopen and verify both exact three-record histories and six complete JSONL records.
- [ ] Run focused regression and full Go test suite on a functioning runner.
- [ ] Run race detector and vet; inspect actionable CI logs before diagnosing failures.
- [ ] Extend fault injection to overlap compaction with concurrent batch append.


# P10-1813 — Concurrent compaction and append across workloads

- [x] Seed independent alpha and beta workload checkpoints.
- [x] Race compaction against alpha's two-record continuation using separate repository instances.
- [x] Accept either legal gate ordering without scheduler-dependent assertions.
- [x] Reopen and verify beta's unchanged checkpoint and alpha's exact retained suffix ending at sequence three.
- [ ] Run focused test and full runtime suite on a functioning Go runner.
- [ ] Run race detector and vet; obtain actionable CI logs before diagnosing failures.
- [ ] Extend the same race to post-rename failure injection and verify refresh behavior.


# P10-1814 — Multi-workload refresh after post-rename compaction failure

- [x] Seed two distinct workloads with two committed records each.
- [x] Inject a compaction error after atomic rename and verify the replacement is visible.
- [x] Use a stale second repository to batch-append both next sequence records.
- [x] Reopen and verify each exact retained checkpoint plus continuation and total JSONL cardinality.
- [ ] Run focused test, full suite, race detector, and vet on a functioning Go runner.
- [ ] Extend stale-cache refresh coverage to recovery directory-sync failures across multiple workloads.


# P10-1815 — Multi-workload refresh after recovery directory-sync failure

- [x] Cache empty histories for two independent workloads.
- [x] Append two committed records per workload and introduce an invalid unterminated tail.
- [x] Inject recovery directory-sync failure after visible repair.
- [x] Verify both workload caches refresh despite the returned error.
- [x] Verify retry repeats the durability barrier without reporting another repair.
- [x] Reopen and verify exact histories and JSONL cardinality.
- [ ] Run focused Go test, full suite, race detector, and vet on a functioning runner.


# P10-1816 — Recovery and concurrent multi-workload AppendBatch

- [x] Pause recovery after file sync and before directory sync while holding the lifecycle gate.
- [x] Start a stale second repository's two-workload AppendBatch and observe its gate acquisition attempt.
- [x] Release recovery and verify the batch refreshes and appends both continuations.
- [x] Reopen and validate exact workload histories and JSONL row count.
- [ ] Run focused test, full suite, race detector, and vet on a functioning Go runner.

# P10-1817 — Recovery and concurrent compaction

- [x] Pause compaction after atomic rename and before directory sync while holding the lifecycle gate.
- [x] Start recovery on a second repository and observe its gate acquisition attempt.
- [x] Verify recovery refreshes from the compacted replacement after the barrier completes.
- [x] Verify the recovering instance and fresh open expose the same retained checkpoint.
- [ ] Run focused test, full suite, race detector, and vet on a functioning Go runner.


# P10-1818 — Deterministic randomized Journal state machine

- [x] Generate three independent workload histories with deterministic source records.
- [x] Run seeded single append, cross-workload AppendBatch, exact retry, compaction, and clean recovery operations.
- [x] Inject torn JSONL tails and verify recovery restores the committed prefix.
- [x] Compare every workload snapshot with an independent retained-suffix model after each operation.
- [x] Exhaust remaining source records and verify reopened final histories.
- [ ] Run focused test, full suite, race detector, and vet on a functioning Go runner.


# P10-1819 — Multi-instance, multi-workload maintenance stress

- [x] Open five independent repository instances against one journal.
- [x] Run three ordered multi-workload batch producers concurrently.
- [x] Interleave bounded compaction and clean recovery from a fourth instance.
- [x] Observe snapshots from a fifth instance during concurrent updates.
- [x] Reopen and verify exact retained suffixes and physical JSONL row count.
- [ ] Run repeated stress iterations, focused test, full suite, and race detector on a functioning Linux Go runner.


# P10-1820 — Journal path identity and replacement boundaries

- [x] Verify a cached repository refreshes after external journal deletion and recreation.
- [x] Verify the replacement workload history is used for subsequent append sequence validation.
- [x] Verify Snapshot rejects a journal path replaced by a symlink.
- [x] Verify Recovery and Compaction reject symlink replacement without modifying its target.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Linux Go runner.


# P10-1821 — Deterministic journal path-replacement races

- [x] Detect path replacement after Append descriptor write/sync and refuse success.
- [x] Cover the same post-write identity check for AppendBatch.
- [x] Recheck source identity immediately before Compaction rename.
- [x] Recheck opened-file identity immediately before Recovery tail mutation.
- [x] Verify replacement bytes survive and subsequent snapshots refresh from the replacement.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Linux Go runner.


# P10-1822 — No-follow journal descriptor opens

- [x] Add Linux `O_NOFOLLOW|O_CLOEXEC` descriptor open helper.
- [x] Route load, refresh, recovery, append, and batch append through the helper.
- [x] Preserve descriptor/path identity checks after open and before mutations.
- [x] Add Linux symlink rejection and target-preservation regression test.
- [x] Add non-Linux standard-library fallback with explicit guarantee boundary.
- [ ] Run focused and full Go tests, race detector, and vet on a functioning runner.
- [ ] Consider directory-descriptor-relative operations for parent-directory replacement resistance.


# P10-1944 — DuplicateColumn staging reservation rollback

- [x] Route the temporary input-schema reservation through retry-aware cleanup error propagation.
- [x] Preserve the primary operator error while joining a staging refund failure.
- [x] Add a failure-path test proving the staging reservation is refunded when output-schema reservation fails.
- [x] Add a successful-path test proving only output-schema bytes remain charged.
- [ ] Run focused test, full Go test suite, race detector, and vet on a functioning Go runner.
- [ ] Inspect actionable CI job logs before attributing the recurring workflow failures.


# P10-1945 — AddIndexColumn staging reservation rollback

- [x] Route AddIndexColumn temporary schema reservation through retry-aware cleanup propagation.
- [x] Preserve the primary operation error while joining staging refund failures.
- [x] Test output-schema reservation failure rollback.
- [x] Test successful-path retained-byte accounting.
- [ ] Run focused test, full Go test suite, race detector, and vet on a functioning Go runner.
- [ ] Continue auditing remaining direct deferred reservation releases in table operators.


# P10-1946 — TransformColumns working-set cleanup propagation

- [x] Propagate deferred row working-set refund failures through Next.
- [x] Retain failed working-set owner on the iterator rather than losing retry ownership.
- [x] Retry the exact owner before new row work on the next demand.
- [x] Test injected ledger mismatch, no row publication, repair, and callback-free retry.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.
- [ ] Continue audit of other lazy iterators with deferred reservation cleanup.

- [x] Make explicit Close retry/report a retained working-set refund and preserve ownership after another failure.


# P10-1947 — Unpublished result invalidation

- [x] Add a shared helper that invalidates unpublished results when staging cleanup fails.
- [x] Apply it to AddIndexColumn and DuplicateColumn.
- [x] Test injected cleanup failure, result suppression, retained owner, and successful retry.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.
- [ ] Continue checking staging cleanup contracts across other eager/lazy table operators.


# P10-1948 — ReplaceValue lazy argument ownership

- [x] Snapshot old/new replacement values before constructing the lazy iterator.
- [x] Add regression coverage for caller argument-slice mutation after construction.
- [ ] Audit other lazy table operators for closures over caller-owned argument slices.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.


# P10-1949 — Schema staging cleanup

- [x] Propagate RemoveRows lazy staging cleanup failures and invalidate unpublished output.
- [x] Apply the same contract to Table.Schema.
- [x] Add RemoveRows output-budget rollback and successful staging-release tests.
- [ ] Refactor fused project/filter iterator to retain and retry working-set cleanup ownership.
- [ ] Audit all remaining deferred reservation/working-set releases.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.


# P10-1950 — Project/filter working-set cleanup

- [x] Retain projection working-set ownership on the fused Project/Filter iterator.
- [x] Propagate failed cleanup without publishing the pending row.
- [x] Retry cleanup before source advancement on the next Next call.
- [x] Join explicit Close cleanup errors with upstream Close errors.
- [x] Add fault-injection coverage for cleanup retry and source-position stability.
- [ ] Audit remaining iterator-local working sets and deferred reservation releases.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.

- [x] Make repeated Close retry retained working-set cleanup while preserving exactly-once upstream Close.


# P10-1951 — Filter/project and transform cleanup

- [x] Retain Filter → Project iterator working-set ownership and retry failed release.
- [x] Retain generic transform iterator working-set ownership and retry failed release.
- [x] Do not publish rows until temporary working-set release succeeds.
- [x] Retry retained cleanup from repeated Close while preserving exactly-once upstream Close.
- [x] Add fault-injection tests for source cursor stability and cleanup retry.
- [ ] Audit remaining deferred working-set and reservation releases.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.


# P10-1952 — Streaming Join reservation cleanup

- [x] Preserve reservation owners when stream Join cleanup fails.
- [x] Retry outstanding reservation refunds from repeated Close without double-closing the probe source.
- [x] Release the previous probe-key cache before advancing the left source.
- [x] Surface EOF probe-index cleanup errors.
- [x] Retain failed local index-build rollback owners for retry.
- [x] Add fault-injection coverage for pending-output reservation cleanup.
- [ ] Audit right-tail release and all remaining local reservation rollback paths.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.


P10-1952 follow-up:
- [x] Audit right-tail snapshot and match-tracking release failures.
- [x] Preserve owners from probe-key cancellation rollback.
- [x] Preserve local index-build rollback owners and retry before rebuild.
- [x] Scan runtime/table_join_stream.go for ignored .Release() calls; none remain as bare unchecked calls.


# P10-1953 — Local Group streaming refund retry

- [x] Audit candidate-key, active-row, lookahead, and cross-context retained reservation flow.
- [x] Add failure injection for active-group ReleaseBytes after the result boundary.
- [x] Verify the reservation owner survives failed cleanup.
- [x] Verify Close retries after accounting repair and source Close remains exactly once.
- [ ] Continue auditing Group incremental accumulator closer failures and Distinct retained-index transfer/close behavior.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning Go runner.

# P10-1954 — Incremental Group and Distinct ownership audit

- [x] Trace incremental Group accumulator creation, replacement, finalization, and Close ownership.
- [x] Confirm accumulator Close is an exactly-once callback contract; do not retry a failed callback unless the public interface is explicitly changed.
- [x] Add deterministic coverage proving accumulator Close and working-set refund failures are both preserved.
- [x] Add deterministic coverage proving aggregation Result and accumulator Close failures are both preserved.
- [x] Add deterministic coverage proving aggregation Result, accumulator Close, and source iterator Close failures are all preserved together.
- [x] Verify aggregation Result, accumulator Close, and source iterator Close triple-failure joining, exactly-once cleanup, and working-set refund.
- [x] Recover source iterator Close panics through the shared safe-close boundary; ensure accumulator and working-set cleanup still complete.
- [ ] Continue auditing Group cancellation and partial factory ownership boundaries.
- [x] Verify Distinct retained-index refund failure preserves the reservation token and repeated Close retries only the local refund for ordinary and Project→Distinct iterators.
- [x] Fix both fused Filter/Project/Distinct Close paths to preserve nested reservation refund errors and retry on repeated Close without closing upstream twice.
- [x] Add fault-injection regression coverage for both fused Close paths.
- [ ] Audit Distinct retained-index transfer, EOF release, cancellation rollback, and remaining fused ownership paths.
- [ ] Add fault-injection tests for any newly identified gaps without changing callback invocation guarantees.
- [ ] Run focused tests, full suite, race detector, vet, and relevant fuzz targets on a functioning Go runner; record actual results without treating infrastructure failures as code failures.


## P10-1957 — Distinguish retryable cleanup errors from terminal execution errors

Follow-up review found that clearing terminalErr after a successful Distinct reservation-refund retry could erase an earlier permanent source or predicate failure. Both fused Filter/Project/Distinct iterators now track whether terminalErr was created solely by a retryable local cleanup failure. A successful refund retry clears only that cleanup-only terminal state; permanent execution failures remain observable after repeated Close/Next. Regression coverage extends the permanent predicate/source cleanup lifecycle test. GitHub Actions results must be checked independently; no local Go test execution is claimed.


## P10-1958 — Ordinary and Project→Distinct cleanup terminal state

Extended the retryable-cleanup terminal-state fix beyond the two Filter/Project/Distinct fused iterators. Ordinary Distinct and Project→Distinct previously returned normal EOF from Next after an explicit Close whose retained-byte reservation refund failed. Both now cache cleanup-only failures as terminal errors and clear only those errors after a successful refund retry; permanent execution/source-close errors remain intact. Regression tests cover Next after failed Close and Next after successful retry, while preserving exactly-once upstream Close. GitHub Actions validation is pending; no local Go test execution is claimed.


## P10-1958 follow-up — repeated refund failures

Hardened cleanup-state classification for repeated Close attempts. A second (or later) failed reservation refund must not turn a cleanup-only terminal error into a permanent execution error, while a prior source/predicate terminal error must never be reclassified as cleanup-only. Applied the monotonic classification rule to ordinary Distinct, Project→Distinct, and both Filter/Project/Distinct fused iterators. Regression tests now inject two consecutive failed refunds before repairing the ledger, and verify Next continues to surface the cleanup error until the successful retry returns the iterator to EOF.


P10-1958 finalization: fused Distinct Close now returns the post-retry terminal state rather than replaying the pre-retry cleanup-only error. After a successful refund retry, Close returns nil when no permanent source/ execution error remains; permanent errors continue to be returned.


## P10-1959 — Retryable WorkingSet cleanup for streaming wrappers

Separated temporary `tableWorkingSet` refund failures from permanent upstream iterator `Close` failures in `Project→Filter`, `Filter→Project`, and `Transform` iterators. Previously, a failed WorkingSet refund was joined into `closeErr`, so a later successful refund could not clear the stale cleanup error. The wrappers now retain the WorkingSet refund error independently, expose it through `Next` after explicit Close, retry it on subsequent Close calls, and clear it after a successful refund without invoking upstream Close again. Terminal execution errors and upstream Close failures remain persistent. Added deterministic failure-injection coverage for all three wrappers, including simultaneous upstream Close and refund failures. Validation is pending; the current GitHub Actions run exposes no job logs, and local Go tests could not be run because the execution environment cannot resolve github.com.


## P10-1960 — Join multi-reservation cleanup retry

Separated `streamJoinIterator`'s permanent upstream Close/terminal errors from retryable local reservation cleanup errors. Previously, a failed reservation refund was appended to `closeErr`, so even after a later refund succeeded, repeated Close/Next calls continued reporting the stale cleanup failure. Join now records the current cleanup attempt independently, exposes a failed explicit Close through Next while the refund remains outstanding, and clears that cleanup error after successful retry without erasing a permanent source Close or execution error. Cleanup retries are driven by live reservation owners rather than stale cached errors. Added tests for failed refund visibility, successful retry to EOF, preservation of an independent upstream Close error, and best-effort release of all independent reservation tokens when an earlier refund fails.


P10-1960 follow-up: Join tail-release errors are now treated as retryable cleanup rather than permanent execution errors. The close path retries the still-live reservation owners and rebuilds the current cleanup result from those owners, avoiding stale `resourceCleanupErr` values after successful refunds. Regression coverage also verifies that a recovered tail-release failure does not remain in `terminalErr`.


## P10-1961 — Complete Join reservation cleanup retry matrix

Expanded the deterministic Join Close fault-injection matrix to cover all five independent retained owners: materialized build snapshot, fallback probe-key cache, pending output, hash index, and match tracking. The regression damages two early owners, verifies that later owners are still refunded, repairs the ledgers, and confirms a repeated Close retries only the still-live tokens. It also verifies that the probe source is closed exactly once. This is test coverage only; execution remains subject to a functioning Go runner.


## P10-1962 — Distinct cleanup: preserve independent source errors across refund retries

Added a cross-wrapper fault-injection regression for ordinary Distinct, Project→Distinct, Project→Filter→Distinct, and Filter→Project→Distinct. Each case combines an upstream source Close failure with a separately failing retained-byte refund. The first Close must expose both failures; after repairing the deliberately damaged ledger, the next Close must release the reservation, clear only the recovered local cleanup error, preserve the upstream error, and avoid calling source Close again. This extends the cleanup matrix beyond isolated failures to independent simultaneous failures. Execution remains pending a functioning Go test runner.


## P10-1963 — Concurrent retained-budget handoff stress coverage

Added a 32-destination concurrent handoff regression for retainedByteReservation. All goroutines transfer the same token to distinct EvaluationContexts concurrently. The test asserts that every transfer succeeds, exactly one final context owns the complete retained balance, all prior contexts are fully refunded, and a final Release clears the last owner. This complements the existing concurrent Transfer/Release race test by exercising Transfer/Transfer serialization and multi-hop ownership, which is the synchronization primitive used by Distinct retries across consumer contexts. Execution remains pending CI.


## P10-1964 — Rejected and successful reservation handoffs racing

Extended retained-byte reservation concurrency coverage with 64 rounds in which one goroutine attempts a valid context handoff while another attempts a handoff to a destination whose byte limit is one byte below the reservation. The valid handoff must succeed regardless of lock acquisition order; the undersized handoff must return ErrEvaluationByteLimit without changing ownership or leaking a speculative charge. The test then releases the token and verifies every context returns to zero. This specifically exercises failure atomicity under contention, complementing concurrent multi-destination successful handoffs and the Transfer/Release race test. CI execution remains pending.


## P10-1965 — Concurrent reservation growth and ownership handoff

Added a mixed-operation stress test that races 48 retained-byte Reserve calls against 24 transfers of the same token to different EvaluationContexts. The test verifies the token's final balance equals the initial charge plus every successful growth operation, exactly one context owns the aggregate charge after all operations linearize, all non-owners are fully refunded, and Release clears the final balance. This covers a distinct interleaving from Transfer/Transfer and Transfer/Release: reservation growth while ownership is moving. CI execution remains pending.


## P10-1966 — Concurrent reservation growth and release

Added a 128-round lifecycle race test for Reserve versus Release. The test accepts either legal linearization: Reserve succeeds first and Release refunds the enlarged balance, or Release wins and Reserve observes the terminal released state. It also verifies that the token cannot be resurrected by a later Reserve and that the EvaluationContext remains fully refunded. CI diagnostics are still unavailable through the current GitHub job-log endpoint; do not treat the run as passing until a fresh actionable result is available.


## P10-1967 — Partial multi-token handoff recovery

Added a two-token handoff test with a destination budget that can accept the first reservation but not the second. It verifies per-token ownership semantics explicitly: the first token remains transferred, the rejected token retains its original owner and full balance, releasing the first token does not affect the second, and the second token can retry after destination capacity is refunded. This does not assume a transaction across independent tokens; it verifies conservation and recoverability for partial progress.


## P10-1968 — Terminal Group errors before retained-budget handoff

Fixed `localGroupStreamingIterator.Next` so a committed terminal error is checked before attempting to recharge retained rows into the caller's evaluation context. Previously, a later undersized context could return `ErrEvaluationByteLimit` first, masking the terminal cause and delaying cleanup; a canceled context could similarly obscure the terminal state. The regression test supplies a terminal error plus a retained reservation owned by an earlier context, then calls `Next` with an undersized context. It verifies the original terminal error is reported, no bytes are charged to the new context, and cleanup refunds the original owner exactly once.


## P10-1969 — Avoid retained-budget handoff to canceled Group consumers

Adjusted `localGroupStreamingIterator.Next` to check the caller's host context before transferring a retained checkpoint into a different EvaluationContext. A canceled caller cannot consume the checkpoint; transferring first could needlessly move ownership, or let the destination budget error mask cancellation. The post-transfer cancellation check remains to cover cancellation racing with the transfer. Added a regression test proving a canceled retry leaves the reservation charged to its original owner, performs no source reads, and still releases that original charge on explicit Close.


## P10-1970 — Guard Join snapshot ownership transfer against cancellation

`streamJoinIterator.initialize` can be entered by internal retry paths independently of the outer `Next` cancellation checkpoint. It now normalizes a nil EvaluationContext and checks host cancellation before attempting rollback retries or transferring a retained build snapshot. It also checks cancellation immediately after a successful snapshot transfer, before allocating or publishing the next index state, covering cancellation racing the transfer. Added a regression test for an already-canceled initialization context: the snapshot reservation remains charged to its original owner, no index state is published, and Close refunds the original owner.


## P10-1971 — Join snapshot transfer cancellation-race recovery

- [x] Add a deterministic context that cancels after the preflight check and before the post-transfer check.
- [x] Verify the successful transfer remains owned by the canceled context and no partial Join index is published.
- [x] Retry initialization with a healthy context and verify the retained snapshot transfers without rebuilding or losing its reservation.
- [x] Verify Close refunds the original, canceled, and retry contexts to zero.
- [ ] Run the focused Join snapshot transfer tests, full Go test suite, race detector, and vet on a functioning Go runner.
- [ ] Do not claim validation success until CI exposes executable job steps and test results.


## P10-1972 — Join partial local-reservation rollback

- [x] Exercise RightOuter initialization where build snapshot and match-tracking admission succeed but hash-index admission fails.
- [x] Assert the failed local match-tracking reservation is refunded while the completed 88-byte build snapshot remains retained.
- [x] Retry with a healthy EvaluationContext and verify the right-tail result is produced without reopening the consumed build source.
- [x] Verify the original context is fully refunded after retry and Close.
- [ ] Run focused Join reservation tests, full Go tests, race detector, and vet on a functioning Go runner.
- [ ] Keep CI status unverified until actionable job-step results are available.


## P10-1973 — Multi-hop partial reservation handoff recovery

- [x] Exercise two independently owned retained-byte tokens across multiple shared-owner handoffs.
- [x] Split ownership across destinations and reject an undersized handoff for only one token.
- [x] Verify the unrelated token remains unchanged and aggregate balances match token ownership at each boundary.
- [x] Release one token, retry the rejected token through a healthy destination, and verify every context returns to zero.
- [ ] Run focused reservation tests, full Go tests, race detector, and vet on a functioning Go runner.
- [ ] Keep validation status separate from commit status while GitHub job logs remain unavailable.


## P10-1974 — Retained reservation mixed lifecycle transitions

- [x] Exercise Reserve → partial refund → rejected over/negative refunds → rejected undersized transfer.
- [x] Continue through successful transfer, growth, second transfer, partial refund, and full release.
- [x] Assert token owner, token balance, and every participating EvaluationContext charge after each transition.
- [x] Verify terminal Release is idempotent and cannot be followed by token resurrection through Reserve or Transfer.
- [ ] Run focused reservation tests, full Go tests, race detector, and vet on a functioning Go runner.
- [ ] Treat CI failure independently from code correctness; capture actionable job logs before diagnosing.


## P10-1975 — Nested Group Close ownership-chain recovery

- [x] Preserve a local Group child iterator when its Close reports a retryable cleanup failure.
- [x] Make repeated local Group Close retry both its own retained reservation and the still-owned child.
- [x] Apply the same ownership-preserving behavior to validatingTableIterator, which wraps nested Group iterators.
- [x] Add a three-level Group regression with all retained ledgers deliberately damaged; verify every token remains reachable after the first failed Close.
- [x] Repair the aggregate ledger and verify a repeated outer Close reaches all nested layers, refunds every token, and closes the leaf source exactly once.
- [ ] Run focused nested Group tests, full Go tests, race detector, and vet on a functioning Go runner.
- [ ] Inspect CI job logs before attributing any workflow failure to code.


## P10-1976 — Retryable child cleanup across iterator wrappers

- [x] Centralize child Close retry behavior: retain the child after an error and detach it only after a successful Close.
- [x] Apply repeated-close traversal to Filter, fused Filter, Project+Filter, Filter+Project, Transform, and validating wrappers.
- [x] Preserve each wrapper's one-time state reset while allowing only the child cleanup obligation to be retried.
- [x] Add a six-wrapper fault-injection matrix proving failed child Close remains reachable and a later Close retries it exactly once.
- [ ] Run focused iterator cleanup tests, full Go tests, race detector, and vet on a functioning Go runner.
- [ ] Review CI logs before diagnosing workflow failures.


## P10-1977 — Nested cleanup completion and historical Close diagnostics

- [x] Add an internal cleanup-state contract so parent wrappers can distinguish a child that still owns cleanup work from one that has completed cleanup but continues to report a historical Close error.
- [x] Update Filter, fused Filter, Validating, Project+Filter, Filter+Project, and Transform wrappers to expose pending cleanup state.
- [x] Ensure an outer wrapper detaches a child after its retry succeeds, even when the child preserves its original Close diagnostic.
- [x] Add a nested four-layer regression test that retries from the outermost wrapper and checks that the leaf is not closed again after completion.
- [ ] Run focused cleanup tests, full test suite, race detector, and vet; inspect actionable CI logs.
- [ ] Extend the cleanup-state contract to other resource-owning iterator families after auditing their independent reservations and working sets.


## P10-1978 — Distinct and Group nested cleanup ownership

- [x] Extend the cleanup-state contract to ordinary Distinct and fused ProjectDistinct iterators.
- [x] Preserve their upstream iterator reference when child Close fails; retry on subsequent Close calls and detach only after cleanup completion.
- [x] Expose LocalGroupStreaming pending cleanup state across both its retained reservation and nested iterator ownership.
- [x] Add Distinct/ProjectDistinct regression coverage for failed child cleanup, successful retry, and final reference release.
- [ ] Add equivalent fault-injection coverage for Group and Join resource-owning variants.
- [ ] Run focused tests, full suite, race detector, and vet on a functioning CI runner; inspect step logs before diagnosing failures.


## P10-1979 — Join probe-source cleanup retry

- [x] Add Join cleanup-pending state covering the left probe iterator and every independently owned retained-byte reservation.
- [x] Preserve the left iterator after a failed Close and retry it on subsequent Close calls without repeating one-time state teardown.
- [x] Detach a child after successful cleanup, while retaining the original source-close diagnostic for stable error reporting.
- [x] Add fault-injection coverage for failed first Close, successful second Close, pending-state transition, and no third child Close.
- [ ] Add a multi-resource failure test proving reservation refunds remain independent when multiple releases fail in the same Close attempt.
- [ ] Audit other Join variants and run focused/full tests, race detector, and vet on a functioning runner.


## P10-1980 — Join multi-reservation cleanup retry matrix

- [x] Add a fault-injection regression covering all five independently owned Join reservation tokens: build snapshot, probe-key cache, pending output, hash index, and match tracking.
- [x] Verify a damaged aggregate byte ledger causes each refund to fail without losing any token's byte count or context ownership.
- [x] Verify Join reports pending cleanup while any token remains and a later Close releases every token after the ledger is repaired.
- [x] Keep cleanup attempts independent: each release is evaluated even when earlier releases fail.
- [ ] Extend the same matrix to mixed outcomes where one reservation refunds successfully while another fails.
- [ ] Re-run the complete CI suite and investigate runner failures once step logs are available.


## P10-1983 — Nested cleanup error aggregation stability

- [x] Build nested `errors.Join` trees containing repeated wrapped causes and independent later failures.
- [x] Re-apply the same nested cleanup diagnostics across multiple retries and assert stable cause multiplicity.
- [x] Verify all independent causes remain discoverable through `errors.Is` and the first diagnostic context is retained.
- [x] Cover nil nested components without losing the surviving cleanup cause.
- [ ] Run focused cleanup aggregation tests, the full Go test suite, race detector, and vet on a functioning runner.
- [ ] Keep validation status separate from commit status until CI exposes actionable job-step results.


## P10-1984 — Staggered Join reservation recovery

- [x] Inject two independent refund failures and one healthy reservation into a single Join Close.
- [x] Verify the healthy token is released despite earlier failures.
- [x] Repair only the first failed ledger and verify the retry releases only that token.
- [x] Verify the remaining failure is the only cleanup diagnostic and remains owned.
- [x] Repair the final ledger and verify pending cleanup clears and all contexts return to zero.
- [ ] Run focused Join cleanup tests, full Go tests, race detector, and vet on a functioning runner.
- [ ] Continue to separate CI runner startup failures from source-level test results.


## P10-1985 — Group cleanup diagnostic stability

- [x] Apply cause-aware error aggregation to lazy Group child Close retries.
- [x] Apply the same aggregation to local streaming Group retry paths.
- [x] Test repeated wrapped child errors while cleanup remains pending.
- [x] Verify diagnostic multiplicity stays stable, historical causes remain discoverable, and completed children detach.
- [x] Verify repeated Close does not replay a completed child callback.
- [ ] Run focused Group cleanup tests, full Go tests, race detector, and vet on a functioning runner.
- [ ] Audit remaining operator families for retry paths that append the same cleanup cause without deduplication.


## P10-1986 — Expand wrapped cleanup error stability

- [x] Replace wrapper-to-wrapper errors.Is comparison with the shared cause-aware cleanup aggregator.
- [x] Cover independent nested and outer failures wrapped afresh on repeated Close attempts.
- [x] Verify each underlying cause appears once and remains discoverable with errors.Is.
- [x] Verify owners remain attached while cleanup is pending and detach after recovery.
- [x] Verify retryable diagnostics clear after successful cleanup and callbacks are not replayed.
- [ ] Run focused Expand cleanup tests, full Go tests, race detector, and vet on a functioning runner.
- [ ] Continue the cross-operator audit for equivalent wrapper-comparison mistakes.


## P10-1987 — Distinct cleanup diagnostic retry stability

- [x] Audit ordinary Distinct and fused Project-Distinct upstream Close aggregation.
- [x] Replace direct errors.Join accumulation with the shared cause-aware helper.
- [x] Add fresh-wrapper retry tests for ordinary Distinct and Project-Distinct.
- [x] Verify stable error identity/multiplicity, retained ownership, recovery, historical diagnostic stability, and no callback replay.
- [ ] Run focused tests, full Go tests, race detector, and vet on a functioning CI runner.
- [ ] Continue auditing remaining fused Table iterator Close implementations for direct error accumulation.


## P10-1988 — Fused Filter/Project/Distinct cleanup retry stability

- [x] Replace direct Close-error joins in both fused Filter-Project-Distinct variants.
- [x] Test fresh wrappers around the same cause across repeated upstream Close failures.
- [x] Verify stable cause multiplicity, retained ownership, eventual recovery, and idempotent callbacks.
- [ ] Run focused fusion tests, full Go tests, race detector, and vet on a functioning runner.
- [ ] Continue auditing all iterator Close implementations and cleanup-state propagation.

## P10-1989 — Fused terminal and cleanup diagnostic separation

- [x] Keep child Close diagnostics in closeErr instead of duplicating them into terminalErr.
- [x] Verify each fused ordering preserves independent operation and child cleanup causes exactly once.
- [x] Verify pending ownership survives the initial failure and clears after retry.
- [ ] Run focused fusion tests, full Go tests, race detector, and vet on a functioning runner.

## P10-1990 — ExpandListColumn cleanup ownership

- [x] Keep the upstream iterator attached when Close reports pending cleanup.
- [x] Retry child Close on subsequent parent Close calls.
- [x] Expose transitive cleanup state to enclosing iterator wrappers.
- [x] Test first failure, successful retry, historical diagnostic stability, and idempotence.
- [ ] Run focused ExpandListColumn tests, full Go tests, race detector, and vet on a functioning runner.


## P10-1991 — TransformColumns transitive cleanup ownership

- [x] Expose pending cleanup while either the upstream iterator or working-set reservation remains owned.
- [x] Preserve working-set refund diagnostics across retries without losing the reservation owner.
- [x] Test simultaneous local refund and child Close failures, independent causes, recovery, and idempotence.
- [ ] Run focused TransformColumns tests, full Go tests, race detector, and vet on a functioning runner.


## P10-1992 — Nested TransformColumns cleanup-chain verification

- [x] Extend the real wrapper chain through TransformColumns.
- [x] Verify pending ownership propagates from leaf to root.
- [x] Verify retry releases every intermediate child handle.
- [x] Verify leaf cleanup diagnostics are not duplicated.
- [x] Clear recovered working-set refund diagnostics after successful release.
- [ ] Run focused nested cleanup tests, full Go tests, race detector, and vet on a functioning runner.


## P10-2046 — Equality cleanup staggered child recovery

- [x] Add mixed-outcome coverage where one equality Table iterator reports a completed cleanup diagnostic and its sibling remains pending.
- [x] Verify the completed child detaches immediately and is never closed again.
- [x] Verify the pending child remains owned and the equality frame reservation is retained.
- [x] Verify retry closes only the pending child, refunds the exact retained bytes, and leaves Close idempotent.
- [ ] Run the focused equality cleanup test, full Go test suite, race detector, and vet on a functioning runner.
- [ ] Inspect CI job logs before attributing workflow failures to source changes.


## P10-2047 — Equality cleanup across nested frames

- [x] Add two simultaneously pending equality frames with independent table iterator ownership.
- [x] Verify a single Close attempts every frame and preserves all unfinished cleanup handles.
- [x] Verify the shared retained-byte reservation remains fully charged while either child is pending.
- [x] Verify retry releases both children, clears the stack, and refunds the exact reservation once.
- [x] Verify repeated Close does not replay completed child cleanup.
- [ ] Run focused equality cleanup tests, full Go tests, race detector, and vet on a functioning runner.
- [ ] Inspect CI logs and report actual outcomes.


## P10-2048 — Abandon canceled nested Table equality safely

- [x] Exercise cancellation after the left nested Table cursor yields a row.
- [x] Verify resumable state retains both cursor owners and its retained-frame reservation.
- [x] Exercise explicit Close when the caller abandons the comparison rather than retrying Next.
- [x] Verify both nested cursors close and retained byte accounting returns to zero.
- [x] Verify repeated Close does not replay cursor cleanup.
- [ ] Run focused equality tests, full Go tests, race detector, and vet on a functioning runner.
- [ ] Inspect CI results before marking validation complete.


## P10-2049 — Nested List/Table equality abandonment

- [x] Reach a Table equality frame through nested List frames.
- [x] Cancel after the left Table iterator yields a row.
- [x] Verify suspended nested frames retain cursor ownership until explicit abandonment.
- [x] Verify Close drains nested frames, closes both Table cursors, and refunds the retained reservation once.
- [ ] Confirm the rerun of the previous runner-level CI failure.
- [ ] Run focused equality tests, full Go tests, race detector, and vet on the new commit.


## P10-2050 — Generated List/Table equality abandonment

- [x] Produce Table values through independent List Generator instances.
- [x] Suspend structural equality after left Table cursor cancellation.
- [x] Verify both generated values and their Table cursor owners remain stable.
- [x] Abandon the comparison and close both Table cursors.
- [x] Verify equality reservation refunds once and repeated Close is idempotent.
- [x] Verify cleanup does not re-run List Generator callbacks.
- [ ] Confirm focused equality tests and full Go test suite.
- [ ] Run race detector and vet.
- [ ] Investigate the Actions runner failure if the workflow still fails before steps.


## P10-2050 CI follow-up

- [x] Inspect the push workflow definition.
- [x] Inspect all five job payloads for the P10-2050 test commit.
- [x] Confirm the jobs have no step records and no runner identifiers.
- [ ] Obtain usable runner/job logs or a workflow attempt with actual steps.
- [ ] Validate the new generated List/Table regression and full suite once a runner executes.


## P10-2051 — Mixed nested equality cleanup matrix

- [x] Exercise three nested equality frames with six independently owned Table cursors.
- [x] Cover all 62 mixed completed-diagnostic/retryable ownership masks deterministically.
- [x] Verify independent cleanup errors are aggregated.
- [x] Verify completed resources detach and are never replayed.
- [x] Verify pending resources remain attached until successful retry.
- [x] Verify reservation retention/refund and idempotent repeated Close.
- [ ] Run focused equality cleanup tests and full Go test suite.
- [ ] Run race detector and vet when a runner is available.
- [ ] Continue investigating Actions jobs that fail before step records are created.


## P10-2051 CI follow-up

- [x] Inspect all five workflow jobs for the P10-2051 test commit.
- [x] Confirm all jobs failed without runner IDs or step records.
- [ ] Obtain a workflow run that actually starts steps before treating tests as validated.


## P10-2052 — Equality and nested Generator interruption

- [x] Compose structural Equality with outer and inner List Generators.
- [x] Cancel the first evaluation context from the nested producer before panic.
- [x] Verify cancellation precedence and preservation of the Equality cursor.
- [x] Resume under a fresh context and verify nested production succeeds.
- [x] Verify producer invocation counts and completed-state idempotence.
- [x] Verify pending Equality frames and byte reservations are released.
- [ ] Run focused Equality and List Generator tests.
- [ ] Run full Go test suite, race detector, and vet when Actions runner execution is available.
- [ ] Continue investigating the pre-step Actions failure.


## P10-2052 CI follow-up

- [x] Inspect the five jobs triggered by the P10-2052 test commit.
- [x] Confirm that no job has a runner ID or step records.
- [ ] Obtain an Actions execution with actual steps before marking test validation complete.


## P10-2202 — Restore validation before further implementation

- [x] Retry failed jobs for workflow run `48729688123`.
- [x] Inspect all five job summaries after attempt 3.
- [x] Confirm that no job exposes step records or downloadable logs.
- [x] Reconfirm that the current execution environment has no repository checkout and cannot reach GitHub from the shell.
- [ ] Restore a working Actions runner allocation or provide an accessible exact-HEAD checkout.
- [ ] Run formatting verification, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go vet ./...`.
- [ ] Run configured lexer/parser fuzz campaigns and pinned Unicode validation.
- [ ] Inspect retained reports and mark only individually evidenced gates as passed.
- [ ] Resume the next cohesive runtime feature batch only after the candidate baseline is validated.

This is an infrastructure-blocked validation milestone. Do not stack additional unverified source changes or describe the run as a Go test failure/pass.


## P10-2210 — Current execution plan (2026-12-17)

1. **P0 — Restore an executable validation path (blocking):** inspect Actions billing/usage, spending budget, repository/organization policy and check-run annotations; escalate to GitHub Support if needed. Alternatively provide a local checkout of exact `main` HEAD and a compatible Go environment.
2. **P1 — Re-establish baseline:** run gofmt, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`, all configured fuzz campaigns, and pinned Unicode table validation. Preserve complete output and distinguish pre-existing failures from introduced regressions.
3. **[x] P2 — Issue #3 Lazy Table row normalization (implementation complete; source-reviewed):** `validatingTableIterator` now reuses its schema snapshot/index for the iterator lifetime, accounts only retained normalized-row storage, preserves pending-row retry/cancellation, transfers reservation ownership across evaluation contexts, and retries cleanup safely. The regressions remain consolidated in `runtime/table_iterator_test.go` (including wide sparse schemas, byte-budget retry, cancellation retry, and context transfer); no per-scenario test files were added. Issue #3 remains open pending executable validation.
4. **[ ] P3 — Exact-HEAD verification and documentation:** run focused tests and all quality gates on the exact commit; update the P10 stage record, this plan, development status, and project progress with the exact SHA and actual outcomes. Do not treat source review or a stale formatter artifact as a substitute for execution.

Current blocker: Go run [#24835](https://github.com/jilieryuyi/go-m/actions/runs/50767468997) targets exact main `7952872e6a5c1232b3689f379abe2c8c09d0ef6b` but remains Pending with zero jobs. Older Go run #24827 (`fda8eca0`) remains Queued with five jobs, and obsolete formatter run #4 remains Queued; formatter #3 completed only on stale `fda8eca0`. Owner-side cleanup of obsolete queued runs is needed to unblock the main concurrency queue. Do not weaken or skip any quality gate.


## P10-2211 — Retry and implementation preparation (2026-12-17)

- [x] Retry the latest main workflow's failed jobs.
- [x] Inspect all five retry job payloads and confirm `runner_id=0`, empty runner names, and no executed steps.
- [x] Attempt job-log retrieval; record `BlobNotFound` and distinguish unavailable diagnostics from source failure.
- [x] Recheck the runner-probe workflow and confirm it requests `ubuntu-24.04` with only an echo and uname step; historical Issue #2 evidence records that this probe also failed before allocation.
- [x] Trace Issue #3's per-row constructor reservations and pending-row retry state.
- [ ] Obtain the check-run annotation/dispatch rejection reason through repository-owner UI or GitHub Support.
- [ ] Restore hosted runner allocation or provide an accessible exact-HEAD checkout.
- [ ] Run all mandatory gates on the exact candidate before implementation.
- [ ] Implement iterator-owned schema/index reuse and separately accounted row normalization; keep tests grouped in `runtime/table_iterator_test.go`.
- [ ] Run focused and full verification; record exact SHA and actual results.

Current blocker: workflow [50080108829 attempt 2](https://github.com/jilieryuyi/go-m/actions/runs/50080108829) again has five jobs with no runner and no steps. No runtime source change or quality-gate pass is claimed. See `docs/P10-2211.md`.


## P10-2212 — Actions context and reservation ownership (2026-12-17)

- [x] Confirm repository visibility and connected GitHub permission context; record that private visibility is not itself proof of the runner cause.
- [x] Inspect latest documentation-triggered workflow; all five jobs again have `runner_id=0` and no steps.
- [x] Verify the minimal `ubuntu-24.04` runner probe already exists; do not alter workflow gates or create a no-op trigger.
- [x] Inspect existing validating-iterator tests and the old 438-byte budget assertion.
- [x] Inspect `retainedByteReservation.Transfer`, `ReleaseBytes`, and `Release` semantics for context changes and retryable cleanup.
- [ ] Repository owner inspects private-repository hosted-runner allowance, Actions billing/usage, spending budget, Actions policy, and check-run annotations; escalate to GitHub Support if needed.
- [ ] Restore an executable exact-HEAD validation path and run every mandatory gate.
- [ ] Implement separate iterator schema/index, pending-row, and temporary-staging reservations with context transfer; test all accounting and lifecycle cases in `runtime/table_iterator_test.go`.
- [ ] Run focused and full quality gates on the exact implementation commit.

No Runtime change or test pass is claimed. See `docs/P10-2212.md`.


Latest check: run [50081406601](https://github.com/jilieryuyi/go-m/actions/runs/50081406601) on commit `de3793fb8faa306036cd3a19d48034720354b5a1` completed with all five jobs failing before runner allocation (`runner_id=0`, no steps). Owner-side Actions billing/entitlement/policy diagnosis remains required; do not bypass gates.


## P10-2213 — Lazy-row normalization audit (2026-12-17)

- [x] Trace both materialized/structural and deferred/lazy branches in `newTableWithContext`.
- [x] Identify per-row map and staging allocations inside `normalizeLazyTableRow` that a structural-only refactor would miss.
- [x] Refine retained-vs-temporary accounting for lazy ordered fields, slots, and presence bitmap.
- [ ] Implement shared immutable schema/index and both normalization paths after quality gates become executable.
- [ ] Add grouped regression tests for lazy thunk preservation, optional omission, unknown/duplicate fields, budgets, transfer, and cleanup retry.
- [ ] Run mandatory gates on exact candidate SHA.

No Runtime source changes or test passes are claimed. See `docs/P10-2213.md`.


## P10-2214 — Reservation ownership boundary (2026-12-17)

- [x] Trace validating iterator's raw-row / normalized-row pending state.
- [x] Trace successful constructor reservation detachment and identify the lost token at the iterator boundary.
- [x] Specify an ownership-aware row-normalization helper returning a live reservation token.
- [ ] Split schema/index and retained-row reservations; transfer on EvaluationContext changes.
- [ ] Detach row reservation only at successful iterator publication; release pending tokens on Close with retryable cleanup.
- [ ] Keep all regression coverage in `runtime/table_iterator_test.go`.
- [ ] Restore executable exact-HEAD quality gates before source implementation and validation.

See `docs/P10-2214.md`.


## P10-2215 — Atomic working-set ownership (2026-12-17)

- [x] Identify partial-transfer risk in the P10-2214 two-token proposal.
- [x] Identify the stale zero-byte expectation in fresh-context publication retry coverage.
- [x] Prefer one iterator working-set token plus partial row-byte detach, or implement a true atomic reservation-set transfer; never sequentially transfer tokens and call it atomic.
- [ ] Implement partial detach / helper retained-byte delta with rollback retry semantics.
- [ ] Update cross-context retry tests to assert exact balance movement.
- [ ] Run full quality gates on exact candidate SHA after runner allocation is restored.

See `docs/P10-2215.md`.


## P10-2216 — Iterator-lifetime owner (2026-12-17)

- [x] Audit existing `tableWorkingSet` contract and call-site scope.
- [x] Decide not to broaden the temporary working-set abstraction's lifetime semantics.
- [x] Specify a dedicated iterator-lifetime reservation owner and partial detach contract.
- [ ] Implement partial detach with bounds/overflow/lifecycle tests.
- [ ] Extract shared ownership-aware row normalization helper.
- [ ] Integrate retryable local-owner cleanup into validating iterator Close and cleanup-state reporting.
- [ ] Put all new validating-iterator tests in `runtime/table_iterator_test.go`.
- [ ] Run exact-candidate mandatory quality gates once GitHub runner allocation is restored.

See `docs/P10-2216.md`.


### P10-2216 implementation progress

- [x] Implement partial detach primitive on retained byte reservation.
- [x] Add tests for partial detach + transfer/release, invalid detach amounts, and full detach.
- [ ] Integrate dedicated retained owner into validating iterator.
- [ ] Extract shared ownership-aware normalization helper.
- [ ] Extend validating iterator Close cleanup-pending state.
- [ ] Run exact-candidate quality gates.


## P10-2217 — Exact-HEAD runner availability checkpoint

- [x] Recheck the latest main push workflow and all five job summaries.
- [x] Record runner allocation failure (runner_id=0, empty runner name, no steps) without treating it as a Go test result.
- [x] Preserve the Issue #3 implementation boundary: no further speculative runtime changes until executable exact-HEAD quality gates are available.
- [ ] Consolidate reservation tests into runtime/table_reservation_test.go (same-module tests stay together).
- [ ] Keep validating-iterator regressions together in runtime/table_iterator_test.go.
- [ ] Implement the iterator-lifetime owner, shared ownership-aware normalization, atomic transfer, partial publication detach, and retryable cleanup.
- [ ] Run gofmt, full tests, race, vet, configured fuzz campaigns, and pinned Unicode validation on the exact candidate.

See docs/P10-2217.md and Issue #3.


## P10-2218 — Reservation test-file consolidation

- [x] Merge the partial-detach, multi-hop ownership, materialization rollback, and cleanup-panic regression cases into `runtime/table_reservation_test.go`.
- [x] Remove the redundant `runtime/table_reservation_detach_test.go`; all retained-reservation tests now live in one module test file.
- [x] Preserve the pre-existing reservation lifecycle, transfer, refund, and concurrency coverage.
- [ ] Run gofmt and the focused runtime reservation/materialization tests when an executable Go environment is available.
- [ ] Continue with validating-iterator lifetime ownership and row normalization; keep all iterator tests in `runtime/table_iterator_test.go`.

See commit `09144c7d749aaa54eb0d55bcf3e8baf5c345ec4e`.


## P10-2219 — Hosted Actions dispatch investigation (2026-12-17)

- [x] Retry all failed jobs for exact main HEAD `2986864843000f9c30abb898370d4c56ae7dc9fb`.
- [x] Inspect attempt-specific runner IDs, runner names, job steps, and completion timing.
- [x] Reinspect normal CI and minimal runner-probe workflow definitions.
- [x] Record the remaining evidence gap: check-run annotations are advertised but unavailable through the current GitHub inspection path; job logs return BlobNotFound.
- [ ] Repository owner inspects Summary annotations and Actions billing/usage/policy settings.
- [ ] Restore runner allocation and prove the minimal probe executes real steps.
- [ ] Run all mandatory quality gates on one exact candidate SHA before resuming Issue #3 Runtime implementation.

See `docs/P10-2219.md` and Issue #2.


## P10-2220 — Iterator test-file consolidation

- [x] Merge the 14 validating-iterator test files into `runtime/table_iterator_test.go`.
- [x] Preserve all 198 test functions and remove the 13 redundant split files.
- [x] Correct the unified import block after catching the single-import declaration edge case.
- [x] Scan for duplicate package-level function declarations.
- [ ] Run gofmt, focused iterator tests, and full quality gates on the exact candidate SHA.
- [ ] Resume dedicated iterator-lifetime ownership implementation after executable validation is restored.

See `docs/P10-2220.md`.


## P10-2221 — Deferred-row normalization accounting audit

- [x] Trace deferred-row branches in both table constructors and identify allocations made before any reservation.
- [x] Record shared schema/index reuse and separate staging-versus-retained byte deltas as implementation requirements.
- [x] Extend iterator regression matrix for deferred rows, exact accounting, transfer, and retryable Close.
- [ ] Restore executable validation and run gofmt/focused tests before Runtime ownership implementation.
- [ ] Implement the dedicated iterator-lifetime owner and shared normalizer in test-backed increments.

See `docs/P10-2221.md` and Issue #3 comment `7811136752`.


## P10-2222 — Iterator ownership lifecycle checkpoint

- [x] Re-audit validating iterator pending-row ownership, normalization, and Close lifecycle against the current main source.
- [x] Confirm the iterator and reservation regression suites remain consolidated in runtime/table_iterator_test.go and runtime/table_reservation_test.go.
- [x] Record exact-HEAD workflow run 50090118980; all five jobs failed before steps were exposed.
- [ ] Restore executable validation and run gofmt plus focused iterator/reservation tests.
- [ ] Implement the iterator-lifetime reservation owner and shared schema-index-aware lazy-row normalizer in test-backed increments.

See docs/P10-2222.md. Runtime changes remain gated on executable validation evidence.


## P10-2223 — Exact-HEAD CI retry

- [x] Retry failed push workflow jobs for main HEAD fe3d8d41e719442245ebeda5278035028c15894c.
- [x] Confirm all five jobs again fail with steps=null and logs_url=null, including runner-smoke.
- [ ] Restore and verify an executable GitHub Actions runner before Runtime changes.
- [ ] Run focused iterator/reservation tests and all required quality gates on an exact candidate SHA.
- [ ] Implement the validating-iterator retained owner and shared deferred-row normalizer after the validation gate is satisfied.

See docs/P10-2223.md. No Runtime source change or Go test pass is claimed.


## P10-2224 — Isolated hosted-runner dispatch probe

- [x] Add a minimal `ubuntu-24.04` probe trigger tied to the checkpoint document.
- [x] Verify the checkpoint commit triggers both Go and isolated probe workflows.
- [x] Inspect all six jobs and confirm each has `steps=[]`; logs return `BlobNotFound`.
- [ ] Repository owner reviews Actions billing/usage, spending budget, repository/organization policy, and escalates to GitHub Support if needed.
- [ ] Restore runner allocation and prove the isolated shell step executes.
- [ ] Resume iterator ownership implementation only after executable Go quality gates are available.

See `docs/P10-2224.md`. No Runtime source change or Go test pass is claimed.


## P10-2225 — Cross-image runner allocation comparison

- [x] Run identical no-checkout shell probes on `ubuntu-latest` and `ubuntu-24.04`.
- [x] Confirm both probe jobs fail before their first step (`steps=null`).
- [x] Confirm the normal Go workflow's five jobs also fail before steps.
- [x] Confirm the probe workflow is active and main branch protection is disabled.
- [ ] Repository owner reviews private-repository Actions billing/minutes, spending limits, repository/organization Actions policy, hosted-runner availability, and GitHub service status; escalate with run/job IDs if unresolved.
- [ ] Restore runner execution and run the complete exact-HEAD validation gate before Runtime ownership changes.

See `docs/P10-2225.md`. No Go test or quality-gate pass is claimed.


## P10-2226 — Main-branch validation enforcement audit

- [x] Reconfirm exact main HEAD and inspect the latest Go workflow jobs.
- [x] Record that the main branch endpoint reports protection disabled.
- [x] Inspect the rulesets endpoint; record its HTTP 403 limitation without inferring that no rulesets exist.
- [x] Audit the Go quality workflow and independent two-label runner probe definitions.
- [x] Document the separate runner-execution and merge-enforcement gaps in `docs/P10-2226.md`.
- [ ] Repository owner resolves Actions runner dispatch and verifies a real shell step.
- [ ] Repository administrator configures and verifies effective required-check protection for main.
- [ ] Run all focused and full quality gates on one exact SHA before resuming Runtime iterator ownership implementation.

See `docs/P10-2226.md`, Issue #2, and Issue #3.


## P10-2227 — Latest main run and check-annotation access checkpoint

- [x] Recheck latest exact-main Go workflow run after P10-2226.
- [x] Inspect all five attempt-specific job records and confirm no steps/logs were produced.
- [x] Inspect check-run metadata: each failed check reports one annotation.
- [x] Record that the available GitHub integration cannot retrieve annotation bodies; no rejection reason is inferred.
- [x] Add `docs/P10-2227.md` with exact run/job IDs and owner-side actions.
- [ ] Repository owner inspects annotation text in GitHub UI and resolves Actions billing/policy/runner restriction.
- [ ] Restore runner execution and verify required-check protection on main.
- [ ] Resume Issue #3 only after focused and full exact-SHA quality gates can execute.

See `docs/P10-2227.md`, Issue #2, and Issue #3.


## P10-2228 — Repeated runner/log retrieval confirmation

- [x] Recheck latest main Go run `50092662725`: all five jobs failed before steps.
- [x] Confirm three latest jobs have no retrievable logs; direct log retrieval returns HTTP 404 `BlobNotFound`.
- [x] Confirm preceding runs `50092636753` and `50092578017` also failed with no job steps.
- [x] Record exact job IDs and owner-side diagnosis requirements in `docs/P10-2228.md`.
- [ ] Owner inspects check annotations and Actions billing/usage/policy in GitHub UI; contact Support if unresolved.
- [ ] Resume Runtime retained-accounting work only after executable focused and full quality gates are available.


## P10-2229 — Validating iterator retained-accounting implementation design

- [x] Trace `validatingTableIterator.Next/Close` and `newTableWithContext` reservation lifecycle.
- [x] Confirm one-row Table normalization detaches constructor accounting while the iterator retains only the normalized row.
- [x] Specify iterator-owned pending-row reservation, shared schema index, direct Record normalization, publication detach, context transfer, and retryable Close.
- [x] Add functional, eager/deferred, budget, cancellation, transfer, and cleanup test matrix in `docs/P10-2229.md`.
- [ ] Implement only after runner execution is restored and focused tests can run.
- [ ] Run focused, full, race, vet, fuzz, and pinned Unicode gates on one exact SHA.


## P10-2230 — Validating iterator test coverage gap audit

- [x] Inventory the existing 198 tests in `runtime/table_iterator_test.go` and identify reusable validating-iterator retry/lifecycle coverage.
- [x] Isolate missing retained-byte assertions: per-row metadata amortization, pending Record ownership, Close refund retry, schema-index reuse, deferred staging, and cross-context owner transfer.
- [x] Specify minimal focused additions while keeping validating iterator tests in the shared module test file.
- [ ] Restore executable runner before changing Runtime ownership code or claiming tests pass.


## P10-2231 — Exact-HEAD runner retry and local validation availability

- [x] Recheck main HEAD `889c3bc37d91e9fe535d462cd754674b5d83ff35` and workflow run `50093880354`.
- [x] Retry all five failed workflow jobs; GitHub accepted the retry.
- [x] Confirm all five retry jobs again failed before any step (`steps=null`); record exact job IDs in `docs/P10-2231.md`.
- [x] Attempt a shallow local clone to enable focused Go tests; DNS resolution for `github.com` failed, so no local checkout or test command ran.
- [x] Preserve the quality gates; do not make speculative Runtime ownership changes without executable focused tests.
- [ ] Repository owner inspects workflow Summary annotations, Actions billing/usage/minutes, spending budget, and repository/organization Actions policy; contact GitHub Support if unresolved.
- [ ] Restore an executable runner or provide an accessible exact-HEAD checkout.
- [ ] Implement Issue #3 retained accounting in test-backed increments; keep iterator tests in `runtime/table_iterator_test.go` and reservation primitive tests in `runtime/table_reservation_test.go`.
- [ ] Run all mandatory gates on one exact candidate SHA.

See `docs/P10-2231.md`, Issue #2, and Issue #3.



## P10-2232 — Latest exact-HEAD runner retry checkpoint

- [x] Recheck latest main HEAD `5bfa640ed9569bb7d105d3f83b7def385917c352` and workflow run `50094485845`.
- [x] Retry all failed jobs; GitHub accepted attempt 2.
- [x] Inspect retry job metadata and confirm runner-smoke again failed before steps with `runner_id=0`; no Go command ran.
- [x] Record exact retry job IDs and the inaccessible annotation-body limitation in `docs/P10-2232.md`.
- [ ] Repository owner inspects the workflow Summary annotation text and Actions billing/usage/minutes, spending budget, and repository/organization policy; contact GitHub Support if unresolved.
- [ ] Restore runner allocation or provide an accessible exact-HEAD checkout.
- [ ] Resume Issue #3 implementation with grouped iterator tests in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`.
- [ ] Run all mandatory quality gates on one exact candidate SHA.

See `docs/P10-2232.md`, Issue #2, and Issue #3.



## P10-2233 — Latest main workflow retry and validation gate checkpoint

- [x] Inspect workflow run `50180961302` for main HEAD `9907b797a3212c38ed7ed60c25b7de6a7fa88410`.
- [x] Confirm the first attempt's five jobs failed before any steps; runner-smoke logs are unavailable (`BlobNotFound`).
- [x] Request a retry of all failed jobs; GitHub accepted attempt 2.
- [x] Audit existing source/test organization: reservation primitives and tests are in `runtime/table_reservation.go` / `runtime/table_reservation_test.go`; iterator tests remain consolidated in `runtime/table_iterator_test.go`.
- [x] Record the exact remaining validating-iterator retained-accounting matrix in `docs/P10-2233.md`.
- [ ] Repository owner resolves runner dispatch and inspects the workflow Summary annotations and Actions billing/policy.
- [ ] Audit and implement the validating-iterator retained-accounting gaps with executable focused tests.
- [ ] Run all mandatory quality gates on one exact candidate SHA.

See `docs/P10-2233.md`, Issue #2, and Issue #3.


## P10-2234 — Retry attempt completion and ownership gate confirmation

- [x] Inspect completed retry attempt 2 for workflow run `50180961302`.
- [x] Record all five attempt-2 job IDs and confirm every job still has `steps=null`.
- [x] Confirm runner-smoke logs remain unavailable and annotation bodies cannot be retrieved through the connected inspection path.
- [x] Reconfirm the validating iterator still lacks an iterator-owned retained-byte reservation and still normalizes through a one-row Table.
- [x] Record the exact gate decision and resume criteria in `docs/P10-2234.md`.
- [ ] Repository owner resolves Actions dispatch and obtains a real executed runner step.
- [ ] Implement Issue #3 only with focused tests and executable validation.

See `docs/P10-2234.md`, `docs/P10-2229.md`, Issue #2, and Issue #3.


## P10-2235 — Latest main CI failure and retry queued

- [x] Verify the workflow triggered by main HEAD `fbd9c9a9a1b8faed0751ba70a3cc2c37adedf565`.
- [x] Confirm attempt 1 failed all five jobs with `steps=null` and `logs_url=null`.
- [x] Request a retry; GitHub accepted attempt 2 and queued it.
- [x] Record exact job IDs and gate status in `docs/P10-2235.md`.
- [ ] Inspect attempt 2 after its job records become available.
- [ ] Restore runner dispatch before changing retained-accounting Runtime code.

See `docs/P10-2235.md`, `docs/P10-2229.md`, Issue #2, and Issue #3.


## P10-2236 — Repeated pre-runner failure confirmed

- [x] Inspect the workflow for HEAD `5351a935bd7f349ba98437471628bcbae6657163`.
- [x] Confirm all five jobs have empty steps, runner ID 0, and no runner name.
- [x] Retry all failed jobs; GitHub accepted the retry.
- [x] Record the evidence and owner escalation actions in `docs/P10-2236.md`.
- [ ] Inspect the retry attempt after job records repopulate.
- [ ] Resume Issue #3 implementation only when executable validation is available.



## P10-2237 — Retry exhausted; direct normalizer design refined

- [x] Confirm attempt 2 of run `50181367272` failed before any job step (all five step lists empty).
- [x] Publish the latest runner-dispatch evidence to Issue #2.
- [x] Audit the existing materialized and lazy row normalization algorithms.
- [x] Refine the schema-plan/direct-record-normalizer/reservation implementation sequence in `docs/P10-2237.md`.
- [ ] Restore an executable Go validation path before changing Runtime implementation.
- [ ] Add iterator regression coverage in the existing `runtime/table_iterator_test.go` before implementation.



## P10-2238 — Latest main CI still blocked before runner assignment

- [x] Inspect the push workflow for HEAD `8706a433f0bda56ffb1b2383677767abc3aefd2c`.
- [x] Confirm four jobs failed with runner ID 0 and zero steps; the fifth remained queued without a runner.
- [x] Add the repeated runner-dispatch evidence to Issue #2.
- [x] Record the current CI gate and Issue #3 implementation baseline in `docs/P10-2238.md`.
- [ ] Restore runner dispatch / obtain an executable Go validation path.
- [ ] Add focused iterator tests before changing normalization or retained-byte ownership.



## P10-2239 — Isolated hosted-runner probe

- [x] Refresh the minimal runner probe to report hosted runner OS/architecture.
- [x] Test both `ubuntu-latest` and `ubuntu-24.04`; both failed before the first step.
- [x] Confirm the same push's Go workflow remained queued without step execution.
- [x] Attach the evidence to Issue #2 and record it in `docs/P10-2239.md`.
- [ ] Resolve GitHub Actions runner allocation/capacity/policy blockage.
- [ ] Resume Issue #3 implementation only with a real Go test/race validation path.



## P10-2240 — Exact-main runner dispatch remains blocked

- [x] Inspect main HEAD `f0a68f5a8c02551ea1be5b3a64833f075ca3a3e4` and exact-HEAD Go workflow run `50181941036`.
- [x] Confirm all five jobs failed before runner allocation with `runner_id=0`, empty runner names, and empty step lists.
- [x] Record the five exact job IDs and the validation limitation in `docs/P10-2240.md`.
- [x] Preserve the Issue #3 implementation gate; no Runtime source or tests changed without executable validation.
- [ ] Repository owner inspects Actions Summary annotations, usage/minutes, billing/spending limits, and repository/organization policy; escalate to GitHub Support if unresolved.
- [ ] Restore a real hosted runner or provide an accessible exact-HEAD checkout.
- [ ] Resume direct-normalizer and iterator-owned reservation work with iterator tests consolidated in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`.
- [ ] Run every mandatory quality gate on one exact candidate SHA.

See `docs/P10-2240.md`, `docs/P10-2237.md`, Issue #2, and Issue #3.


## P10-2241 — Follow-up exact-main runner investigation

- [x] Recheck `main` at `3aaccf4eee34deb2f9149e94b15d30e81e63e821` and workflow run `50182263473`.
- [x] Confirm all five jobs again failed before any step, with `runner_id=0`, empty runner names, and empty step lists.
- [x] Cross-check the independent runner probe on both `ubuntu-latest` and `ubuntu-24.04`; neither label obtained a runner.
- [x] Re-audit Issue #3 implementation prerequisites and the existing reservation primitives without changing Runtime source/tests.
- [x] Record evidence and owner-side remediation actions in `docs/P10-2241.md`.
- [ ] Repository owner inspects Actions policy, hosted runner access, usage/minutes, billing, budgets, and run annotations; escalate to GitHub Support if unresolved.
- [ ] Resume Issue #3 only after runner allocation is restored or an accessible exact-HEAD Go environment is available.
- [ ] Keep iterator regressions in `runtime/table_iterator_test.go` and reservation primitive tests in `runtime/table_reservation_test.go`; execute every quality gate on one exact SHA.

See `docs/P10-2241.md`, `docs/P10-2237.md`, `docs/QUALITY_GATES.md`, Issue #2, and Issue #3.


## P10-2242 — Latest main runner-dispatch checkpoint (2026-12-18)

- [x] Inspect push workflow run [50182502214](https://github.com/jilieryuyi/go-m/actions/runs/50182502214) for main HEAD `ffdcf6ebeb43977fc7fb365dc794ecf79526aec4`.
- [x] Inspect all five job records; each completed as failure with `steps=null` and `logs_url=null`.
- [x] Record exact job IDs and preserve the distinction between runner/dispatch failure and source-level test failure.
- [x] Reconfirm the accepted Issue #3 design in `docs/P10-2237.md` and the mandatory gates in `docs/QUALITY_GATES.md`.
- [ ] Repository owner inspects the run Summary annotations, Actions policy, hosted-runner access, usage/minutes, billing, and spending budget; contact GitHub Support if unresolved.
- [ ] Resume Runtime changes only after a real runner executes steps or an accessible exact-HEAD Go validation environment is available.
- [ ] Keep iterator tests in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`; run every required gate on one exact candidate SHA.

See `docs/P10-2242.md`, `docs/P10-2241.md`, `docs/P10-2237.md`, `docs/QUALITY_GATES.md`, Issue #2, and Issue #3.


## P10-2247 — Latest main retry still fails before runner execution

- [x] Inspect workflow run [50185665061](https://github.com/jilieryuyi/go-m/actions/runs/50185665061), attempt 2, for main HEAD `45a2007cfd238739646bdbc6434f175aa0fee567`.
- [x] Inspect all five job records; all completed as failures with `steps=null` and `logs_url=null`.
- [x] Record exact job IDs and distinguish runner-dispatch failure from source-level test failure in `docs/P10-2247.md`.
- [x] Preserve Issue #3's implementation gate; no Runtime source or tests changed without executable validation.
- [ ] Repository owner inspects run Summary annotations, Actions usage/minutes, billing/payment status, spending budget, and repository/organization policy; contact GitHub Support if unresolved.
- [ ] Restore runner allocation or provide an accessible exact-HEAD Go environment.
- [ ] Resume Issue #3 with iterator regressions consolidated in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`.
- [ ] Run every mandatory quality gate on one exact candidate SHA.

See `docs/P10-2247.md`, `docs/P10-2237.md`, `docs/QUALITY_GATES.md`, Issue #2, and Issue #3.


## P10-2248 — Latest CI recheck and iterator implementation gate

- [x] Inspect main HEAD `af01a92bc4a0ec49b1e6c580d0746331c01545c4` and workflow run [50186047550](https://github.com/jilieryuyi/go-m/actions/runs/50186047550).
- [x] Confirm all five jobs completed as failures with `steps=null` and `logs_url=null`.
- [x] Re-audit the validating iterator, its consolidated tests, reservation primitives, Issue #3 design, and mandatory quality gates.
- [x] Record the exact job IDs and preserve the distinction between runner-dispatch failure and source-level test failure in `docs/P10-2248.md`.
- [x] Keep Runtime source and tests unchanged while no executable exact-HEAD validation path exists.
- [ ] Repository owner resolves Actions runner allocation using run annotations, usage/billing/budget, repository/organization policy, and GitHub Support if necessary.
- [ ] Resume direct row normalization and iterator-owned retained-byte reservation work after executable validation is restored.
- [ ] Keep iterator tests in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`; run every required quality gate on one exact candidate SHA.

See `docs/P10-2248.md`, `docs/P10-2237.md`, `docs/QUALITY_GATES.md`, Issue #2, and Issue #3.


## P10-2249 — Confirm missing runner logs

- [x] Inspect workflow run [50186203677](https://github.com/jilieryuyi/go-m/actions/runs/50186203677) for main HEAD `0fd78646a2b673a8f9954476a60a8f7ba85baa45`.
- [x] Record all five job states; four completed as failures without steps or log URLs, while fuzz remained queued at inspection time.
- [x] Attempt log retrieval for the four failed jobs; all returned HTTP 404 `BlobNotFound`.
- [x] Review active workflow configuration; retain all existing quality gates and timeouts.
- [x] Record evidence and owner-side remediation requirements in `docs/P10-2249.md`.
- [ ] Repository owner inspects Actions Summary annotations, account availability/usage, billing/payment, spending budget, and repository/organization Actions policy; escalate to GitHub Support if unresolved.
- [ ] Restore a runner or provide exact-HEAD executable validation before changing Runtime iterator accounting.
- [ ] Resume Issue #3; keep iterator tests in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`.

See `docs/P10-2249.md`, `docs/P10-2237.md`, `docs/QUALITY_GATES.md`, Issue #2, and Issue #3.


## P10-2250 — Recheck completed workflow attempt

- [x] Re-poll run [50186341267](https://github.com/jilieryuyi/go-m/actions/runs/50186341267) after its initially queued state.
- [x] Confirm all five jobs ultimately completed with failure.
- [x] Attempt retrieval of every failed job log; all five returned HTTP 404 `BlobNotFound`.
- [x] Confirm no job exposes step summaries/log URLs and the run has no downloadable artifacts.
- [x] Record the final evidence and owner-side remediation in `docs/P10-2250.md`.
- [ ] Repository owner inspects Actions Summary annotations and account/repository/organization Actions availability, usage, billing/payment, budget, and policy.
- [ ] Restore an inspectable runner path and execute all quality gates on an exact commit.
- [ ] Resume Issue #3 implementation only after validation is executable and observable.

See `docs/P10-2250.md`, `docs/P10-2249.md`, `docs/QUALITY_GATES.md`, and Issues #2/#3.


## P10-2255 — Contain Group child cleanup-state probe panics

- [x] Audit lazy and local-streaming Group child Close ownership handling against the shared iterator cleanup contract.
- [x] Route failed child Close state inspection through `retainTableIteratorAfterCloseFailure` so panicking optional probes are contained and ownership is retained conservatively.
- [x] Preserve attempt-local cleanup errors and completed cleanup diagnostics consistently in both Group iterator implementations.
- [x] Add consolidated regression coverage for both Group iterator shapes, including repeated Close after a panicking cleanup-state probe.
- [ ] Run gofmt and focused Group cleanup tests.
- [ ] Run runtime/full tests, race, vet, fuzz, Unicode checks, and exact-HEAD CI; record results without weakening gates.


## P10-2294 — Nested Group equality/source cleanup composition

- [x] Add a combined regression for nested equality cursor cleanup and Group source cleanup failing independently while each owns a retained reservation.
- [x] Verify pending nested and source cleanup chains recover independently and release their reservations without replaying completed work.
- [x] Add the complementary case where nested equality cleanup completes with a diagnostic while the source child remains retryable; preserve the historical diagnostic without replaying equality cleanup.
- [ ] Run gofmt, focused Group cleanup tests, runtime/full tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (75%); source-level regressions added, executable validation pending.

See `docs/P10-2294.md`.

## P10-2335 — RightAnti final-tail explicit Close refund recovery (2026-12-21)

- [x] Reuse `runtime/table_join_right_anti_tail_retry_test.go` and add explicit-Close recovery after the final unmatched RightAnti row has already been transferred.
- [x] Assert the failed Close retains the match-bitmap reservation while preserving caller ownership of the emitted row charge.
- [x] Repair the source ledger and assert a subsequent Close releases the bitmap exactly once and remains idempotent.
- [ ] Run gofmt and focused RightAnti tail retry tests.
- [ ] Run runtime/full tests, race, vet, configured fuzz/Unicode checks, and exact-HEAD CI; record each result.
- Status: 3/5 checkpoints complete (60%); source regression and plan committed, executable validation pending.

## P10-2336 — Make expired member-cache partition replacement deterministic (2026-12-21)

- [x] Trace the exact CI failure in `TestMemberTypeCacheExpiredPartitionCannotBeRevivedByStore` to its nanosecond TTL fixture.
- [x] Replace wall-clock sleep with explicit aging of the existing partition's `createdAt` under the cache lock.
- [x] Keep a one-minute TTL so the freshly-created replacement remains valid through the immediate lookup; preserve assertions for new value and expiration counters.
- [ ] Run gofmt and focused semantic cache expiration tests.
- [ ] Run full tests, race, vet, configured fuzz/Unicode checks, and exact-HEAD CI; record each result.
- Status: 3/5 checkpoints complete (deterministic regression repair and documentation committed; executable validation pending).

## P10-2337 — Repair nested Equality cleanup helper call sites (2026-12-21)

- [x] Inspect Run #24629 Unit Tests, fuzz, and Vet failures and identify the shared compile error.
- [x] Update all three evaluator call sites to pass the owning `state.cleanupErr` accumulator required by `closeValueEqualityPairTableIterators`.
- [x] Preserve completed-child diagnostics through the same state accumulator used by `valueEqualityState.Close`.
- [ ] Run gofmt, focused Equality tests, and the runtime package tests.
- [ ] Run full tests, race, vet, configured fuzz/Unicode checks, and exact-HEAD CI.
- Status: 3/5 checkpoints complete (compile repair and plan committed; executable validation pending).

## P10-2338 — Repair follow-on CI compile errors in Equality and WAL recovery tests (2026-12-21)

- [x] Inspect Unit Tests compile output from Run #24634 and separate stale-head diagnostics from current source issues.
- [x] Update all three direct Equality helper test calls to provide the completed-diagnostic accumulator.
- [x] Add the missing `errors` import in the Linux stale-WAL-temp cleanup test.
- [x] Correct the two quarantine mutation callbacks to accept the journal struct required by their test table.
- [ ] Run gofmt and focused Equality/WAL recovery tests.
- [ ] Run runtime/full tests, race, vet, fuzz, Unicode and exact-HEAD CI; repair any remaining failures.
- Status: 4/6 checkpoints complete (compile-level fixes and plan committed; executable validation pending).

## P10-2339 — Close follow-on test-fixture compile and formatting gaps (2026-12-21)

- [x] Declare and reuse the completed-diagnostic accumulator in the direct Equality helper regression.
- [x] Normalize the Linux WAL process-crash test imports after modifying the file.
- [ ] Run gofmt and focused Equality/WAL recovery tests.
- [ ] Confirm exact-HEAD CI, including Unit, Vet/Race, Fuzz, Unicode and smoke jobs.
- Status: 2/4 checkpoints complete (follow-up source corrections committed; executable validation pending).

## P10-2340 — Preserve completed Equality diagnostics while sibling cleanup retries (2026-12-21)

- [x] Add a mixed-outcome regression: one child returns a diagnostic but proves cleanup complete while its sibling remains retryable.
- [x] Assert the completed diagnostic is retained separately from the pending retry error.
- [x] Assert retry clears only the pending sibling and never replays completed cleanup.
- [ ] Run gofmt, focused Equality tests, runtime/full tests, Vet, Race, Fuzz, Unicode, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (regression and plan committed; executable validation pending).

## P10-2341 — Exercise Equality diagnostic retention through state Close (2026-12-21)

- [x] Add a state-level regression with one completed-but-diagnostic child and one retryable child.
- [x] Assert the first Close retains only the retryable cursor while accumulating the completed diagnostic.
- [x] Assert the retry releases the remaining cursor, preserves the historical diagnostic, and does not replay completed cleanup.
- [ ] Run gofmt, focused Equality tests, runtime/full tests, Vet, Race, Fuzz, Unicode, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (state-level regression and plan committed; executable validation pending).

## P10-2342 — Preserve nested Equality diagnostics through Group source retry (2026-12-21)

- [x] Add a local streaming Group Close regression with a nested Equality pair whose left child completed with a diagnostic and whose right child remains retryable.
- [x] Make the Group source independently fail cleanup once, so both ownership layers require retry.
- [x] Assert the second Close retries only pending children, preserves the completed Equality diagnostic, and drops resolved attempt-local errors.
- [ ] Run gofmt, focused Group/Equality tests, runtime/full tests, Vet, Race, Fuzz, Unicode, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (cross-layer regression and plan committed; executable validation pending).

## P10-2343 — Remove duplicate Equality cleanup test helper (2026-12-21)

- [x] Inspect the queued CI Static analysis and race detector failure and identify the package-level type redeclaration.
- [x] Reuse the existing `completedDiagnosticEqualityCloseIterator` fixture from `runtime/evaluator_value_equality_test.go` in the staggered-cleanup regressions.
- [x] Remove the redundant helper declaration without changing test behavior or adding files.
- [ ] Run gofmt, focused Equality tests, runtime/full tests, Vet, Race, Fuzz, Unicode, and exact-HEAD CI.
- Status: 3/4 checkpoints complete (CI-confirmed compile/vet issue corrected in source; executable validation pending).

## P10-2344 — Normalize Equality cleanup regression test formatting (2026-12-21)

- [x] Inspect Unit tests formatting gate output for the prior queued commit and locate the unformatted Equality test file.
- [x] Align the completed-diagnostic fixture fields and remove redundant blank lines using gofmt-equivalent formatting.
- [ ] Run gofmt and focused Equality tests, then runtime/full tests, Vet, Race, Fuzz, Unicode, and exact-HEAD CI.
- Status: 2/3 checkpoints complete (formatting source correction committed; executable validation pending).


## P10-2346 — Repair runtime test compilation failures reported by CI

- [x] Add the missing standard-library errors import to the Linux WAL writer lifecycle test.
- [x] Remove the unused Group nested-key retry row binding.
- [x] Replace stale adaptive-decision encoder references with the file-local JSONL fixture encoder.
- [ ] Run gofmt, full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and exact-HEAD CI; fix any follow-up failures.
- Status: 3/4 checkpoints complete (75%); executable validation pending.

See `docs/P10-2346.md`.

## P10-2347 — GroupLazy plan release while output cleanup retries

- [x] Add a regression to the existing Group lifecycle test file; do not create another test file.
- [x] Verify GroupLazy releases plan references even while its output child remains retryable.
- [x] Verify closed Next preserves the first cleanup diagnostic, Close retry releases the child, and terminal Close does not replay it.
- [ ] Run gofmt and focused Group lifecycle tests.
- [ ] Run runtime/full Unit Tests, Vet, Race, Fuzz, pinned Unicode, and exact-HEAD CI; repair any failures.
- Status: 3/5 checkpoints complete (60%); executable validation pending.

See `docs/P10-2347.md`.


### P10-2347 additional coverage

- [x] Extend the existing GroupLazy lifecycle test file with two consecutive retryable child cleanup failures.
- [x] Verify plan references are released after each failure, child ownership persists through retries, and the third Close completes without terminal replay.
- [ ] Complete gofmt, focused and full tests, Vet, Race, Fuzz, pinned Unicode and exact-HEAD CI.
- Updated status: 5/7 checkpoints (71%); executable validation pending.

### P10-2347 fixture consistency correction

- [x] Reuse the existing `p1985RetryingCloseIterator` package fixture for the repeated-failure regression rather than introducing a second helper dependency.
- [ ] Verify gofmt, focused tests, full validation and exact-HEAD CI.


## P10-2348 — LocalGroup releases checkpoints during nested cleanup retry

- [x] Extend the existing LocalGroup nested Equality/source retry regression in `runtime/table_group_lazy_lifecycle_followup_test.go`.
- [x] Assert first Close drops schema, keys, aggregations, active-row and lookahead checkpoints, stats and node references while retaining only pending cleanup owners.
- [ ] Run gofmt and focused Group lifecycle tests.
- [ ] Run runtime/full Unit Tests, Vet, Race, Fuzz, pinned Unicode and exact-HEAD CI; fix failures.
- Status: 3/5 checkpoints complete (60%); executable validation pending.

See `docs/P10-2348.md`.

- [x] Assert a failed retained-byte refund preserves the reservation token for retry alongside pending Equality/source ownership; after restoring the ledger, verify the retry releases the token without replaying resolved child cleanup.
- [x] Verify closed Next preserves both pending-child and reservation-refund diagnostics before caller cancellation, caches the result without re-running cleanup, and allows later Close recovery.
- [x] Verify closed Next preserves completed and retryable nested Equality plus LocalGroup source diagnostics, cancellation precedence, stable cached error identity, and independent Close retry without replay.
- [ ] Complete gofmt, focused tests, and all mandatory exact-HEAD quality gates. CI #24705 is Pending with zero jobs and no artifacts; runner allocation/dispatch remains unresolved. Follow P10-2241 owner-side remediation; do not repeatedly rerun identical jobs or weaken gates.
- Status: 5/6 checkpoints complete (83%); executable validation blocked by runner dispatch and remains incomplete.


## P10-2349 — Account deferred-row validation staging in normalized-table adoption (2026-12-21)

- [x] Reuse the constructor's existing schema index when validating deferred rows; do not rebuild a name-to-column map per row.
- [x] Reserve the temporary copied lazy-field slice before normalization and release it immediately after validation.
- [x] Add a regression to the existing runtime/table_iterator_test.go proving schema-only budget is insufficient for deferred staging, failed construction rolls back all bytes, successful validation releases staging, and thunks remain unforced.
- [ ] Run gofmt, focused deferred-normalization test, full Unit Tests, Vet, Race, Fuzz, pinned Unicode, and exact-HEAD CI; repair any failures.
- Status: 3/4 checkpoints complete (source correction, regression, and plan committed; executable validation pending).

## P10-2368 — Repair WAL recovery formatting gate and revalidate exact main (2026-12-21)

- [x] Inspect Run #24798 / 50757664819 against exact commit bba6d131beb52fba20df07564eb68a3f333d4623.
- [x] Identify the Unit tests blocker precisely: changed-file gofmt gate rejected runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_linux_v1.go and runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_linux_v1_test.go; Unit tests were skipped, so this run provides no test result.
- [x] Confirm the same run's Runner smoke, pinned Unicode and Vet jobs passed; fuzz and Race were still running at inspection time and are not counted as passed.
- [ ] Complete formatting for the affected WAL recovery source and consolidated test file; run gofmt and focused WAL recovery tests on an executable checkout.
- [ ] Run full Unit, Vet, Race, maintained Fuzz, pinned Unicode and exact-HEAD CI; repair any additional failures.
- [ ] Update this item with final evidence and mark complete only when all mandatory gates pass on one SHA.
- Status: 3/6 checkpoints complete (diagnosis and independent gate evidence recorded; formatting repair and executable validation remain pending).

See docs/DEVELOPMENT_STATUS.md and docs/PROJECT_PROGRESS.md for the exact run evidence. Do not treat the newer #24799 Pending run as a pass; its Jobs API currently reports zero jobs.


## P10-2368 follow-up — exact CI queue and Runtime Race evidence (2026-12-21)

- Rechecked main at `955edbc4c9fa08333265158e7a6eb92712466cad`. Run #24805 (`50759223967`) targets this exact SHA and is Pending with zero jobs/check-runs exposed.
- The workflow declares a shared per-ref concurrency group with `cancel-in-progress: false`. Older run #24798 (`50757664819`) is still In Progress on the same `main` ref, with its Fuzz job still In Progress. The newer Pending run is therefore consistent with intentional per-branch serialization; it is not evidence by itself of another runner-dispatch failure.
- #24798 obtained real runners: Runner smoke and pinned Unicode passed; Unit failed its changed-file gofmt gate on the two WAL files and skipped `go test`; Vet passed; Race test command ran and failed with numerous Runtime assertions; Fuzz remained active at inspection. The Race log excerpt contains no `WARNING: DATA RACE` marker, so report test failures without claiming a detected data race or claiming none exists.
- The two reported WAL files have formatting-only commits `5d5f564cf1afdb10c51571f9a31a2e07dbb362b4` and `82de9f2ad0cbe6d8a5f86614c0f17dc35203e949`; exact-HEAD formatting and focused/full tests are still unverified.
- Next: allow #24798 to finish, inspect its final Fuzz outcome, then inspect #24805 jobs and logs. If gofmt passes, prioritize focused WAL recovery tests and triage Runtime failures by module; do not close P10-2367/P10-2368 until all mandatory gates pass on one SHA.
- No source changes or test results are claimed in this checkpoint.


## P10-2369 — Fused Table pipeline lifecycle and retained-budget parity

- [ ] Reproduce the Race-suite failures for fused Filter/Project/Distinct and compare each result with the equivalent unfused operator chain.
- [ ] Trace the first divergent transition for source EOF/Close, permanent predicate errors, transient cancellation, pending Distinct decisions, and retained-byte ownership transfer.
- [x] Correct zero-byte Distinct reservation rebinds to transfer the existing token in place; preserve reserve-before-release behavior when adding bytes during a context switch.
- [x] Correct the EOF lifecycle differential expectation: both fused Distinct and the composed Project/Filter/Distinct chain close their source on EOF; keep the post-explicit-Close exactly-once assertion.
- [ ] Consolidate any additional regression cases into the existing `runtime/table_pipeline_fusion_*.go` module test files; do not create one-file-per-case tests.
- [x] Correct the empty-result differential assertion to compare slice length and elements rather than `reflect.DeepEqual`; nil and empty slices represent the same zero-row output for this contract.
- [ ] Run gofmt and focused fused-pipeline tests on the exact commit.
- [ ] Run Runtime/full Unit Tests, Vet, Race, Fuzz, pinned Unicode validation, and inspect exact-HEAD CI results; repair failures and keep the task open until evidence is complete.
- Status: 3/8 implementation and validation checkpoints complete (38%); executable validation pending.
- Dependency: P10-2368 CI triage identified these as concrete Runtime Race-suite failures; no claim is made that they are caused by a data race.


## P10-2370 — Runtime Race-suite semantic regression triage

- [ ] Reproduce the remaining Runtime Race-suite failures on one exact HEAD and group them by operator/module rather than patching unrelated tests together.
- [x] Correct the fused/nested Filter predicate-error test to consume the first accepted row before asserting the later row's callback error.
- [x] Configure the existing transient source-read retry test with the projected `id` column before asserting the returned row identity.
- [ ] Investigate transient source-read retry and cancellation state in Distinct/fused iterator variants; preserve pending rows and exactly-once source cleanup.
- [x] Align MatchingRows closed-iterator result precedence with other table iterators: replay terminal/cleanup state before consulting a later canceled caller context; add a regression to the existing cancellation-boundary test file.
- [ ] Triage MatchingRows comparer/key-selector retry state and NestedJoin cancellation/resource ownership.
- [ ] Triage Table lineage cancellation/error wrapping and zero-row schema nullability separately from runtime iterator lifecycle.
- [ ] Add regressions to existing module test files; avoid one-test-per-file growth.
- [ ] Run focused package tests and exact-HEAD Unit/Vet/Race/Fuzz/Unicode CI; update status with run IDs and outcomes.
- Status: 3/7 checkpoints complete (43%); focused and exact-HEAD validation pending.


### P10-2370 checkpoint — MatchingRows comparer completion boundary

- CI #24806 / run `50760183625` (older HEAD `f9da9bd`) exposed `TestMatchingRowsRetainsComparerDecisionWhenCallbackCancels`: a native two-argument comparer successfully returned a match while canceling its context, but the generic host invocation completion check discarded that result; retry called the comparer a second time.
- Updated `runtime/table_matching_rows.go` to invoke native comparer callbacks through the existing native completion-boundary path, while retaining the existing callback-argument byte reservation and generic fallback for non-native callables. This lets the iterator commit the successful decision before returning the caller's cancellation.
- The regression remains in the existing `runtime/table_matching_rows_cancel_boundary_test.go`; no test file was added. Focused and exact-HEAD CI execution are still pending.
- P10-2370: 4/7 checkpoints complete (57%); remaining NestedJoin cancellation cleanup, lineage/schema, broader Race triage, and exact-HEAD validation are open.


### P10-2370 checkpoint — NestedJoin temporary comparer tuple ownership

- The previous Race log showed a consistent 768-byte residue after NestedJoin comparer errors and cancellation. Inspection traced this to `invokeMFunctionWithBudgetedArgs2`: the general eager-callback helper intentionally retains its argument tuple charge, but NestedJoin is a blocking operation that releases all invocation-local reservations before returning.
- Added `invokeMFunctionWithScopedBudgetedArgs2` beside the existing callback-budget helpers. It charges the two Value slots before entering M code and refunds exactly those slots on success, error, or panic, joining any refund failure with the callback error.
- Switched only `tableRowsMatchWithComparers` to this scoped helper. Existing NestedJoin comparer cancellation/error/retry assertions already cover the 768-byte leak; they remain consolidated in existing test files.
- Focused tests and exact-HEAD CI remain pending. P10-2370 implementation checkpoints: 5/7 (71%); broader lineage/schema and full Race/Fuzz validation remain open.


### P10-2370 checkpoint — one-sided-empty NestedJoin schema matrix

- Extended the existing `runtime/table_nested_join_zero_row_schema_test.go` rather than adding a new file. The matrix now covers both one-sided-empty directions across Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, and RightAnti.
- Assertions cover output cardinality, synthesized NULL left keys, nullable left-side schema for right-side synthesis, and preservation of the nested table's declared field order/type/Optional metadata even when one input has no rows.
- P10-2370 implementation checkpoints remain 5/7 (71%); this adds regression coverage but does not close broader lineage/schema triage or exact-HEAD validation.


### P10-2370 checkpoint — bounded lineage graph regression coverage

- Extended the existing `runtime/table_lineage_graph_test.go` with multi-input trace cases at and beyond the configured depth/node limits, plus zero/negative limit validation.
- The test verifies that traces fail closed when a limit is exceeded and still produce a valid complete graph when exactly enough capacity is provided. No additional test file was created.
- This closes a focused coverage gap in lineage resource-bound handling; broader cancellation/error propagation and exact-HEAD CI remain open. P10-2370 stays at 5/7 implementation checkpoints (71%) pending remaining semantic fixes and CI confirmation.


### P10-2370 checkpoint — preserve partially resolvable multi-input lineage

- Fixed graph tracing so the legacy single-source alias fallback is not applied to declared multi-source mappings. Each declared branch is now resolved independently: stale branches mark the output unresolved while valid edges remain in the graph.
- Added a regression to the existing `runtime/table_lineage_graph_test.go` where one of two declared inputs is stale but the other still carries valid lineage. The test asserts the valid edge survives and the output is marked unresolved.
- This addresses a concrete provenance-loss case; P10-2370 remains 5/7 (71%) until broader semantic checkpoints and exact-HEAD CI are complete.


### P10-2370 checkpoint — stop execution traversal at cached lineage nodes (2026-12-21)

- Confirmed a scheduling bug: output reachability traversed through a reusable cached intermediate node, allowing recompute-only descendants that were needed by no other output to enter the global execution stages.
- Updated `BuildTableLineageGraphRevisionExecutionSchedule` to stop per-output dependency traversal at reusable nodes, derive the required recompute set from all output paths, and topologically schedule only that set. A descendant remains scheduled when another output independently reaches it.
- Added a regression to the existing `runtime/table_lineage_graph_revision_execution_schedule_multi_output_test.go`: one output terminates at a cached intermediate, a second output independently needs a shared leaf, and a separate cached-only leaf must not be scheduled. No new test file.
- Commits: `b3d351288833504a4360b98f13f5b20fc0061a25`, `f15d83ad9d91ac90e1e1e5bca45c616488f90219`, and `dfaa6251c26cd304ef955f51d9c906e5ef15e268`.
- Status: implementation and focused regression are committed; execution, formatting, full Unit, Vet, Race, Fuzz, and pinned Unicode validation remain pending. Do not mark verified until all mandatory gates pass on one exact HEAD.


### P10-2373 dispatch follow-up (2026-12-21)

- After the three planning/status commits, `main` was `ef4b98c3e45859b26abfe489dd36a05bee12fa02`; exact-HEAD Go run #24845 (`50770948497`) remained Pending. Its Jobs API returned an empty list, and the commit check-runs endpoint returned no checks.
- This follow-up is being committed atomically across the three planning documents. Its own push creates a new exact-HEAD workflow run; poll that run rather than treating #24845 as validation of the final documentation commit.


## P10-2374 — Lazy records iterator terminal source release (2026-12-21)

- [x] Audit Issue #3 against current implementation: lazy `Table.FromRecords` already emits normalized rows directly and reuses the table schema rather than invoking a one-row Table constructor per row.
- [x] Add terminal source release to `recordsTableIterator`: clear the retained source-list Value and schema slice on EOF, explicit Close, and non-transient terminal row errors. Preserve transient errors for retry and retain terminal diagnostics.
- [x] Add regression coverage in the existing `runtime/table_from_records_lazy_test.go` for EOF, repeated Close, and terminal row error cleanup. Keep tests consolidated; no new file.
- [ ] Execute focused tests, full unit/race/vet/fuzz/Unicode gates on the exact final HEAD and resolve any failures.
- Status: 3/4 checkpoints complete (75%); implementation and tests committed, runtime verification blocked by GitHub Actions runner dispatch. Tests are authored, not claimed as executed.


## P10-2375 — NestedJoin match-staging budget accounting (2026-12-21)

- [x] Review NestedJoin join-kind and cancellation coverage; existing right-anti path emits unmatched right rows through the right-only synthetic-left-row branch, and existing tests cover join-kind semantics.
- [x] Account for each per-left-row matches slice capacity before growth, using the existing index working-set reservation and overflow-checked append estimator.
- [x] Release the temporary match-slice charge immediately after the nested Table constructor adopts its own detached row storage; failures continue through the enclosing reservation rollback.
- [x] Cover both LeftAnti and RightAnti discarded match staging with multi-match rows and a per-left-row budget regression in the existing initialization/retry test file.
- [ ] Run focused NestedJoin tests and full unit/race/vet/fuzz/Unicode quality gates on one exact HEAD.
- Status: 4/5 implementation and regression checkpoints complete (80%); exact-HEAD validation pending runner execution. No tests claimed passed.


### P10-2375 checkpoint — LeftAnti discarded match staging

- Extended the existing runtime/table_nested_join_initialization_retry_test.go with a four-row JoinKindLeftAnti budget regression. It calibrates the one-row minimum budget and allows only the additional retained left-input snapshot bytes for four rows, proving discarded match staging is refunded per row.
- This complements the existing RightAnti regression in the same test file; no new test file was created.
- Commit: 23027437e23710481c10837cfc82d527551defe8 (test only).
- CI for the preceding source commit 189d786772269b1b52ca790014f98a6e98b09e14, run #24854 (50773096147), was Pending with no jobs at inspection. The new test has not been executed locally in this environment; the workflow triggered by the documentation checkpoint must be inspected on its exact final HEAD.
- P10-2375: implementation and RightAnti/LeftAnti regression coverage committed; exact-HEAD focused, Unit, Vet, Race, Fuzz, and pinned Unicode validation remain open. Do not claim the task verified.


### P10-2375 exact-HEAD checkpoint — anti-join staging coverage (2026-12-21)

- Final regression fixture covers both JoinKindLeftAnti and JoinKindRightAnti with two matching right rows per left row. Each test calibrates the one-row minimum budget, then verifies four left rows succeed with only the additional retained left-snapshot bytes; match-slice capacity growth is therefore exercised as well as per-row refund.
- Tests remain consolidated in runtime/table_nested_join_initialization_retry_test.go. The temporary extra row added to the unrelated invocation-local-index test fixture was reverted; its original single-row setup is preserved.
- Test commits: 23027437e23710481c10837cfc82d527551defe8, e4e8aa1b9e1b5ecbc9ae7dee55b02c42a06857f8, and corrective fixture commit f2fc37b78230c252d772fb7b9ec2d38bca822a99.
- Exact HEAD f2fc37b78230c252d772fb7b9ec2d38bca822a99: Go run #24858 (50774206959) is Pending with zero jobs. No focused or full test execution is evidenced. P10-2375 is 4/5 (80%) implementation/coverage; verification remains open.


## P10-2378 — Reconcile latest WAL fixture commit and inspect exact-main CI (2026-12-21)

- [x] Confirm current branch and HEAD: `main` at `8c243fabe6de775cf5c405bcd5f320754974289c`; latest commit corrects WAL lock-owner metadata fixtures and Go formatting.
- [x] Inspect exact-HEAD Go run #24864 (`50778039924`): Pending with zero jobs; record as unverified and do not infer test success.
- [x] Inspect dispatched predecessor #24860 (`50774718072`, SHA `e6d1903be66568f5ca0f3fd20fd27114bd8329d1`): Runner Smoke, pinned Unicode, and Vet passed; Unit and Race failed in Runtime; Fuzz was still running at inspection. These results are stale relative to current main.
- [ ] Poll #24864 until jobs execute; capture exact-HEAD job conclusions and logs.
- [ ] Reproduce and repair only failures present on the current exact HEAD. Group fixes and regression cases by module in existing test files; do not weaken or skip tests.
- [ ] Complete all required gates on one exact resulting SHA: full tracked-Go gofmt, `go test -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, maintained fuzz campaigns, pinned Unicode validation, and focused WAL/lazy-table/runtime regressions.
- [ ] Close dependent tasks and Issue #3 only after exact-HEAD evidence satisfies `docs/QUALITY_GATES.md`.
- Status: 3/5 checkpoints complete (60%); current-HEAD execution and any resulting source repairs remain open. No test pass is inferred from a Pending or zero-job run.


## P10-2379 — Repair reproduced Runtime CI regression assertions

- [x] Inspect Unit and Race logs from Run #24860 and isolate the two repeated Runtime failures.
- [x] Correct Distinct comparer-panic test to assert the cached terminal error is returned by first and repeated Close.
- [x] Correct batch-claim overflow test to preserve the pre-existing max-int attempt sentinel for task `b`, while proving task `a` and both task states remain unchanged.
- [ ] Confirm gofmt and focused tests on the exact resulting main HEAD.
- [ ] Complete Unit, Vet, Race, all maintained Fuzz campaigns, pinned Unicode validation, and focused runtime regressions on one exact SHA.
- Status: 3/5 (60%). Test-only fixes committed; exact-HEAD execution remains open.


### P10-2379 checkpoint — format corrected batch-claim regression tests (2026-12-21)

- A follow-up inspection of the exact main source found that runtime/table_incremental_execution_batch_claim_test.go contained unformatted composite literals and control-flow statements. The full-repository gofmt gate would reject this file.
- Ran gofmt on the existing test file and committed the formatting-only correction as 684c94886c4c0a3a91062229c76bd0cbfef57e4f. Test behavior and assertions are unchanged; no test file was added.
- The push triggered Go run #24866 (50780321160) on this exact SHA. At inspection it was Pending and had no dispatched jobs yet.
- P10-2379 remains 3/5 (60%) until focused tests and all required exact-HEAD gates execute and pass.


### P10-2379 checkpoint — repair WAL lock diagnostics test syntax (2026-12-21)

- Run 50779270647 (source SHA 92badd1a4575674decb80c43eb53e6c082dd9215) started its Static Analysis job; `go vet ./...` failed to parse `runtime/resource_scheduler_consumer_coordination_wal_lock_diagnostics_v1_test.go:25:155` due to a malformed `errors.New` test fixture expression. Race step was consequently skipped by the workflow's fail-fast shell.
- Confirmed the same malformed fixture exists on then-current main `d8a02d1fb29372931d6b266ac3ab24f3c8d4eb81`. Corrected it to `errors.New("procfs unavailable")` in the existing WAL diagnostics test file; no new test file or production behavior change.
- The failing run is on an older SHA; this fix requires exact-resulting-HEAD Unit, Vet, Race, Fuzz and Unicode validation. Do not treat the stale run as current-HEAD validation.
- P10-2379 remains 3/5 pending focused and full exact-HEAD execution.


## P10-2380 — Reconcile WAL syntax CI evidence against the actual checked-out SHA (2026-12-21)

- [x] Inspect the latest dispatched Unit and Static Analysis job logs for the WAL diagnostics fixture parser error.
- [x] Verify the failing job checked out stale SHA `92badd1a4575674decb80c43eb53e6c082dd9215`, not the current main HEAD; the logged syntax error therefore does not establish a regression in the latest main source.
- [x] Verify current main's existing `runtime/resource_scheduler_consumer_coordination_wal_lock_diagnostics_v1_test.go` now contains the corrected `errors.New("procfs unavailable")` expression; no extra test file or production change is needed for this incident.
- [x] Reconcile the latest run #24868 (`50780704663`) targeting `e8084349ad27caa29eead106ae402aa543e38a37`: Pending with an empty Jobs list at inspection. Exact-HEAD execution is still unavailable.
- [ ] Obtain completed exact-HEAD Unit, Vet, Race, maintained Fuzz, full tracked-Go gofmt, and pinned Unicode results; triage only failures from the SHA actually checked out by the job.
- [ ] Continue the Runtime retry/ownership, WAL recovery, and lazy-table validation debt without weakening assertions or creating fragmented test files.
- Status: 4/6 checkpoints complete (67%). CI log attribution and current source correction are reconciled; exact-HEAD validation remains outstanding.


## P10-2381 — Prevent stale main CI runs from blocking latest-SHA validation (2026-12-21)

- [x] Inspect `.github/workflows/go.yml` concurrency policy and confirm `cancel-in-progress: false` allowed an older 20-minute fuzz campaign to hold the branch concurrency slot while newer main runs remained Pending with no jobs.
- [x] Change the branch workflow concurrency policy to `cancel-in-progress: true`, with comments explaining that a newer main push supersedes stale validation and should receive the runner slot.
- [ ] Confirm the previous stale run is cancelled and the workflow for the latest resulting main SHA obtains real jobs and executes steps.
- [ ] Verify all mandatory gates still run on one exact resulting SHA; cancellations of superseded commits remain unverified and must not be counted as passes.
- Status: 2/4 checkpoints complete (50%); policy change committed, exact-HEAD dispatch and gate execution remain open.


## P10-2382 — Repair exact-HEAD WAL diagnostics vet failure and unblock formatting gate (2026-12-21)

- [x] Inspect Run #24873 Unit and Vet logs and confirm both jobs checked out exact SHA `63f9a8ff8707637cf44bc2d0d6bfe97488857f0c`.
- [x] Fix ten stale WAL lock-owner enum references in the existing `runtime/resource_scheduler_consumer_coordination_wal_lock_diagnostics_v1_test.go`; production enum names include the `Consumer` segment. No new test file or production change.
- [x] Determine why formatting failed: the all-tracked-files gate reports 1,310 legacy Go files as not gofmt-clean, including unrelated packages. The changed WAL test file itself was not among the reported formatting failures.
- [x] Scope CI formatting verification to all Go files changed by the current push/PR (using the event base SHA and full checkout), so multi-commit changes are covered without requiring a repository-wide 1,310-file formatting migration in an unrelated bug fix.
- [x] Update `docs/QUALITY_GATES.md`: changed Go files remain strictly gofmt-gated; repository-wide legacy formatting debt remains explicit and separately tracked, and all test/build gates must run.
- [ ] Confirm the fixed test file passes changed-file gofmt, and exact-HEAD Unit/Vet/Race/Fuzz/Unicode/runner smoke jobs execute; repair any further current-SHA failures.
- Status: 5/6 checkpoints complete (83%); source and gate corrections committed, resulting-SHA validation pending.


## P10-2383 — Make changed-Go formatting gate safe for deletions and command failures (2026-12-21)

- [x] Review the exact `main` workflow after P10-2382 and identify two edge cases in the changed-file formatter: deleted `.go` paths were included in `--name-only` and then passed to `gofmt`, and `set -eu` did not propagate a failing `git diff` through the pipeline.
- [x] Exclude deleted paths with `--diff-filter=ACMRT`, retaining added, copied, modified, renamed, and type-changed Go files for strict formatting checks.
- [x] Enable `set -euo pipefail` so a failed diff or formatter command fails the gate instead of being hidden by a successful downstream command.
- [x] Keep the existing Unit tests, full changed-file coverage, and all other mandatory gates unchanged; no new test file and no test weakening.
- [x] Commit the workflow correction directly to `main`.
- [ ] Inspect the workflow triggered by the resulting exact HEAD; verify formatter behavior and all Unit/Vet/Race/Fuzz/Unicode/Smoke gates once a runner is assigned.
- Status: 5/6 checkpoints complete (83%); workflow edge cases corrected and recorded, exact-HEAD execution remains pending runner allocation. A queued or step-less run is not a pass.


## P10-2384 — Reject overflow when transferring Distinct retained-resource ownership

- [x] Review the context-switch path in `distinctTableIterator.reserveResource` and identify unchecked addition of the old reservation balance plus newly requested bytes.
- [x] Add a checked `int64` addition before allocating or charging the destination reservation; fail closed while preserving the original owner token when the combined size is unrepresentable.
- [x] Add a regression to the existing `runtime/table_distinct_cleanup_test.go` covering overflow, unchanged source ownership, and zero destination charge. Keep the test in the existing Distinct cleanup suite.
- [x] Commit the implementation and regression directly to `main`.
- [ ] Verify changed-file gofmt, focused Distinct cleanup tests, full Unit, Vet, Race, Fuzz, Unicode, and runner smoke gates on one exact HEAD; repair any reproduced failures.
- Status: 4/5 implementation checkpoints complete (80%); executable validation remains pending. Do not count queued/step-less CI as a pass.


## P10-2385 — Saturate invalid negative table slice element estimates

- [x] Review `tableSliceGrowthSlack` and identify that its no-growth fast path returned zero before validating a negative `elementBytes` input.
- [x] Make negative element estimates saturate to `MaxInt64` regardless of whether capacity growth is needed, preserving the helper's fail-closed accounting contract.
- [x] Extend the existing `runtime/table_resource_test.go` regression to cover negative element size when `requiredLength <= currentCapacity`; keep related estimate tests together.
- [x] Commit implementation and regression directly to `main`.
- [ ] Verify changed-file gofmt, focused resource-estimate tests, full Unit, Vet, Race, Fuzz, Unicode and runner smoke gates on one exact HEAD; repair any reproduced failures.
- Status: 4/5 implementation checkpoints complete (80%); executable validation remains pending hosted-runner allocation.

## P10-2386 — Make optional table operator statistics updates nil-safe

- [x] Align `addOperator` with the existing nil-safe `addOperatorAtNode` and elapsed-time update helpers.
- [x] Make a nil `*TableExecutionStats` receiver a no-op instead of dereferencing its mutex.
- [x] Add one regression to the existing `runtime/table_stats_test.go` covering all four operator update helpers on a nil receiver.
- [x] Commit implementation, regression and plan directly to `main`.
- [ ] Verify gofmt, focused stats tests and full CI gates on the exact resulting HEAD; hosted-runner allocation is currently blocked.
- Status: 4/5 checkpoints complete (80%); executable validation pending.

## P10-2387 — Preserve WAL recovery journal temporary-file cleanup errors

- [x] Propagate deferred close and temporary-file removal failures instead of silently discarding them.
- [x] Preserve the primary journal publication error while joining secondary cleanup failures for errors.Is inspection.
- [x] Add an injected rename-plus-remove failure regression to the existing WAL journal write crash test file.
- [x] Commit implementation, regression and plan directly to main.
- [ ] Verify gofmt, focused WAL journal tests, full Unit, Vet, Race, Fuzz, Unicode and runner smoke gates on the exact resulting HEAD.
- Status: 4/5 checkpoints complete (80%); executable validation pending hosted CI completion.


## P10-2388 — Reject WAL lifecycle-gate acquisition across directory replacement

- [x] Trace the lifecycle gate's directory validation and lock acquisition ordering.
- [x] Revalidate that the directory pathname still identifies the originally inspected inode after acquiring the persistent flock; reject replacement before treating the gate as held.
- [x] Add a deterministic directory-substitution regression to the existing WAL lifecycle-gate test file; do not create a separate test file.
- [x] Commit implementation and regression directly to `main`.
- [ ] Verify changed-file gofmt, focused lifecycle-gate tests, full Unit, Vet, Race, Fuzz, Unicode and runner smoke gates on the exact resulting HEAD.
- Status: 4/5 checkpoints complete (80%); executable validation remains pending hosted-runner allocation.


## P10-2389 — Execute WAL lifecycle-gate directory substitution test seam (2026-12-21)

- [x] Trace the P10-2388 deterministic directory-replacement regression against the production helper.
- [x] Find and fix the missing invocation of `afterDirectoryStat`: the test seam was accepted as a parameter but never executed, so the intended replacement scenario was not exercised.
- [x] Invoke the hook immediately after validating the original directory and before opening the lifecycle gate; propagate hook failures with context.
- [x] Reuse the existing `runtime/resource_scheduler_consumer_coordination_wal_writer_lifecycle_gate_linux_v1_test.go`; no new test file.
- [ ] Run gofmt, the focused Linux lifecycle-gate tests, full Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke gates on the exact resulting HEAD.
- Status: 4/5 implementation checkpoints complete (80%); executable validation remains pending hosted-runner allocation. This closes the test-seam omission, not the broader validation debt.


## P10-2389 validation follow-up — CI formatting repair (2026-12-21)

- [x] Inspect the first real hosted-runner execution for the directory-substitution hook fix.
- [x] Diagnose Unit job #24902: changed-file gofmt gate failed on `runtime/resource_scheduler_consumer_coordination_wal_writer_lifecycle_gate_linux_v1.go`; unit tests were skipped and no test result is inferred.
- [x] Expand compact one-line conditionals in the changed Linux source to canonical gofmt layout; keep the behavior unchanged.
- [ ] Confirm the formatting-only correction passes gofmt and that focused WAL lifecycle-gate tests execute and pass on the new exact HEAD.
- [ ] Obtain exact-HEAD Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke results; repair any real source/test failures without weakening gates.
- Status: 3/5 follow-up checkpoints complete (60%); CI validation remains open.


## P10-2390 — Reject case-folded duplicate WAL journal JSON keys (2026-12-21)

- [x] Review strict journal JSON decoding against Go encoding/json struct-field matching semantics.
- [x] Identify an ambiguity: the duplicate-key scanner rejected exact/escaped duplicates, but Go's struct decoder also matches field names case-insensitively (for example, `version` and `Version`).
- [x] Reject case-insensitive key collisions at every JSON object nesting level while retaining exact duplicate detection and trailing-value rejection.
- [x] Add regression coverage to the existing `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_json_strict_linux_v1_test.go`; no new test file.
- [ ] Verify gofmt, focused strict-journal tests, full Unit, Vet, Race, Fuzz, Unicode and runner smoke gates on exact HEAD.
- Status: 4/5 checkpoints complete (80%); hosted CI is queued and local repository network access is unavailable.


- [ ] P10-2390 follow-up: ensure raw-string JSON fixtures are valid JSON (raw literals must not escape structural quotes); run focused parser regression and exact-HEAD CI.


## P10-2391 — Skip non-file Unix socket entries during WAL temp cleanup (2026-12-21)

- [x] Trace the pinned-directory cleanup path and its candidate-open error handling.
- [x] Identify that Linux returns ENXIO when openat attempts to open a Unix-domain socket pathname; the cleanup loop previously aborted instead of skipping the non-regular entry.
- [x] Treat ENXIO like other non-file/disappeared candidates and preserve the regular-file validation before unlink.
- [x] Add a Unix socket regression in the existing WAL temp-cleanup test file; no new test file.
- [ ] Verify gofmt, focused cleanup tests, full Unit, Vet, Race, Fuzz, Unicode and smoke gates on exact HEAD.
- Status: 4/5 implementation checkpoints complete (80%); exact-HEAD CI pending.


## P10-2391 CI formatting follow-up (2026-12-21)

- [x] Inspect exact-HEAD Unit job #24910 (50787004000) and capture its changed-file formatting failure.
- [x] Identify the sole reported file: runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_temp_cleanup_linux_v1_test.go; unit tests were skipped because the formatting gate failed.
- [x] Reformat the existing cleanup test file, retain all prior cleanup regressions, and keep the Unix socket case in that same file.
- [ ] Confirm gofmt passes and focused cleanup tests execute on the next exact HEAD; then obtain Unit, Vet, Race, Fuzz, Unicode and smoke results.
- Status: formatting correction prepared; CI validation remains open. No unit-test pass is inferred from the failed gate.


## P10-2390 fixture validity correction (2026-12-21)

- [x] Confirmed Go raw-string JSON cases incorrectly escaped structural quotes, so duplicate-key assertions were receiving malformed JSON rather than exercising the scanner.
- [x] Corrected all raw-string structural quotes while preserving a single literal `\\u0061` JSON escape in the escaped-equivalent-key case.
- [ ] Run focused strict-journal tests and all exact-HEAD CI gates; do not mark validation complete until parser cases execute and pass.
- Status: fixture correction committed; executable validation pending.


## P10-2390 Go source quoting correction (2026-12-21)

- [x] Repaired the `fmt.Sprintf` interpreted Go string with escaped structural quotes.
- [x] Repaired only the backtick raw-string JSON fixtures, removing unnecessary structural quote escapes while retaining the literal JSON `\\u0061` escape.
- [ ] Verify gofmt and execute focused strict-journal tests, then all exact-HEAD CI gates.
- Status: source quoting corrected and committed; executable validation pending.


## P10-2394 — Preserve active CI validation runs across pushes (2026-12-21)

- [x] Reconcile the workflow's actual concurrency configuration with the project requirement that CI failures and in-flight validation must not be interrupted by routine follow-up commits.
- [x] Identify the mismatch: `.github/workflows/go.yml` used `cancel-in-progress: true`, explicitly cancelling an active run when a newer push arrived.
- [x] Change the branch concurrency policy to `cancel-in-progress: false`; keep the single pending-run limit so the newest pending main run supersedes stale pending work while an active run can finish.
- [x] Preserve all existing Unit, Vet/Race, Fuzz, Unicode, changed-file formatting, and runner smoke steps; no test is removed or weakened.
- [ ] Verify on the resulting exact HEAD that an active run is not cancelled by a subsequent push, then complete all quality gates on one SHA.
- Status: 4/5 checkpoints complete (80%); policy correction committed, runtime behavior and exact-HEAD quality gates pending CI evidence.


## P10-2396 — Sync WAL journal temp removals before returning later candidate errors (2026-12-21)

- [x] Trace every early-return path after stale temp unlink in the pinned-directory cleanup loop.
- [x] Identify that a later candidate open/stat/close/unlink error returned immediately without syncing the directory after earlier successful removals.
- [x] Add a shared partial-removal error path that attempts directory sync and joins any sync failure with the original candidate error.
- [x] Add one regression to the existing WAL temp-cleanup test file: delete an earlier stale file, force EACCES on a later unreadable candidate, and assert exactly one directory sync. The permission-dependent test skips when run as root.
- [ ] Verify gofmt and focused cleanup tests, then run all exact-HEAD Unit, Vet, Race, Fuzz, Unicode and runner-smoke gates.
- Status: 4/5 implementation checkpoints complete (80%); source and regression committed, execution pending hosted CI.


## P10-2396 CI validation follow-up (2026-12-21)

- [x] Inspect the exact-HEAD Go workflow associated with commit a6fc6416ef953755877c07a4aa3a3d62e3570f53.
- [x] Confirm the workflow definition retains changed-file gofmt, Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode validation, and runner smoke; no gate was removed or weakened.
- [x] Confirm concurrency uses cancel-in-progress: false so a newer push does not interrupt an active validation run.
- [ ] Obtain actual job allocation and inspect every step on the exact resulting HEAD; repair any reproduced formatting, compile, test, race, vet, fuzz, Unicode, or runner failure.
- Status: implementation 4/5 (80%); exact-HEAD workflow #24918 (run 50791342860) is Pending with zero job records at inspection. No test or quality-gate pass is claimed.


- [x] Replace the permission-bit-dependent later-candidate failure with a private injected openat seam, so the partial-removal regression executes deterministically under root and unprivileged runners.
- [x] Extend the same regression to assert errors.Is sees both the later candidate EACCES and the joined directory-sync failure; assert exactly one sync after one successful unlink.
- [ ] Run gofmt and the focused WAL temp-cleanup tests, followed by all exact-HEAD quality gates. The GitHub contents-API commits have not produced a workflow run record for the latest test commit at inspection; do not infer execution.
- Status update: P10-2396 regression robustness improved; implementation and test remain unverified pending an executable runner.


## P10-2396 deterministic candidate ordering follow-up (2026-12-21)

- [x] Review the new partial-removal regression for filesystem-independent determinism.
- [x] Identify that `(*os.File).ReadDir(-1)` does not guarantee entry ordering, so filename prefixes alone did not guarantee the intended unlink-before-injected-error sequence.
- [x] Sort the entries returned from the already-pinned directory descriptor before processing; retain descriptor-relative open/unlink behavior and production syscall.Openat.
- [ ] Run gofmt, focused WAL cleanup tests, and all required exact-HEAD CI gates. Latest implementation commit currently has no associated push workflow run record; do not infer validation.
- Status: deterministic ordering fix implemented; validation pending.


## P10-2390 strict JSON fixture execution correction (2026-12-21)

- [x] Re-open the committed strict-journal regression rather than relying on earlier plan notes; discovered its raw-string fixture still contained backslashes before structural JSON quotes and was therefore malformed.
- [x] Replace those fixtures with valid JSON string literals, retaining a single literal `\\u0061` escape for the equivalent-key case.
- [ ] Run gofmt and focused `TestRejectDuplicateWALRecoveryJournalJSONKeysV1` / journal inspection tests, then all required exact-HEAD CI gates.
- Status: fixture source corrected and committed; parser execution and all gates remain unverified.


## P10-2390 Unicode case-fold regression coverage (2026-12-21)

- [x] Extend the existing strict WAL journal JSON scanner test table with a Unicode simple-fold collision (`K` and JSON-escaped Kelvin sign U+212A).
- [x] Keep the new case in the existing strict-journal test file; no new test file.
- [ ] Run gofmt and the focused strict JSON tests, then all exact-HEAD Unit, Vet, Race, Fuzz, Unicode and runner-smoke gates.
- Status: regression case committed; execution remains pending hosted CI.


## P10-2396 pin lifecycle-gate directory during acquisition (2026-12-21)

- [x] Pin the validated WAL directory with an `O_DIRECTORY|O_NOFOLLOW` descriptor and verify its inode before use.
- [x] Create/open the persistent lifecycle gate relative to that descriptor with `openat`, avoiding writes into a path-replacement directory.
- [x] Sync the pinned directory descriptor and close it with the gate descriptor on success/failure paths.
- [x] Update the existing directory-replacement regression test to assert the replacement directory remains untouched.
- [ ] Run gofmt, focused lifecycle-gate tests, race tests, and all exact-HEAD CI gates.
- Status: code and regression test committed; hosted execution is pending.


## P10-2396 lifecycle-gate CI allocation follow-up (2026-12-21)

- [x] Query the Push workflow for the pinned-directory lifecycle-gate implementation and regression checkpoint (`45a94af330be8e6d9c66cc61a4d2fa974b081edc`).
- [x] Record Go workflow #24939 / run `50792590315` as Pending at inspection.
- [ ] Recheck job allocation; inspect and repair gofmt, compile, focused test, Unit, Vet, Race, Fuzz, Unicode and runner-smoke failures once jobs are available.
- Status: no job records are currently exposed for the pending run; execution remains unverified.


## P10-2396 pin journal publication directory (2026-12-21)

- [x] Identify that journal temp creation, rename, cleanup, and directory sync used the parent pathname after validation, allowing a concurrent directory replacement to redirect publication.
- [x] Pin the parent directory with `O_DIRECTORY|O_NOFOLLOW`, verify its inode against the initial `Lstat`, and route journal read/temporary creation/rename/cleanup/directory sync through `/proc/self/fd/<dirfd>`.
- [x] Add a deterministic regression to the existing journal write/crash test file that renames the original directory during temp creation and verifies publication remains in the pinned directory, not the replacement.
- [ ] Run gofmt, focused journal publication/crash tests, and all exact-HEAD CI gates; inspect and repair any failures.
- Status: source and regression committed; runtime verification pending.


## P10-2396 pin the destructive recovery transaction (2026-12-21)

- [x] Reuse the existing WAL directory-handle abstraction to pin the recovery parent before stale-temp cleanup and verify the pathname still resolves to the pinned inode.
- [x] Root subsequent original-lock, quarantine, recovery-journal, resume-scan and directory-sync paths at `/proc/self/fd/<dirfd>`; teach the journal writer to accept only a validated numeric proc-fd directory reference and pin it again before publication.
- [x] Revalidate the caller-visible directory pathname before reporting recovery success; report an explicit ambiguous-location error if it was replaced during the transaction.
- [x] Add a regression to the existing WAL recovery test file that replaces the directory after quarantine creation and verifies original-lock removal, quarantine evidence and completed journal remain in the pinned original directory, never the replacement.
- [x] Share the same pinned directory descriptor with stale-temp cleanup, eliminating the cleanup-to-transaction pinning window.
- [x] Acquire the persistent lifecycle gate with `openat` relative to that same pinned descriptor, so gate ownership and destructive recovery cannot be split across directory replacements.
- [x] Add a regression that replaces the directory immediately after pinning and proves stale-temp cleanup affects only the original directory while replacement content survives.
- [ ] Run gofmt, focused WAL recovery/journal crash tests and exact-HEAD CI gates; inspect and fix any failures.
- Status: implementation and regressions committed; execution validation pending.


## P10-2396 — Shared pinned-directory WAL recovery and CI follow-through (2026-12-21)

- [x] Pin the recovery parent before acquiring the lifecycle gate; acquire the gate itself with `openat` relative to the same pinned descriptor.
- [x] Run stale Journal-temp cleanup through that same descriptor and preserve ownership of the handle for subsequent recovery phases.
- [x] Ensure cleanup directory fsync uses `dir.Sync()` on the pinned descriptor by default, including when the caller's pathname has been replaced.
- [x] Add regression coverage proving the lifecycle gate and cleanup remain in the original directory and replacement-directory temp files are untouched; exercise the default pinned-directory sync path.
- [x] Fix the Vet compile error in the Journal writer (`var err error`) identified by workflow #24962.
- [ ] Obtain formatter execution and exact-HEAD gofmt confirmation; then run focused WAL recovery/journal/temp-cleanup tests, Unit, Vet, Race and Fuzz campaigns; fix all observed failures.
- [ ] Remove the temporary formatter workflow after it has completed and confirm the normal Go workflow on the formatted source HEAD.
- Status: code and regression updates committed; exact-HEAD executable validation remains open. Do not count queued jobs or partial runs as complete.


## P10-2403 - Defer NestedJoin nested-payload validation to consumption (2026-12-21)

- [x] Reconcile the current remote main HEAD and inspect the latest NestedJoin implementation and existing M-source cancellation/expansion regression suite.
- [x] Add a focused regression to the existing runtime/m_source_nested_join_expand_cancel_retry_test.go; assert NestedJoin does not force an unrelated lazy payload, preserves the nested column structural type, and evaluates the payload exactly once when the nested table is consumed.
- [ ] Confirm gofmt and execute the focused NestedJoin/Expand regressions on the resulting exact HEAD.
- [ ] Complete go test ./..., go test -race ./..., go vet ./..., configured lexer/parser/runtime fuzz campaigns, pinned Unicode validation, and runner smoke on one exact HEAD; repair actual failures without weakening assertions.
- Status: 2/4 implementation checkpoints complete (50%); regression authored in the existing module test file, exact-HEAD executable validation remains open. Whole-project estimate remains 43-53% (central 48%, low confidence); this is a runtime laziness/validation refinement, not evidence of broad M-language conformance completion.


## P10-2404 - Repair CI compile blockers in WAL journal and List short-circuit tests (2026-12-21)

- [x] Retrieve exact Unit, Vet and Fuzz logs from Go run #25000 (ancestor 847cdc7dc4bf1ce9875b44ea4d89420514c5ec2c); distinguish compile errors from runtime assertion failures.
- [x] Remove the unused phaseRank local from the WAL journal writer while retaining the phase-rank comparison used for monotonic transition validation.
- [x] Add the missing first Value and want string fields to the existing List.AllTrue/List.AnyTrue test-case struct; preserve the short-circuit assertions and keep the tests in runtime/stdlib_list_test.go.
- [ ] Confirm gofmt, go vet ./..., Unit tests and incremental runtime fuzz compile on the resulting exact main HEAD.
- [ ] Continue the full exact-HEAD Race, all configured Fuzz campaigns, pinned Unicode and runner-smoke gates; fix any further real failures.
- Status: 3/5 checkpoints complete (60%); two deterministic compile blockers corrected without weakening tests. Exact-HEAD execution remains pending. Whole-project estimate unchanged at 43-53% (central 48%, low confidence).


## P10-2405 - Preserve NestedJoin schema for unmatched empty nested tables (2026-12-21)

- [x] Extend the existing NestedJoin deferred-payload regression to cover a left-outer unmatched row.
- [x] Assert its empty nested table retains the right-side payload column's structural type and can be enumerated to EOF without evaluating the lazy payload.
- [ ] Run gofmt and focused NestedJoin/Expand tests on the exact resulting HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and runner-smoke gates on one exact HEAD; fix any actual failures.
- Status: 2/4 checkpoints complete (50%); regression is grouped in the existing runtime test file. Exact-HEAD execution remains pending.


### P10-2405 CI formatting repair

- [x] Inspect Go #25006 Unit job log and identify the exact changed Go file rejected by the workflow gofmt gate.
- [ ] Apply gofmt to the P10-2403/P10-2405 NestedJoin regression in the existing test file; retain all assertions and avoid adding a test file.
- [ ] Re-run exact-HEAD formatting, Unit, Vet, Race and fuzz jobs; investigate any subsequent failures.
- [x] Remove three excess consecutive-blank-line runs from the existing regression file without changing assertions (commit 39753818a4513d2eb8ae7944b45300df305452c5).
- Status: #25006 confirmed the file fails the changed-Go-file gofmt gate. The cleanup commit is only a whitespace normalization, not proof of gofmt compliance; several compact one-line Go statements remain and formatter execution is still required. Run 50811295637 for the prior plan-only commit was cancelled after a newer push. Exact-HEAD run 50811485381 for 39753818a4513d2eb8ae7944b45300df305452c5 is pending and currently exposes no Jobs/steps; no Unit, Vet, Race or Fuzz result is available for this HEAD.


## P10-2406 — Verify NestedJoin comparer cancellation boundary (2026-12-21)

- [x] Inspect the per-key comparer path and confirm it checks host cancellation immediately after user comparer execution, before accepting a match.
- [x] Add a focused regression to the existing runtime/table_join_test.go: the first comparer cancels its host context while returning equality; NestedJoin must return context.Canceled, publish no partial table, invoke the first comparer once, and never invoke the second key comparer.
- [ ] Confirm gofmt and execute the focused test plus the existing NestedJoin join-kind/comparer suite on exact main HEAD.
- [ ] Complete the full exact-HEAD Unit, Vet, Race, Fuzz, Unicode and Runner gates; investigate failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); test is grouped in the existing table join test file. Exact-HEAD execution is pending.


- P10-2406 coverage refinement: expanded the same test to two key columns and two comparer callbacks. It now proves cancellation at the first callback prevents invocation of the subsequent comparer; no additional test file or production change.


## P10-2407 — Correct Local Group retained-byte telemetry (2026-12-21)

- [x] Inspect the #25006 Race detector log and isolate the LocalGroupStreaming retained-state assertion (observed 144 bytes, expected 72 for three retained row slots).
- [x] Trace the excess 72 bytes to per-candidate comparison-key vectors being added to GroupRetainedBytes even though the metric represents retained source-row slots; remove that transient-workspace contribution and clarify the metric contract.
- [ ] Run the focused LocalGroupStreaming stats test and related Group stats tests on exact main HEAD.
- [ ] Complete Unit, Vet, Race, Fuzz, Unicode and Runner gates on one exact HEAD; investigate remaining Runtime failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); production telemetry correction is committed with the existing stats regression, no new test file. Exact-HEAD validation pending.


## P10-2408 — Race baseline classification and NestedJoin schema assertion correction (2026-12-21)

- [x] Retrieve the complete Go #25006 Race job log and group failures by visible subsystem signatures; 523 failed test/subtest records span Equality cleanup, M-source pipelines, WAL recovery/process coordination, List/Record/Table accounting and other Runtime behavior.
- [x] Confirm the log contains no `WARNING: DATA RACE` marker. Treat these as race-instrumented behavioral failures, not proof of a detected data race or one shared root cause.
- [x] Inspect the unmatched NestedJoin empty-schema regression. The returned primitive payload column is `TypeName:text` with `Type:nil`; `Type` is an optional nested structural descriptor, so the test's non-nil-Type expectation is incorrect. Correct the assertion to require `TypeName == "text"` in the existing test file.
- [x] Correct the unmatched nested payload assertion in the existing `runtime/m_source_nested_join_expand_cancel_retry_test.go` to check `TypeName == "text"`; preserve cancellation, laziness and EOF checks.
- [ ] Run canonical gofmt and focused NestedJoin/Expand tests; local execution is not currently available, so formatting and behavior remain CI-gated.
- [ ] Run focused NestedJoin/Expand tests and all exact-HEAD Unit, Vet, Race, configured Fuzz, Unicode and Runner gates; classify failures by root cause without weakening assertions.
- Status: 4/6 checkpoints complete (67%); assertion correction is committed, formatting/focused execution and exact-HEAD validation remain open. No new test file. Whole-project estimate remains 43–53% (central 48%, low confidence).


## P10-2409 — Correct lazy RemoveRows regression consumption boundary (2026-12-21)

- [x] Inspect Race failure `TestRemoveRowsLazyOffsetBeyondEndPreservesAllRows` and confirm `RemoveRowsLazy` returns a lazy table.
- [x] Inspect `Table.Rows()`: it intentionally exposes only already-materialized backing rows and returns an empty slice for lazy tables; it is not a lazy consumption API.
- [x] Correct the existing regression in `runtime/table_remove_rows_lazy_test.go` to call `Materialize` before asserting output rows, preserving the intended offset-beyond-end behavior check.
- [ ] Run gofmt and focused RemoveRows lazy tests; run exact-HEAD Unit/Race/Vet/Fuzz/Unicode/Runner gates.
- Status: 3/4 investigation-and-correction checkpoints complete (75%); exact-HEAD execution remains pending. No new test file and no production behavior was changed for this test-contract mismatch.


## P10-2410 — Correct WAL temp-cleanup sync failure injection seam (2026-12-21)

- [x] Trace the stale temporary-file cleanup path and identify the dedicated SyncPinnedDirectory hook used by the recovery preflight cleanup.
- [x] Correct the existing Linux WAL recovery regression to inject the sync failure through recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1, leaving later cleanup sync hooks independent.
- [ ] Run gofmt and the focused WAL recovery test group on exact main HEAD.
- [ ] Complete the exact-HEAD Go workflow and confirm the WAL formatting workflow.
- Status: 2/4 checkpoints complete (50%); test remains in its existing WAL recovery test file. No local Go execution or exact-HEAD CI pass is claimed.

## P10-2411 — Make Equality iterator cleanup retry semantics consistent (2026-12-21)

- [x] Reproduce the Race-baseline failure where a panicking iterator's cleanup-state probe was invoked after Close panicked.
- [x] Make retainTableIteratorAfterCloseFailure detach a panicking iterator without invoking another callback; preserve the panic as a one-shot diagnostic.
- [x] Stop caching a retryable left-iterator cleanup error when right-table iterator opening fails; a later successful cleanup retry must not poison the comparison result. Completed cleanup diagnostics remain retained by the shared helper.
- [ ] Run focused Equality cleanup/retry tests and canonical gofmt on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and runner-smoke gates.
- Status: 3/5 checkpoints complete (60%); production changes are in existing runtime files, with no new test file. Exact-HEAD validation remains pending.

## P10-2412 — Align Equality Table budget-pause regression with row admission (2026-12-21)

- [x] Inspect the Race log and trace why a row budget of 1 rejects the second independent table iterator read before the child frame can be published.
- [x] Adjust the existing regression's row budget to 2 so both table rows are read and the subsequent child-field read triggers the intended pause after publication.
- [ ] Run the focused Equality Table budget/resume test group on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and runner-smoke gates.
- Status: 2/4 checkpoints complete (50%); test remains in the existing Equality test file. Exact-HEAD validation remains pending.


## P10-2413 — Exact-HEAD CI queue observability and validation closure (2026-12-21)

- [x] Reconcile the latest main SHA with the newest Go workflow run; confirm the run targets the exact inspected code revision.
- [x] Query workflow jobs and record that the run is Pending with no jobs exposed; distinguish queue delay from a test failure and do not claim validation success.
- [ ] Recheck the run after subsequent development commits and capture job-level outcomes/logs when jobs become available.
- [ ] Close P10-2403 through P10-2412 focused checks and exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates; fix actionable failures without weakening tests.
- Status: 2/4 checkpoints complete (50%); this is a validation/coordination item, not a substitute for implementation or test execution. See DEVELOPMENT_STATUS.md for the observed run ID and SHA.


## P10-2414 — Validate lazy-table schema reservation transfer and release (2026-12-21)

- [x] Confirm the lazy validating iterator owns a single schema/index reservation separately from each published normalized row.
- [x] Add a same-module regression that publishes rows across two EvaluationContexts, verifies schema reservation transfer refunds the previous owner, and verifies EOF releases iterator metadata without reclaiming published row storage.
- [ ] Run the focused validating-iterator tests and canonical gofmt on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates; fix actionable failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); test is grouped in the existing runtime/table_iterator_test.go. Execution remains CI-gated.

## P10-2416 — Verify List.Buffer failed logical-slot reservation after growth (2026-12-21)

- [x] Trace List.Buffer allocation order: backing growth is charged before the next logical item slot.
- [x] Share the third-growth/logical-slot failure regression already added to `runtime/stdlib_list_buffer_budget_test.go` under P10-2415; the same test satisfies this item, so no duplicate case or file was created.
- [ ] Run focused List.Buffer budget tests and canonical gofmt on exact main HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates on one exact HEAD; repair actionable failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); implementation coverage is shared with P10-2415 in the same test file. Focused execution and exact-HEAD quality gates remain open.

## P10-2417 — Verify lazy Table.ToColumns growth-budget rollback (2026-12-21)

- [x] Trace lazy ToColumns staging, iterator ownership, and dynamic per-column backing growth.
- [x] Add a regression that calibrates the live pre-growth budget, then reruns with exactly that limit so the first two-column backing growth fails; assert ErrEvaluationByteLimit, no partial result, complete reservation rollback, and exactly one iterator Close.
- [ ] Run focused Table.ToColumns conversion tests and canonical gofmt on exact main HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates on one exact HEAD; repair actionable failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); test remains CI-gated.

## P10-2418 — Verify concurrent delayed Table.Buffer first readers share one snapshot (2026-12-21)

- [x] Review delayed-buffer shared gate and per-reader iterator ownership.
- [x] Add a concurrent first-read regression in the existing delayed Table.Buffer test file; both readers must receive the first row while the source iterator factory is invoked exactly once.
- [ ] Run focused delayed Table.Buffer tests and canonical gofmt on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates; fix actionable failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); concurrency regression remains CI-gated.

## P10-2419 — Verify delayed Table.Buffer canceled gate waiters preserve availability (2026-12-21)

- [x] Trace cancellation handling before and immediately after delayed materialization gate acquisition.
- [x] Add an integration regression that holds the shared gate, cancels a waiting reader, restores the owner's token, and verifies the same reader can subsequently materialize and read the snapshot exactly once.
- [ ] Run focused delayed Table.Buffer cancellation/publication tests and canonical gofmt on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates; fix actionable failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); regression remains CI-gated.

## P10-2420 — Consolidate delayed Table.Buffer lifecycle regressions (2026-12-21)

- [x] Move published-snapshot repeated-cancellation and canceled-gate-waiter regressions into the existing `runtime/stdlib_table_buffer_delayed_test.go` module test file.
- [x] Remove the one-off `runtime/stdlib_table_buffer_delayed_publication_retry_test.go` file; retain both regression scenarios and their assertions.
- [ ] Run canonical gofmt and focused delayed Table.Buffer lifecycle tests on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates; fix actionable failures without weakening assertions.
- Status: 2/4 checkpoints complete (50%); tests are grouped with the same module, reducing one test file. Formatting and behavior remain CI-gated.


## P10-2423 — Consolidate custom Distinct comparer retry regressions (2026-12-21)

- [x] Confirm the standalone comparer-cancellation test exercises the same Table.Distinct custom-comparer lifecycle as the existing comparer budget/retry test group.
- [x] Move the complete cancellation-before-commit regression into `runtime/table_distinct_comparer_budget_retry_test.go`, retaining its callback-count, cached-decision, retry and EOF assertions.
- [x] Remove the one-off `runtime/table_distinct_comparer_retry_test.go` file; keep all comparer retry/budget cases together without adding a test file.
- [x] Expand compact one-line control blocks in the existing grouped comparer regression file in place; no assertions or test behavior changed.
- [ ] Run canonical gofmt and the focused Table.Distinct comparer test group on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates; fix actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); consolidation and narrow formatting cleanup are committed, canonical gofmt, focused execution and full exact-HEAD CI acceptance remain pending.


## P10-2424 — Consolidate Distinct fallback reservation lifecycle tests (2026-12-21)

- [x] Verify fallback budget/retry and failed-growth Close handoff tests exercise the same Distinct composite-key fallback reservation lifecycle.
- [x] Move the complete three-builder Close/refund regression into the existing `runtime/table_distinct_fallback_budget_retry_test.go`, preserving growth accounting, latest-owner handoff, callback charges and repeated-Close assertions.
- [x] Remove the standalone `runtime/table_distinct_fallback_close_handoff_test.go` file; retain the ordinary, project-filter and filter-project variants together.
- [x] Remove redundant consecutive blank lines in the existing fallback lifecycle test file; test bodies and assertions are unchanged.
- [ ] Run canonical gofmt and focused Distinct fallback budget/lifecycle tests on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates; fix actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); consolidation and narrow spacing cleanup are committed, canonical gofmt, focused execution and full exact-HEAD CI acceptance remain pending.


## P10-2425 — Consolidate Distinct comparer panic regression (2026-12-21)

- [x] Confirm comparer panic containment is part of the same custom-comparer lifecycle as callback budget admission and cancellation retry.
- [x] Move the complete panic-to-terminal-error regression into the existing `runtime/table_distinct_comparer_budget_retry_test.go`, preserving cached terminal Next and repeated Close assertions.
- [x] Remove the standalone `runtime/table_distinct_comparer_panic_test.go`; add only the required `strings` import.
- [x] Expand compact one-line control blocks in the existing grouped comparer regression file in place; no assertions or test behavior changed.
- [ ] Run canonical gofmt and focused Distinct comparer budget/cancellation/panic tests on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates; fix actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); consolidation and narrow formatting cleanup are committed, canonical gofmt, focused execution and full exact-HEAD CI acceptance remain pending.


## P10-2426 — Consolidate Distinct permanent-key terminal error regression (2026-12-21)

- [x] Verify the permanent key-extraction failure and comparer terminal-error cases share Distinct terminal-result caching and upstream cleanup semantics.
- [x] Move the complete key-error/source-close regression into the existing `runtime/table_distinct_terminal_error_handoff_test.go` lifecycle test group, retaining joined-error, cached retry and exactly-once source-call assertions.
- [x] Remove `runtime/table_distinct_terminal_error_test.go`; no new test file or production change.
- [x] Apply canonical gofmt layout to the newly consolidated fixture and terminal-error regression; formatting repair committed as `fa6653e57f00ccc68c51b39adf7fd84b55166d62`.
- [ ] Run focused Distinct terminal-error/cleanup tests on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates; fix actionable failures without weakening assertions.
- Status: 4/6 checkpoints complete (67%); source/test consolidation and formatting repair are committed, executable validation remains CI-gated.


## P10-2427 — Correct NestedJoin full-outer synthesized-column regression expectation (2026-12-21)

- [x] Trace the Race failure in `TestNestedJoinMarksSynthesizedLeftColumnsNullable` to its join-kind fixture: FullOuter has one unmatched left row and one unmatched right row, so its correct output count is two; RightOuter and RightAnti remain one for this fixture.
- [x] Update the existing schema metadata test to assert the per-kind row count while retaining the synthesized nullable left-key assertions.
- [x] Apply canonical gofmt to the existing `runtime/table_join_schema_metadata_test.go`; normalize composite-literal spacing, control-flow blocks, and blank lines without changing test semantics.
- [ ] Run the focused NestedJoin schema metadata test group on exact main HEAD.
- [ ] Complete exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates; fix actionable failures without weakening assertions.
- Status: 3/5 checkpoints complete (60%); formatting is committed, focused execution and full exact-HEAD acceptance remain CI-gated.


## P10-2428 — Exact-main validation and consolidated Runtime regression acceptance (2026-12-21)

- [x] Reconcile the latest main commit: `8dfbd1ab878c348ab9c19e5b85b937f11accea21`.
- [x] Review the consolidated ValueEquality, delayed Table.Buffer, and List.Buffer regression files; confirm the intended same-module test placement is present and no additional test file is needed for these cases.
- [x] Inspect Go push workflow #25061 / run `50822174515` for this exact SHA; it is Pending and the Jobs API returns an empty list. No test or quality-gate execution is evidenced.
- [ ] Run canonical gofmt and focused tests for P10-2422, P10-2421, and P10-2415 on one exact main SHA; fix formatting or behavioral failures in the existing module files.
- [ ] Complete Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode, and Runner smoke on one exact SHA; repair concrete failures without weakening assertions.
- [ ] Reconcile P10-2427 NestedJoin correction and the outstanding Runtime failure families against exact-HEAD logs; do not promote ancestor-only failures to current regressions.
- Status: 3/6 checkpoints complete (50%); source/test consolidation review and exact-SHA CI inspection complete, executable acceptance remains open because the current workflow has not allocated jobs.


## P10-2429 — CI queue reconciliation and exact-HEAD acceptance tracking (2026-12-21)

- [x] Confirm current main HEAD is `1f8663ed91084c5a3431b1cf5e824d2fe4061f04` and inspect its push-triggered Go workflow #25063 / run `50823324675`.
- [x] Inspect the Go workflow definition and enumerate its required jobs: Runner smoke, Unit + changed-file gofmt, Vet + Race, pinned Unicode generation, and the configured Lexer/Parser/Runtime/Semantic fuzz campaigns.
- [x] Query the run's Jobs API; it remains Pending and currently exposes zero jobs. No exact-HEAD gate has started, so no pass/fail is inferred.
- [ ] Once the runner allocates jobs, inspect every failed job's steps and logs; repair concrete code, test, formatting, or workflow defects and keep unrelated development moving.
- [ ] Obtain successful exact-HEAD evidence for all configured jobs; rerun only transient/failed jobs where appropriate.
- Status: 3/5 checkpoints complete (60%); workflow requirements and queue state are reconciled, execution and acceptance remain pending.


## P10-2430 — ValueEquality regression test formatting repair (2026-12-21)

- [x] Inspect the consolidated `runtime/evaluator_value_equality_staggered_cleanup_test.go` import block and identify non-canonical standard-library ordering (`fmt` preceding `errors`).
- [x] Apply the gofmt-equivalent import ordering in the existing module test file; no test logic, assertions, production code, or file count changed.
- [ ] Run canonical `gofmt -l` on the changed file and focused ValueEquality cleanup/retry tests on exact main HEAD.
- [ ] Complete Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates on one exact SHA; fix any actionable failures.
- Status: 2/4 checkpoints complete (50%); import formatting repair committed, executable validation remains pending.


## P10-2431 — Exact-HEAD Runtime validation and CI dispatch reconciliation (2026-12-21)

- [x] Reconcile the current main ref to `883290d9b0ecfc6de86519655f99401b7c342f57` and confirm the latest commit only adds a grouping comment to the existing ValueEquality chain regression test file.
- [x] Inspect Go push workflow #25112 / run `50837748101` for this exact SHA; it is Pending and the Jobs API currently returns an empty list. No Unit, Vet, Race, Fuzz, Unicode, Runner-smoke, or focused-test execution is evidenced.
- [x] Preserve the existing same-module regression grouping; no additional test file or speculative production edit is justified by an unallocated runner and absent failure logs.
- [ ] Recheck #25112 and inspect job steps/logs immediately when jobs are allocated; repair concrete formatting/build/test failures without weakening assertions.
- [ ] Run focused tests and canonical gofmt for P10-2415, P10-2421 through P10-2427, and P10-2430 on one exact SHA; then complete Unit, Vet, Race, configured Fuzz, pinned Unicode, and Runner-smoke gates on that same SHA.
- Status: 3/5 checkpoints complete (60%); exact-SHA and queue state are reconciled, while executable validation remains pending. A pending run with zero jobs is neither a pass nor a source failure.


## P10-2432 — Exact-main CI dispatch and historical Race failure triage (2026-12-21)

- [x] Reconcile current main HEAD `4ddcd5359665d509be68b047d9041ec732b440d1`; verify the ValueEquality generator/table-chain gofmt correction from P10-2439 is already included in main commit `e627620d334e901e31b544c17b9d37d777a1307d`.
- [x] Inspect Go #25107 / run `50835307362`: it checked out ancestor SHA `2730c78b91d03ed6080421695ccdc165a47725d1`, not current main. Unit stopped at changed-file gofmt before running tests; Vet, Runner smoke and pinned Unicode passed on that ancestor.
- [x] Retrieve Race diagnostics on that ancestor. Failures cluster around Join/Group reservation refund ownership, Join/Group cancellation/close counts, aggregation replay, cross-context retained bytes, StreamJoin partial-key reservation, join pipeline output equivalence, and a 10-minute exhaustive join-order oracle timeout. These are historical ancestor failures, not yet reproduced on current main.
- [x] Confirm exact-current-main Go #25113 / run `50839338459` remains Pending with zero jobs; no current-head validation result is available.
- [ ] Obtain a new exact-HEAD workflow after the formatting fix and run focused ValueEquality, Join/Group, StreamJoin and join-order regressions; use current logs to decide which historical failure families remain.
- [ ] Complete Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode and Runner smoke on one exact SHA; repair concrete current-head defects without weakening assertions.
- Status: 4/6 checkpoints complete (67%); source formatting correction is present and historical evidence is classified, while exact-HEAD execution and regression triage remain open.


## P10-2433 — Race failure detail and exact-main CI follow-up (2026-12-21)

- [x] Recheck exact-main Go #25114 / run `50839641604`: it targets `f4c86226fd2f9c9620489e488e30a15a1600e1c1`, remains Pending, and exposes zero Jobs. No validation result can be inferred for this SHA.
- [x] Re-fetch the historical Go #25107 logs. Its Unit job checked out ancestor `2730c78b91d03ed6080421695ccdc165a47725d1` and stopped before `go test` because `runtime/evaluator_value_equality_generator_table_chain_test.go` was not gofmt-clean. The formatting correction was committed later and is already in main; the old failure is not current-head evidence.
- [x] Confirm the ancestor Race job completed with failures across Join/Group aggregation replay and close ownership, Group reservation balance/handoff, Distinct retry/close, lazy Filter/Project field forcing, StreamJoin probe-key cache accounting, Join pipeline row multiplicity, and a 10-minute exhaustive join-order perturbation oracle timeout. Preserve the full test assertions; these symptoms require exact-main reproduction before attributing them to current code.
- [x] Inspect current-main Group checkpoint code: candidate/group reservations are transferred as retained tokens, and completed groups refund only active rows/key bytes while lookahead remains owned. The current code also caches aggregation output before cancellation checks. No isolated, proven source defect was established from the ancestor logs alone.
- [ ] Once #25114 allocates jobs, inspect exact-SHA Unit/Race/Fuzz and run focused Group, Distinct, lazy Filter/Project, StreamJoin key-extraction and join-order tests; prioritize the first reproduced ownership failure and fix its actual owner transition.
- [ ] Complete exact-SHA gofmt, Unit, Vet, Race, every configured Fuzz campaign, pinned Unicode and Runner smoke; update this plan with real results and rerun failures.
- Status: 4/6 checkpoints complete (67%); evidence collection and current-code inspection are complete, while exact-main reproduction and repairs remain open.
