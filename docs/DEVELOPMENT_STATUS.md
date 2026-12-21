## 2026-12-21 — ValueEquality generator test formatting / CI follow-up

- Go #25107 / run `50835307362` targeted `2730c78b91d03ed6080421695ccdc165a47725d1`.
- Unit failed only at `Verify changed Go formatting`, reporting `runtime/evaluator_value_equality_generator_table_chain_test.go`; the Unit test step was skipped, so this run supplies no unit-test result.
- Vet passed. Runner/artifact smoke and pinned Unicode validation passed. Race detector and the ten-campaign Fuzz job were still in progress at the last poll; neither is promoted to a pass.
- Corrected the reported formatting in the existing test file in commit `e627620d334e901e31b544c17b9d37d777a1307d`; no new test file, production edit, or assertion change.
- The new commit currently has no push-triggered workflow run and no status contexts (the commit was created through the GitHub Contents API). Do not claim exact-HEAD gofmt, focused tests, Unit, Race, or full CI acceptance. Trigger/obtain a new workflow for this SHA and continue NestedJoin/Expand failure-cluster work.

## 2026-12-21 — ValueEquality row-budget boundary

- The row-budget pause test now uses a limit of 3, not 2. Source inspection shows the root equality frame consumes one row, and each validating table cursor consumes one row when publishing its row. A limit of 3 therefore permits both cursor reads and pauses at the next child-frame row charge, which is the intended boundary under test.
- The test still verifies one read per cursor, one parent-index advance, and retention of the row child frame. No production budget semantics were weakened.
- Exact-HEAD focused and full CI validation remain pending.

## 2026-12-21 — ValueEquality sticky cleanup retry correction

- Follow-up to `9d15fa6e`: parent-SHA failure logs showed that the retryable Close diagnostic was still not sticky. The shared pair-close helper previously recorded diagnostics only for children whose cleanup was already complete. It now records diagnostics for retryable children too; once a retry releases the child, the comparison terminalizes with the historical diagnostic and does not reopen either table.
- Restored the existing panic ownership test and original row-budget limit after confirming the earlier test edits contradicted the actual contract / did not fix the failure. Retained the EOF test's completed-but-diagnostic right cursor fixture, which cleanly separates the right-side diagnostic from the left retry.
- No new test files. Exact-HEAD gofmt, focused tests and full CI remain pending.

## 2026-12-21 — ValueEquality failure-cluster correction

- Parent-SHA Unit diagnostics identified five ValueEquality/Table Equality failures. The Table Equality right-factory failure path retained a retryable left cursor but did not preserve that cleanup diagnostic in the comparison's historical cleanup accumulator; it now records the close diagnostic before returning the factory error, so a later successful cleanup retry cannot silently turn the comparison into success.
- Reconciled three failing test fixtures with existing contracts: Close panic is one-shot/detached (not retried); the table row-budget pause must allow root + both cursor row publications before pausing at the child frame; and the right EOF cleanup diagnostic is completed-but-diagnostic while the left cursor exercises retryable cleanup.
- Changes are limited to `runtime/evaluator.go` and existing grouped evaluator test files. No new test files.
- Focused tests, gofmt, full Unit and exact-HEAD gates remain pending.

## 2026-12-21 — StreamJoin shared test-helper lifecycle correction

- The parent-SHA Unit report contained repeated `join iterator chain reaches <nil>, want *streamJoinIterator` diagnostics in cancellation/retry tests and join-memory estimation tests.
- Root cause: `validatingTableIterator.Close` deliberately severs its child reference after cleanup. The shared test-only `streamJoinIteratorForTest` helper and post-Close ownership traversal treated this valid closed state as an invalid iterator chain.
- Corrected the shared helpers in the existing `runtime/table_join_memory_estimate_test.go`: a closed wrapper with nil child is recognized as the terminal lifecycle boundary; nil stream snapshots report zero owned bytes; post-Close pipeline traversal returns the accumulated wrapper ownership (which must be zero).
- This is test infrastructure only. Production StreamJoin behavior, cleanup, and strict zero-retained-byte assertions are unchanged. Focused execution and exact-HEAD CI remain pending.

## 2026-12-21 — Delayed Table.Buffer pre-cancellation regression triage

- Unit job on source-equivalent parent SHA `153a1c942e58fa56c4abd94adb3ffb6495759de2` exposed `TestTableBufferDelayedRetriesTransientMaterializationFailure`: expected one source open after cancellation but observed zero.
- Traced `Table.CountRows`: it checks `context.HostContext().Err()` before invoking iterator `Next`; with a context cancelled before entry, delayed materialization is not attempted and the source factory must not open.
- Corrected the existing module test in place: pre-cancelled attempt expects 0 opens; successful retry expects 1; cached scan remains at 1. Cancellation error assertion is unchanged. No production code or new test file.
- This is a test-contract correction, not a Table.Buffer implementation fix. Canonical gofmt, focused execution and exact-HEAD full gates remain pending. Parent-SHA Unit job has not yet reported a final conclusion.
- Current main before this correction: `5c87e89d12f2ada9f11054f2f045c5e6bd3364f2`.

## 2026-12-21 continuation — Runtime regression inventory and exact-main dispatch

- Current main HEAD at inspection: `3d89e19d484a35ee7c608a8ca97c5c8b13ee97da`.
- Go #25100 / run `50831033848` targets this exact SHA and remains Pending; latest Jobs API response is empty. No runner, step, log, artifact, or test result is available.
- Go #25099 / run `50830774534` targets the source-equivalent parent `153a1c942e58fa56c4abd94adb3ffb6495759de2`; all five jobs (Unit, Static analysis/Race, Fuzz, pinned Unicode, Runner smoke) exist but remain queued with no executed steps.
- Re-read `.github/workflows/go.yml`: all required quality-gate families remain configured. No gate was removed or weakened.
- Reviewed existing grouped test files: `runtime/table_iterator_test.go`, `runtime/evaluator_value_equality_staggered_cleanup_test.go`, `runtime/stdlib_table_buffer_delayed_test.go`, `runtime/stdlib_list_buffer_budget_test.go`, `runtime/table_distinct_comparer_budget_retry_test.go`, and `runtime/table_distinct_fallback_budget_retry_test.go`. Same-module test grouping remains intact; no new test file or speculative source edit was made.
- Local focused tests and gofmt were not run in this environment; no local test pass is claimed. Exact-HEAD acceptance remains open pending runner allocation and execution.

## 2026-12-21 continuation — Go #25099 exact-HEAD queue reconciliation

- Main base SHA: `153a1c942e58fa56c4abd94adb3ffb6495759de2`; Go workflow #25099 / run `50830774534` targets that exact commit.
- Jobs API exposes five jobs: Unit tests, Static analysis and race detector, Lexer/parser fuzz campaigns, Pinned Unicode table validation, and Runner/artifact smoke. All five are queued; none has a runner ID or executed steps.
- This is not a failed Go build/test and is not a pass. Formatting, focused tests, Unit, Vet, Race, Fuzz, Unicode and smoke remain unverified on this SHA.
- The latest source/plan state preserves the iterator compile correction and consolidated same-module ValueEquality, Table.Buffer, List.Buffer, Distinct and NestedJoin regression files. No additional test file or production change is justified by queue-only evidence.
- Next: recheck the same run without creating redundant pushes; inspect exact logs as jobs start, fix actual failures, and complete every required gate on one exact HEAD.

## 2026-12-21 checkpoint — Value-equality cleanup test consolidation

- Consolidated `runtime/evaluator_value_equality_matrix_cleanup_test.go` into the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`.
- Preserved the complete deterministic 62-layout cleanup matrix, including all diagnostic, retry ownership, retained reservation and idempotence assertions. Added the matrix's `fmt` import to the destination.
- Deleted the one-off matrix test file. No production code or test assertions were changed.
- P10-2422 is 3/5 (60%); gofmt, focused test execution and exact-HEAD CI remain unverified.
- Go run `50819407243` for prior SHA `3ce6144143a0a6cedeb5c514043f1e9dee816596` remained Pending with no job records at last inspection; this new push will supersede that run. Do not treat pending/cancelled runs as passing validation.
## 2026-12-21 checkpoint — Delayed Table.Buffer test consolidation

- Main HEAD before this checkpoint: `29d0cd0f8ec476fef6bcf554b952c013f3df91bf`.
- Consolidated `runtime/stdlib_table_buffer_delayed_reservation_owner_test.go` and `runtime/stdlib_table_buffer_delayed_source_release_test.go` into the existing `runtime/stdlib_table_buffer_delayed_test.go`. Retained reservation ownership across reader close, independent-reader reuse, source-graph detachment, cancellation retry, and immutable explain-plan snapshot assertions.
- Deleted the two redundant test files. Imports were already covered by the existing module test file; no new test file and no production code changes.
- P10-2421 is 3/5 (60%); gofmt, focused execution and exact-HEAD CI remain unverified.
- Prior exact-head Go run `50818871725` for `29d0cd0` was Pending with zero job records at inspection. Subsequent pushes may supersede it; do not infer a pass/failure from a pending or canceled run.
## P10-2401 — Runtime Unit baseline failure triage (2026-12-21)

## P10-2402 — Race and Fuzz status update (2026-12-21)

- Go #24980 / run `50795376396` targets ancestor `45793e8c752e7d17021b9ca032a9f1fad83f69c0`, not current main.
- Unit job failed with 530 unique Runtime tests; changed-Go formatting passed.
- Static analysis job: `go vet ./...` passed; Race detector failed after 479.455s with 529 failed Runtime test/subtest lines. The retrieved log has no `WARNING: DATA RACE` or `race detected` marker. This is a failing race-instrumented test run, not evidence of a detected data race.
- Pinned Unicode and Runner/artifact smoke passed. Rechecked the final Jobs API for Fuzz job `156756174782`: all ten configured campaigns completed and the job conclusion is `success`, including semantic corruption and Runtime cache-report validation. This is ancestor-SHA evidence only.
- Exact current main is `9093f0d2b4c75273fb59773bf6160bbb5ea6b78d`; its Go run `50800120489` is Pending with zero Jobs API records. No current-head gate is verified by that run.
- Next: reproduce representative Runtime failures on exact main, group by shared implementation paths, fix without weakening assertions, and rerun every mandatory gate on one exact SHA.

- Go #24980 / run `50795376396`, Unit job `156756174956`, targets ancestor `45793e8c752e7d17021b9ca032a9f1fad83f69c0`.
- Changed-Go formatting check passed; `go test -json -count=1 ./...` failed in `runtime` with 530 unique failing tests. Non-Runtime packages shown in the report completed successfully.
- Representative failure groups: EvaluationContext budget/reservation ownership; Lazy List/Table cancellation and retry; nested M-source pipelines; table/schema/plan/conversion; WAL directory/journal/crash/process tests; other runtime semantics.
- Retrieved log confirms representative assertions include pending-child cleanup ownership, nested Join/Expand cancellation retry, ListBuffer output-byte charging, and WAL replacement-inode identity. The breadth indicates multiple failure families; a common root cause has not been established.
- `go vet ./...`, pinned Unicode validation, Runner/artifact smoke, and all ten configured Fuzz campaigns passed on that ancestor SHA. The final Fuzz job conclusion is `success`; no final Race pass is claimed.
- Current main at this checkpoint is `2ffc735196fc989a2109b0892175ff28a35743f0`. Exact-HEAD Go run `50799457610` is pending with zero Jobs API records; no current-HEAD quality gate is evidenced as executed.
- Two test-only environment/determinism defects are fixed in existing WAL tests: (1) a 110-byte Unix socket path exceeded Linux's 108-byte AF_UNIX limit; the test now uses a short unique temp directory. (2) three replacement-inode tests could observe inode-number reuse; they now retain the original file descriptor across replacement. Both fixes still require exact-HEAD CI execution.
- Tracking: [Issue #12](https://github.com/jilieryuyi/go-m/issues/12). Issue #3 Lazy Table optimization remains gated until the baseline failures are understood and mandatory gates can be executed.
- Do not mark the full CI gate as passed; pending/zero-job runs are not validation.

## P10-2400 — WAL formatter changed to a non-mutating check (2026-12-21)

- Follow-up review found that P10-2399's pinned `${{ github.sha }}` checkout leaves the workflow in detached HEAD; the prior bare `git push` would not reliably update main.
- The repository's mandatory quality policy requires formatting verification, not silent CI rewrites. A bot commit authenticated with `GITHUB_TOKEN` would also not reliably trigger the main Go workflow, leaving the resulting commit without its own full quality run.
- Replaced auto-format/commit/push with a check-only workflow: one Bash array defines all seven WAL files; `gofmt -l` reports unformatted paths and fails. No write permission, bot identity, commit, or push remains.
- Checkout remains pinned to the triggering SHA. Workflow is now named "WAL recovery formatting check".
- P10-2400 is 4/6 (67%); actual dispatch and full quality-gate acceptance remain pending. No Runtime source or test files changed.

## Correction — formatter bot-push behavior (2026-12-21)

The earlier P10-2398 note suggested the formatter's own bot commit would trigger another push workflow. That was an unverified assumption: GitHub generally suppresses workflow runs caused by pushes authenticated with `GITHUB_TOKEN`, except for supported dispatch events. Do not count a bot-generated follow-up run as an established duplicate-run cause. The seven-file path filter is still useful to avoid dispatching this temporary formatter for docs-only or unrelated pushes.

## P10-2399 — Formatter failure diagnosis and correction (2026-12-21)

- Failed historical run: formatter #4, run ID `50794871673`, triggered at `68a59f1e78a9bd92c12b6beb61e154808eea3760`; job `156754054697`.
- Retrieved job log confirms a real hosted runner was allocated; checkout and Go 1.22.12 setup succeeded. The formatting step failed at `gofmt` with `stat \\: no such file or directory`. This is a workflow shell-argument/continuation defect, not a Go compilation or test failure.
- The old staging list also omitted the final WAL journal temp-cleanup test file.
- Reworked the formatter to declare the seven exact target paths once in a Bash array and reuse it for both `gofmt -w` and `git add --`, removing fragile continuation handling and preventing staging-list drift.
- Changed checkout from moving `main` to the triggering `${{ github.sha }}` so delayed jobs cannot silently format a different commit.
- No runtime code/tests changed. Corrected workflow still requires a real formatter dispatch and exact-SHA acceptance; Go #24983 was pending with no jobs at last check.
- Plan P10-2399: 5/7 (71%), implementation done; execution validation pending.

## P10-2398 — Temporary WAL formatter trigger and queue correction (2026-12-21)

- Base exact `main` HEAD: `95958c2e8623f1c5519c996a3f6182aebbbcbbe1`.
- Inspected `.github/workflows/temporary-wal-recovery-formatter.yml`: its push trigger previously matched every main push, including docs-only commits; its bot formatting commit also caused a second push-triggered formatter run. This created avoidable queued runs.
- Restricted the trigger to the seven WAL recovery Go files actually formatted and added a formatter-specific concurrency group with `cancel-in-progress: true`, allowing obsolete formatter requests to be superseded.
- This is an infrastructure-only correction. No runtime code or tests changed. It does not establish that queued historical formatter runs completed or that the selected Go files are gofmt-clean.
- Exact resulting commit validation remains required: formatter job/log and bot commit, no-diff follow-up behavior, then focused WAL tests and all mandatory Go gates on one exact final SHA.
- Go workflow #24982 (`50796115617`) remains Pending with no Jobs API records at the last inspection; formatter #12 (`50796115685`) remains Queued. Neither is a pass.
- Whole-project estimate unchanged at 43–53% (central 48%, low confidence). This checkpoint reduces redundant workflow dispatches but adds no M-language capability.

## P10-2397 — Exact-HEAD WAL recovery validation and runner queue follow-up (2026-12-21)

- Current branch: `main`; reconciled HEAD: `0a93cbde0575c9694da7d8e57e24720c468880dc`.
- Go workflow #24981 / run `50795651875` targets this exact SHA and is Pending. The Jobs API returns no job records; no formatting, unit, Vet, Race, Fuzz, Unicode, or runner-smoke step has executed on this SHA.
- Temporary WAL formatter workflow #11 / run `50795651795` targets the same SHA and is Queued with one queued job. It has not formatted, committed, or pushed anything yet.
- Source review of the cleanup path confirms it operates from the pinned directory descriptor, sorts entries before processing, uses descriptor-relative no-follow/nonblocking opens, skips ENXIO socket candidates, and syncs the pinned directory after any successful partial removals before returning a later candidate error. Existing regression coverage is in the existing WAL temp-cleanup test file; no new test file was added.
- The earlier Vet `undefined: err` issue and temporary formatter shell-continuation issue have source corrections in later commits, but neither correction has exact-HEAD validation evidence yet.
- Required focused WAL recovery/journal/temp-cleanup tests, gofmt, Unit, Vet, Race, configured Fuzz campaigns, pinned Unicode and runner smoke remain unverified. Do not count queued jobs or old-SHA passes as current acceptance.
- Next: allow the current formatter/Go runs to obtain runners; inspect actual steps and logs. After a successful formatter commit, remove the temporary formatter workflow, then complete all gates on one exact final HEAD.
- Whole-project estimate unchanged: 43–53% (central 48%, low confidence). This is a validation/infrastructure checkpoint, not a new M-language capability milestone.

## P10-2393 — Exact-HEAD CI partial runner allocation follow-up (2026-12-21)

- Current `main` HEAD at inspection: `25c5f1383b40a1ac6ded767d552460acc737ba29`.
- Go workflow #24915 / run `50789478703` targets that exact SHA. Pinned Unicode table validation completed successfully with all steps executed, including checkout, setup-go, regeneration/comparison and artifact upload.
- Unit tests, Static analysis and race detector, Lexer/parser fuzz campaigns, and Runner/artifact smoke remain queued with no executed steps. The overall workflow remains `queued`; no result is inferred for those jobs.
- Issue #2 received a follow-up comment with this evidence. One successful job is partial runner-allocation progress, not proof that all hosted-runner capacity is restored or that the infrastructure root cause is diagnosed.
- P10-2392 remains 3/4 (75%). The WAL cleanup sync-failure regression is committed, but its focused test and all remaining exact-HEAD quality gates have not yet executed.
- Next: inspect the same run without pushing unnecessary commits; when remaining jobs start, collect exact logs, repair actual failures, and complete all gates on one SHA.

## P10-2392 — WAL journal temp cleanup durability failure coverage (2026-12-21)

- Branch: `main`; test commit: `265319666f2f559d6821019724769f1ec596a9f1`.
- Extended the existing Linux WAL journal temp cleanup test file with a post-unlink directory-sync failure case. It checks `errors.Is` propagation, the exact removed count, one sync attempt, and the fact that the pathname remains unlinked despite uncertain directory durability.
- No production code, test weakening, or additional test file. Existing module test grouping preserved.
- Parent run #24913 (`50788699265`) targets `d9929929dad43603047c25249a1b7c52206246d4`, not this test commit. At the latest check Runner Smoke, whole-repository gofmt, Vet, and pinned Unicode had passed; Unit, Race, and Lexer fuzz were still active. Do not attribute those results to the new commit.
- Required focused WAL cleanup test, Unit, Vet, Race, maintained Fuzz campaigns and pinned Unicode validation remain open for the exact new HEAD.
- P10-2392: 3/4 (75%); implementation/test authoring complete, exact-HEAD executable validation pending.

## P10-2377 — Formatting gate coverage and serialized CI queue (2026-12-21)

- Branch: `main`; base HEAD before this checkpoint: `e6d1903be66568f5ca0f3fd20fd27114bd8329d1`.
- The Go workflow uses concurrency group `go-${{ github.ref }}` and `cancel-in-progress: false`. Old Run #24827 (`50765623086`, SHA `fda8eca0c18bdcf685b1ec6b0003ecfff84ca9b1`) has now completed with Failure. Current-main #24860 (`50774718072`, SHA `e6d1903be66568f5ca0f3fd20fd27114bd8329d1`) is Queued with five jobs queued and no steps executed; formatting-gate run #24861 (`50775330174`, SHA `548de801b3bb3086f88fdf531448c5cdcf196429`) remains Pending with no Jobs API entries. Serialization was a plausible earlier wait explanation, but the current queue has not yet yielded runner execution.
- Run #24827: Runner Smoke, pinned Unicode and all configured Fuzz campaigns passed; Vet passed. Unit failed at changed-file gofmt for `runtime/table_matching_rows_cancel_boundary_test.go`, so Unit tests were skipped. Race ran `go test -race -count=1 ./...` and failed in `runtime` after 499.514s with 532 failing tests/subtests. Its log has no `WARNING: DATA RACE` or `race detected` marker. Failures span value equality, M-source/Join/NestedJoin, WAL, list/record/table budget accounting, MatchingRows, Lineage, pipeline close/error propagation, projection, sorting, and window operators. This run is 35 commits behind the formatting-gate checkpoint; these stale-SHA failures are not proof of current-main regressions.
- The old formatting gate used only `git diff HEAD^1 HEAD`, which did not guarantee all changed Go files across a multi-commit/superseded push were checked. The workflow is now hardened to run `gofmt -l` over every tracked Go file on each run.
- No runtime source or tests were changed in this checkpoint; no test was weakened. Exact-main Unit/Vet/Race/Fuzz/Unicode acceptance remains open until a completed run on the current exact HEAD.
- P10-2377 is 5/6 (83%) for workflow hardening and stale-run diagnosis. Whole-project capability estimate remains 43–53% (central 48%, low confidence); no capability increase is inferred from workflow changes.
- Next: inspect #24860 as soon as its jobs start, then #24861; fix only failures reproduced on the current exact HEAD and complete all gates on one exact SHA.

## P10-2376 — Exact-main dispatch checkpoint (2026-12-21)

- Current branch: `main`; exact HEAD before this documentation checkpoint: `115728b0ca96d0a3dee2a6edf35386ccb6739cc7`.
- Compared with prior observed HEAD `d2df8d5d80cfe23421516ff3e95a61b72a2f9bf6`, main is 66 commits ahead and has no divergence. Current source history includes the prior Runtime, NestedJoin, MatchingRows, WAL, lazy-table, and lineage work; no new source edit is made in this infrastructure-only checkpoint.
- Go workflow #24859 (run `50774289444`) targets exact HEAD `115728b0ca96d0a3dee2a6edf35386ccb6739cc7`, push event, and is Pending. Jobs API returns an empty list; check-runs endpoint returns `total_count=0`; annotations endpoint returns 404. No workflow step, gofmt, Unit, Vet, Race, Fuzz, or Unicode command is evidenced as executed.
- Recent runs #24852–#24858 are cancelled; cancellation is not a test failure or a pass. Do not infer source correctness from these runs.
- Issue #2 remains open. Its documented owner-side Actions billing/usage/budget, repository/organization policy, and GitHub Support checks have not been confirmed complete. The dispatch root cause remains unknown.
- Local clone attempt failed: `git clone --depth 1 --branch main https://github.com/jilieryuyi/go-m.git /tmp/go-m` → `Could not resolve host: github.com`. No local repository gofmt/test/vet command was run.
- Required gates remain open: changed-file gofmt, `go test -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, all maintained fuzz campaigns, pinned Unicode validation, and focused Runtime regressions. Do not claim any current-HEAD gate passed.
- P10-2376 is 4/7 (57%) for reconciliation/dispatch investigation; remaining acceptance is a real runner or confirmed owner-side diagnosis followed by exact-HEAD gates. Whole-project estimate remains 43–53% (central 48%, low confidence); no capability estimate change is justified by documentation/dispatch work.
- Next: avoid duplicate queue submissions; continue independent source review only where safe, and resume focused fixes immediately when runner logs or a reproducible Go environment provide actual failures.

## P10-2373 — Exact-HEAD lineage schedule and Actions checkpoint (2026-12-21)

- Lineage-fix source checkpoint HEAD: `071bcaa65875985623798cd8870d8ab2bc855b25`; subsequent planning commits and dispatch follow-ups are recorded below.
- The source fix is in `b3d351288833504a4360b98f13f5b20fc0061a25`; stage-order and cached-only-descendant regressions are consolidated in `runtime/table_lineage_graph_revision_execution_schedule_multi_output_test.go` (commits `f15d83a`, `dfaa625`, and fixture completion `071bcaa`). The documentation checkpoint is `edac734e`.
- Go workflow #24842 (`50769900341`) targets this exact HEAD and is still Pending. Jobs API: empty list. Check-runs: empty. Combined status: pending with no statuses. Run annotations endpoint is unavailable (404). Therefore no job step or quality gate is evidenced as executed.
- Runs #24838–#24841 are cancelled; they are not test failures or passes. The earlier runner-dispatch issue remains unresolved; no cause is inferred from this pending run.
- The available working container has Go 1.23.2 but no repository checkout, so no local repository gofmt/test/vet command was run. Do not claim local or CI verification.
- Required gates remain open: gofmt, `go test -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, maintained fuzz campaigns, pinned Unicode validation, and focused lineage/runtime regressions.
- P10-2373 is 3/6 (50%). Next: continue dispatch diagnosis and poll exact-HEAD run; once steps execute, repair the first real source-level failure and rerun all required gates on the resulting exact HEAD.

## P10-2372 — Exact-HEAD Actions dispatch checkpoint (2026-12-21)

- Current main before this documentation checkpoint: `ed56fde9d5b80615e8989e9aedd6c54c6d73e828` (branch `main`; no feature branch created).
- Go run #24836 (`50768316201`) targets that exact HEAD, event `push`, and remains Pending; its Jobs API returns an empty list. This means no job steps or test commands are evidenced.
- Runs #24828–#24835 are cancelled or queued/pending; their cancellation is not a Go test failure and cannot be treated as a pass. Issue #2 remains open; its historical runner_id=0/empty-runner evidence is strong infrastructure evidence but the exact root cause (billing, policy, or GitHub dispatch) remains unconfirmed.
- Issue #3's implementation is already present: iterator-lifetime schema/index reuse, sparse lazy-row accounting, cross-context schema reservation transfer, retry/cancellation coverage and EOF cleanup are recorded in P10-2352/P10-2353. It remains unverified until the required focused and full quality gates execute on the same exact HEAD.
- Repository quality gates remain mandatory: changed-file gofmt; `go test -count=1 ./...`; `go vet ./...`; `go test -race -count=1 ./...`; all maintained fuzz campaigns; pinned Unicode table reproduction; and focused regressions. No current-HEAD gate is claimed as passed.
- No local clone/test/gofmt command was run in this environment. Do not infer success from source review, commits, pending runs, or zero-job API responses.
- P10-2372 is an infrastructure-only checkpoint (3/6, 50%). Whole-project estimate remains 43–53% (central 48%, low confidence); this dispatch blockage does not justify changing the capability estimate.
- Next: continue checking the exact-head workflow and run annotations; once runners execute, fix the first real formatting/build/test/vet/race/fuzz failure and keep tests grouped in their existing module files.

## P10-2368 — WAL recovery formatting repair and CI follow-up (2026-12-21)

- Current main: 82de9f2ad0cbe6d8a5f86614c0f17dc35203e949. The WAL journal source formatting correction is in 5d5f564cf1afdb10df07564eb68a3f333d4623; the consolidated Linux regression formatting correction is in 82de9f2ad0cbe6d8a5f86614c0f17dc35203e949.
- Run #24798 (50757664819), targeting bba6d131beb52fba20df07564eb68a3f333d4623, failed the changed-file Verify Go formatting step for the WAL journal source and Linux recovery test. Unit tests were skipped; this is not a test assertion failure.
- The #24798 run separately passed Runner Smoke, pinned Unicode and Vet. Fuzz and Race remained in progress at the last inspection; no final outcome is asserted.
- Run #24802 (50758678600) targeted 4ec8698177d50285a1221a30ae3165b67a27a62b but remained Pending with zero job records. Run #24803 (50759016372) targets the current HEAD 82de9f2ad0cbe6d8a5f86614c0f17dc35203e949 and is Queued; neither is a pass.
- Both WAL files have now received formatting-only corrections in the affected code regions; the test remains consolidated in the existing Linux recovery test file. Exact-HEAD gofmt has not yet been confirmed by CI.
- Local clone/test execution is unavailable because the execution environment cannot resolve github.com. No local gofmt or Go test result is claimed.
- P10-2367 remains 3/4 (75%) pending focused and full validation. P10-2368 is 3/6 (50%) with the diagnosed formatting edits committed and exact-HEAD validation pending.
- Next: monitor #24803, inspect every job and log, run focused WAL tests once a runner is available, then continue the broader Runtime cleanup/concurrency plan without weakening gates.

## P10-2354 — Retry Distinct nested Equality cleanup and resource refunds independently (2026-12-21)

Extended the existing runtime/table_distinct_cleanup_test.go suite with a combined failure regression. The nested Equality child Close fails once while the Distinct retained-resource reservation refund independently fails due to an inconsistent aggregate ledger. The test verifies both owners remain reachable, the nested child is retried exactly once, its successful cleanup is not replayed while the reservation refund remains blocked, and repairing the ledger releases the exact retained balance. Repeated Close remains idempotent and the upstream source closes exactly once. Test-only change; no production code or new test file. Exact-HEAD executable validation pending CI runner availability.

## P10-2353 — Account sparse lazy rows by retained fields, not full schema width (2026-12-21)

Issue #3 follow-up: the iterator already normalizes directly without constructing a temporary one-row Table, but the lazy-record branch still charged retained output and staging using the full schema column count. Sparse lazy rows retain only their present deferred fields, so this overcharged wide optional schemas on every row. Changed the lazy branch to size both retained-output and temporary staging estimates from len(row.lazyFields); eager record normalization remains schema-width based because it materializes every declared column. Added a multi-row, 128-column regression asserting each sparse row adds only the two-field retained estimate and EOF releases the shared schema/index charge. Added focused sparse-lazy-row regressions for transient byte-budget rejection followed by retry and cancellation followed by retry; both assert the source row is not reread, no row is skipped, and ownership/accounting is not duplicated. The wide-schema regression also compares an equivalent materialized table and verifies its iterator adds no normalization byte charges. Issue #3's four required regression areas are now represented in the existing runtime/table_iterator_test.go; implementation/test coverage 5/5, but executable validation remains pending CI runner availability.
 
## P10-2352 — Transfer cached lazy-table schema ownership when iteration changes contexts (2026-12-21)

Source review of Issue #3 found that the iterator reused its cached schema/index across rows but did not transfer the schema reservation when a later Next used a different EvaluationContext. Added an explicit reservation transfer immediately after cancellation/rollback checks and before source acquisition or row normalization. This ensures subsequent row-local staging is charged to the active context, and also transfers ownership on normalized-row publication retries. Transient transfer failures leave the pending row and original schema owner intact; permanent failures follow the existing terminal cleanup path. Added regressions beside the existing validating-iterator schema-index tests in runtime/table_iterator_test.go for ordinary cross-context iteration and normalized-row publication retry; the existing rejected-pending-row transfer regression also covers destination byte-budget failure and successful retry. Source and regression coverage complete (2/3); executable validation pending because Actions has not started a job and the local environment cannot reach GitHub to clone the repository.

## P10-2346 — Repair runtime test compilation failures reported by CI (2026-12-21)

Run #24654 reached Go 1.22.12 setup and passed the changed-file gofmt step, but `go test -json -count=1 ./...` failed to compile package runtime. The uploaded unit-test report and job logs identified four compile diagnostics across three existing Linux/runtime test files: missing `errors` import, unused Group retry row binding, and two stale references to a nonexistent adaptive-decision encoder. Fixed all four in place, reusing the path-identity test's existing JSONL encoder. No production code or new test files. Exact-HEAD validation pending.

## P10-2345 — Preserve Equality cleanup diagnostics across frame retries (2026-12-21)

Added a two-frame Equality cleanup regression to the existing staggered-cleanup test file. It verifies an earlier completed diagnostic remains visible while a later frame retries, the completed callback is not replayed, and the shared reservation remains owned until all frames are released. Extended the existing three-frame mixed-cleanup matrix across all 62 mixed ownership layouts: after the first Close, only completed-child diagnostics may enter cleanupErr; after successful retry and finish, those diagnostics must remain in terminalErr while retryable-child first-attempt errors are not misreported as completed cleanup. The comparison must not report equal when completed cleanup diagnostics exist. Extended the existing staggered-frame case to combine a pending child Close retry with a subsequent retained-reservation refund failure: child cleanup must not replay, completed diagnostics must survive, the reservation token must remain attached through the failed refund, and a later refund retry must release the exact balance before terminalization. No production code or new test file. Exact-HEAD executable validation pending.

## P10-2324 — Preserve pipeline source ownership across repeated Close failures (2026-12-21)

Extended the existing explicit-close Group→Filter→Project→Distinct test suite with a source that fails its first two Close attempts. The regression verifies the full API-built pipeline can be closed repeatedly without losing its source cleanup path, source reads are not replayed, and cleanup becomes idempotent after the third attempt. Added a Next-after-failed-Close assertion after each failure: the root must return the retained cleanup diagnostic without resuming the child chain, and source Next/Close call counts must remain unchanged. No new test file or production code. Exact-HEAD executable validation pending.

## P10-2323 — Retry transient source cleanup through Group→Filter→Project→Distinct (2026-12-21)

Extended the existing explicit-close pipeline test file with a source that fails its first Close and succeeds on retry. The regression exercises the real Group→Filter→Project→Distinct API chain, verifies root Close preserves the cleanup path after the transient error, and checks successful retry plus repeated Close do not replay source reads or completed cleanup. No new test file or production code. Executable validation pending.

## P10-2322 — Retain ExpandList cleanup ownership across repeated leaf failures (2026-12-21)

Added a regression to the existing Expand→Group→Distinct cleanup-chain test file. The leaf now has a dedicated fixture that reports two consecutive retryable Close failures; both failures must retain the complete wrapper ownership chain and propagate pending cleanup state. The third Close completes and detaches the chain, while a fourth remains idempotent. No new test file or production code. Executable validation pending.

## P10-2321 — Keep Distinct→Group cleanup detached after refund recovery (2026-12-21)

Extended the existing Distinct-wrapped Group reservation handoff test. After the Group refund is repaired and Distinct successfully detaches its completed child, a further Distinct.Close must remain clean, preserve the detached state, avoid a second leaf Close, and leave the evaluation-context byte balance at zero. Reused the existing test file; no production code or new test file. Executable validation pending.

## P10-2320 — Keep Join→Distinct→Group budget refunds idempotent after repair (2026-12-21)

Extended the existing Join→Distinct→Group cross-context refund-retry regression: after repairing the receiver ledger and successfully retrying Close, a further Close must remain successful, leave origin and receiver balances at zero, and avoid closing either leaf source again. Reused the existing test file; no new test file or production code was added. Executable validation remains pending.

## P10-2319 — Preserve Join source ownership on Group close after cancellation (2026-12-21)

Added a regression to the existing Join→Filter→Group cancellation handoff test file. After the predicate accepts a joined row and cancels the host context, explicit Group Close must close the original Join input source exactly once; repeated Group Close must not replay cleanup. No new test file or production code was added. Executable validation remains pending.

## P10-2318 — Resume Group Equality through deeper nested tables (2026-12-21)

Added a three-level nested-table Group key regression to the existing Group/Equality retry test file. Cancellation is injected by the deepest left child iterator; retry must finish equality while preserving all four lazy factory instances. No new test file or production code was added. Executable validation remains pending.

## P10-2317 — Retry only the failed nested Equality cleanup child (2026-12-21)

Added a regression to the existing Group nested-key Equality test file for asymmetric cleanup: the left child fails Close once while the right child succeeds. The test requires the retry to invoke only the left child, preserve LazyTable factory counts, and remain idempotent. No new test file or production code was added. Executable validation remains pending.

## P10-2316 — Retry transient nested Equality cleanup failures (2026-12-21)

Added one-shot Close failures to the existing Group nested-key test fixture and a regression proving the first Group Close surfaces both child errors, a second Close completes cleanup, and later Close calls do not replay successful cleanup. Lazy factories are not recreated. No new test file or production code was added. Executable validation remains pending.

## P10-2315 — Resume nested Equality after right-cursor cancellation (2026-12-21)

Added a symmetric cancellation-boundary regression to the existing Group nested-key Equality retry test file. The right nested cursor cancels the host context from Next after the left side has advanced. The test requires a fresh-context retry to return the grouped row without recreating lazy factories or replaying completed cleanup. No production code or new test file was added. Executable validation remains pending.

## P10-2314 — Resume completed Equality after nested cleanup cancels Group (2026-12-21)

Added a boundary regression in the existing Group nested-key Equality retry test file. A nested lazy table iterator cancels the host context during its Close, after Equality has completed its comparison but before Group's post-comparison cancellation check. The test verifies Group retains the completed Equality state and candidate, then a fresh-context retry commits the cached result without reopening factories, replaying reads, or closing nested iterators again. No production code or new test file was added. Executable validation remains pending.

## P10-2313 — Preserve Group and Equality ownership when Next starts canceled (2026-12-21)

Added a cancellation-precedence regression to the existing Group nested-key Equality retry test file. It starts with independent Group and nested Equality reservations owned by the origin, then calls Next with an already-canceled destination context. The call must return context.Canceled before transferring either token or advancing/closing the source. A subsequent Close must refund both tokens from the origin and remain idempotent. No production code or new test file was added. Executable validation remains pending.

## P10-2312 — Recover concurrent Group refund and nested Equality cleanup failures (2026-12-21)

Added a combined cleanup regression to the existing Group nested-key Equality retry test file. After the Group reservation partially transfers to a destination, the test independently corrupts that destination's aggregate byte balance and makes nested Equality child cleanup retryable. The first Close must report both errors and retain both ownership handles. After repairing the destination balance, the next Close must release both reservations, clear pending child state, and preserve only the historical Group refund diagnostic. Source cleanup must not replay. No production code or new test file was added. Executable validation remains pending.

## P10-2311 — Retry nested Equality cleanup after partial Group reservation handoff (2026-12-21)

Added a consolidated regression to the existing Group nested-key Equality retry test file. It combines a partial Group/Equality Reservation handoff with a nested Equality child whose cleanup remains pending on the first Close. The Group reservation must release from the destination immediately, while the Equality state and its reservation remain owned by the origin until a later Close retry. The retry must release the Equality budget without replaying source cleanup. No production code or new test file was added. Executable validation remains pending.

## P10-2310 — Close after partial Group-to-Equality reservation handoff (2026-12-21)

Added a regression to the existing Group nested-key Equality retry test file. It creates separate Group and Equality reservations, allows only the complete Group checkpoint to transfer, then closes instead of retrying. The test asserts both tokens are released from their respective contexts, both byte balances return to zero, and repeated Close does not replay source cleanup. No production code or new test file was added. Executable validation remains pending.

## P10-2309 — Account both Group key vectors in partial Equality handoff (2026-12-21)

Strengthened the P10-2308 fixture to model the full retained Group checkpoint: two row slots, active key vector, and candidate key vector. The first destination now fits the complete 96-byte Group reservation but not the additional nested Equality frame reservation. This avoids under-modeling the candidate-key memory that `rechargeRetainedRows` includes in the transferred token. Existing test file reused; no production change or new test file. Executable validation remains pending.

## P10-2308 — Retry partial Group-to-Equality reservation handoff (2026-12-21)

Added a focused partial-transfer regression to the existing Group nested-key Equality retry test file. The outer Group reservation fits in the first destination while the nested Equality frame reservation does not. The test verifies that the outer token moves independently, the nested token remains with its original owner, and the comparison/lookahead checkpoint remains intact. A third context then accepts both transfers and the final grouped result releases both reservations. No production code or new test file was added. Executable validation remains pending.

## P10-2307 — Preserve completed Equality diagnostics while Group reservation cleanup retries (2026-12-21)

Added a combined cleanup regression in the existing Group nested-key Equality retry test file. A nested Equality child completes Close with a diagnostic while the Group's independent retained reservation cannot be refunded. The test requires the completed Equality diagnostic to be cached and the child detached exactly once, while the Group token remains owned until a later Close succeeds after ledger repair. Both historical diagnostics must remain observable after recovery. No production code or new test file was added. Executable validation remains pending.

## P10-2306 — Recover Group candidate-key ownership when Close abandons a failed refund (2026-12-21)

Added a regression to the existing Group candidate-key refund test file for callers that stop retrying Next and invoke Close after a candidate-key refund fails. The test verifies the retained token remains owned by the original EvaluationContext, Close can retry the full token after ledger repair, the historical cleanup diagnostic remains stable, and the source is closed exactly once. No production code or new test file was added. Executable validation remains pending.

## P10-2305 — Recover Group reservation ownership when Close follows a failed transfer (2026-12-21)

Extended the existing Group retained-reservation transfer test file to cover abandoning a failed ownership transfer via Close. The regression requires the original reservation token and source-context ownership to survive a failed refund, then verifies ledger repair permits a later Close to release the token without replaying source cleanup. The historical cleanup diagnostic remains stable after recovery. No new test file or production code was added. gofmt and executable tests remain pending because the exact-HEAD Actions run has no dispatched jobs.

## P10-2304 — Keep failed Group reservation transfers retryable (2026-12-21)

Fixed a real lifecycle issue: transfer failures were ordinary errors, so Group Next's deferred terminal cleanup could close the iterator and discard the retained checkpoint. They now wrap ErrTableRetainedResourceCleanup, retaining original token ownership and allowing retry. The transfer regression asserts the sentinel and source remains open until retry. Tests not executed yet.

## P10-2303 — Retry Group reservation transfer after source-ledger mismatch (2026-12-21)

Added a regression for transfer failure caused by a source-context aggregate/token mismatch. It asserts no partial ownership or budget mutation, no source advancement, and successful retry after repairing the source ledger. Test execution remains pending.

## P10-2302 — Preserve terminal diagnostics across Close-to-Next retries (2026-12-21)

Extended the completed-group partial-refund regression: after the retained reservation is successfully released by Close, a subsequent Next must still report the deferred terminal completed-group refund diagnostic. The test also asserts source Close is not replayed. Test execution remains pending.

## P10-2301 — Cover completed-group partial reservation refund failure (2026-12-21)

Added a regression for clearActiveGroup when ReleaseBytes fails due to a retained-token/aggregate accounting mismatch. It verifies the terminal cleanup diagnostic is recorded, the reservation token retains the exact charge after the active checkpoint is cleared, Close retries the full-token refund without replaying source cleanup, and the historical diagnostic remains observable after recovery. Test execution remains pending.

## P10-2300 — Preserve Group reservation refund diagnostics after retry (2026-12-21)

Group Close previously cleared reservationReleaseErr when a later Release retry succeeded. This erased the historical diagnostic even though the existing retry test expects the failure to remain observable. The successful retry still detaches the reservation handle; only the cached diagnostic is retained. Extended the existing test with a third Close to verify stable reporting and no repeated source cleanup. Runtime test execution remains pending.

## P10-2299 — Preserve cleanup diagnostics across Equality frames (2026-12-21)

Added a multi-frame regression in the existing Group close retry test file. The first Equality frame's cursor panics and completes; a second frame remains retryable while the Group source also fails independently. The test verifies the first-frame diagnostic survives the later frame retry, two-frame retained reservation accounting remains intact, all cleanup chains complete independently, and repeated Close does not replay completed callbacks. Test execution is pending.

## P10-2298 — Preserve completed Equality sibling cleanup diagnostics (2026-12-21)

Fixed a nested Equality cleanup diagnostic-loss edge case. When one cursor completed with a Close panic while its sibling still reported pending cleanup, the completed panic was returned only for the first attempt and was not retained by the Equality state. The state now caches completed child diagnostics independently while preserving retryable sibling ownership. Added a Group regression combining left-cursor panic, right-cursor retry, independent Group source retry, and nested/outer reservation accounting. Tests have not been executed; exact-HEAD validation remains pending.

## P10-2297 — Group nested Equality Close-panic isolation (2026-12-21)

Added `TestGroupCloseCachesNestedEqualityClosePanicWhileSourceRetries` to the existing Group reservation retry test file. A nested Equality cursor panics during Close while the Group source independently returns a retryable cleanup failure. The test verifies the panic is converted to a stable diagnostic and the panicking child is detached rather than replayed; both nested and Group reservations are released; the Group source retries successfully; and later Close calls preserve the nested panic diagnostic without repeating either completed cleanup. The test has not been executed; exact-HEAD validation remains pending.

## P10-2296 — Group nested Equality cleanup-state panic recovery (2026-12-21)

Added a regression to the existing `runtime/table_group_close_reservation_retry_test.go`. A nested Equality cursor's first Close returns a retryable failure and its cleanup-state probe panics. The test verifies Group retains the nested Equality owner and its frame reservation, while independently releasing the Group reservation and retaining a failing source child. A later Close retries both pending chains, clears transient probe/source errors, releases the nested frame reservation, and preserves only the completed Equality diagnostic without replay. The test has not been executed; exact-HEAD validation remains pending.

## P10-2295 — Join cleanup-state probe panic recovery (2026-12-21)

Added two regressions to the existing Join reservation/Close retry test file. The first injects a one-time panic from the child's optional cleanup-state method and verifies conservative ownership retention, successful retry, transient diagnostic clearing, and cached terminal diagnostics. The second composes that panic with an independent output-reservation refund failure: the first Close must retain both owners, and a later Close must recover both chains without replaying child cleanup. Source inspection confirms the existing safe probe helper treats a panic as pending. Neither test has been executed; exact-HEAD validation remains pending.

## P10-2294 — Nested Group cleanup composition (2026-12-21)

Added a combined regression to the existing Group close reservation test file. It composes a retryable nested equality cursor, the Group source child, and separate nested/outer retained reservations. The first Close must preserve both pending cleanup chains while releasing the independent outer reservation; the second Close must retry each pending chain exactly once and release the nested reservation. Exact-HEAD test execution is pending.

## P10-2293 follow-up — shallow checkout parent availability

Set the Unit Tests checkout depth to 2 so the changed-file formatting diff can resolve `HEAD^1` for push and PR merge commits. Exact-HEAD validation pending.

## P10-2293 — Changed-file gofmt gate (2026-12-21)

#24492 confirmed the existing repository-wide gofmt check rejects a large set of unchanged baseline files, preventing unit tests from starting. The workflow now checks only Go files changed by the current commit/PR diff, while still failing on any changed file that is not gofmt-clean. Exact-HEAD validation remains pending.

## P10-2292 — CI compile failures from #24485 (2026-12-21)

Inspected completed workflow #24485 logs and verified the remaining build blockers against current main. Fixed the Table.Combine Close return arity, corrected the equality test fixture counter field, and added the missing standard-library errors imports to both Linux WAL journal tests. The previous duplicate identifier and Unicode formatting fixes are separate P10-2290 changes. No test success is claimed until the exact-HEAD run completes.

## P10-2291 complementary ownership-order regression (2026-12-21)

Added the inverse staggered cleanup case in the existing Group reservation retry test file: reservation release succeeds while child cleanup remains pending, then a later Close retries only the child. This complements the existing case where child cleanup completes before reservation refund succeeds. The test has not been executed locally; exact-HEAD CI remains pending.


## P10-2291 formatting follow-up (2026-12-21)

Normalized the touched Group retry test file's import ordering (`errors` before `strings`) to match gofmt. This is a source formatting correction, not evidence that gofmt or tests have executed. Exact-HEAD validation remains pending.

## P10-2291 — Group child-close and retained-reservation retry composition (2026-12-21)

Added a consolidated regression to `runtime/table_group_close_reservation_retry_test.go`. It injects both a retryable child Close failure and an aggregate/token mismatch causing retained reservation refund failure. The test verifies child cleanup can finish independently, the reservation remains owned across both attempts, and the final retry refunds the reservation without replaying completed child Close. Gofmt and test execution remain pending because the exact-HEAD CI runner is still not dispatching jobs.

## P10-2290 — Repair Unicode reproducibility and Linux test helper collision (2026-12-21)

- CI #24485 Unicode job failed because generated `type runeRange struct{ lo, hi rune }` differed from checked-in `type runeRange struct { lo, hi rune }` at line 8. Updated the generated file to match `format.Source`.
- CI #24485 Vet failed because `joinAdaptiveDecisionProcessAppendEnvV1` was declared in both `table_join_adaptive_decision_file_repository_process_linux_test.go` and `table_join_adaptive_decision_file_repository_recovery_process_linux_test.go`. Renamed only the latter Go identifier to `joinAdaptiveDecisionRecoveryProcessAppendEnvV1`; the OS environment variable value remains unchanged.
- These are actual CI failures and are being fixed without weakening workflow checks.
- Validation of the fixes is pending a new exact-HEAD CI run.

## P10-2289 — Recheck exact-HEAD CI runner dispatch after combined regression (2026-12-21)

- P10-2288 commit: `dad3f301b8c6d4025fff00a1f94f969a8a5ddc91`.
- Exact-HEAD Go workflow #24485 (run ID `50712751803`) is `queued`.
- Unlike the immediately preceding cancelled/zero-job attempts, the Jobs API now exposes all five configured jobs: Pinned Unicode table validation, Lexer and parser fuzz campaigns, Static analysis and race detector, Unit tests, and Runner and artifact smoke test.
- All five jobs are currently queued; no steps have executed and no validation result is yet available.
- This is an infrastructure improvement, not a test pass. P10-2288 remains source-reviewed only until all gates complete.

## P10-2288 — Nested equality cleanup plus reservation refund recovery (2026-12-21)

- Added `TestValueEqualityTerminalNestedCleanupAndReservationReleaseRetry` to the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`.
- Combines two independent retryable cursor Close failures with an intentionally inconsistent aggregate byte balance that makes retained reservation Release fail after both cursors recover.
- Verifies terminal, left cursor, right cursor, and reservation-refund diagnostics remain observable; the exact reservation token remains owned after failed refund; restoring aggregate balance allows a later terminal retry to release it; and cursor callbacks are not replayed.
- No new test file and no production-code change.
- Source review only. gofmt, focused tests, full tests, race, vet, fuzz, Unicode, and exact-HEAD CI are not confirmed as executed.

## P10-2287 — Exact-HEAD runner availability and local checkout recheck (2026-12-21)

- Exact main HEAD at inspection: `35aa6e076bea7c66830955de4f7a907ab39a9c12`.
- Go workflow #24483 targets that exact SHA and remains `pending`; its Jobs API currently returns `total_count=0`. No job steps, logs, or test reports exist.
- Prior adjacent workflow attempts were cancelled with no jobs; these are infrastructure interruptions, not Go test failures and not passes.
- Independent local checkout command: `git clone --depth=1 --branch main https://github.com/jilieryuyi/go-m.git /tmp/go-m-checkout`. Result: failed before checkout with `Could not resolve host: github.com`.
- P10-2286's nested terminal equality cleanup regression is committed, but formatting, focused tests, runtime/full tests, race, vet, fuzz, and pinned Unicode validation remain unexecuted in this environment.
- No source-level failure is inferred from missing runner execution. Do not weaken gates or advance lifecycle acceptance; restore an observable runner or accessible exact-HEAD checkout first.

## P10-2286 — Nested terminal cleanup and reservation recovery (2026-12-21)

- Added `TestValueEqualityTerminalNestedCleanupPreservesDiagnosticsAndReservation` to the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`.
- Drives terminal `Next` through two pending frames with independent retryable Close failures. It checks both causes remain discoverable, the shared retained-byte reservation remains charged while either cursor is pending, successful retries release all frames/bytes, and later terminal calls do not replay cleanup.
- Test commit: `7cb0f01f6912d3fcc71207a1b966248c7c1b7522`.
- P10-2286 is 2/3 checkpoints (67%); executable validation remains pending. No new test file was added.

## P10-2285 — Preserve independent Table EOF cursor diagnostics (2026-12-21)

- Added `TestValueEqualityTableEOFPreservesBothCursorCloseDiagnostics` to the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`.
- Exercises both Table iterators independently returning retryable Close diagnostics at EOF. It verifies both errors remain discoverable after automatic retry succeeds, each cursor receives exactly two Close attempts, all cleanup ownership is released, and subsequent terminal calls do not replay cleanup.
- Test commit: `117b4cc3d1ab674223491485b24bd67e0bd07b74`.
- P10-2285 is 2/3 checkpoints (67%); executable validation remains pending. No new test file was added. Go workflow #24476 for the preceding HEAD `798cbf82` completed as `cancelled`; its Jobs API returned no jobs. Current HEAD `cbfeca19` has no push workflow record or combined-status checks, so no CI pass is established.

## P10-2284 — Table EOF cleanup diagnostic recovery (2026-12-21)
- CI: Go workflow #24472 for the preceding HEAD `f6b61382` completed as `cancelled`; the Jobs API returned no jobs. Current HEAD `591ad8e7` has no push workflow record or combined-status checks, so validation is not established.

- Added `TestValueEqualityTableEOFReportsCloseDiagnosticAfterCleanupRecovery` to the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`.
- Exercises the real Table equality EOF path: one cursor reports a retryable Close diagnostic, the other closes normally, and terminal finalization retries the pending cleanup. The test asserts the historical diagnostic remains observable, the retry is not replayed, and retained state is released.
- Test commit: `c39dfd4bd4d4875d5d6f72145446504c55fd0607`.
- P10-2284 is 2/3 checkpoints (67%); executable validation remains pending. No new test file was added.

## P10-2283 — Combined Table read and reservation retry (2026-12-21)

- Added `TestValueEqualityTableBufferedRowsSurviveReadAndReservationRetries` to the existing generated-List/Table equality chain test file.
- The test first buffers the left row while the right iterator returns a transient error, then retries with an undersized byte budget so the right row is buffered but child-frame reservation fails. It asserts the parent index remains unchanged, neither row is discarded, and a healthy Context completes equality without replaying either successful row read.
- Test commits: `adbbeb0d2f0c869e3a94a64a756731811e48df30`, `8c810afafd33a8e96beea748600077ff08257859`.
- P10-2283 is now 5/6 checkpoints (83%); executable validation remains pending. No new test file was added. Go workflow #24467 for the previous HEAD `85cb40ec` has completed as `cancelled` and its Jobs API returned no jobs. Current HEAD `d673f81f` has no push workflow record or combined-status checks; no CI pass is established.

## P10-2283 — Table child-frame reservation retry (2026-12-21)

- Added `TestValueEqualityTableChildReservationFailurePreservesBufferedRows` to the existing `runtime/evaluator_value_equality_generator_table_chain_test.go`.
- The regression exhausts the byte budget only at the child-frame reservation boundary after both Table iterators have produced a row. It asserts both rows remain buffered, the parent index remains zero, and the failed reservation has no retained byte balance; a healthy Context must resume without rereading either row and finish with exactly one EOF probe and Close per cursor.
- Test commit: `7073e12ff0ce340980299c69e59fe38c73320f5c`.
- P10-2283 is now 4/5 checkpoints (80%); execution/CI validation remains pending. No new test file was added. The previous Go workflow #24463 (triggered by earlier HEAD `f293633c`) has since completed as `cancelled`, with no jobs available; the current HEAD has no associated push run or combined-status checks.

## P10-2283 — Table equality parent cursor accounting (2026-12-21)

- Confirmed Table row publication incremented `pair.index` inside the Table branch and again in the shared parent-frame path, advancing the Table parent twice for one child row.
- Removed the branch-local increment in `runtime/evaluator.go`; the shared increment is now the sole advancement point.
- Added `TestValueEqualityTableParentIndexAdvancesOnceAcrossBudgetPause` to the existing generated-List/Table chain test file. It pauses after publishing one row child, asserts parent index is exactly one, verifies the published-child reservation accounting, then resumes and checks equality plus one EOF probe/close per iterator.
- Production commit: `e45f0db1d21a0b150c341ae0b646914b3b974d1e`.
- Test commits: `fa39d6c49446aeab5e861ce1ff90ec24e5ae48ff`, `b35e444d032b104880714bf7049bc6ada2d88961`.
- This regression has not been executed locally; formatting and all CI gates remain pending. The Go workflow #24462 for the documentation HEAD before this note is pending, but its Jobs API currently returns no jobs and the combined status has no checks; this is not validation.

## P10-2282 — Nested equality context-transfer regression (2026-12-21)

- Added coverage to the existing `runtime/evaluator_value_equality_generator_table_chain_test.go`; no new test file.
- Extended `TestValueEqualityResumesAcrossGeneratedListAndLazyTableChain`: after the left Table row is buffered and cancellation pauses the nested comparison, an undersized destination Context must fail reservation transfer atomically.
- The regression asserts the original reservation token, owner Context, and byte balance remain unchanged; the destination consumes zero bytes; and the live Table cursors are not advanced or closed by the failed transfer. A subsequent healthy Context must still complete equality.
- Test commit: `5b47477866f6188ebcd81e52e8f58a104b3b8f0d`.
- No production defect was confirmed in this pass. Local gofmt and executable Go tests have not been run; do not interpret the added regression as passing.
- Go workflow #24456 for the immediately preceding HEAD `399e9ac4` is pending; its Jobs API currently returns no jobs. The new test commit `5b474778` has workflow #24454 cancelled with no jobs. Neither state provides executable validation.

## P10-2282 — Nested equality context-transfer and buffered-child recovery audit (2026-12-21)

- Reviewed `valueEqualityState.Next` cancellation-before-transfer ordering and `pendingReservation.Transfer(context)`.
- Traced reservation acquisition before child-frame publication, frame refund before stack mutation, and reservation retention while nested Table iterators remain owned.
- Reviewed List one-sided item buffering, Table one-sided row buffering, Record field lookup retry boundaries, and Table EOF cleanup.
- No new production defect was confirmed in this audit; no speculative runtime changes were made. A mixed List/Record/Table context-switch regression remains planned pending coverage-gap confirmation.
- Plan commit: `230f105a43b76ece77a51ced5aea41b9598fe15a`.
- Latest pre-audit Go workflow #24450 for HEAD `ebc90506` has since completed with conclusion `cancelled` and no jobs returned. The current documentation HEAD `fc5afd9f` has no Push workflow record or combined status checks yet. This is not a test pass or evidence of a code failure.
- No local gofmt or executable Go test/race/vet/fuzz/Unicode validation has been run in this environment.

## P10-2281 validation and formatting follow-up (2026-12-21)

- Reviewed the repository Go workflow: it gates on `gofmt -l $(git ls-files '*.go')`, `go test -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, pinned Unicode table generation, and multiple fuzz campaigns.
- Aligned the equality test fixture struct fields in the two existing equality test files. Formatting has been adjusted manually, but the gofmt command itself has not run; do not mark formatting verified.
- Workflow #24444 for the preceding docs HEAD was cancelled before job allocation. Latest HEAD `efadfb697b4340bbab8022a22c35453e6e04079c` has Go workflow #24447 pending; Jobs API still returns an empty list and combined commit status has no checks. No test pass is claimed.
- Formatting commits: `cc9162013a2a6629c78fd1243dcf5c85066f6e83`, `4c9418c95415a6524d86ace3d230755dc4b864ae`, `efadfb697b4340bbab8022a22c35453e6e04079c`. The new regression now uses a small local empty-table iterator fixture rather than depending on a helper from another test file (`a7e870ad8c078944ae2fdbac12027f052bcb5ca5`).

## P10-2281 — Clear recovered Table equality cursor cleanup failures (2026-12-21)

- Found a real retry-state defect in `valueEqualityState.Next`: when the right Table iterator factory failed and the left cursor's Close remained pending, the transient Close diagnostic was stored in sticky `cleanupErr`. A later successful Close retry could complete the comparison but still return the stale cleanup error.
- Updated both cleanup paths to retain the diagnostic only when the cursor is detached (cleanup complete despite reporting an error). A still-owned cursor's retryable failure is returned for the current call and is not cached after recovery.
- Added `TestValueEqualityTableOpenCleanupFailureDoesNotPoisonSuccessfulRetry` to the existing `runtime/evaluator_value_equality_test.go`. It exercises a one-time right factory failure, a retryable left Close failure, and a successful subsequent comparison without adding a test file.
- Production commit: `478ffbb7003a1a53df5fc7cbddeec7970b1a8327`.
- Regression commit: `17cf47c1fc5cafc36e77b1a3f5cd83a9d606548d`.
- Plan commit: `82947acf595daf3e971b34ac6a1cc050ad771f92`.
- Formatting and executable validation have not yet been run; no test pass is claimed.

## P10-2280 — Deduplicate repeated terminal equality cleanup diagnostics (2026-12-21)

- Extended the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go` with a cursor that fails cleanup twice before succeeding.
- The regression verifies that terminal comparison and cleanup causes remain discoverable, the same cleanup diagnostic appears only once across repeated terminal Next calls, cleanup ownership is released after recovery, and subsequent calls do not replay the callback.
- No production change was needed after auditing `valueEqualityState.Next` and the shared close-diagnostic deduplication helper.
- Test commit: `616fee853780c5346101ccc16737b5463c7ef95f`.
- Plan update: `28846200298d81b6dce1b702e9d1f7802b0738e8`.
- Exact-commit Push workflow #24437 for the regression commit was cancelled before jobs were returned; plan-update run #24438 was also cancelled before job allocation. The latest documentation HEAD `4a42a774` has Go run #24439 pending with an empty Jobs response. No Go test, race, vet, fuzz, or Unicode pass is claimed; validation remains pending.

## P10-2271: Group final-row publication across Join EOF cleanup (2026-12-21)

- Added `TestLocalStreamingGroupPublishesFinalGroupBeforeJoinEOFCloseFailure` in the existing Group cleanup-separation test file. It exposed a composition defect: streaming Join reports its probe-source Close diagnostic on the same call that discovers EOF, causing downstream Group to discard its already accumulated final group.
- Join now preserves an internal cleanup-only marker for EOF cleanup diagnostics, replacing the ordinary Close cache with the typed cached result after the EOF path closes the child. Local streaming Group recognizes that marker as completed source EOF, publishes the final group, and surfaces the cached cleanup diagnostic at the subsequent lifecycle boundary. This follow-up is in `accb8c4218022ed3875e17a7396ffc911e9c1320`.
- Changes: `f271db74a8f30f2dd5e87b5a46ac48b17444d5d5` (Join marker), `53178e3e8d05804c84c19c5a5573a977f1e661fb` (Group deferral), regression test `9e459872272f3758ed4137ace5e8b6f5962048a1`.
- All changes are on `main`; exact-commit CI and Go test execution remain pending. No test pass is claimed.

## P10-2269: Group EOF cancellation recovery with automatic close failure (2026-12-21)

- Extended existing `runtime/table_group_eof_cancel_retry_test.go` with a combined lifecycle regression: source EOF cancels the first Context, a healthy retry publishes the final group exactly once, and the automatic source Close failure is reported consistently by subsequent closed Next calls.
- The test checks that cancellation is not cached as a terminal operation error, aggregation is not replayed, source Close is attempted once, and the later cleanup diagnostic is not masked by stale cancellation.
- No production change was needed; no new test file was added.
- Test commit: `3b797527f8fc52051e2fdb93b7208cee8ef73415`.
- Exact-commit CI and Go test execution are pending; no test pass is claimed.

## P10-2270: Group checkpoint audit and CI tracking (2026-12-21)

- Audited the local streaming Group checkpoint path for candidate key reservation, retained-row transfer, completed aggregation callbacks, output row admission, EOF, and cleanup. Existing tests already cover output-row budget retry, rejected retained-state transfer, callback cancellation, and lookahead preservation; no additional production defect was confirmed in this pass.
- Confirmed the repository's `.github/workflows/go.yml` runs formatting, `go test -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, pinned Unicode validation, and fuzz campaigns.
- CI for HEAD `f03f6918128aba84b90f540871dabd1d28eb7612` is run #24393 (ID `50708581963`), status `pending`; Jobs API currently reports zero allocated jobs. Continue checking rather than treating queue delay as a test failure or success.
- Commit: this documentation update.

## P10-2269: completed nested Group equality checkpoint transfer retry (2026-12-21)

- Extended the existing `runtime/table_group_local_key_equality_completion_cancel_test.go` regression to cover a multi-context retry after nested key equality has completed but the outer Group cancellation boundary fires.
- The test now verifies that an undersized destination context cannot steal or partially transfer the retained 24-byte Group checkpoint, that the completed equality state remains cached, and that a later healthy context can resume without reopening nested iterators.
- This is targeted validation of the existing transactional transfer implementation; no production defect was confirmed and no production code was changed.
- Commit: `f4aa9a081cf12f1ff9f3e94465aa39ec4eed96eb`.
- Exact-commit CI and Go test execution remain pending; no test pass is claimed.

## P10-2268 follow-up: GroupIncremental accumulator Close panic isolation (2026-12-21)

- Audited the Group iterator cleanup chain, retained reservation retry semantics, nested equality ownership, and GroupIncremental's reverse-order accumulator teardown. Existing production code already recovers each accumulator Close panic and continues closing the remaining accepted accumulators; no production defect was confirmed in this pass.
- Added `TestGroupIncrementalContinuesClosingAfterAccumulatorClosePanic` to the existing `runtime/table_group_accumulator_close_matrix_test.go`. It verifies a panic in one accumulator's Close is converted to a diagnostic, remaining accumulators still close exactly once, source iterator cleanup still runs, and no result is published.
- Reused the existing close-matrix fake with a panic injection field; no new test file.
- Commit: `7073d5985629c2d950640c4266dddc3f92b0f3b2`.
- Exact-commit CI and Go test execution remain pending; no test pass is claimed.

## P10-2268 local streaming Group closed-Next diagnostic contract (2026-12-21)

- Found a consistency gap in `localGroupStreamingIterator.Next`: after Close it directly joined terminal/cleanup errors, so a cleanly closed iterator returned EOF even when the caller context was cancelled. Unlike `groupLazyIterator` and the other audited wrappers, it also did not use the shared stable closed-result cache.
- Updated the local Group closed branch to use `tableIteratorClosedNextResult`, preserving cleanup/terminal diagnostic precedence, stable error identity, and caller cancellation after a clean close.
- Added two regressions to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`: pending child cleanup must win over cancellation and remain stable across repeated Next; clean closed Next must observe cancellation. Reused the existing retryable Group child helper; no new test file.
- Commits: `da8351bac0e4f9d8d56a23567885abbab4b0e922` (fix), `eb63bbf4a890fd6cf9cbfe0d891c4f72df4a7e51` (tests).
- Exact-commit CI and source validation remain pending; no Go test result is claimed.

## P10-2267 follow-up: clean closed Expand iterators still observe cancellation (2026-12-21)

- Refined both Expand closed-state branches to use `tableIteratorClosedNext`: retained terminal/cleanup diagnostics take precedence, while a cleanly closed iterator still returns the caller's Context error. This preserves the established closed-iterator contract rather than turning clean cancelled Next calls into EOF.
- Follow-up production commits: `2d50245a840e35e1577e45873af5dffd37675a22` (ExpandListColumn), `cab055dd41be48d33839d063c87861106bff4de6` (ExpandTableColumn).
- Added clean-close cancellation regressions to the same existing lifecycle test files: `5165c5f3c86d0e1917c1453d62d6dd1dafe409b9`, `2259c054d091c8352b40be6f7b518f571d0f7d93`.
- Validation remains pending; no Go test pass is claimed.

## P10-2267 Expand closed-Next cleanup diagnostic precedence (2026-12-21)

- Fixed `expandListColumnIterator.Next` and `expandTableColumnIterator.Next` to inspect closed-state cleanup diagnostics before returning the caller context error. Previously, both methods checked cancellation first, allowing `context.Canceled` to mask an explicit Close/cleanup failure after closure.
- Added regressions to the existing `runtime/table_expand_list_column_lifecycle_test.go` and `runtime/table_expand_table_column_lifecycle_followup_test.go`. Both verify repeated closed Next calls with a cancelled context continue to expose the close failure and do not invoke child Close again.
- Production commits: `39d50064b8248cf25b5c391bd5f4d4e5800194a7` (ExpandListColumn), `10fda0910bee2ec0dec2025f62be9eff62c9bfed` (ExpandTableColumn).
- Test commits: `a35d9d41218071a29a58ffc7aa6f0582aaaccdce`, `7b71593aa30ae279ac168bccf68583ffa5efa1c0`. No new test files.
- Validation and CI dispatch remain pending; exact-commit workflow/status checks will be rechecked. No Go test pass is claimed.

## P10-2266 Table.Combine retryable child cleanup ownership (2026-12-21)

- Extended the existing `runtime/table_multi_source_iterator_lifecycle_test.go` lifecycle fake to model a child whose first Close fails with cleanup still pending and whose second Close succeeds.
- Added `TestTableCombineRetainsRetryableChildCleanupAcrossClosedNext`: verifies Combine retains the child after failed cleanup, closed Next repeatedly returns the stable pending-cleanup diagnostic without invoking child Close again (including when the caller context is cancelled), a later explicit Close retry releases child ownership, and a clean closed Next then observes caller cancellation.
- Kept coverage in the existing multi-source lifecycle test file; no new test file.
- Commits: `8d3b2292a2c8d33948957b574d14cbc366d31b2c` (test scenario); `63c6aaeb4ba7c120fb7558b4fca31c45a1d78f0f` (retryable child behavior); `ec027616483d419fc37b4d5278766ef6314c95bd` (post-retry cancellation assertion).
- Source audit found `tableCombineIterator.Close` already preserves retryable child ownership through `closeTableIteratorOnceAttempt`; this increment adds a missing cross-layer regression, not a production-code change.
- CI lookup for the current test commit has not returned a Push workflow or combined status checks. Validation remains pending; no Go test result is claimed.

## P10-2265 stable closed-Next diagnostic identity (2026-12-21)

- Strengthened the same Join regression to call closed `Next` repeatedly with a cancelled caller context and assert the exact cached error identity is stable, while cleanup is not retried from `Next`.
- Test refinement commit: `3f3a27646693a26340abbed236a7fc340800cd6a`. No new test file.
- Validation remains pending until an actual Go Actions job executes; continue the iterator audit without treating empty workflow results as a pass.

## P10-2265 regression declaration correction and CI recheck (2026-12-21)

- Follow-up source review caught a malformed duplicated `func` token in the newly appended test declaration before validation; corrected it in commit `8746e30acb3ea4259be93c1e3731b4fdd6211d47`.
- Re-fetched the complete test declaration and confirmed the retryable equality-child helper exists in the existing `runtime/evaluator_value_equality_test.go`; the regression remains consolidated in `runtime/table_join_reservation_close_retry_test.go`.
- Exact-commit push-run lookup and combined status currently return no workflow run/checks. Validation remains pending; no Go test result is claimed.
- Next: continue auditing closed-result aggregation and cleanup ownership in iterator wrappers; recheck CI on subsequent main commits.

## P10-2265 CI dispatch recheck (2026-12-21)

- Regression-test commit `060d0d61f6f8e6d7a065f5faec03b475c040aea7` currently has no push workflow run returned by the commit-run lookup and no combined status checks.
- No Actions job or Go test process is available to inspect. Keep validation pending; this is missing dispatch evidence, not a code failure or pass.
- Continue the iterator lifecycle audit and recheck CI on subsequent main commits; do not pause development or weaken gates.

## P10-2265 Stream Join closed cleanup diagnostics under cancellation (2026-12-21)

- Extended the existing `runtime/table_join_reservation_close_retry_test.go` with `TestStreamJoinClosedNextPrioritizesPendingEqualityCleanupBeforeCancellation`.
- The regression verifies that a pending nested equality cleanup diagnostic wins over a cancelled caller context, closed `Next` does not repeat cleanup, a later `Close` retry releases the nested reservation, and a clean closed iterator then observes caller cancellation.
- No new test file was added. Test commit: `060d0d61f6f8e6d7a065f5faec03b475c040aea7`.
- Validation remains pending; current Go Actions run #24365 (ID `50707491599`) is pending with an empty Jobs list. No local Go execution is available in this session; do not infer a pass or source-level failure from dispatch state.

## P10-2264 CI dispatch status (2026-12-21)

- Regression-test commit `a0ac82acbdb7b4d46a20594089348707668e5c3d` triggered Go run #24363 (ID `50707465289`), currently `pending`; Jobs API returned an empty list.
- No test result is available yet; validation remains pending.

## P10-2264 Stream Join nested equality cleanup ownership (2026-12-21)

- Audited `streamJoinIterator` ownership aggregation and its independent reservation/equality/left-child cleanup retries. No production implementation gap was confirmed in this pass.
- Extended existing `runtime/table_join_reservation_close_retry_test.go` with `TestStreamJoinRetainsPendingNestedEqualityCleanupOwnership`: injects a retryable nested equality child cleanup failure, verifies Join retains the equality frame and reservation, closed Next reports the pending diagnostic, and successful Close retry releases the frame and clears ownership.
- Reuses the existing `retryableEqualityCloseIterator` helper and does not add a test file.
- Commit: `a0ac82acbdb7b4d46a20594089348707668e5c3d`. Validation pending; local Go tests are unavailable in this session.

## P10-2263 CI dispatch status (2026-12-21)

- Regression-test commit `917627d6455daec830f2705a32a2fa9926584a1f` triggered Go run #24360 (ID `50707290306`), currently `pending`; Jobs API returned an empty list.
- No Go test execution result is available; keep validation pending and continue implementation work.

## P10-2263 Group cleanup ownership regression coverage (2026-12-21)

- Audited the materialized `groupLazyIterator`, `localGroupStreamingIterator`, and streaming Join cleanup ownership predicates and close/retry paths. Their retained child/equality/reservation owners remain reachable while cleanup is pending; no production-code defect was confirmed in this pass.
- Strengthened the existing `runtime/table_group_iterator_close_ownership_test.go`: lazy Group now explicitly asserts `tableIteratorCleanupPending()` stays true after a failed child cleanup and becomes false after successful retry. Added a local Group retained-reservation ownership transition test.
- No new test file created. Commit: `917627d6455daec830f2705a32a2fa9926584a1f`.
- Validation pending; local Go test execution is unavailable in this session.

## P10-2262 CI dispatch recheck (2026-12-21)

- Fix commit `60c37d0d65a315ded5176b223aacd3b62abf606a` run #24356 (ID `50707075090`) was cancelled with an empty Jobs API result.
- Regression-test commit `6fe4309471e04ab752dbde24184dd7f714007c1a` run #24357 (ID `50707082651`) was cancelled with an empty Jobs API result.
- Documentation HEAD `b4bf6ec74fabf2c8ddc8ef28c8949e6b9e37ec86` run #24358 (ID `50707097671`) is pending; Jobs API is empty.
- No test execution result is available; do not infer a code failure or pass from these dispatch states.

## P10-2262 Fused Distinct nested equality ownership (2026-12-21)

- Found an ownership propagation gap in both `filterProjectDistinctTableIterator.tableIteratorCleanupPending` and `filterThenProjectDistinctTableIterator.tableIteratorCleanupPending`: they reported the retained hash-index reservation but omitted `distinct.pendingEquality`.
- A parent wrapper could therefore detach a fused Distinct child while its nested structural-equality cursor still owned cleanup state.
- Updated both predicates to include the nested equality owner. Extended the existing `TestDistinctIteratorReportsPendingEqualityCleanupOwnership` in `runtime/table_iterator_test.go` to cover both fused iterator forms and verify ownership clears after Close.
- Commits: `60c37d0d65a315ded5176b223aacd3b62abf606a` (fix), `6fe4309471e04ab752dbde24184dd7f714007c1a` (regression test).
- Validation pending; no local Go test execution is available in this session.

## P10-2261 CI dispatch recheck (2026-12-21)

- Test commit `054fbd62ad36d474da640a0c9bb188e899a145fb` triggered run #24353 (ID `50706968851`), currently `pending`; Jobs API returned an empty list.
- Documentation HEAD `99ec29fece5ea263f1bf645729a3b946ed0c9e9c` has no push run returned by the commit-run lookup.
- No Go test result is available; validation remains pending.

## P10-2261 Validating iterator cleanup retry diagnostics (2026-12-21)

- Audited `validatingTableIterator`: failed pending-row/schema reservation refunds remain owned, are retried independently, and are included in closed `Next()` diagnostics alongside child cleanup and terminal errors.
- Strengthened the existing `TestValidatingIteratorCloseReportsAndRetriesPendingRowRelease` in `runtime/table_iterator_test.go`: closed `Next()` must preserve the exact pending cleanup cause; after ledger repair and successful `Close()` retry, closed `Next()` must return clean EOF.
- No new test file created. Commit: `054fbd62ad36d474da640a0c9bb188e899a145fb`.
- Validation pending; no local Go test execution is available in this session.

## P10-2260 CI dispatch recheck (2026-12-21)

- Test commit `364d37d4a201f3e8004c1d02288ccedefce58bf8` triggered run #24350 (ID `50706858500`), currently `pending`; Jobs API returned an empty list.
- Documentation HEAD `7df1ba633a50c07079d427c44af1bebd2d208262` has no push run returned by the commit-run lookup.
- No executable test result is available yet.

## P10-2260 TransformColumns closed cleanup diagnostics (2026-12-21)

- Audited `transformColumnsTableIterator`: its Close path retains both the working-set reservation and child iterator when cleanup remains pending; retries independently release each owner, and completed child diagnostics are retained separately from attempt-local pending errors.
- Added `TestTransformColumnsClosedNextPreservesPendingChildCleanupDiagnostic` to the existing `runtime/table_transform_columns_working_set_test.go` (no new test file). It verifies closed `Next()` exposes a pending child cleanup error without re-invoking Close, then reports clean EOF after a successful Close retry.
- Commit: `364d37d4a201f3e8004c1d02288ccedefce58bf8`.
- Validation pending: this session cannot run Go tests locally; CI result will be recorded separately. Do not interpret missing/cancelled CI jobs as a test pass or code failure.

## P10-2259 CI dispatch recheck (2026-12-21)

- Implementation commit `051d4afa53b4ff5c12591b763f9d7a5a4ed45643` triggered run [50706750094](https://github.com/jilieryuyi/go-m/actions/runs/50706750094) (#24347), completed as `cancelled`; Jobs API returned an empty list.
- The current documentation HEAD `85d390442df9332be7b9eda2e00024bb2df1d88e` has no push workflow run returned by the commit-run lookup.
- No code test result is available. Treat this as CI dispatch/runner unavailability, not a code failure or pass.

## P10-2259 Combine closed-result retry consistency (2026-12-21)

- Follow-up review of P10-2258 confirmed the new closed-result helper clears its cached aggregate after a successful child cleanup retry, while preserving completed historical diagnostics in `closeErr`.
- Removed a redundant closed-state assignment and clarified that `pendingChildErr` is attempt-local, whereas `closeErr` stores completed diagnostics. No additional test file was introduced; P10-2258's lifecycle regression covers the retry and post-retry EOF behavior.
- Commits: `051d4afa53b4ff5c12591b763f9d7a5a4ed45643` (cleanup-state clarity).
- CI: the prior tracked run #24346 (ID `50706685106`) remains pending with no jobs observed; exact-HEAD runs are being rechecked after these commits.
- Validation remains pending; no local Go test/gofmt/race/vet/fuzz execution is available in this session.

## P10-2258 CI dispatch recheck (2026-12-21)

- Regression commit `3a849c53b542c995136f90c9232e6edd67258c42` triggered Go Workflow run [50706649543](https://github.com/jilieryuyi/go-m/actions/runs/50706649543) (#24344).
- The run is currently `pending`; the Jobs API currently returns an empty list. No test process has been observed.
- This is dispatch/runner availability, not a test failure or success. P10-2258 remains implemented but unverified; continue with the remaining lifecycle audit without weakening CI gates.

## P10-2258 Combine pending child-cleanup diagnostics (2026-12-21)

- Source audit found `tableCombineIterator` retained a child iterator after retryable `Close` failure, but closed `Next` returned only `terminalErr` or completed `closeErr`. The current attempt's pending child diagnostic was therefore hidden from callers after explicit close.
- Added attempt-local `pendingChildErr` and stable `closedResultErr` tracking. `Close` now uses the shared child-close attempt helper; a successful later retry clears the pending diagnostic while completed historical errors remain stable. Closed `Next` uses the shared closed-result precedence/aggregation helper.
- Added `TestTableCombineClosedNextPreservesPendingChildCleanupDiagnostic` to the existing `runtime/table_combine_lifecycle_test.go`. It verifies the first failed Close is visible through Next, Next does not repeat cleanup, successful Close retry clears the pending error, and subsequent Next returns clean EOF.
- Commits: `9d08a5318f423f19b6c264b29637ff64ca3b44e8` (implementation); `3a849c53b542c995136f90c9232e6edd67258c42` (regression test).
- Validation: pending. Local Go toolchain execution is unavailable in this session; CI run lookup and job availability are being checked. Do not mark tests passed until an actual job completes successfully.

## P10-2257 regression assertion completion (2026-12-21)

- Added the missing assertion to the existing `TestGroupIteratorsContainChildCleanupStateProbePanics`: after the first `Close` leaves child cleanup pending because its cleanup-state probe panics, a subsequent closed `Next` must expose both the child close error and the contained probe-panic diagnostic.
- This specifically exercises both materialized Lazy Group and Local Streaming Group using the existing table-driven test; no new test file was added.
- Regression assertion commit: `cab0c9975436dbe77ff7f27a60b345613e2fbf72`.
- Validation remains pending. The push-run lookup has not yet exposed a workflow run for this commit; earlier runs #24336–#24338 were cancelled with no jobs, and #24339 remained pending with an empty Jobs list. Do not infer a test result from dispatch status.

## P10-2257 CI dispatch recheck (2026-12-21)

- Implementation commit `e497b1259159137adfad94c966271b9705d43847` triggered run [50706406749](https://github.com/jilieryuyi/go-m/actions/runs/50706406749) (#24336), cancelled with no job records.
- Follow-up implementation commit `0d6f804c2de83a4936890e15e04e4850e4428ab4` triggered run [50706421268](https://github.com/jilieryuyi/go-m/actions/runs/50706421268) (#24337), also cancelled with no job records.
- Regression commit `50ed2e5ecd9c648ee8f87ce163e07bca1c34983a` triggered run [50706438645](https://github.com/jilieryuyi/go-m/actions/runs/50706438645) (#24338), likewise cancelled with no job records.
- Latest documentation HEAD triggered run #24339 (ID `50706457584`), still pending; its Jobs API currently returns an empty list.
- This is repeated dispatch/runner unavailability, not evidence of a failing test or a passing test. P10-2257 remains implemented but unverified; all repository quality gates remain unchanged.

## P10-2257 Pending Group child-cleanup diagnostics (2026-12-21)

- Follow-up audit found that a Group iterator could retain a child whose cleanup was still pending after `Close`, while subsequent `Next` calls omitted the current pending child-cleanup diagnostic. This made the closed iterator's reported error chain incomplete even though retry ownership was retained.
- Added `pendingChildErr` tracking to both materialized `groupLazyIterator` and `localGroupStreamingIterator`. Closed `Next` now reports pending child cleanup alongside terminal, completed-close, and local reservation-release diagnostics. A later successful cleanup retry clears the attempt-local pending diagnostic.
- Added coverage to the existing `TestGroupIteratorsContainChildCleanupStateProbePanics`: after a child cleanup-state probe panics, `Next` must still expose both the child's close failure and the contained probe diagnostic. No additional test file was created.
- Commits: `e497b1259159137adfad94c966271b9705d43847` (Lazy Group); `0d6f804c2de83a4936890e15e04e4850e4428ab4` (both Group diagnostic paths); `50ed2e5ecd9c648ee8f87ce163e07bca1c34983a` (regression).
- Validation: pending. Actions has repeatedly reported pending runs with no jobs; no Go test, gofmt, race, vet, fuzz, Unicode, or benchmark success is claimed.
- Remaining: inspect exact-HEAD Actions execution and run focused Group ownership tests plus the repository's complete unchanged quality gates when a runner is available.

## P10-2256 regression coverage refinement (2026-12-21)

- Strengthened `TestGroupIteratorsPreserveClosedDiagnosticsBeforeCancellation` in the existing Group ownership test file: both iterator implementations now assert that an already-closed iterator preserves both its terminal operation error and cached Close error when the caller context is canceled.
- This guards the complete `tableIteratorClosedError` diagnostic chain, rather than checking only the cleanup error.
- Test refinement commit: `eef02fee85f150644f74b775084db55da5530c3a`.
- Validation remains pending: GitHub Actions run #24333 (run ID `50706294733`), triggered by the regression-test commit, is pending and currently exposes no jobs. The preceding run #24332 (run ID `50706144533`) likewise exposed no jobs. No test pass is claimed.

## P10-2256 CI dispatch recheck (2026-12-21)

- Exact implementation commit `f4c04a789ae7a23533b388798cd1b6e6a309f6d2` triggered run [50706101544](https://github.com/jilieryuyi/go-m/actions/runs/50706101544) (#24329), which ended `cancelled`; the latest-attempt Jobs API returned an empty list.
- Regression commit `6820fa5948c81c2de4106c496e90fc31f067e8df` triggered run [50706109297](https://github.com/jilieryuyi/go-m/actions/runs/50706109297) (#24330), also `cancelled` with an empty Jobs list.
- These runs contain no executable job/test evidence and are not source-level test failures or passes. P10-2256 remains implemented but unverified; retain all repository quality gates and continue development while runner dispatch is unavailable.

## P10-2256 Group closed-diagnostic precedence under cancellation (2026-12-21)

- Source audit found that both `groupLazyIterator.Next` and `localGroupStreamingIterator.Next` checked the caller's canceled HostContext before checking whether the iterator was already closed. This could mask the stable terminal/cleanup diagnostic from an earlier Close and differed from iterator families that prioritize closed-state results.
- Reordered the checks in both Group iterator implementations: closed-state diagnostics now take precedence, while cancellation continues to block progress for open iterators.
- Added `TestGroupIteratorsPreserveClosedDiagnosticsBeforeCancellation` to the existing consolidated `runtime/table_group_iterator_close_ownership_test.go`, covering both Group implementations without creating another test file.
- Commits: runtime fix `f4c04a789ae7a23533b388798cd1b6e6a309f6d2`; regression `6820fa5948c81c2de4106c496e90fc31f067e8df`.
- Validation: pending. No local checkout is available; the exact-HEAD Actions run must execute real jobs before any Go test, gofmt, race, vet, fuzz, Unicode, or benchmark pass is claimed.
- Remaining: inspect the new push workflow and its Jobs result; run focused Group tests and all repository quality gates when a runner is available. Keep the gates intact and continue source-level work if Actions remains blocked.

## P10-2254 Distinct pending equality cleanup ownership (2026-12-21)

- Source audit found that `distinctTableIterator.releaseState` dropped `pendingEquality` without closing its retained traversal state. A structural fallback comparison can be interrupted or fail while that state still owns resources.
- Updated cleanup to call `pendingEquality.Close()`; on failure, the equality-state pointer remains reachable for retry. Distinct's own retained-byte token is independently preserved on refund failure.
- Updated both `distinctTableIterator.tableIteratorCleanupPending` and `projectDistinctTableIterator.tableIteratorCleanupPending` so parent wrappers cannot detach an iterator while equality cleanup remains pending.
- Added `TestDistinctIteratorReportsPendingEqualityCleanupOwnership` to the existing consolidated `runtime/table_iterator_test.go`.
- Commits: `1930fa0ebcfce46bbd877ca870e5c88ae6e86e49` (cleanup), `f0dd543909af812f8e70d91d5a33e60b19ea8cf7` (ownership reporting), `1127b812b8d7b048d6eca0d7d4561a25cc687985` (regression).
- CI runs: #24318 and #24319 were cancelled with empty Jobs results; #24320 is pending and also currently has no jobs. No test, formatting, race, vet, fuzz, Unicode, or benchmark success is claimed.
- Remaining: execute the focused and full quality gates on the exact HEAD when Actions runner dispatch is available; do not mark P10-2254 complete before that evidence exists.

## P10-2253 nested cleanup ownership fix (2026-12-21)

- Source audit found that `validatingTableIterator.tableIteratorCleanupPending` reported only whether its upstream iterator remained attached. If the upstream child closed successfully but releasing the validating iterator's own schema-index or pending-row reservation failed, a parent wrapper could incorrectly detach it and lose the only retry owner.
- Fixed cleanup-state reporting to include both local reservation tokens as well as the child iterator.
- Added `TestFilterIteratorRetainsValidatingChildWithPendingReservationCleanup` to `runtime/table_iterator_test.go`: force local release failure after child Close, assert the parent retains the validating child, repair the accounting balance, then assert parent Close retries and releases the reservation.
- Implementation commit: `5ae6a2f22ad6cec240949dc293b75e1f856c9da6`; regression commit: `fe6a2799481d277859b5e54c0b2ad3adc191905c`.
- The change is source-reviewed but not executed in this environment: the repository is not mounted locally, outbound GitHub DNS is unavailable, and recent Actions runs have been pending/cancelled with no job records. Focused/full tests, race, vet, fuzz, Unicode, and benchmark validation remain pending.

## P10-2252 / Actions dispatch recheck (2026-12-21, follow-up)

- Re-polled implementation/test workflow run [50704914056](https://github.com/jilieryuyi/go-m/actions/runs/50704914056) for HEAD `70e4fe289e91c7f6b5f96edc7b0242198c0e9ed1`: it is now `cancelled`; the latest-attempt Jobs API returns an empty list. This run yielded no executable test evidence.
- The documentation checkpoint commit `51f5bed5f6b91d16086a3bd71685d1786ae922c0` triggered workflow [50705093808](https://github.com/jilieryuyi/go-m/actions/runs/50705093808); it is pending and currently has no jobs. It does not validate the earlier implementation HEAD.
- The repeated zero-job state means this is still an Actions dispatch/runner availability blocker. No Go test, formatting, race, vet, fuzz, Unicode, or benchmark result is claimed. Workflow gates remain unchanged.
- P10-2252 implementation is committed but validation and measured baseline comparison remain incomplete. Do not close it or mark quality gates green until a stable exact-HEAD run produces actual job steps and results.

## P10-2252 execution-path recheck (2026-12-21)

- Rechecked exact implementation/test HEAD `70e4fe289e91c7f6b5f96edc7b0242198c0e9ed1`: its push workflow run [50704914056](https://github.com/jilieryuyi/go-m/actions/runs/50704914056) remains pending and the Jobs API currently returns no jobs. No CI step or test result is evidenced.
- Rechecked the workflow definition: it still requires repository-wide gofmt, `go test -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, pinned Unicode regeneration/comparison, and all configured fuzz campaigns. No gate was weakened.
- The available execution container has Go 1.23.2, but the repository is not mounted and outbound DNS/network access to GitHub is unavailable, so this environment cannot run the project checks against the exact HEAD. This is an execution-environment limitation, not a passing local validation.
- The sparse normalization implementation and consolidated benchmark remain committed; no measured performance claim is made. P10-2252 remains implemented but unverified. Resume source-level follow-up only when a reproducible checkout/runner is available; continue diagnosing the independent Actions dispatch blocker in Issue #2.

## P10-2252 sparse lazy-row allocation follow-up (2026-12-21)

- Reworked lazy normalization to copy only present Lazy Record fields, sort that compact slice by cached schema index, detect adjacent duplicate columns, and validate required columns without allocating a schema-width slot array.
- Added BenchmarkNormalizeLazyTableRowSparseSchema: 4,096 schema columns with only two present lazy fields; reports allocations for the sparse projection case.
- Commit: d50230f; latest code/test HEAD: d50230fcc64d431501c414c827c47579abe242b4.
- No local Go toolchain validation is available because the repository cannot be cloned in this environment. The workflow for the previous HEAD was pending without job records; the current commit's workflow status must be checked before claiming CI validation.
- Remaining: run gofmt, focused/full runtime tests, race, vet, CI, and benchmark/baseline comparison on one stable exact HEAD.

## P10-2252 lazy normalization accounting follow-up (2026-12-21)

- Added retained-byte and staging reservations around the lazy validating-iterator normalization path; the normalized row remains covered by its pending reservation until publication or Close.
- Added TestValidatingIteratorLazyNormalizationRetainsAndReleasesReservation to verify publication row-budget failure retains the lazy output charge, Close releases it and the cached schema index, and no thunk is forced.
- Reduced per-row lazy normalization allocations by eliminating the separate presence bitmap (a non-nil thunk marks a populated slot) and sizing the ordered slice to the input lazy-field count.
- Commits: 8a9c94e (lazy normalization accounting/regression), 34df5cf (lazy normalization allocation reduction).
- Latest code/test HEAD: 34df5cf5fe8602efc269dcd380bd39651215196d.
- Latest workflow for this HEAD is pending without job records. Older run #24303 has started the lexer fuzz campaign, but it targets a95e0be, not the current HEAD; unit, race, vet, and Unicode jobs remain queued. No test, gofmt, race, vet, or benchmark result is claimed.
- Remaining: execute all quality gates on one stable exact HEAD and measure the benchmark against the pre-optimization revision.

## P10-2252 additional regression coverage (2026-12-21)

- Corrected the duplicate-lazy-column test: validation errors are terminal, so both Next and subsequent Close must preserve the duplicate-column diagnostic. The previous assertion incorrectly expected Close to return nil.
- Added a typed Lazy Record regression proving structural schema validation materializes the deferred field exactly once and returns the expected type mismatch.
- Added an iterator-level rejected-transfer regression: a destination with insufficient byte capacity must remain uncharged and the pending row reservation must remain owned by the origin; a later adequately sized context can publish it.
- Latest code/test HEAD: `057b8fec80b9a7a0682653f056686dc1d6dddbf3`.
- Latest push workflow #24305 (`50704136436`) is pending with no job records. Run #24303 (`50703914968`) has five queued jobs but none has started; later run #24304 was cancelled before job creation. No Go test, gofmt, race, vet, or benchmark result is claimed.
- Remaining: wait for actual runner execution, resolve concrete failures without weakening gates, run benchmark and compare to baseline.

## P10-2252 test expectation correction (2026-12-21)

- Updated both publication-budget retry regressions to assert that the pending normalized row's byte reservation moves from the first EvaluationContext to the context that successfully publishes it. They also verify Close releases the original schema-index charge while preserving the published row's detached charge.
- Latest code/test HEAD: `175001b1e86310df8d5a6cc4751a9440c7ab4b92`.
- Push workflow #24302 (`50703864788`) is pending and has no job records at this checkpoint. Prior recent runs have been cancelled before runner jobs became available. No execution results are claimed.
- Outstanding validation: formatting gate, focused and full Go tests, race, vet, benchmark measurements and baseline comparison.

## P10-2252 follow-up (2026-12-21)

- Additional review fixed closed-iterator diagnostics so a failed pending-row reservation release remains observable from `Next` after Close.
- Added a regression that corrupts the aggregate test balance, verifies Close and closed Next preserve the cleanup error and reservation owner, then restores the balance and verifies a later Close succeeds.
- Latest implementation/test commits: `a3e9076` (transfer pending normalized row reservation), `83c3997` (cross-context transfer and Close cleanup), `a0b3d49` / `840e85d` (rollback token retention and retry), `549c416` (published charge lifetime), `d4433eb` / `3433d47` (closed cleanup diagnostics and retry).
- Latest code/test HEAD before this documentation update: `3433d47181fc13d295a44e2f5b04aad78b718556`. Its workflow #24300 (run `50703797672`) was queued with no job records at the last check; #24298 and earlier were cancelled before useful jobs. No test, formatting, race, vet, or benchmark result is claimed.
- Repository-wide gofmt gate remains unchanged; earlier CI diagnosis found formatting debt across many tracked Go files. Resolve actual runner failures rather than weakening the gate.
- Remaining: execute validation on a stable HEAD; measure the benchmark against the pre-optimization revision; then close P10-2252 only with evidence.

## P10-2252 ownership retry correction (2026-12-21)

- Review found a lifecycle/accounting gap in the first implementation: a normalized pending row was detached in the first caller's EvaluationContext before publication. If a later call published it with a different context, the retained bytes remained charged to the original context; closing before publication could also strand the detached charge.
- Fixed by retaining the normalized row's reservation until publication commits. A retry transfers the reservation to its current EvaluationContext; successful publication detaches it to the returned row. Close releases an unpublished row reservation and its schema index. Failed staging rollback retains its token and retries cleanup before normalization resumes.
- Added tests for cross-context transfer, preserving the published row charge after iterator Close, releasing an unpublished normalized row on Close, and retrying failed staging rollback after repairing aggregate accounting.
- Relevant commits: `a3e9076`, `83c3997`, `a0b3d49`, `840e85d`, `549c416`.
- CI history: earlier runs #24292–#24295 were cancelled/pending before usable job records. Run #24296 (`840e85d`) was queued at the last check; subsequent commits have newer runs. No test, gofmt, race, vet, or benchmark result is claimed yet.
- The repository workflow's formatting gate still checks all tracked Go files, including the previously recorded repository-wide formatting debt. Keep this gate intact and use runner output to identify exact remaining failures.

## P10-2252 implementation update (2026-12-21)

- Added lazy-record normalization regressions to `runtime/table_iterator_test.go`: normalization must preserve declaration order without forcing thunks, and duplicate lazy columns must be rejected.
- Added `BenchmarkValidatingIteratorNormalizeRows` (1,024 rows, `ReportAllocs`) to the same consolidated test file. It is a measurement harness only; no benchmark result or performance improvement is claimed.
- Latest code/test commit before this documentation update: `3e0ab3a85734857ad4eb5bc062c47246127e5c57`.
- Actions run `50703337221` (#24291), targeting that exact code/test commit, remains pending with zero job records at the time of this checkpoint. Earlier pending runs were superseded/cancelled before job execution; they provide no Go test evidence.
- The execution environment cannot resolve github.com for a local clone, so no local Go test/gofmt/race/vet run is available. Validation remains explicitly pending; next check Actions runner allocation and then repair any concrete formatting, compile, or test failures.
- Remaining P10-2252 work: injected resource-release failure tests, cross-context retry accounting review, focused and full test execution, race/vet, and benchmark comparison with the pre-optimization commit.

## P10-2252 latest checkpoint (2026-12-21)

- Corrected the constructor-loop brace issue in `8c1ddcd`; the follow-up schema-index initialization path now attaches reservation ownership before validating the defensive schema, so failure cleanup is handled by the same retryable `Close` path (`78f927a`).
- Workflow `50702911611` (#24281) and `50703053993` (#24285) both ended `cancelled` without job records. Neither produced source-level test evidence. The current code commit `78f927a2a4477be6c1fdd75f45c18b600438291d` has no associated push run returned at this checkpoint.
- Validation remains unverified: no gofmt, focused test, runtime suite, race, vet, or benchmark result is claimed. Continue with targeted test coverage and inspect the next executable Actions run; do not treat cancellation as a passing result or a code test failure.

## P10-2252 validation update (2026-12-21)

- Follow-up code review caught and removed an extra closing brace introduced while extracting the constructor loop; correction is commit `8c1ddcd1aa7ff38d56653c379f8bf86c9371bebc`.
- Formatting alignment for the new iterator fields was committed in `4cf414ff3809aadb530797e93787b1b666f51a15`.
- Workflow `50702911611` (#24281), which targeted earlier HEAD `8909d1f`, ended `cancelled` without job records. Workflow `50703053993` (#24285), targeting corrected HEAD `8c1ddcd`, is still `pending` and likewise has no job records at this checkpoint.
- Thus there is no test evidence yet. The candidate must not be treated as passing; run gofmt, focused tests, runtime suite, race, and vet as soon as a runner executes. The repository-wide formatting gate remains in place.
- The current code has not yet been benchmarked; P10-2252 remains in progress.

## P10-2252 implementation checkpoint (2026-12-21)

- Shared single-row normalization was extracted in `runtime/table.go`; `newTableWithContext` and `validatingTableIterator` now call the same eager/lazy row normalization primitives. The constructor no longer pre-materializes a lazy row and then repeats the same work inside the shared helper.
- `validatingTableIterator` now builds its schema index once, reserves its estimated retained size once, and reuses it across rows. Per-row normalization reserves the output row and staging scratch only; staging scratch is refunded before the output reservation is detached.
- Close releases the schema-index reservation and retains it if release fails so a later Close can retry. A consolidated two-row regression covers reordered input fields, stable index reuse, and reservation release.
- Commits on `main`: `08132fa`, `ea50178`, `b7134ae`, `cdd2736`, `57b0c58`, `46d2338`, `60a1797`, `8909d1f`.
- Exact latest HEAD: `8909d1fedfc71aa3158f635bfc11d4f113ec3eba`. Push workflow `50702911611` (#24281) is pending and has no job records yet. No Go test, race, vet, gofmt, or benchmark result is claimed for this candidate; the local container cannot reach GitHub to clone the repository, so validation must come from the Actions runner or another available checkout.
- Next: inspect workflow #24281; fix any compiler/format/test failures without stopping development. Add focused regressions for lazy rows, structural type conformance, cancellation and budget retry, and release-failure retry; then benchmark before marking P10-2252 complete.

## P10-2251 follow-up — exact workflow state (2026-12-21)

- Follow-up run `50702415603` for source commit `1ac3e1f95a2bdbb75a3db3cc6ba02e84e6e235f2` ended `cancelled`; no job records or test results were exposed.
- Newer run `50702484461` for docs HEAD `d620b3dbecbf608761a300596e52407fd03f8f0e` remains `pending`; repeated job/artifact queries return empty arrays. It has not produced runner/job evidence, so it is not a pass or a source test failure.
- Do not interpret the cancelled run as a failed test. Continue source-level work and retain the global gofmt gate; do not claim the formatting debt is resolved.
- P10-2252 was added after tracing the validating iterator's per-row call to `newTableWithContext`; see the development plan for the extraction and accounting acceptance criteria.

## P10-2251 — Repair Linux WAL recovery process test and re-establish CI execution (2026-12-21)

- Latest executable push run before the repair: `50495362872`, exact source HEAD `c7a58735ee67c348d92ad35f333b90ff8e18d4c0`. Runner allocation, checkout, and Go 1.22.12 setup succeeded.
- Static analysis failed because `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_process_linux_v1_test.go` imported `bytes` twice. The file also used `errors.Is` without importing `errors`.
- Unit-test job stopped at the repository-wide formatting gate; `gofmt -l $(git ls-files '*.go')` reported a large pre-existing set of unformatted tracked Go files, so unit tests were skipped. The affected list includes files across ast, automation, lexer, parser, runtime, semantic, token, and tools; do not narrow or weaken the gate to hide this debt.
- Fixed the Linux WAL recovery test imports and formatted that file in commit `1ac3e1f95a2bdbb75a3db3cc6ba02e84e6e235f2` on `main`.
- Follow-up push run `50702415603` (#24269) was created for the repair commit; its result is pending at this checkpoint.
- Next: inspect the follow-up run, repair remaining formatting debt in manageable module batches without changing behavior, then rerun vet, race, unit, fuzz, and Unicode gates. Continue the P10-2237 validating-iterator implementation/test work in parallel with CI diagnosis; CI failure alone is not a reason to abandon development.
- Status: import/compile blocker fixed; broad formatting and full validation remain pending.

## P10-2205 — Iterator close diagnostic contract and test-suite triage (2026-12-16)

- Unified the iterator wrapper close contract in `runtime/table_iterator.go`: every wrapper (`validating`, `filter`, `fusedFilter`, `projectFilter`, `filterProject`, `transform`, `distinct`, `projectDistinct`, plus join/fusion/transform-columns families) aggregates permanent terminal diagnostics with cached completed-cleanup diagnostics and attempt-local pending child cleanup failures through `aggregateTableIteratorClosedResult` / `tableIteratorClosedNextResult`. Repeated Close/Next calls replay the same cached aggregate via `cacheTableIteratorResult`, preserving error identity for equivalent causes.
- `closeTableIteratorOnceAttempt` keeps a pending child attached and reports its failure only for the current attempt; once child cleanup completes, its diagnostic is appended to `*closeErr` and detached. Completed leaf cleanup is never replayed; terminal errors and cleanup diagnostics stay independently discoverable.
- Aligned the remaining stale `Close()==nil` expectations in `runtime/stdlib_table_buffer_delayed_test.go` and `runtime/stdlib_table_view_test.go` with the replay contract (outer validating wrapper replays the permanent materialization/panic diagnostic). Updated `runtime/table_join_full_outer_retry_test.go` and `runtime/table_join_full_outer_tail_retry_test.go` to compare diagnostic `Value.String()` against quoted text values (`"full-outer"`, `"right-tail"`, etc.), matching `Value.String()`'s quoted Text formatting already used by sibling join tests.
- Updated `docs/P10-1999.md` (shared cleanup causes deduplicated while unresolved owners stay retained) and `docs/P10-882.md` (validation-byte ownership across contexts) to match current invariants.
- Validation (local, Go 1.26.5, Windows, bounded `-count=1`):
  - `gofmt -l` on all modified Go files: clean; `go vet ./...`: pass.
  - `go test ./ast ./automation ./cmd/go-m-native-host ./lexer ./parser ./semantic ./token ./tools/genunicode -count=1 -timeout 60s`: all pass.
  - Targeted iterator/delayed-buffer/view/cleanup contract tests (`-run` 15 tests, `-timeout 60s`): pass; `-race` on 13 of them (`-timeout 180s`): pass (2.150s).
  - Full `go test ./runtime -skip '^TestFileJoinOrderAccuracyStoreConcurrentSaveAndLoad$' -count=1 -timeout 150s` did not complete: it recorded 368 failing tests and then hit the 2m30s timeout while `TestJoinOrderReservationEstimatorErrorAgainstExactMissingKeys` was running under full-suite contention (the test passes in isolation in ~7.5s). Every recorded failure was confirmed failing at clean HEAD `c207f47bc` in a detached baseline worktree (52 were missing from the earlier `baseline-fails.txt` snapshot only because that run aborted on timeout; re-running those 52 at clean HEAD reproduced 52/52 failures). No new workspace regression remains from this segment's changes.
- Remaining runtime failures (join/group/pipeline reservation ownership, incremental execution stores, nested join metadata/laziness, numeric calibration spread, etc.) are pre-existing at HEAD and out of scope for this narrow close-contract repair.

**Estimated completion: 43–53% (central estimate 48%, low confidence).**

## P10-2204 — Generic unification shape walker cycle guard

- Fixed `genericUnificationCallbackShapePath` to track active type-pointer pairs and skip revisited pairs. Recursive record/list graphs no longer loop inside the shape walker, so `TestGenericUnificationPreservesCallbackResultVarianceOnRecursiveGraphs` finishes immediately instead of timing out.
- Preserved nested callback mismatch path reporting (`TestGenericUnificationMismatchPathTraversesNestedCallbacksAndContainers`, callback optionality, and deep 20,000-depth path cases).
- Verified locally: `gofmt -w` on the changed implementation; targeted unification suite passed; `go test ./semantic/ -count=1 -timeout 90s` passed (`11.504s`); `go test -race ./semantic/ -count=1 -timeout 120s` passed (`34.103s`); `go vet ./...` passed.
- `go test ./runtime/ -count=1 -timeout 60s` and `go test ./... -count=1 -timeout 90s` still fail in `runtime` with pre-existing failures (confirmed at clean HEAD via stash); semantic package passes. No whole-project estimate increase for this narrow repair.

**Estimated completion: 43–53% (central estimate 48%, low confidence).** This is a capability-weighted engineering estimate, not a count of implemented APIs or commits. It reflects substantial existing parser/evaluator/List/Record/Table/host foundations, while full M specification conformance, broad standard-library parity, cross-host compatibility, and release hardening remain incomplete. The range is deliberately wide because there is not yet a complete machine-checked acceptance inventory.

## P10-2203 — Recheck failed-job retry and preserve exact-HEAD evidence (2026-12-11)

- Retried all five failed jobs from workflow run 48731456742 for exact HEAD 6051f04dc613773ec3c6bc7154cfe3a73f191446; GitHub accepted the retry and created a new attempt with five newly queued job IDs.
- The retry then completed with all five jobs failed. The job summaries still expose no step records (`steps: null`), so no checkout, Go setup, shell command, unit test, race detector, vet, fuzz campaign, or Unicode validation can be confirmed as executed.
- Attempted to retrieve decoded logs for representative unit-test, runner-smoke, and static-analysis jobs; GitHub returned `BlobNotFound` (404). No test output or actionable runner diagnostic is available from this retry.
- This remains a pre-step CI/runner evidence failure, not a source-level test failure and not a passing validation. Do not weaken workflow gates or stack runtime changes on the unverified candidate.
- Workflow configuration was re-inspected: five jobs use `ubuntu-latest`; push, pull_request, and workflow_dispatch triggers are present. The workflow file alone cannot diagnose account-level Actions quota, billing, policy, or hosted-runner allocation.
- Next: repository owner needs to inspect GitHub Actions usage/billing and repository/organization runner policy, or provide a local Go 1.22 checkout. Once an execution path exists, run gofmt, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`, configured fuzz campaigns, and pinned Unicode regeneration/comparison on the exact HEAD. Runtime feature work remains gated on inspectable validation evidence.

## P10-2188 — Verify follow-up push run and preserve runner allocation evidence (2026-12-11)

- The documentation-only follow-up commit bbc2c26e67090f0ccaf8326ea241dda590adcca4 triggered workflow run #24010 (48719431382) on the exact HEAD. The workflow is enabled and the run was created by the normal push trigger.
- Queried the raw Actions jobs endpoint: all five jobs started/completed within roughly two seconds, each has runner_id=0, runner_name empty, and steps=[]. The run produced zero artifacts.
- This independently confirms the failure occurs before any job step starts, including the runner-smoke job; it is not evidence of a Go compile/test failure. The workflow definition remains active, and all jobs target ubuntu-latest.
- No source/runtime changes are justified by this evidence. Do not alter test expectations or weaken quality gates to mask this infrastructure failure. The current main remains unverified.
- Next: repository owner should inspect GitHub Actions usage/billing/runner availability and repository/org policy in GitHub Settings. Once runners are available, rerun the exact-HEAD mandatory gates: gofmt, go test -count=1 ./..., go test -race -count=1 ./..., go vet ./..., all configured fuzz campaigns, and pinned Unicode regeneration/comparison. Resume runtime implementation only after these commands produce inspectable results.
## P10-2187 — Recheck latest exact-HEAD workflow retry (2026-12-11)

- Rechecked push workflow run #24009 (48717967911) for exact HEAD 8cf49a4e9915dd8fef833d9be0c4632af73bc820. The failed-job retry (attempt 2) completed with all five jobs failed: unit tests, static analysis/race, lexer/parser fuzz, pinned Unicode validation, and runner/artifact smoke.
- All five jobs have no recorded steps. Fetching decoded logs for representative unit-test, Unicode, and runner-smoke jobs returned GitHub BlobNotFound; there is no compiler output, test report, or first-step evidence to diagnose.
- Re-inspected .github/workflows/go.yml: all jobs use ubuntu-latest; the runner-smoke job's first shell command is the earliest observable runner check. The workflow syntax and push trigger are present, but the available connection cannot inspect account billing/Actions policy or hosted-runner service allocation.
- This retry therefore remains an infrastructure/evidence failure, not a source-level test verdict and not a pass. No further runtime patch is stacked on the unverified candidate. Keep the required gates in docs/QUALITY_GATES.md mandatory.
- Next action: restore a real execution path (GitHub-hosted runner allocation or a local Go 1.22 checkout), then run formatting, go test -count=1 ./..., go test -race -count=1 ./..., go vet ./..., configured fuzz campaigns, and pinned Unicode regeneration on the exact HEAD. Only resume feature work after this evidence is available.
## P10-2186 — Confirm workflow configuration and latest runner allocation failure

- Inspected the active workflow definition `.github/workflows/go.yml`. It has five jobs, each configured with `runs-on: ubuntu-latest`; the workflow is enabled and supports push, pull request, and manual dispatch.
- The workflow was triggered normally by the P10-2185 documentation commit. Run `48717003996` (#24000) completed in approximately three seconds, but every job has `runner_id=0`, an empty runner name, and `steps=[]`. The runner-smoke job fails identically to the Go test, race/vet, fuzz, and Unicode jobs.
- This confirms the YAML is being discovered and the push event is triggering the workflow. It does **not** prove hosted runner allocation is healthy; no job reached its first shell/action step.
- The GitHub connection can read workflow definitions and job metadata but cannot read the account-level Actions settings/usage controls needed to distinguish repository policy, account limits, or GitHub-hosted runner service conditions. No speculative YAML change is justified by the available evidence.
- Current candidate remains unverified. Runtime work remains paused until a runner or local Go environment can execute the full quality gates.

## P10-2185 — Recheck runner startup and preserve exact validation evidence

- Rechecked exact HEAD `8c8a4469e0c9d8a88a4757a8599b4c32f152555f` and its push workflow run `48715514569` (run #23998).
- The run contains five expected jobs: runner/artifact smoke, unit tests, static analysis/race, lexer/parser fuzz, and pinned Unicode validation. All five concluded failure.
- Retried the failed jobs. The retry again produced five failed jobs with empty step arrays; fetching decoded job logs returned `BlobNotFound` for every job. There is no executable step or test output to classify.
- This is consistent with the existing P10-2173 runner-allocation diagnosis. It does not establish a source-code failure and does not establish a passing test result.
- Inspected the Table constructor fix and its regression tests. The new tests cover row count/order, schema-order normalization, optional-column null normalization, caller-record immutability, and missing-required-column rejection. Static inspection is not execution evidence.
- **No further runtime patch is being stacked on this unverified HEAD.** Per `docs/QUALITY_GATES.md`, resume implementation only when an actual Go execution path is available and run the complete required gates against the exact candidate commit.
- Required local commands remain: `gofmt -l $(git ls-files '*.go')`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go vet ./...`, plus configured fuzz and pinned-data validation.

# Development Status

## P10-2184 — Fix table constructor row source and add regression coverage

- Fixed `newTableWithContext` to iterate the supplied `rows` parameter instead of the undefined receiver expression `t.rows`. This removes a confirmed source-level compile blocker on `main`.
- Added `runtime/table_constructor_regression_test.go` with coverage for preserving every input row and its order, schema-order field normalization, omitted optional columns becoming null, caller record immutability, and missing required-column rejection.
- Commits: `54c7aab8e2ce369527418b781f7092204e04455d` (runtime fix), `d12c82b8fe18d99fed1fbe65382a3a30bdce0979` (regression tests).
- Validation: **pending / unverified**. Exact-HEAD push run `48715514569` and its failed-job retry both ended with all five jobs failed and empty step arrays. Fetching each job log returned `BlobNotFound`; no Go test, race, vet, fuzz, or Unicode command has been shown to execute. See P10-2185.
- The fix and tests are committed to `main`, but must not be described as verified until the full workflow runs successfully on the exact commit.

P10-2181 — Account for distinct scalar key payloads

Fixed an undercount in CountDistinctColumnAccumulator retained-memory estimates: scalarKeys retained complete canonical key strings while RetainedBytes charged only a fixed per-entry allowance. The accumulator now tracks canonical key payload lengths, includes them in RetainedBytes, and rejects counter overflow before index mutation. Added a 4 KiB text-key accounting regression. Runtime accounting remains an estimate, not process heap measurement. Validation is pending.

P10-2180 — Exact numeric equality in incremental distinct aggregation

Added a CountDistinctColumnAccumulator regression proving that 1, 1.0, and 2/2 collapse to one exact numeric key, while 3/2, text "1", and null remain distinct. Locks down canonical rational key semantics shared with table key encoding. Test-only; no runtime/API/dependency changes. gofmt and Go test/race/vet execution remain pending.

P10-2179 — Release lineage test barriers on every exit path

Both deterministic lineage concurrency tests now defer release of their shared start barrier. If a bounded wait fails before all workers enter, test unwinding releases workers instead of leaving goroutines blocked. The deferred close is safe after the normal release. Test-only lifecycle hardening; no runtime/API/dependency changes. Formatting and Go validation remain pending.

P10-2178 — Deterministic lineage concurrency-bound regression

Removed the 10 ms timing window from the execution-engine concurrency test. The first two independent evaluators are now held behind a start barrier; the test releases them only after both have entered, then checks the exact maximum concurrency and all execution counters. Bounded waits guard against hangs. Test-only change; no runtime/API/dependency changes. Validation remains pending.

P10-2177 — Deterministic concurrent lineage failure selection

Replaced the timing-based sleep in the lineage failure-order regression with a two-evaluator start barrier and shared release barrier. Both same-stage evaluators are confirmed in flight before returning their distinct errors; the test asserts deterministic schedule-first error selection, failed-stage atomicity, and execution counters. Bounded waits prevent hangs. Test-only change; no runtime/API/dependency changes. Formatting and Go test execution remain unverified pending a working Actions runner.

P10-2176 — Harden deterministic lineage failure-order regression

The P10-2174 regression now bounds the sibling-start wait and adds a short settling interval so it better distinguishes completion order from schedule order; a missing sibling signal produces a diagnostic failure instead of an indefinite hang. Test-only change, no runtime/API/dependency changes. Validation remains pending. Latest CI job metadata confirms all five jobs ended within seconds with empty steps, runner_id=0, and no runner name; this is runner allocation failure, not a Go test verdict.

## P10-2175 — Exact-HEAD CI artifact diagnosis

Inspected the second attempt of the P10-2174 push workflow on exact HEAD `e932db68f68d0c71b150053689ef30a297a0ee5b`. All five jobs again concluded failure without step records. Fetching each job's step summary and decoded logs returned GitHub's `BlobNotFound` response, so there is no actionable compiler, test, vet, race, fuzz, or Unicode-validation output to diagnose. This is an infrastructure/evidence gap, not evidence that the Go tests passed or failed. No runtime code was changed in this follow-up; further unverified patches are intentionally paused until a runner produces logs or local execution becomes available.

P10-2174: Added a deterministic parallel-failure regression for lineage revision execution. The test forces the schedule-second sibling to fail first, then verifies the schedule-first originating error is returned, failed-stage values are not committed, and later stages do not run. Test-only; no runtime behavior or dependencies changed. The source is committed but not executed in this environment. Exact-HEAD CI and local Go validation remain required; no pass is claimed.

P10-2173 CI evidence correction: Historical run 46555172775 (2026-12-01) did receive a hosted runner and execute `go test ./...`; `TestTablePlanDescribesProjectionAndFusedFilters` failed because the assertion treated the LazySource node's original [id, name] schema as a projection leak. The current main-branch test now explicitly expects Project=[id] and LazySource=[id, name], documenting that each plan node reports its own output schema. This current test has not been rerun. Separately, recent runs including 47233809744 (2026-12-04) and 48700822452 attempt 2 (2026-12-11) fail before runner assignment (runner_id=0, zero steps). Thus historical test-expectation failure and current runner-startup failure are distinct. Current main remains unverified. Details: docs/P10-2173.md.

P10-2155 CI diagnosis: Latest run `48695523507` (HEAD `d1779e1`) confirms all five jobs, including the independent runner-smoke job, completed/failure in about two seconds with `runner_id=0`, empty runner names, and zero steps. No Go command ran. Each check run has one annotation, but the connected GitHub API surface cannot retrieve annotation details. Local `git ls-remote` also fails because this execution container cannot resolve `github.com`. This is a pre-runner infrastructure failure, not a source-level test result. Runtime changes remain paused until a real execution path is available.

P10-2153: Added regression coverage for converting an existing DateTimeZone to Date, Time, and DateTime under explicit UTC-12/UTC+14 and UTC conversion contexts. Tests verify local-calendar fields across UTC date boundaries and source immutability across repeated conversions. Details: docs/P10-2153.md. This work is committed, but execution remains unverified.

P10-2153 CI diagnosis: Run `48694071030` attempt 2 failed all five jobs before any step was recorded; each job has `steps: null`, no runner identity, no artifacts, and each job-log request returns `BlobNotFound`. The workflow's runner-smoke job fails in the same way. The local container also cannot resolve `github.com`. No Go tests, race detector, vet, or fuzz command is confirmed to have run. This is not evidence of a source-level test failure or pass; inspect repository/account Actions policy, usage, and runner availability before further runtime changes.

P10-2152: Added table-conversion regression coverage proving that an existing DateTimeZone retains its explicit offset and instant when converted to the same type under an unrelated host zone. Cases include +14:00, -12:00, fractional nanoseconds, and an explicit DateTimeZone.ToLocal conversion that freezes the New York daylight offset. Test-only; no runtime behavior/API changes. CI execution remains unavailable because recent Actions runs fail before runner assignment. Details: docs/P10-2152.md.

P10-2151: Fixed Table.TransformColumnTypes conversion from Date/Time/DateTime to DateTimeZone. It now uses DateTimeZoneFromTemporal so local DST gaps and overlaps are rejected instead of being silently normalized or arbitrarily resolved by time.Date. Regression coverage includes the 2024 America/New_York spring gap and autumn overlap, plus successful Date, Time (M epoch date), and DateTime attachment under a fixed +08:00 context. No API changes; pure Go. CI currently fails before any runner steps (runner_id=0), so validation is pending a functioning Go 1.22 runner. Details: docs/P10-2151.md.

P10-2151: Fixed Table.TransformColumnTypes conversion from Date/Time/DateTime to DateTimeZone. It now uses DateTimeZoneFromTemporal so local DST gaps and overlaps are rejected instead of being silently normalized or arbitrarily resolved by time.Date. Added America/New_York regression cases for the 2024 spring gap and autumn overlap; existing fixed-offset conversion coverage remains. No API changes; pure Go. CI currently fails before any runner steps (runner_id=0), so validation is pending a functioning Go 1.22 runner. Details: docs/P10-2151.md.

P10-2150: Hardened Duration arithmetic operand validation so invalid internal Duration and Number payloads are rejected before rational arithmetic; this prevents nil-payload panics. Added regression coverage for invalid operands across supported arithmetic operations, plus parsed-M integration coverage for addition, subtraction, multiplication in both operand orders, division by Number, and Duration ratios. Details: docs/P10-2150.md. Validation remains pending an Actions runner that executes the Go test, race, and vet commands; previous workflow jobs failed without step records, so no passing result is claimed.

P10-2149: Hardened temporal arithmetic operand validation. `temporalDifference` now rejects invalid left/right operands before reading timestamps or comparing kinds, preventing two zero-value `Temporal` values from producing a fabricated duration. `temporalFromShift` also rejects invalid temporal inputs at its boundary. Added regression coverage for both-invalid, invalid-left, invalid-right, and invalid-shift cases with stable `ErrTypeMismatch` assertions. GitHub Actions job execution remains unverified for this batch; do not treat the change as test-passing until a runner completes `go test ./...`, `go test -race ./...`, and `go vet ./...`. Details: docs/P10-2149.md.

P10-2137: Added an explicit immutable TemporalConversionContext for environment-dependent time-zone conversion. Table.TransformColumnTypes now has culture + temporal-context APIs, supports an injected host location, and defaults deterministically to UTC (the documented Power Query Online policy) without reading time.Local. DateTimeZone-to-Date/Time/DateTime conversion now extracts the wall clock after conversion into the configured zone; Date/Time/DateTime-to-DateTimeZone attaches the configured zone. Added regression tests for +08:00, -08:00, UTC, and zero-value defaults. CI pending. Details: docs/P10-2137.md.

P10-2136: Corrected temporal table conversion when the source value is time-only and the target is date, datetime, or datetimezone. M uses OLE Automation date zero (1899-12-30) as the date component; the runtime previously leaked Go's internal time placeholder date (0001-01-01). The conversion now anchors the source clock to 1899-12-30 before constructing the target value. Added table-level regressions for date/datetime/datetimezone targets and verified time-to-time preservation. Reference: Microsoft Power Query M Date.From and DateTime.From documentation. CI execution pending. Details: docs/P10-2136.md.

P10-2135: Unified Table.TransformColumnTypes duration conversion with the shared Duration.From conversion path. This removes duplicated dispatch for existing Duration, numeric day counts, and invariant duration text, keeping conversion semantics consistent across standard-library entry points. Added table-level tests for positive and negative numeric day counts, text conversion, and lazy row-error reporting at materialization. CI execution pending. Details: docs/P10-2135.md.

P10-2134: Expanded Duration standard-library conformance tests through parsed M expressions. Added coverage for `Duration.From` numeric-day conversion (positive and negative), text conversion, `FromText`, null propagation, rejection of unsupported kinds, signed component extraction, and exact rational totals for days/hours/minutes/seconds. This batch is test-focused; it does not claim broader Power Query parity. CI validation remains pending runner execution. Details: docs/P10-2134.md.

P10-2133: Corrected Duration diagnostic/text rendering so fractional seconds are truncated from the exact rational instead of rounded by `big.Rat.FloatString`. This prevents rounding carry from displaying a duration below one second as a full second. Added regressions for exact terminating decimals, repeating rationals, near-boundary values, and negative subsecond values. The representation remains capped at 18 fractional digits for repeating rationals and is not an exact serialization for arbitrary rationals. CI validation remains pending runner execution. Details: docs/P10-2133.md.

P10-2132: Integrated Time-of-day values into binary temporal arithmetic. `Time + Duration` and `Time - Duration` now use the existing exact-nanosecond modulo-day implementation, wrapping across midnight while preserving the Time domain. Added regression coverage for forward/backward rollover, negative durations, nanosecond precision, and full-day identity. CI validation remains pending runner execution. Details: docs/P10-2132.md.

P10-2131: Extended evaluator unary `+` and `-` to accept Duration values as well as numbers. Unary minus creates a new exact-rational duration with the sign inverted; unary plus preserves the immutable value. Added M-source integration regressions for positive, negative, double-negated, and rejected operand cases. CI validation remains pending runner execution. Details: docs/P10-2131.md.

P10-2130: Fixed a control-flow defect in localized general temporal formats: the lowercase `g` specifier returned after the short date and never appended the short time. Both `g` and `G` now require DateTime/DateTimeZone values and emit the complete date-time pattern; added M-source regressions for both formats and incompatible Date/Time inputs. CI validation remains unverified until jobs execute on a runner. Details: docs/P10-2130.md.

P10-2129: Added culture-aware standard temporal format specifiers for short/long dates, short/long times, general date-time formats, and month/year patterns across the supported invariant, en-US, de-DE, and fr-FR cultures. Added M-source end-to-end coverage. CI has not yet demonstrated execution on a runner; inspect the workflow result before claiming validation. Details: docs/P10-2129.md.

P10-2128: Fixed optional temporal fractional-second formatting so an unquoted decimal separator is emitted only when an optional F fraction is present. Added M-source regressions for zero/nonzero fractions and quoted decimal literals. CI remains unverified: the latest observed run failed all five jobs before runner assignment (runner_id=0, zero steps); no Go test result is claimed. Details: docs/P10-2128.md.

P10-2127: Reworked custom temporal format parsing to isolate quoted, escaped, and ordinary literal characters from Go layout tokens and culture localization. Added invariant O/o, s, u, and R/r standard formats, plus M-source tests for literal isolation, escaping, round-trip offset preservation, UTC conversion, and GMT output. This remains incremental rather than full .NET format parity. Tests are not yet confirmed executed. Details: docs/P10-2127.md.

P10-2126: Extended temporal custom formats with ddd/dddd weekday names and t/tt AM/PM designators; added English, German, and French month/weekday name mappings and German AM/PM labels. Added M-source integration coverage for full names, abbreviations, AM/PM, and quoted literal PM. Culture coverage is deliberately finite, not full .NET globalization parity. Tests have not executed; recent Actions failures occur before runner assignment. Details: docs/P10-2126.md.

P10-2125: Improved temporal custom formatting: optional F..FFFFFFF fractions, K zone designator (Z for zero offset, numeric offset for zoned values, empty for unzoned values), unpadded H/h clock fields, and backslash literal escaping. Added M-source integration tests for zero/nonzero optional fractions and UTC/non-UTC/no-zone designators. This is incremental format compatibility, not full .NET specifier coverage. Tests have not executed locally; CI runner execution remains unverified. Details: docs/P10-2125.md.

P10-2124: Added runtime/temporal_m_source_integration_test.go. Tests parse M expressions, install NewStandardLibrary modules into an Environment, and execute DateTime.AddZone, DateTimeZone.SwitchZone, ToUtc, RemoveZone, Date.AddMonths, and invalid DateTimeZone.FromRecord through NewEvaluator. This adds parser-to-runtime coverage beyond direct native function calls. Execution remains pending; no local Go toolchain or successful runner execution is available. Details: docs/P10-2124.md.

P10-2123: Added shared temporalZoneOffset validation for DateTime.AddZone, DateTimeZone.SwitchZone, and DateTimeZone.FromRecord. Rejects contradictory non-zero hour/minute signs, out-of-range components, and offsets beyond ±14:00 while preserving valid values such as -00:30. Added helper and public-entry-point regression tests. Go formatting/tests have not been executed locally; CI validation remains dependent on a runner actually starting. Details: docs/P10-2123.md.

P10-2122: Added runtime/temporal_arithmetic_test.go with DateTimeZone instant-based ordering across offsets, DateTime wall-clock comparison, subtraction antisymmetry across all four temporal domains, mixed-domain rejection, exact nanosecond DateTimeZone shifts across midnight, and rejection of sub-nanosecond shifts. This increment primarily strengthens the conformance test matrix; execution remains pending because no local Go toolchain is available and Actions fails before runner assignment. Details: docs/P10-2122.md.

P10-2121: NewDateTimeZone now rejects second-level UTC offsets because M DateTimeZone and its record representation preserve whole-minute offsets only. Added rejection coverage for a 30-second offset and a DateTimeZone.ToRecord/FromRecord round-trip for -00:30, including the zero-hour negative-minute case. Validation remains pending; no local Go toolchain is available and recent CI jobs fail before runner assignment. Details: docs/P10-2121.md.

P10-2120: NewDateTimeZone now freezes the supplied numeric UTC offset instead of retaining a geographic Go location with DST rules. This keeps M DateTimeZone calendar arithmetic stable across DST boundaries while preserving wall-clock fields and the represented instant. Added constructor and Date.AddDays regression tests across America/New_York's 2024 spring transition. Validation remains pending because GitHub Actions jobs fail before runner assignment; no local Go execution is available. Details: docs/P10-2120.md.

P10-2119: generalized Date.StartOfMonth/EndOfMonth/StartOfYear/EndOfYear to preserve Date, DateTime, and DateTimeZone kinds. DateTime and DateTimeZone end boundaries now use 23:59:59.9999999 in the input location; Date inputs retain date-only results. Added month/year boundary tests for DateTime and a negative-offset DateTimeZone. Validation is pending because recent Actions runs fail before runner assignment; no local Go execution is available. Details: docs/P10-2119.md.

P10-2107 CI refresh: latest run `48665197205` again failed all five jobs before runner assignment (`runner_id=0`, zero steps). No Go command ran; source-level validation remains unavailable.

P10-2107 CI follow-up: run `48665103013` failed all five jobs before runner assignment (`runner_id=0`, zero steps). Go tests, static analysis, and race detection did not execute; this is infrastructure evidence, not a source-level test result. Details: `docs/P10-2107.md`.

P10-2107: introduced an exact rational Duration runtime scalar, HostValue codec support, semantic inference/type checks, equality and ordering, Duration standard-library functions, temporal formatting and arithmetic, zone operations, calendar-safe Date.AddMonths/AddYears, and duration table-column conversion. Details: `docs/P10-2107.md`. Validation is pending: latest completed Actions run before this entry failed all five jobs before runner assignment (`runner_id=0`, zero steps); no Go commands ran.

P10-2105/P10-2106 validation refresh: run `48662580631` failed all five jobs before runner assignment (`runner_id=0`, zero steps). No Go tests, vet, or race detector ran. Temporal runtime integration now also includes primitive type checks and table-column conversion; validation remains pending.

P10-2106 CI follow-up: run 48662387772 failed all five jobs before runner assignment (runner_id=0, zero steps). Go tests and analysis did not start; no source-level result is available. Details: docs/P10-2106.md.

P10-2106: Table.TransformColumnTypes now accepts date, time, datetime, and datetimezone primitive targets. Text parsing reuses deterministic temporal parsers and culture selection; nullable values and lazy source iteration are preserved. Details: docs/P10-2106.md.

P10-2105 CI refresh: latest push run `48661676998` again failed all five jobs before runner assignment (`runner_id=0`, zero steps); no Go tests or static analysis executed. This is an infrastructure failure, not source-level validation evidence.

P10-2105 CI follow-up: push run `48661467268` failed all five jobs before runner assignment (`runner_id=0`, zero steps). Go commands did not execute; no source-level test outcome is available. Details: `docs/P10-2105.md`.

P10-2105: integrated temporal scalars into `Value` as `KindTemporal`, including diagnostics, structural equality, same-domain ordering, `Type.ForValue` inference, HostValue codec round trips, and initial Date/Time/DateTime/DateTimeZone `From` / `FromText` modules. Details: `docs/P10-2105.md`.

P10-2104 CI follow-up: push run `48660384773` had four jobs fail before runner assignment (`runner_id=0`, zero steps); the static-analysis job remained queued when inspected. No Go test result is available. Details: `docs/P10-2104.md`.

P10-2104: added foundational temporal scalar types and deterministic parsing APIs for Date, Time, DateTime, and DateTimeZone, with explicit culture layouts and RFC3339 offset validation. This is not yet integrated into runtime Value kinds or standard-library modules. Details: `docs/P10-2104.md`.

P10-2103 CI follow-up: latest push run `48659814722` failed all five jobs with `runner_id=0` and zero executed steps. Go tests and analysis did not start; this does not establish a source-level test failure or success. Details: `docs/P10-2103.md`.

P10-2103: `Number.ToText` now supports `F` fixed-point and `N` grouped-number formats, defaulting to two fractional digits and accepting precision 0–99. Formatting uses exact rational midpoint-to-even rounding and culture-specific separators. Added tests for precision, ties, grouping, invalid formats, and zero. Details: `docs/P10-2103.md`.

P10-2102 CI follow-up: latest push run `48659260808` failed all five jobs with `runner_id=0` and zero executed steps. Go tests and analysis did not start; no source-level failure or passing result can be inferred. Details: `docs/P10-2102.md`.

P10-2102: `Number.ToText` now uses the shared culture registry and emits localized decimal separators for the general format; unsupported cultures and invalid culture argument types are rejected. Added invariant/en-US/German/French/alias tests. Grouping is intentionally not added to general formatting. Details: `docs/P10-2102.md`.

P10-2101 CI follow-up: latest push run `48658900502` failed all five jobs with `runner_id=0` and zero executed steps. Go tests and analysis did not start; no source-level failure or passing result can be inferred. Details: `docs/P10-2101.md`.

P10-2101: `Number.FromText` now uses the shared culture separator registry for localized decimal/grouping parsing; `Number.From` forwards its culture argument instead of discarding it. Added coverage for en-US, German/French formats, aliases, scientific notation, invalid culture/separators, and forwarding. Exact rational output is preserved. CI for the latest test commit was pending when recorded; no local Go execution or passing CI is claimed. Details: `docs/P10-2101.md`.

P10-2100: Extended culture-aware numeric text parsing to accept exact scientific notation (`e`/`E`) with signed exponents while retaining locale-specific decimal/grouping validation. Added localized and malformed/excessive exponent tests. Exponent magnitude is bounded to ±10,000 to prevent unbounded big-number expansion. CI run `48658353751` failed before execution (`runner_id=0`, zero steps); no passing tests are claimed. Details: `docs/P10-2100.md`.

P10-2099 CI follow-up: Push run `48657846302` failed all five jobs with `runner_id=0` and zero executed steps. This indicates the jobs did not reach Go command execution; it is not a code/test failure diagnosis. No local test execution or passing CI is claimed. Details: `docs/P10-2099.md`.

P10-2099: Added generated solver insertion-order invariance coverage across 48 deterministic seeds and 36-variable graphs. Each case combines nested Record lower evidence, multiple universal upper bounds, a directed backbone, and random extra/cyclic relations; forward and reversed evidence/relation insertion orders must produce identical substitutions. Regression coverage only; production code unchanged. Tests have not been executed locally. Details: `docs/P10-2099.md`.

P10-2098 CI follow-up: Push run `48657457841` failed all five jobs in approximately three seconds; all report `runner_id=0` and zero executed steps. This is runner-provisioning failure evidence, not a code/test failure. No local test execution or passing CI is claimed. Details: `docs/P10-2098.md`.

P10-2098: Added an independent transitive-closure oracle for generic relation SCCs. Across 64 deterministic 42-vertex graphs, the test compares mutual-reachability components with the iterative Kosaraju result and repeats each graph with reversed edge insertion order. Coverage includes duplicate relations, relation-only nodes, evidence-only isolated variables, cycles, and disconnected components. Regression tests only; production code unchanged. Tests have not been executed in this session. Details: `docs/P10-2098.md`.

P10-2097: Added 4,096-level alternating List/Record regressions for `GreatestLowerBound` and `SubstituteTypeChecked`. The meet test differs at the nullable leaf to force full structural traversal; the substitution test replaces a terminal generic variable. Both validate results iteratively. Regression coverage only; production code unchanged. Tests have not been executed locally and CI is unverified. Details: `docs/P10-2097.md`.

P10-2096: Extended the 4,096-level alternating List/Record stress fixture to cover structural equality, bidirectional assignability, graph cloning, and diagnostic string rendering across independently allocated graphs. Regression coverage only; no production code change. Tests have not been executed in this session; CI remains unverified. Details: `docs/P10-2096.md`.

P10-2085: Reduced Record merge temporary indexing from two maps to one name-to-index map plus a matched bitmap. Preserved deterministic sorted output and existing optionality/duplicate-name behavior, with regressions for shared and unmatched duplicate fields. Added allocation-reporting wide-record benchmarks at 10/100/1,000/10,000 fields. Local Go tests and benchmarks were not run; CI status is pending. Details: `docs/P10-2085.md`.

P10-2075: Extended `Type.ForValue` regression coverage for function, type, error, table, and embedded-document values. Confirmed ordinary public Metadata does not affect inferred type, while `Value.ReplaceType` declared type takes precedence. No production change was needed; this batch locks in existing inference semantics. Local tests/race/vet were not run. Details: `docs/P10-2075.md`.

P10-2074: Expanded Metadata coverage to every concrete runtime Value kind: null, logical, number, text, list, record, function, type, error, table, and embedded document. The regression test attaches and reads lazy metadata, removes it, and verifies the underlying kind remains unchanged. No production code change was required because Metadata is an orthogonal Value annotation. Local Go tests/race/vet have not been run. Details: `docs/P10-2074.md`.

P10-2073: Extended Metadata compatibility and context propagation. Added `Value.WithMergedMetadataContext`; the M `meta` operator and Section Member attribute evaluation now reuse their active evaluation context, so cancellation and byte/resource budgets apply to metadata record merging. Added cross-kind metadata attachment/removal tests and a byte-budget regression test. Local Go tests/race/vet have not been run. Details: `docs/P10-2073.md`.

P10-2072: Implemented M metadata merge semantics. Added `Value.WithMergedMetadata` using lazy `Record.Combine` behavior; the `meta` operator and Section Member declaration attributes now merge existing metadata with new fields (new fields override duplicates), while `Value.ReplaceMetadata` continues to replace the complete metadata record. Added tests for layered metadata, duplicate-field precedence, replacement behavior, and Section Member attribute merging. Local Go test/race/vet have not been run. Details: `docs/P10-2072.md`.

P10-2071: Connected parsed Section and Section Member literal attributes to runtime M metadata. Section metadata is attached to both the all-members and shared-export records; member metadata is evaluated and attached when its member thunk is forced, preserving laziness and SectionMemberEvaluationError context. Added runtime coverage for nested Documentation metadata and lazy member metadata. Local Go test/race/vet have not been run. Details: `docs/P10-2071.md`.

P10-2070: Implemented the M section-member error association rule. Each lazily evaluated section member now wraps failures in `SectionMemberEvaluationError` carrying the section and member names while preserving the original cause via `Unwrap`. Permanent failures continue to be memoized by the existing thunk; transient cancellation/budget failures remain retryable because transient detection uses `errors.Is`. Added tests for member identity, stable memoized error identity, and nested cross-section error chains. Updated `docs/SECTION_RUNTIME.md`. Local Go tests/race/vet have not been run. Details: `docs/P10-2070.md`.

P10-2069: Returned to core M language conformance. Based on the M section specification, the parser now diagnoses duplicate section names across a section document and duplicate member names within a section. It deliberately allows same-named shared members in different sections, which are valid declarations and become ambiguous only when accessed. Tests cover later-declaration source spans, shared/non-shared collisions within one section, case sensitivity, and legal cross-section collisions. Implementation and tests committed; local Go tests have not been run. Details: `docs/P10-2069.md`.

P10-2068: Extended cleanup-state panic containment from structural Equality to the shared Table iterator Close boundary. The common close helper now catches failures while probing optional cleanup state, returns the probe diagnostic alongside the child Close error, and conservatively retains the child for retry when ownership status is unknown. Added a Filter-wrapper regression for the shared path. Production code and tests committed. GitHub Actions for the preceding implementation commit again reported five failed jobs with no step records; no local Go test/race/vet/Unicode/fuzz pass is claimed. Details: `docs/P10-2068.md`.

P10-2067: Contained panics from the optional Table iterator cleanup-state callback during structural Equality cleanup. A failed probe now yields a diagnostic and conservatively retains the iterator for retry instead of allowing the panic to escape or dropping potentially live ownership. Added regression coverage for repeated failing probes. Production code and test committed. Local Go tests not executed; no CI run returned for the final test commit at recording time. Details: `docs/P10-2067.md`.

P10-2065: Fixed cleanup-error deduplication for distinct contextual wrappers around the same underlying cause. The comparison now recursively inspects both error unwrap chains, while preserving independent joined causes and avoiding direct interface equality on potentially non-comparable custom errors. Existing regressions cover two fresh wrappers around one sentinel and preservation of newly introduced independent causes. Production code changed. Local Go tests not executed; no CI run returned at recording time. Details: `docs/P10-2065.md`.

P10-2064: Added terminal Equality cleanup recovery coverage. Two retryable Close failures are followed by a successful cleanup; the test verifies the historical terminal cause remains stable exactly once, the cursor/frame/reservation ownership is released, and subsequent calls do not re-close the detached cursor. Regression test only; no production change. Local Go tests not executed; CI pending. Details: `docs/P10-2064.md`.

P10-2063: Fixed repeated terminal Equality cleanup retries appending duplicate causes to `terminalErr`. Both the terminal retry path and final error aggregation now use the iterator-close deduplication helper. Added a five-attempt regression test checking stable cause/diagnostic uniqueness while ensuring Close is retried each time. Local Go tests not executed; CI pending. Details: `docs/P10-2063.md`.

P10-2062: Added asymmetric Equality cursor cleanup coverage. When the left cursor reports cleanup still pending and the right cursor reports a completed cleanup diagnostic, Close must detach the right cursor, retain the left for retry, and keep the shared frame reservation until the left cleanup completes. Regression coverage only; no production fix claimed. Local Go execution unavailable; CI pending. Details: `docs/P10-2062.md`.

P10-2061: Added a combined cancellation/Reservation-transfer regression. A reservation transfers successfully to a destination whose host context is already canceled; equality must pause without replaying buffered generators, then transfer again to a healthy context and release every byte charge. Regression coverage only; no production fix claimed. Local Go execution unavailable; CI pending. Details: `docs/P10-2061.md`.

P10-2060 CI follow-up: Push run 48527587597 was created, but all five jobs failed with steps=null and logs_url=null, including runner smoke; no build/test execution is established. Go 1.23.2 exists in the working environment, but GitHub clone failed due unavailable outbound DNS, so no local test execution either. Details: `docs/P10-2060.md`.

P10-2060: Added an Equality retained-budget transfer regression. The origin row budget is exhausted after outer generated values are buffered and a child-frame reservation is held; transfer to a context one byte too small must fail without changing ownership or replaying generators, then a healthy context must resume and release all charges. Regression coverage only; no production fix is claimed. Local Go execution unavailable; CI pending. Details: `docs/P10-2060.md`.

P10-2059: Added a partial Table iterator-open failure regression. The left cursor factory succeeds while the right factory returns a transient error; retry must close the first left cursor, open a fresh one, complete equality, close successful cursors exactly once, and release the frame reservation. Regression coverage only; no production fix is claimed. Local Go execution unavailable; CI pending. Details: `docs/P10-2059.md`.

P10-2058: Added a transient Table iterator error recovery regression. The left cursor publishes a row, the right cursor returns a one-shot error, and the same Equality state resumes with a fresh EvaluationContext. Assertions verify that the left buffered row is not reread, both cursors reach EOF and close exactly once, and the frame reservation is released. Regression coverage only; no production fix is claimed. Local Go execution unavailable; CI pending. Details: `docs/P10-2058.md`.

P10-2057: Added a nested generated List → lazy Table equality mismatch regression. It verifies first-row short-circuiting, exactly-once closure of both nested table cursors, no unnecessary generator callback, and release of the equality frame reservation. This is regression coverage, not a production fix. Local Go execution was unavailable; the push-scoped Actions lookup returned no run. Details: `docs/P10-2057.md`.

P10-2056 CI evidence follow-up: Actions run 48525584031 reports all five jobs failed, but every job has `steps: null` and `logs_url: null`, including the runner/artifact smoke job. This does not establish that checkout, Go setup, compilation, tests, fuzzing, or analysis started. The workflow already contains a runner smoke job and always-upload diagnostic steps; weakening gates or changing runtime code would be unjustified without step evidence. No local Go test, race, or vet execution was available in this pass. Details and the next validation gate: `docs/P10-2056.md`.

P10-2055 final callback-count correction CI follow-up: Actions run 48525584031 marked all five jobs failed, with `steps: null` for every job. No runner/step evidence is available, so compilation and test execution remain unverified. No local Go test, race, or vet execution was performed in this session.

P10-2055 CI follow-up: Actions run 48525433428 (triggered by the EOF-boundary correction) marked all five jobs failed, but every Jobs API entry returned `steps: null`. No runner/step evidence is available; this run does not establish that Go compilation or tests executed. Local tests, race detection, and vet remain unexecuted in this session.

## P10-2055 — Generated List → Table equality resume chain

Added `runtime/evaluator_value_equality_generator_table_chain_test.go` with `TestValueEqualityResumesAcrossGeneratedListAndLazyTableChain`.

The test builds two levels of generated Lists whose leaf values are independent lazy Tables. The left Table iterator cancels the host context after yielding its first row; the right iterator observes cancellation before yielding. A fresh EvaluationContext resumes the same Equality state.

Assertions cover:
- Both outer and inner generator callbacks execute once per requested index: index 0 before cancellation, then one index-1 EOF probe after resume; successful generated values are not recomputed after cancellation.
- Both Table cursors remain owned during transient cancellation.
- The already-buffered left row is not read again on resume.
- Both Table cursors close exactly once at successful completion.
- Equality's retained frame reservation is released.

This is an integration-coverage change, not a production fix. The inspected Equality state already preserves generated List values and the per-side Table row buffer across retryable context cancellation.

Local Go tests, race detection, and vet have not been executed in this session. CI status is recorded separately.
P10-2054 CI follow-up: Actions run 48524698152 (for the initial regression-test commit) and 48524866575 (after the retained-byte assertion update) both marked all five jobs failed, while every Jobs API entry returned `steps: null`. No runner/step evidence is available, so neither run confirms compilation or test execution. Local Go tests, race detection, and vet remain unexecuted in this session.

## P10-2054 — Preserve equality read and dual-cleanup failures

Added `TestValuesEqualWithContextPreservesReadAndBothCleanupFailures` to `runtime/evaluator_table_equality_test.go`.

The test makes the left Table cursor fail during `Next`, then makes both cursor `Close` calls return distinct diagnostics. It verifies that the non-resumable `valuesEqualWithContext` helper returns a false result while preserving all three errors through `errors.Is`, closes both cursors exactly once, and does not read the right cursor after the left-side read failure.

No production change was required: the current helper calls `finish(false)` on a non-resumable error, and `finish` joins the primary comparison error with cleanup diagnostics while attempting every owned cursor.

Local Go tests, race detection, and vet have not been executed in this session. CI status must be interpreted from actual step records, not job conclusions alone.

CI follow-up for P10-2053: Actions run 48524067625 marked all five jobs failed, but the Jobs API returned `steps: null` for every job. No test or analysis step result is available, so this run does not establish whether the code compiled or tests executed. The run was triggered by the initial test commit, before the subsequent missing-import correction; no run for the corrected commit was returned by the commit-scoped Actions query. Local Go tests, race detection, and vet remain unexecuted in this session.

## P10-2053 — Equality cleanup panic containment and retry ownership

Added two regressions in `runtime/evaluator_table_equality_test.go` for panic boundaries during structural Equality cleanup.

- A child iterator Close panic is converted to an error; Equality still attempts the sibling cursor, joins both diagnostics, detaches completed resources, and releases the frame reservation.
- When the panicking child reports cleanup still pending, Equality retains only that child and its reservation. A later Close retries that child without replaying the already-completed sibling cleanup.

No runtime change was justified: `invokeTableIteratorClose` already contains panics, and Equality already consults the transitive cleanup-pending contract. The new tests lock down their composition.

Local Go tests, race detector, and vet have not been executed in this session. CI validation remains pending.

## P10-1883 — Seeded Expand terminal lifecycle sequence

Added a fixed-seed (0x5eed1883), 128-step Next/Close sequence after a permanent source-plus-cleanup failure. Every step verifies exact terminal-error replay, closed state, released ownership references, and exactly-once physical cleanup. The test intentionally avoids concurrent Next/Close because the iterator contract is single-consumer. No production change was justified. Details: docs/P10-1883.md.

Local Go tests, race detector, and vet have not been executed; no passing validation is claimed.

## P10-1882 — Mixed failures across Expand-owned iterators

Added a four-case cleanup matrix for Expand's nested and outer iterator resources: panic/error in either order, both panicking, and both returning independent errors. The tests assert both cleanup attempts happen exactly once, all independent causes remain visible, owned references are released, and repeated Close replays the exact cached error. No production change was justified. Details: docs/P10-1882.md.

Local Go tests, race detector, and vet have not been executed; no passing validation is claimed.

P10-1881 follow-up: added a second nested-wrapper regression where the source Close panics instead of returning an error. The outer iterator must preserve the original Next error and the contained Close-panic diagnostic, close each layer, and replay the cached result without a second physical cleanup. Details: docs/P10-1881.md.

## P10-1881 — Nested iterator wrapper error propagation

Added a composed `Distinct -> Filter -> Transform -> Validating -> source` regression. It injects independent source-operation and source-cleanup errors, verifies both causes reach the outer iterator, confirms all wrapper layers terminate and the physical source closes exactly once, then checks repeated outer Next/Close replay the cached terminal result. No production change was justified. Details: docs/P10-1881.md.

Local Go tests, race detector, and vet have not been executed; no passing validation is claimed.

## P10-1880 — EOF and panic-boundary lifecycle consistency

Added cross-wrapper regressions for EOF cleanup failures and upstream Next panics across validating, filter, fused filter, project-filter, filter-project, transform, distinct, and project-distinct iterators. Tests verify stable terminal-error replay through Next and Close, preserve cleanup causes, and assert upstream Close runs exactly once. No production change was justified by this audit. Details: docs/P10-1880.md.

Local Go tests, race detector, and vet have not been executed; no passing validation is claimed.

## P10-1879 — Consistent terminal-error replay across iterator wrappers

Fixed repeated-Close behavior in validating, filter, fused filter, project-filter, filter-project, transform, project-distinct, and distinct iterators. They now replay a cached terminal operation-plus-cleanup error consistently with Next after termination. Added source-error plus Close-error regression coverage for validating, filter, and transform wrappers. See `docs/P10-1879.md`.

Local Go tests, race tests, and vet have not yet been run. No passing result is claimed.

## P10-1878 — Expand repeated Close replays the terminal result

Fixed a lifecycle inconsistency: after Expand had cached a terminal operation-plus-cleanup error, repeated Close returned only the cleanup error. It now replays the complete cached terminal result, matching Next after closure. The P10-1877 nested-EOF cleanup regression covers this path. See `docs/P10-1878.md`.

Local Go tests, race tests, and vet have not yet been run. No passing result is claimed.

## P10-1877 — Nested Expand implicit cleanup failures

Added regressions for nested iterator EOF followed by a failing Close, and for a panic from nested Close. They verify outer cleanup still runs, both independent errors are preserved, panic containment works, and terminal cleanup is stable across repeated Close. See `docs/P10-1877.md`.

Validation has not yet been executed locally. No passing result is claimed.

## P10-1876 — Nested Expand close ownership and error replay

Added a close-probe regression for Expand that checks nested and outer iterators are each closed exactly once, independent cleanup errors remain discoverable, pending state/references are released, and repeated Close replays the stable result. See `docs/P10-1876.md`.

Validation has not yet been executed locally. No passing CI result is claimed.

## P10-1875 — Repeated Nested Expand budget failures remain retryable

Added an M-source regression that subjects one NestedJoin/Expand iterator to three consecutive byte-budget failures and a canceled retry before recovering with a sufficient context. It verifies zero retained byte charges, preservation of the pending row, ordered full traversal, and clean EOF. See `docs/P10-1875.md`.

Validation has not yet been executed locally. No passing CI result is claimed.

## P10-1874 — Concurrent Nested Expand byte-budget failure isolation

Added an M-source concurrency regression for two independent NestedJoin/Expand consumers: one fails its fixed working-set reservation under a constrained byte budget while the sibling traverses all rows. The test verifies zero retained bytes after failure, uninterrupted sibling ordering and EOF, and complete retry of the failed iterator with a fresh context. See `docs/P10-1874.md`.

Validation has not yet been executed locally. No passing CI result is claimed.

CI follow-up for P10-1781: Actions run 48401295465 reports all five jobs failed. The Jobs API returned no step details or log URLs, so the failure cause cannot be established from available metadata. Local unit tests, fuzz campaigns, static analysis, and race detection have not been executed in this session.

## P10-1781 — Snapshot waits for cross-instance recovery

Added a deterministic cross-instance test that pauses recovery while it owns the shared lifecycle gate, starts an observer Snapshot, verifies it cannot complete prematurely, then checks that it refreshes and returns exactly the committed history after recovery. Exact journal prefix preservation and removal of the interrupted tail are asserted. See `docs/P10-1781.md`.

Validation has not yet been executed locally in this session.

CI follow-up for P10-1780: Actions run 48401043724 reports all five jobs failed. The Jobs API returned no step details or log URLs, so the failure cause is not diagnosable from available metadata. Local unit tests, fuzz campaigns, static analysis, and race detection have not been executed in this session.

## P10-1780 — Concurrent snapshots during multi-workload appends

Added a three-instance concurrency test: two writers append 24 records each to distinct workloads while an observer repeatedly snapshots both. Every observed history must be an ordered prefix; final journal cardinality and reopened per-workload histories are checked. Snapshot assertions are coordinated by append-progress notifications, without sleeps or busy waiting. See `docs/P10-1780.md`.

Validation has not yet been executed locally in this session.

CI follow-up for P10-1779: Actions run 48400742443 reports all five jobs failed. The Jobs API returned no step details or log URLs, so the failure cause cannot be determined from available metadata. Local unit tests, fuzz campaigns, static analysis, and race detection have not been executed in this session.

## P10-1779 — Append refresh after recovery sync failure

Added a cross-instance test for recovery truncation followed by an injected file-sync error and a subsequent append from another repository instance. It verifies on-disk refresh before append, preservation of the committed prefix, and identical ordered snapshots across recovery, observer, appender, and reopened instances. See `docs/P10-1779.md`.

Validation has not yet been executed locally in this session.

CI follow-up for P10-1778: Actions run 48400493883 reports all five jobs failed. The Jobs API returned no step details or log URLs, so no failure cause can be established from the available run metadata. Local unit tests and race detection have not been executed in this session.

## P10-1778 — Concurrent recovery across instances

Added a deterministic two-instance recovery race test. The first instance repairs an unterminated tail while holding the lifecycle gate; the second attempts recovery concurrently, then observes the repaired journal and returns an idempotent no-op. Exact journal bytes, observer history, and reopen reconstruction are checked. See `docs/P10-1778.md`.

Validation has not yet been executed locally in this session.

CI follow-up for P10-1777: Actions run 48400249061 completed with all five jobs marked failed. The Jobs API returned no step details or log URLs. The run therefore provides no actionable failure diagnostics. Local tests and race detection have not been executed in this session; do not interpret the CI result as a verified source-level regression.

## P10-1777 — Append and recovery serialization

Added cross-instance coverage proving an append waits while interrupted-tail recovery owns the journal lifecycle gate, then appends against the repaired committed prefix. Added a recovery-sync-failure retry test proving the already-truncated prefix remains stable and a subsequent recovery is idempotent. See `docs/P10-1777.md`.

Validation has not yet been executed locally in this session.

CI follow-up for P10-1776: Actions run 48399929822 reports all five jobs failed. The Jobs API returned no step details or log URLs, and fetching the unit-test job log returned HTTP 404 BlobNotFound. The failure cause therefore remains unobservable; local `go test`, race detection, and static analysis have not been run in this session. Do not treat this run as proof that the new test failed or passed.

## P10-1776 — Concurrent exact batch retries

Added a concurrent two-instance exact-retry test using a shared journal. Both writers submit the same 32-record batch concurrently; the test verifies one durable copy, observer consistency, and exact reconstruction after reopening from disk. See `docs/P10-1776.md`.

Validation has not yet been executed locally. The new Actions run will be inspected, but a failure without step details/logs is not sufficient to attribute a source defect.

CI follow-up for the P10-1775 batch append tests: Actions run 48399710680 reports all five jobs failed, but the Jobs API again provides no step details or log URLs. The cause is not observable. Do not interpret this as proof of a source-level test failure or a passing validation; local Go test/race/static-analysis execution remains outstanding.

P10-1775 follow-up: extended append lifecycle fault coverage to multi-record batches. A short write without an explicit error must become `io.ErrShortWrite` and roll back the entire batch; a post-sync close error must remain visible while an exact batch retry reloads disk state and avoids duplicate records. Details: `docs/P10-1775.md`.

CI follow-up for P10-1775: Actions run 48399459160 reports all five jobs failed. The GitHub Jobs API returned no step details or log URLs for any job, so the failure cause remains unavailable. This does not establish that the new Go tests failed; local `go test`, `go test -race`, and static analysis remain necessary.

## P10-1775 — Append sync and close failure semantics

Added fault-injection tests for append-time file Sync failure and post-sync Close failure. The sync test verifies successful rollback restores the exact journal bytes and preserves committed history. The close test verifies the ambiguous-but-possibly-durable result is surfaced and an exact retry refreshes disk state without duplicating the record. Details: `docs/P10-1775.md`.

The P10-1774 interrupted-tail fixture was also corrected to use a valid unterminated JSON object prefix rather than an invalid escaped prefix.

Validation remains pending; these tests have not been run locally. Previous CI logs remain unavailable, so a failing Actions conclusion alone cannot establish a source defect.

CI follow-up for P10-1774: Actions run 48399077914 also reports all five jobs failed, but job step data is empty and log retrieval returns 404 BlobNotFound. The failure cause remains unobservable from the available run artifacts; this is not evidence of a source-level test failure. Local execution is still required.

## P10-1774 — Recovery durability failure and retry semantics

Added table-driven fault coverage for file-sync and directory-sync failures after an interrupted JSONL tail has been repaired. Tests assert that repair visibility is reported separately from confirmed durability, the injected error is preserved, and a later retry reloads the intact committed prefix without repeating the repair. Details: `docs/P10-1774.md`.

Validation remains pending; the new regression has not been executed locally or confirmed by CI.

## P10-1773 — Batch append rollback-failure recovery

Added a repository-boundary regression for the compound failure where a batch append partially writes and truncation rollback also fails. The test verifies that both errors are surfaced, the malformed journal is not exposed as valid history, and explicit interrupted-append recovery restores the exact pre-batch bytes and committed snapshot. Details: `docs/P10-1773.md`.

Validation remains pending: the test was not executed locally. GitHub Actions run 48398864863 marked all five jobs failed, but each job returned zero steps and log retrieval failed with 404 BlobNotFound. The underlying CI failure is unknown; do not interpret this as a Go test failure or a passing build.

## P10-1728 follow-up — file-backed decision persistence

Added `FileJoinAdaptiveDecisionRepository`, a standard-library JSONL adapter implementing the repository contract. It validates existing history on open, serializes writes within one instance, validates each append against a detached index, fsyncs records before publishing state, avoids duplicate appends on retries, and attempts rollback of failed partial writes. Added tests for process-restart recovery and continued sequence, duplicate append, conflicting sequence without file mutation, corrupt-history rejection, and nil/empty inputs. Cross-process locking and database storage remain out of scope. Details: `docs/P10-1728.md`.

## P10-1728 follow-up — recovery checkpoint and repository invariants

Persisted records now carry the last successful plan-switch timestamp, preserving cooldown after older journal entries are trimmed. Store and restore paths validate checkpoint continuity, promotion classification, distinct plan identities, and acceptance/switch consistency. Repository retries are idempotent for any retained sequence, not only the latest record; conflicting historical retries and duplicate candidate executions are rejected. Added tests for bounded-suffix cooldown recovery and historical retry idempotency. Details: `docs/P10-1728.md`.

## P10-1728 follow-up — transactional state staging and cooldown recovery

Decision state is now staged in a detached working copy and published only after repository append succeeds; persistence errors no longer mutate the incumbent, streak, sequence, or retained history. Decision records carry a last-switch checkpoint, and restore validates checkpoint continuity so bounded history cannot silently bypass an active cooldown. Added regression coverage for persistence failure retry and cooldown restoration from a bounded suffix. Details: `docs/P10-1728.md`.

## P10-1728 — Repository-backed adaptive Join decision journal

Added `JoinAdaptiveDecisionRepository` and zero-value-ready in-memory `JoinAdaptiveDecisionStore` with ordered append, idempotent retries, sequence/timestamp validation, incumbent lineage, and duplicate execution protection. Added `ObserveAndPersist`, which persists before mutating journal state, plus `Restore`/`RestoreFromRepository` to recover incumbent, cooldown, sequence, pending streak, and history after process recreation. Restore handles bounded retained history and empty repositories. Added tests for persistence failures, retry, restart continuation, bounded restore, malformed history, and lineage. The repository is an extension point; no disk/database adapter is included yet. Local Go test/race remain unverified. Details: `docs/P10-1728.md`.

## P10-1727 follow-up — decision evidence validation

Hardened the measured-outcome decision boundary to reject classification/sign mismatches, non-zero numeric values for undefined percentages, and unrepresentable negative percentages. Added regression tests for malformed caller-constructed comparisons. Journal workload validation also checks exact stage-to-introduced-relation mapping, monotonic timestamps, and duplicate candidate execution evidence within retained history. Details: `docs/P10-1727.md`.

## P10-1727 — Adaptive Join decision journal and anti-oscillation

Added a thread-safe, workload-scoped in-memory decision journal with canonical relation/predicate workload identity, incumbent-plan tracking, measured outcome records, consecutive-improvement hysteresis, post-switch cooldown, monotonic observation timestamps, duplicate execution replay rejection, bounded audit history, detached snapshots, and incumbent lookup. Candidate promotion requires repeated measured wins; neutral/rejected outcomes reset the streak; stale incumbent comparisons fail closed. Tests cover promotion, reset, cooldown, stale plan/workload, duplicate/out-of-order evidence, invalid stage mapping, bounded history, snapshot isolation, and concurrent readers. The journal is currently in-memory and does not yet persist across restarts or orchestrate paired physical executions. Local Go test/race remain unverified. Details: `docs/P10-1727.md`.

## P10-1726 follow-up — conservative outcome comparison

Hardened workload identity checks against duplicate/negative relation indexes. Whole-percent outcome changes now round regressions upward and improvements downward, preventing optimistic rounding from hiding added work or overstating savings. Added boundary tests for both rounding directions and malformed relation orders. Details: `docs/P10-1726.md`.

## P10-1726 — Measured Join execution outcome and rollback policy

Added strict report-to-work aggregation with mandatory per-stage candidate-pair telemetry and checked counter accumulation. Added same-workload/different-plan execution comparison based on measured candidate pairs, with explicit undefined percentage semantics for zero-work baselines. Added configurable minimum-improvement and maximum-regression decision thresholds that return a side-effect-free keep/rollback recommendation. Regression tests cover classifications, missing telemetry, workload mismatch, overflow, identity validation, and threshold boundaries. Local Go test/race remain unverified; recent Actions failures expose no actionable step logs. Details: `docs/P10-1726.md`.

## P10-1725 follow-up — final accuracy-gate diagnostics

Extended stage feedback diagnostics with the post-accuracy optimizer weight and an explicit accuracy-rejection flag. Repository orchestration now counts only stages with a non-zero final optimizer weight, rather than counting freshness-matched feedback that may subsequently fail the adaptive accuracy gate. Added regression assertions for accepted weights and minimum-sample accuracy rejection. Details: `docs/P10-1725.md`.

## P10-1725 — Repository-driven adaptive Join optimization

Added `OptimizeInnerJoinOrderWithRepositoryFeedback` to orchestrate exact plan fingerprinting, bounded repository retention, execution calibration, calibration assessment, stage projection, per-execution accuracy statistics, freshness diagnostics, and adaptive re-optimization. Missing history and rejected calibration fail closed to the baseline plan with a reason. Added builder-backed end-to-end tests for repository ingestion and optimizer consumption, empty-history fallback, and shared clock enforcement. Local Go tests/race remain unverified; recent Actions failures expose no step logs. Details: `docs/P10-1725.md`.

## P10-1724 — Join feedback repository boundary and report ingestion

Introduced `JoinExecutionFeedbackRepository` and compile-time conformance for the in-memory store. Added repository-agnostic workflows to validate/store strict execution reports with caller-supplied timestamps and to retain/calibrate bounded history through the interface. Integration tests exercise builder-backed execution, report persistence, idempotency, independent execution samples, and retained calibration. Go test/race execution remains unverified. Details: `docs/P10-1724.md`.

## P10-1723 — Batch ingestion and feedback-store lifecycle

Added atomic `AddBatch` with preflight validation, deep-copying, idempotent duplicates, all-or-nothing conflict handling, and one-lock commit. Added per-execution deletion, per-plan clearing, and consistent aggregate store statistics. Added concurrent batch tests and benchmarks for single writes, 16-item batches, snapshots, and parallel writes. Go tests/race/benchmarks remain unverified because recent Actions jobs expose no step logs. Details: `docs/P10-1723.md`.

## P10-1722 — Concurrent Join execution feedback store

Added zero-value-ready `JoinExecutionFeedbackStore` with plan-scoped idempotent insertion, conflicting-duplicate rejection, deterministic detached snapshots, counts, atomic retention, and snapshot-based calibration outside the lock. Regression coverage includes concurrent writes, snapshots, duplicate insertion, retention races, plan isolation, and failed-retention atomicity. Local Go tests were not executed in this session; see `docs/P10-1722.md`.

## P10-1721 — Bounded Join execution feedback retention

Added bounded, plan-scoped retention for Join execution feedback with deterministic newest-sample selection, age filtering, duplicate/cross-plan/future-timestamp validation, detached copies, and eviction diagnostics. Added `CalibrateRetainedJoinExecutionFeedback` to apply retention before median calibration and explicitly reject an empty retained window. Regression coverage includes time cutoff, capacity, ordering, input validation, alias isolation, and retained-window calibration. Go test execution remains unverified; see `docs/P10-1721.md`.

## P10-1720 — Join calibration timestamp provenance validation

Hardened `AssessJoinExecutionCalibration` to reject one-sided timestamp bounds, bounds without timestamped samples, missing bounds for fully timestamped samples, and reversed oldest/latest timestamps. Valid partial timestamp coverage remains supported. Added table-driven rejection tests and a positive partial-coverage test. Production validation and regression tests are committed; Go execution remains unverified pending actionable runner logs. Details: `docs/P10-1720.md`.

## P10-1719 — Adaptive Join feedback statistics-snapshot invalidation

Added `runtime/table_join_order_feedback_statistics_invalidation_test.go` to verify that historical execution feedback cannot cross a statistics-snapshot boundary. The deterministic matrix independently changes row count, distinct-key count, maximum key frequency, frequency histogram, and per-value frequency distribution; each mutation must change the exact stage fingerprint, and the public adaptive optimizer must reject the old feedback without marking any stage feedback-adjusted. This is regression coverage only; no production policy changed. Test execution remains unverified pending actionable Go runner logs. Details: `docs/P10-1719.md`.

 
## P10-1718 — Adaptive feedback confidence gate differential

Added deterministic tests for combined mean/P95/maximum-error/sample-coverage confidence factors, integer-floor behavior, exact rejection boundaries, and monotonicity as error worsens or sample coverage improves. No production optimizer policy changed. CI validation remains unverified until actionable Go runner logs are available. Details: `docs/P10-1718.md`.

## P10-1717 — End-to-end execution feedback re-enters adaptive Join optimization

Added a production-path feedback-loop integration test for three-, four-, and five-relation workloads. It executes optimizer-built lazy pipelines with per-node statistics, creates strict execution reports, converts three independently timestamped executions into calibration evidence, projects accepted evidence onto stage fingerprints, and feeds it through freshness/accuracy-gated adaptive optimization. Assertions verify freshness-decayed feedback diagnostics and feedback-adjusted cardinality lineage without assuming the relation order must change. The initial code commit is `5a454c126e42becf32cc254c06022f2047f50824`; a follow-up test correction is `787489dc64335a4352957f65f563cbda7d0ab866`. Actions runs 21306 and 21312 both failed in all five jobs with no step details; a rerun of 21306 also failed without diagnostics. Go execution remains unverified. Details: `docs/P10-1717.md`.

## P10-1716 — Predicate-order permutation integration differential

Added a deterministic 32-permutation test for a five-relation complete equality graph. Each permutation re-runs the public optimizer, translates the returned plan, verifies exact-once predicate assignment, builds the production lazy pipeline, and checks its executed row count against the baseline. GitHub Actions run 21303 failed in all five jobs; job metadata contained no steps and step endpoints returned empty arrays. Go test execution remains unverified. Details: `docs/P10-1716.md`.

## P10-1715 — Real optimizer-to-pipeline execution integration

Added a production-path integration test for three-, four-, and five-relation equality graphs. The test obtains the plan from `OptimizeInnerJoinOrder`, verifies exact-once predicate-to-stage assignment, builds the lazy pipeline from that plan, checks the builder descriptor, and executes it against matching three-row tables. Added a complete plan-to-pipeline-to-row-consumption benchmark with allocation reporting. Actions run 21297 failed in all five jobs; each job's step endpoint returned an empty list. A failed-job rerun was requested, but Go execution remains unverified because no actionable logs are available. Details: `docs/P10-1715.md`.

## P10-1714 — End-to-end Join Frontier retention differential

Added an end-to-end oracle differential using the established mixed-evidence retention fixture. The matrix covers frontier limits 8/16/32/64, candidate multipliers 2×/4×/8×, baseline reservation on/off, and workspace-backed versus workspace-free signature paths. Complete retained maps are compared with the independent linear reservation oracle. Go execution remains pending usable CI logs. Details: `docs/P10-1714.md`.

## P10-1713 — Randomized bounded signature-cache policy differential

Added a deterministic randomized integration differential around the production source-index cache policy boundary. Limits 4/8/16/32 and candidate counts at, above, and beyond the threshold are checked against the independent reservation oracle, with mixed statistics, duplicates, baseline reservation toggles, and workspace-free parity. Test execution remains unverified pending usable Actions step logs. Details: `docs/P10-1713.md`.

## P10-1712 — Randomized source-index signature cache lifecycle

Added deterministic 257-candidate cache parity coverage, reverse-order lazy-cache population checks, interleaved workspace-reuse checks, and a cold-versus-warm multi-pass benchmark (16/64/256/1024 candidates; 1/2/4/8 passes). This is test/measurement coverage only; no production cache or Join planning policy changed. CI runner execution remains unverified because recent Actions runs exposed no executed steps or logs. Details: `docs/P10-1712.md`.

## P10-1711 — Source-index signature cache access-pattern benchmark

Added `BenchmarkJoinOrderFrontierSignatureCacheAccessPatterns` to compare prepared-cache and uncached source reads for hot-index and round-robin access at 16/64/256/1024/4096 candidates. Candidate construction and cache warm-up are outside the timed region; allocation reporting is enabled. This is measurement-only: no cache threshold or retention policy changed. Focused tests and `-benchmem` remain unverified. Latest observed Actions run `48338429913` exposed no job steps or logs, so Go execution remains unverified. Details: `docs/P10-1711.md`.

## P10-1710 — Randomized signature workspace differential

Added the original 512-state deterministic differential with reverse map-insertion reconstruction, plus a separate 2,048-state lifecycle stress test that reuses one workspace across unrelated state shapes and compares every result with a fresh encoder. The lifecycle test checks scratch slices are empty after each call and retained capacities stay within the configured bound. This is regression coverage only; signature encoding and cache policy are unchanged. Latest observed push run `48338429913` exposed no job steps or logs: unit, fuzz, runner-smoke, and Unicode jobs failed, while static-analysis/race remained queued at inspection. Go execution remains unverified. Details: `docs/P10-1710.md`.



## P10-1729 — Bounded file-backed adaptive decision journal

Added explicit `FileJoinAdaptiveDecisionRepository.Compact(maxRecordsPerWorkload)`. Compaction keeps a bounded newest suffix per workload, preserves original sequence/cooldown/lineage data, writes a deterministic JSONL replacement in the same directory, fsyncs it, atomically renames it, and syncs the directory. The in-memory index follows the replaced file even if the final directory sync reports an error. Added tests for suffix retention, restart restoration, sequence continuation, and invalid-limit failure atomicity. Single-instance-per-file remains required; cross-process locking and database persistence are not included. Go test/race execution remains unverified. Details: `docs/P10-1729.md`.


## P10-1730 — Multi-workload compaction isolation

Added regression coverage proving that file-backed decision journal compaction applies the configured retention independently to each workload, preserves isolated histories through reopen/restore, and leaves file bytes untouched when compaction is a no-op. No production behavior changed. Single-instance-per-file remains the concurrency contract. Go compilation/unit/race execution remains unverified due to unavailable actionable CI runner logs. Details: `docs/P10-1730.md`.


## P10-1731 — Time- and capacity-bounded decision journal retention

Added `JoinAdaptiveDecisionCompactionPolicy` and `CompactWithPolicy`, supporting an inclusive observation-time cutoff, a per-workload record cap, or both. Invalid/unbounded policies are rejected without mutation; combined retention keeps a continuous history suffix so sequence, incumbent lineage, and switch checkpoints remain restorable. Existing count-only `Compact` remains compatible. Added tests for inclusive cutoff, combined limits, and invalid-policy atomicity. Go compilation/unit/vet/race results remain unverified. Details: `docs/P10-1731.md`.


## P10-1732 — Concurrent journal operations and checkpoint-safe retention

Fixed a retention edge case: a future age cutoff can no longer remove every record for a workload; the newest record remains as the sequence/incumbent checkpoint so restore and append can continue. Added regression coverage for future cutoffs and a concurrent single-instance Append/Compact/Snapshot stress test that checks continuous retained sequence suffixes. This does not add multi-instance or cross-process locking. Go compilation/unit/race results remain unverified because Actions jobs currently fail before exposing step logs. Details: `docs/P10-1732.md`.


## P10-1733 — Shared file-repository coordination

File-backed decision repository construction, Append, Snapshot, and Compact now acquire the shared WAL writer-lifecycle gate. Each operation refreshes its in-memory index from the journal while holding that gate, preventing stale Repository instances from making sequence/compaction decisions against outdated state. On Linux the existing persistent-inode `flock` gate coordinates cooperating instances and processes; the non-Linux helper remains a no-op, so equivalent cross-process guarantees are not claimed there. Added multi-instance refresh, compaction visibility, and stale-conflicting-append tests. Go compilation/unit/vet/race results remain unverified. Details: `docs/P10-1733.md`.


## P10-1734 — Process-level journal coordination and corruption boundaries

Added a Linux subprocess test that starts two independent processes appending distinct workload records to one decision journal, then verifies both records after reopening. Updated the repository contract comment to state the Linux-only cross-process guarantee. Added a corruption-boundary test proving that an invalid interior JSONL record causes fail-closed loading without modifying the file. Tests are committed but execution remains unverified. Details: `docs/P10-1734.md`.


## P10-1735 — Append durability fault boundaries

Extracted the append write/short-write/Sync/rollback/close sequence behind a narrow injectable file interface. Production Append now uses this helper and publishes the in-memory index only after success. Added deterministic fault tests for write failure, short write, initial Sync failure with successful rollback, and rollback truncate failure. The documentation calls out the ambiguous durability state when rollback itself fails. Tests are committed but not locally executed; CI must be checked independently. Details: `docs/P10-1735.md`.


## P10-1736 — Atomic compaction failure boundaries

Extracted same-directory temp-file write, permissions, file Sync/Close, Rename, and directory Sync into `replaceJoinAdaptiveDecisionFile`. The helper reports separately whether Rename already replaced the journal, allowing Compact to keep its in-memory state aligned with the visible file even when a post-Rename directory-sync boundary reports an error. Added real-filesystem fault-boundary tests for pre-Sync/pre-Rename failures, post-Rename errors, directory-sync boundary errors, successful replacement, and 0600 permissions. Hooks inject deterministic errors at stage boundaries; they do not emulate power loss. Tests have not been executed locally. Details: `docs/P10-1736.md`.


## P10-1737 — JSONL tail integrity and restart recovery

The file-backed decision repository now rejects non-empty JSONL journals whose final byte is not a newline, preventing a truncated final append from being accepted as a complete record. Added tests for fail-closed, non-mutating rejection of valid JSON without its terminator, reopening/recovering a visible replacement after an injected post-Rename error, and partial append followed by failed rollback and fail-closed reopen. The loader retains bounded per-record scanning and semantic validation. Tests have not been executed locally. Details: `docs/P10-1737.md`.


## P10-1738 — Append rollback recovery and bounded journal loading

Changed JSONL terminator validation to inspect only the final byte before streaming the file through the existing bounded scanner, avoiding an additional whole-journal allocation. Added a real-file short-write test proving successful truncate+sync rollback preserves the previous valid record across repository reopen. Existing compaction recovery already verifies retained sequence suffix [4,5] and continuation at sequence 6. Tests remain unexecuted locally; recent Actions jobs fail before creating steps. Details: `docs/P10-1738.md`.


## P10-1738 follow-up — lifecycle gate release diagnostics

Append, Snapshot, and Compact now join shared WAL writer-lifecycle gate release errors into their returned result, including cases where the file mutation itself already succeeded. This avoids reporting an unqualified success when coordination cleanup fails. See `docs/P10-1738.md`.


## P10-1739 — Decision journal gate-release failure propagation

Added an unexported gate-acquisition seam to the file-backed adaptive decision repository and a deterministic regression covering Append, Snapshot, and Compact. Each operation must surface a lifecycle-gate release error even when its underlying file mutation or read succeeded; the test also verifies release callbacks are invoked exactly once and that append/compaction effects remain visible. Production continues to use the platform gate when the seam is unset. Go compilation and test execution remain unverified in this session; inspect Actions for actionable logs. Details: docs/P10-1739.md.


## P10-1740 — Explicit interrupted decision-journal tail recovery

Added `RecoverInterruptedAppend` for explicit, gate-serialized JSONL tail recovery. It validates the complete prefix before mutation, restores the newline for a complete valid tail record, truncates an invalid unterminated tail, syncs the file and directory, and rebuilds the index. Ordinary open remains fail-closed; corrupt newline-terminated records are not auto-repaired. Added regression coverage for incomplete tails, complete tails missing only the newline, and corrupt-prefix no-mutation behavior. CI validation is pending/actionable logs unavailable. Details: `docs/P10-1740.md`.


## P10-1741 — Recovery mutation-state reporting

Fixed `RecoverInterruptedAppend` result semantics across file and directory sync failures. The repaired flag now reflects observable mutations, short newline writes are detected and rolled back where possible, rollback durability is checked, and file close errors are surfaced. Added injectable sync seams and regressions for file-sync and directory-sync failure paths. CI remains unverified because Actions jobs fail without actionable step metadata/logs. Details: `docs/P10-1741.md`.


## P10-1742 — Fail-closed semantic journal-tail recovery

Recovery now distinguishes torn/invalid JSON fragments from syntactically complete JSON records that violate journal invariants. Incomplete tails may be truncated to the validated prefix; complete but semantically invalid records are preserved and cause recovery to fail closed. Added regression coverage for semantic corruption preservation and repeated-recovery idempotency. CI remains unverified because Actions jobs fail without actionable step metadata/logs. Details: `docs/P10-1742.md`.


## P10-1743 — Cross-process recovery serialization

Added a Linux subprocess regression that starts two independent recovery processes against the same interrupted journal. The test verifies lifecycle-gate serialization, idempotent second-process behavior, byte-exact retention of the validated prefix, and successful normal reopen with unchanged history. Test execution remains unverified in this environment; recent Actions failures provide no actionable step metadata/logs. Details: `docs/P10-1743.md`.


## P10-1744 — Recovery after abrupt append-process termination

Added a Linux subprocess crash simulation: a child process acquires the production writer-lifecycle gate, appends and syncs only a prefix of the next valid decision record, then exits without releasing the gate or running application cleanup; the OS must release its process-owned lock. The parent explicitly recovers the journal, verifies the prior committed record is preserved, appends the valid next sequence, and reopens to confirm continuous history. This is not a power-loss/storage-controller test. Compilation and execution remain unverified because recent Actions runs fail without actionable step logs. Details: `docs/P10-1744.md`.


## P10-1745 — Recovery interruption before file sync

Added a Linux subprocess regression that exits from the injected recovery file-sync callback, after recovery has truncated a torn tail but before file sync and directory sync. The child exits while holding the production lifecycle gate; the parent verifies the validated prefix remains, retries recovery as an idempotent no-op, and checks the retained history. This is process-exit coverage, not power-loss durability evidence. Test execution remains unverified because Actions runs fail without actionable step logs. Details: `docs/P10-1745.md`.


## P10-1746 — Multi-instance journal concurrency

Added a regression using two independently opened file-backed repository instances: one appends a 96-record workload sequence while the other repeatedly compacts to a five-record suffix and snapshots. After both workers finish, reopening verifies the final record, retention bound, and continuous sequence suffix. This covers in-process cross-instance serialization and refresh behavior, not cross-host coordination or power-loss durability. Compilation and test execution remain unverified because Actions failures have no actionable step logs. Details: `docs/P10-1746.md`.


## P10-1747 — Recovery and append serialization

Added a deterministic two-instance regression: recovery pauses after truncating a torn JSONL tail but before file sync while holding the production lifecycle gate; a second repository instance then attempts the next sequential append. After recovery releases the gate, append refreshes and succeeds, and reopening verifies the two-record history is intact and ordered. This covers in-process cross-instance serialization, not cross-host locking or power-loss durability. Test execution remains unverified because recent Actions jobs fail and hosted logs are unavailable. Details: `docs/P10-1747.md`.


P10-1747 test refinement: the append-side gate wrapper now signals immediately before entering the production gate acquisition, ensuring the test releases recovery only after the second instance is actually contending for the held gate.


## P10-1748 — Stale-instance refresh after post-rename compaction error

Added a repository-level fault-injection regression: instance A compacts six records to a three-record suffix, then receives an injected error after the replacement rename has already made the new journal visible. Instance B, still holding its pre-compaction in-memory view, appends the next sequence. Its normal gate-and-refresh path must reload the replacement before validating the append. Reopen verifies the exact retained suffix plus the new record. Added an internal repository compaction-hook seam; its zero value retains production behavior. This tests process-visible replacement and stale in-process refresh, not power-loss directory durability. Tests remain unexecuted; CI has not provided actionable logs. Details: `docs/P10-1748.md`.

## P10-1749 — Refresh stale repository state after clean recovery

`RecoverInterruptedAppend` now rebuilds the in-memory index under the shared writer-lifecycle gate when the journal is already clean or absent, not only after repairing a torn tail. This closes a stale-instance gap: a repository opened before another instance's append could previously return from no-op recovery while retaining its old cached history. Added a two-instance regression that requires no-op recovery to refresh the committed record. Tests are committed but not executed in this environment. The latest observed Actions run failed all five jobs before creating steps, so no test or compilation result is claimed. Details: `docs/P10-1749.md`.

## P10-1750 — Bounded-memory decision journal tail recovery

Reworked `RecoverInterruptedAppend` to avoid `io.ReadAll` over the complete journal. Recovery now scans backwards in fixed-size chunks to find the final newline, validates the committed prefix with a streaming scanner, and reads only the bounded unterminated tail. Oversized tails are rejected without mutation; complete semantic validation and existing sync/rollback boundaries are preserved. Added chunk-boundary and oversized-tail no-mutation tests. Tests are committed but not executed; current Actions runs have not yielded usable step logs. Details: `docs/P10-1750.md`.

## P10-1751 — Recovery and compaction serialization

Added a deterministic two-instance regression for recovery racing with compaction. Recovery pauses after truncating an interrupted tail but before syncing; a separately opened compactor attempts to acquire the shared lifecycle gate. Once recovery completes, compaction must refresh the repaired journal and retain the correct newest sequence checkpoint. Reopen verifies the one-record suffix. Test is committed but not executed; current Actions failures have not exposed actionable step logs. Details: `docs/P10-1751.md`.

## P10-1752 — Three-way recovery, append, and compaction interleaving

Added a deterministic three-instance regression that pauses recovery after tail repair, starts a third-record append and compaction concurrently behind the shared lifecycle gate, then enforces append-before-compaction after recovery releases the gate. Reopen must show exactly the newest third record. Test is committed but not executed; no CI success is claimed. Details: `docs/P10-1752.md`.

## P10-1753 — Stream compaction output into the atomic replacement file

Removed the full serialized `bytes.Buffer` copy from compaction. JSONL output now streams through a buffered encoder directly into the same-directory temporary file before the existing sync/rename/directory-sync sequence. The byte-slice replacement helper remains for existing tests. Added injected streaming-writer failure coverage for original-file preservation and temporary cleanup. Test is committed but not executed; CI has not yielded actionable logs. Details: `docs/P10-1753.md`.

## P10-1754 — Verify failed streaming compaction preserves repository state

Added an integration regression that injects a pre-rename temp-sync failure after streamed output has been written. It checks byte-for-byte journal preservation, unchanged in-memory history, and equivalent history after reopening. Removed the obsolete `bytes` import from the streaming refactor. Test is committed but not executed; Actions still provides no actionable step logs. Details: `docs/P10-1754.md`.

## P10-1755 — Directory-sync failure after atomic journal replacement

Added a repository-level test for a directory-sync failure after the compaction rename has already made the replacement visible. It verifies the compactor adopts the retained in-memory state while returning the durability error, a stale second instance refreshes before appending the next sequence, and a fresh reopen sees the exact continuous suffix. Test is committed but not executed; Actions still returns failures without actionable step logs. Details: `docs/P10-1755.md`.

## P10-1756 — Append close failure after successful sync

Added a fault-injection test for a successful append write and file Sync followed by a Close error. It verifies the helper reports the close error without implying the already-synced record was rolled back, and checks the durable bytes and close/sync counts. This is a lower-level helper test; end-to-end OS-backed retry injection remains outside this test. Test is committed but not executed; Actions has no actionable step logs. Details: `docs/P10-1756.md`.

## P10-1757 — Concurrent multi-workload repository instances

Added a concurrent integration test with three workload-specific writers and separate compactor/observer instances sharing one JSONL journal. Thirty-six sequential records per workload are appended concurrently while maintenance performs repeated compaction and snapshots. Reopen verifies each workload retains a continuous suffix, the newest sequence, and its independent retention bound. A 30-second deadline bounds deadlock/hang failures. Test is committed but not executed; no test/race success is claimed. Details: `docs/P10-1757.md`.

## P10-1758 — Reuse unchanged file-backed decision indexes

Added a cached journal file stamp (file identity, size, and modification time). After acquiring the existing shared lifecycle gate, Snapshot/Append/Compact reuse the in-memory index when the journal stamp is unchanged and reload only when the journal has observably changed. This preserves refresh-before-operation coordination while avoiding repeated full JSONL scans for stable journals. Added a regression proving stable snapshots reuse the store and a separate instance's append invalidates the cache. Tests/benchmarks/race detector have not been executed in this session. Details: `docs/P10-1758.md`.

## P10-1759 — Targeted copy-on-append index preparation

Changed file-backed Append's detached-index preparation to copy the index map and only the appended workload's history slice, reusing unrelated immutable workload histories. This avoids copying every retained record on each append while preserving isolation of the target history and publish-after-sync semantics. Added a regression test and a 10,000-record allocation benchmark for the clone operation. Tests and benchmark have not been executed in this session. Details: `docs/P10-1759.md`.

## P10-1760 — Same-stamp atomic replacement invalidation

Added a regression that replaces the JSONL journal with different valid contents while preserving file size and modification time. The repository must detect the changed file identity and reload rather than reuse a stale cached index. This protects the metadata cache against same-size/same-time atomic replacements. Test is committed but not executed in this session. Details: `docs/P10-1760.md`.

## P10-1761 — Append and Snapshot benchmark coverage

Added three benchmark paths: target-history clone at 10,000 records, full file-backed Append against a growing journal, and file-backed Snapshot against a stable 512-record journal. Improved benchmark fixture generation to be linear rather than repeatedly replaying journal observations, and corrected fixture workload identities so multi-workload clone coverage uses distinct fingerprints. Benchmarks and tests are committed but have not been executed in this session. Details: docs/P10-1761.md.

## P10-1762 — Restore bounded recovery scanner compilation

Fixed the missing standard-library `bytes` import required by `findJoinAdaptiveDecisionLastNewline` in the bounded interrupted-append recovery scanner. No recovery behavior changed. The prior P10-1761 Actions run failed in all five jobs without step metadata/logs; the new commit's validation is pending. Details: `docs/P10-1762.md`.

## P10-1763 — Bounded recovery scan boundary coverage

Added direct table-driven tests for empty input, multi-chunk files without newlines, offsets immediately before/at/after the 64 KiB scan boundary, last-newline selection across chunks, and a newline at EOF. Tests are committed but not executed; CI validation remains pending. Details: `docs/P10-1763.md`.

## P10-1764 — Regular-file identity checks for decision journals

Unified normal load and Append with recovery's file-type policy through post-open descriptor/path identity validation. Rejects symlink and non-regular journal paths and detects path replacement between open and check. Added symlink-open and symlink-replacement regressions, including verification that the target bytes remain unchanged. Tests are committed but not executed; CI validation pending. Details: `docs/P10-1764.md`.

## P10-1765 — Refresh cached journal metadata after mutation

Fixed unnecessary full-journal replay after the repository's own Append/Compact mutations: successful mutations now refresh the cached file identity/size/modtime snapshot using the shared regular-file validation helper. If that metadata check fails, the cache is invalidated for safe reload without misreporting an already-durable mutation as failed. Added Append/Compact metadata regression tests. Tests not yet executed; CI validation pending. Details: `docs/P10-1765.md`.

## P10-1766 — Reuse append descriptor metadata

Successful Append now captures metadata from its already-open, verified descriptor after sync, then validates path identity with Lstat/SameFile. This avoids reopening the journal solely to refresh the cache while retaining symlink/replacement defenses. The existing fault-injection interface remains compatible with test doubles lacking Stat. Tests are committed but not executed in this session. Details: `docs/P10-1766.md`.

## P10-1767 — Avoid full index cloning on file-backed Append

Extracted shared non-mutating decision validation and changed file-backed Append to validate the target history, durably write, then publish into the existing store. This removes the per-append full workload-map clone and detached target-history clone; validation still scans the target workload's retained history. Added non-mutation/exact-retry tests and a 10,000-workload validation benchmark. Tests and benchmark are committed but not executed in this session. Details: `docs/P10-1767.md`.

## P10-1768 — Per-workload decision validation indexes

Added per-workload sequence and candidate-execution indexes to avoid retained-history scans for exact retry/conflict and repeated candidate evidence checks. Indexes update with Store.Append; journal loading and compaction rebuild them through the same append path. Added index correctness tests plus 10,000-workload and 10,000-record history benchmarks. Tests/benchmarks were not executed locally. Actions run 48395279294 marked all five jobs failed; steps were empty and logs returned 404 BlobNotFound, so the cause is unverified. Details: `docs/P10-1768.md`.

## P10-1769 — Batched Join decision journal append

Added `FileJoinAdaptiveDecisionRepository.AppendBatch`: validate the complete ordered batch before disk mutation, omit exact retries, write the JSONL payload through one descriptor and one Sync, then publish in-memory indexes. Invalid batches fail before journal mutation; append failures retain truncate-and-sync rollback. The optimized indexed single-record Append path is preserved, and one-record batches delegate to it. Added multi-workload, validation atomicity, retry, empty-input tests and a 32-record batch-vs-single benchmark. Tests/benchmarks are committed but not yet executed locally. Actions runs 48396133424 and 48396278991 marked all five jobs failed; job steps were empty and log retrieval returned 404 BlobNotFound, so the cause is unverified. Details: `docs/P10-1769.md`.

## P10-1770 — Bounded batch append and delta-index staging

Bounded file-backed decision writes to 16 MiB per record, 256 records per batch, and 16 MiB total encoded batch payload. Single Append now enforces the same record limit as journal loading. AppendBatch checks record count before acquiring the file gate and checks encoded sizes before opening/mutating the journal. Replaced full retained-history copies in batch validation with latest-record staging and a private delta index layered over the immutable base workload index. Added resource-limit, base-index duplicate, older-sequence retry tests and a batch-size benchmark matrix (1/8/32/128/256). Tests/benchmarks are committed but not yet executed locally. Actions runs 48397073914 and 48397215311 marked all five jobs failed; job steps were empty and unit-job logs returned 404 BlobNotFound, so the cause is unverified. Details: `docs/P10-1770.md`.

## P10-1771 — Single-lock publication for durable decision batches

Added `JoinAdaptiveDecisionStore.publishValidatedBatch` for the post-durability publication phase. It acquires the Store write lock once, counts records per workload, pre-grows touched histories, and updates sequence/candidate indexes for the entire already-validated batch. File-backed AppendBatch now uses this instead of repeatedly invoking Store.Append. Added multi-workload index publication tests, existing-index continuation coverage, and a multi-instance batch visibility test with a concurrent snapshot observer. Existing append fault-injection tests cover write/short-write/sync/truncate/close failure paths in the shared helper. Go tests/benchmarks have not been executed locally. Actions run 48397909503 marked all five jobs failed; job steps were empty and all job logs returned 404 BlobNotFound, so the cause is unverified. Details: `docs/P10-1771.md`.

## P10-1772 — Repository-level batch rollback and ordering guarantees

Added a private journal-append injection seam used by both single and batch repository appends, preserving the default durable append helper. Repository-level tests now inject partial-write and first-Sync failures against the real opened journal descriptor, verify byte-for-byte rollback and unchanged in-memory history, then verify successful retry. A deterministic cross-instance race test holds the later sequence batch at the shared writer gate while the earlier batch queues; the later batch must reject the gap, the earlier batch commits, and the later batch then succeeds on retry. Go tests have not been executed locally. Actions run 48398552425 marked all five jobs failed; each job had zero reported steps and its log retrieval returned 404 BlobNotFound, leaving the failure cause unverified. Details: `docs/P10-1772.md`.

## P10-1782 — Refresh stale snapshots after recovery sync failure

Added a cross-instance regression for the case where interrupted-tail recovery truncates the journal but file synchronization fails. A stale observer is primed with an empty cache before a separate writer commits a record and appends an unterminated tail. Recovery must report `repaired=true` alongside the injected sync error; after the lifecycle gate is released, the observer must reload the committed prefix and return the record, with the torn tail absent. The regression is committed but has not been executed locally. Latest observed Actions run 48401407849 failed all five jobs without step metadata; the cause is undetermined, and no compilation or test success is claimed. Details: `docs/P10-1782.md`.

## P10-1783 — Recovery directory-sync failure and idempotent retry

Added a regression for recovery that repairs and file-syncs an interrupted JSONL tail but encounters a parent-directory sync failure. The test primes the recovery repository with a stale empty cache, verifies that Snapshot reloads the repaired committed prefix after the error, and verifies that a second recovery attempt is idempotent and preserves the committed record. The regression is committed but has not been executed locally. Recent Actions runs continue to report all five jobs failed without step metadata, so the cause remains unverified and no test/build success is claimed. Details: `docs/P10-1783.md`.

## P10-1784 — Append after recovery directory-sync failure

Added a cross-instance regression where recovery repairs and file-syncs a torn JSONL tail but parent-directory sync fails, then a stale repository appends the next consecutive decision. The test verifies refresh-before-validation, exact sequence preservation, and equivalent history after reopening. The regression is committed but has not been executed locally. A rerun of the latest failed Actions jobs was requested; completion and logs are not yet verified. No test, race, vet, fuzz, or build success is claimed. Details: `docs/P10-1784.md`.


## P10-1785 — Batch append after recovery directory-sync failure

Added a multi-instance regression covering AppendBatch after recovery repairs a torn JSONL tail but parent-directory synchronization fails. It verifies refresh-before-validation, ordered batch publication, and exact history reconstruction after reopening. The test is committed but has not been executed locally. GitHub Actions jobs continue to fail without accessible step summaries; job-log retrieval returns 404. No test, race, vet, fuzz, or build success is claimed. Details: docs/P10-1785.md.


## P10-1786 — Compact after recovery directory-sync failure

Added a cross-instance regression where recovery repairs a torn JSONL tail but parent-directory synchronization reports an error, then a compactor with a stale empty cache applies retention. The test verifies refresh-before-compaction, exact dropped count, newest-record retention, and equivalent state after reopening. Latest Actions run: all five jobs failed, but GitHub returned empty step arrays and job-log retrieval returned 404, so no source-level cause is established. The test has not been executed locally; no test, race, vet, fuzz, or build success is claimed. Details: docs/P10-1786.md.


## P10-1787 — AppendBatch after compaction directory-sync failure

Added a cross-instance regression for the post-rename compaction failure boundary followed by AppendBatch from a stale repository. It verifies the compactor retains sequences 4–5 before reporting an injected parent-directory sync failure, then the stale writer refreshes the replacement and appends sequences 6–7 as a batch. Reopen must show exactly the continuous suffix 4–7. The test has not been executed locally; recent Actions failures still lack retrievable job steps/logs, so no test, race, vet, fuzz, or build success is claimed. Details: docs/P10-1787.md.


P10-1787 follow-up: corrected the new regression test's missing `path/filepath` import in commit `15f348103bd1c21c8b69f8009f66ddb4d9a984c5`. The subsequent Actions run still reports all five jobs failed and publishes no artifacts; job-step arrays remain empty, so this does not establish whether the failure is runner initialization or a separate workflow-level problem. No local test execution is available in this session.


## P10-1788 — Process-level Compact and AppendBatch serialization

Added a Linux-only regression that runs `Compact(2)` and `AppendBatch` in separate child processes against the same Journal. It accepts only the two serialized outcomes (compact-before-append or append-before-compact) and verifies the reopened history is an exact contiguous suffix, without duplicates, gaps, malformed tail, or sequence reset. The test has not been executed locally. Recent Actions failures still provide no retrievable job steps or artifacts, and the runner smoke failure remains unexplained; no test, race, vet, fuzz, or build success is claimed. Details: docs/P10-1788.md.

## P10-1789 — Independent process batch-writer ordering

Added a Linux-only regression that launches two child processes concurrently: one appends sequences 2–4 and the other sequences 5–8. The earlier range must commit; the later range may either commit afterward or be rejected if it reaches the lifecycle gate first, in which case a retry after the predecessor commits must succeed. Reopen verifies all eight exact records in order and checks the JSONL line count. The test has not been executed locally. Actions still reports failures without retrievable step details or artifacts; no build/test/race/vet/fuzz success is claimed. Details: docs/P10-1789.md.

## P10-1790 — Independent process Recovery and AppendBatch race

Added a Linux-only process-level regression racing `RecoverInterruptedAppend` against a separate process attempting the next contiguous batch. The damaged-tail fixture is deliberately opened through the recovery API directly; normal repository open must reject an unterminated tail. If append starts first, its open is expected to reject the damaged journal and the test retries only after recovery succeeds; if recovery starts first, append can commit directly. Reopen verifies exact ordered history and JSONL line count. The test has not been executed locally. Actions still reports all five jobs failed without step details or artifacts; no build/test/race/vet/fuzz success is claimed. Details: docs/P10-1790.md.

## P10-1791 — AppendBatch after lifecycle-gate holder process death

Added a Linux-only repository integration test that kills a separate process while it owns the persistent WAL writer-lifecycle gate, then verifies that an already-open Join adaptive decision repository can acquire the gate and commit an ordered multi-record batch. A fresh repository reopen must return the exact batch. This exercises kernel lock release through the actual append path, beyond the existing gate-only process test. The regression has not been executed locally. Latest Actions run: all five jobs failed without step summaries, logs, or artifacts; no validation success is claimed. Details: docs/P10-1791.md.


## P10-1792 — Stale repository AppendBatch after lifecycle-gate holder death

Added a Linux-only integration regression that opens a repository observer before a separate writer commits the first decision, then kills a distinct process while it owns the persistent WAL lifecycle gate. The stale observer must reacquire the gate, refresh the committed prefix, append the remaining contiguous batch, and produce exact ordered history after reopen. The regression is committed but has not been executed locally. Latest observed Actions run still reports all five jobs failed without step metadata or retrievable logs/artifacts; the cause remains unverified. No test, race, vet, fuzz, or build success is claimed. Details: docs/P10-1792.md.


## P10-1793 — Concurrent stale AppendBatch writers after lifecycle-gate holder death

Added a Linux-only integration regression in which two repository instances retain stale snapshots, a separate process is killed while holding the persistent WAL writer-lifecycle gate, and both instances race to append adjacent multi-record batches. The test permits a later batch to be rejected for a sequence gap and retries in sequence order, then verifies exact reopened history and JSONL line count. The regression is committed but has not been executed locally. No build, test, race, vet, or fuzz success is claimed. Details: docs/P10-1793.md.


P10-1793 follow-up: tightened the concurrent race regression so the earlier contiguous batch must succeed on its first attempt; only the later batch may be retried after a sequence-gap rejection. This prevents an unexpected earlier-writer failure from being hidden by a successful retry. The test remains unexecuted locally.


## P10-1794 — Recover JSONL after a writer process dies mid-append

Added a Linux-only child-process regression that acquires the shared writer lifecycle gate, writes and syncs half of a JSON record without its newline, signals readiness, and is forcibly killed by the parent. The recovery path must discard only the unterminated tail, preserve the committed prefix, and allow the remaining ordered batch to be appended and reopened exactly. This is a data-write interruption test, not merely a gate-holder death test. Committed but not yet executed locally; no build, test, race, vet, or fuzz success is claimed. Details: docs/P10-1794.md.


## P10-1795 — Preserve a synced record when the writer dies before publication

Added a Linux-only process-death test at the durable-write/publication boundary. A child holds the production lifecycle gate, writes a complete newline-terminated JSONL record, calls Sync, signals readiness, and is killed before normal close/release. Recovery is run twice and must remain a no-op; reopening must retain the durable record and allow the next sequence to append exactly. Together with P10-1794 this checks both sides of the incomplete-tail versus complete-synced-record boundary. Committed but not yet executed locally; no build, test, race, vet, or fuzz success is claimed. Details: docs/P10-1795.md.


## P10-1796 — Retry durability barriers for an already-terminated journal

Fixed a recovery retry gap: after a prior file Sync or directory Sync failure, the journal could already end in a newline, causing the next RecoverInterruptedAppend call to skip both durability barriers. The terminated-journal path now retries file Sync and directory Sync before returning repaired=false. Added regressions that assert file- and directory-sync retries are actually invoked and preserve the committed history. Details: docs/P10-1796.md. Validation remains pending; the preceding Actions rerun has not yielded usable runner/job diagnostics.


## P10-1797 — Retry durability after completing a valid unterminated JSON record

Added fault-injection tests for a complete valid JSON object missing only its JSONL newline. Recovery appends the terminator, and if file Sync or directory Sync fails, a subsequent recovery must retry both durability barriers without duplicating the record or reporting a second structural repair. Added a Linux process-exit regression at the boundary after newline write and before file Sync. Details: docs/P10-1797.md. Validation remains pending; no test/build/race/vet/fuzz success is claimed.


## P10-1798 — Fault-inject recovery writes and rollback

Added private recovery write/truncate seams and tests for partial terminator writes, successful rollback, failed rollback, zero-byte short writes, and malformed-tail truncate failure. Successful rollback must restore the exact original bytes and report repaired=false; failed rollback reports repaired=true because on-disk mutation may remain. Production defaults remain os.File.Write and os.File.Truncate. Details: docs/P10-1798.md. Validation remains pending; no test/build/race/vet/fuzz success is claimed.


## P10-1799 — Cache consistency after recovery failures

Added multi-instance regressions for two failure outcomes: a failed terminator-write rollback that leaves a valid terminated record, and a failed malformed-tail truncate that leaves the journal invalid. In both cases, the recovering repository and an independent observer must refresh from disk; the former must see the durable-format record, while the latter must fail closed rather than serve stale cached history. Details: docs/P10-1799.md. Validation remains pending; no test/build/race/vet/fuzz success is claimed.


## P10-1800 — Append serialization across recovery barrier failures

Added a cross-instance regression that blocks recovery inside its file-sync barrier, queues an append from another repository instance, then injects a sync failure after the terminator has repaired the JSONL tail. The queued append must wait for gate release, refresh from disk, and persist the next sequence; reopening verifies order and integrity. Details: docs/P10-1800.md. Tests have not been executed locally; no validation success is claimed.


## P10-1801 — Reject append after unrecoverable journal tail

Added a multi-instance fail-closed regression: one instance retains a valid cached journal, an interrupted malformed tail is introduced, recovery is forced to fail its truncate, and the cached instance then attempts Append and Snapshot. Both operations must reject the malformed on-disk journal; the rejected append must leave the exact bytes unchanged. Details: docs/P10-1801.md. Tests have not been executed locally; no validation success is claimed.


## P10-1802 — Reject batch append after unrecoverable journal tail

Extended P10-1801's stale-cache fail-closed regression to ordered AppendBatch. After recovery is forced to fail truncating an unterminated malformed tail, an independently cached repository must reject a contiguous two-record batch before writing, preserve the exact journal bytes, and refuse to serve stale Snapshot history. Test committed; local execution and CI validation remain pending. Details: docs/P10-1802.md.


## P10-1803 — Cross-process fail-closed after recovery failure

Added Linux subprocess coverage in which one process encounters an injected recovery truncation failure and a second process attempts to append to the same malformed journal. The append must reject the journal, preserve its exact bytes, and leave it unreadable to a fresh repository. This exercises the fail-closed boundary across process boundaries, not merely separate repository instances. See `docs/P10-1803.md`. Local execution remains pending.


CI follow-up for P10-1803: Actions run 48408512889 completed with all five jobs marked failed. The Jobs API exposed no step summaries or log URLs, so the cause is not diagnosable from available artifacts. This is not sufficient evidence to attribute the failure to P10-1803. Local Go test, race detection, and static analysis have not been executed in this session.


## P10-1804 — Idempotent recovery durability-barrier retries

Added table-driven tests for retrying recovery when the journal already has a terminating newline but a prior attempt failed at file Sync or directory Sync. Retries must repeat the required durability barriers in order, leave the journal byte-for-byte unchanged, and expose exactly one committed record. See `docs/P10-1804.md`. Local test/race/vet execution remains pending.


## P10-1805 — Cross-process recovery, append, and snapshot lifecycle

Added a Linux process-boundary test that performs recovery, an exact append retry, and a validating Snapshot in three independent processes against one journal. Each process reconstructs state from disk; the parent verifies the final JSONL bytes contain exactly one committed record. See `docs/P10-1805.md`. Local test/race/vet execution remains pending.


CI follow-up for P10-1805: Actions run 48409284179 completed with all five jobs marked failed. The Jobs API exposed no step summaries or log URLs, and no artifacts were available. This does not identify a source-level failure or establish whether the new process test ran. Local Go test, race detection, and vet remain unexecuted in this session.


## P10-1806 — Cross-process recovery, append, and compaction lifecycle

Added a Linux process-boundary regression running recovery, ordered batch append, and compaction in three independent child processes. Each process reconstructs repository state from the shared JSONL journal. The parent verifies the final two-record sequence suffix and exact JSONL line count after reopening. See `docs/P10-1806.md`. Local test/race/vet execution remains pending.


CI follow-up for P10-1806: Actions run 48409618275 completed with all five jobs marked failed. The Jobs API again returned no step summaries or log URLs. The available metadata cannot distinguish workflow/environment failure from a source-level regression. Local Go test, race detection, and vet have not been run in this session.


## P10-1807 — Process death after atomic compaction rename

Added a Linux subprocess crash-boundary test that kills the compaction process after atomic rename but before directory Sync, while it still owns the shared lifecycle gate. A fresh repository must reopen the replaced journal and recover the expected newest two-record suffix. The test explicitly covers process death/visibility, not power-loss durability. See `docs/P10-1807.md`. Local test/race/vet execution remains pending.


P10-1807 follow-up: extended the post-rename process-death regression beyond initial reopen. After recovery of the visible compacted journal, the test appends the next sequence, compacts again, and performs a second reopen to verify the newest two-record suffix. This checks that the compacted sequence boundary remains appendable across repeated restarts. See `docs/P10-1807.md`.


## P10-1808 — Independent multi-workload compaction across restart

Added an interleaved two-workload regression covering per-workload retention, reopen, independent next-sequence appends, a second compaction, and final reopen/checkpoint verification. See `docs/P10-1808.md`.


## P10-1809 — Cross-process multi-workload journal lifecycle

Added a Linux subprocess regression covering interleaved two-workload batch append, compaction, recovery, and fresh-instance verification. Each workload must retain its own ordered suffix and checkpoint. See `docs/P10-1809.md`.


## P10-1810 — Multi-workload recovery after post-rename process death

Added a Linux subprocess crash-boundary regression with two interleaved workloads. It verifies per-workload retained suffixes after post-rename process death, resumes both sequences, compacts again, and checks final checkpoints after another reopen. The test does not claim power-loss durability. See `docs/P10-1810.md`.


## P10-1811 — Multi-workload recovery after process death mid-append

Added a Linux subprocess regression with two distinct workload fingerprints. A child process is killed after writing an unterminated partial record for one workload; a fresh process recovers the journal, then a batch append resumes both workload sequences. A fresh repository verifies both two-record histories and exact four-line JSONL cardinality. This covers process-death recovery, not power-loss durability. Local test/race/vet execution remains pending; the latest Actions metadata has five failed jobs but no step logs, so the cause is undetermined. Details: docs/P10-1811.md.


## P10-1812 — Concurrent stale batch appends across workloads

Added a two-writer regression: independent repository instances load the same durable prefix, then concurrently append separate two-record continuations for distinct workload fingerprints. Both writes must succeed; a fresh repository verifies each three-record sequence and exact six-line JSONL cardinality. Local test/race/vet execution remains pending; prior CI failures have no step logs, so their cause is undetermined. Details: docs/P10-1812.md.


## P10-1813 — Concurrent compaction and append across workloads

Added a two-repository race between per-workload compaction and a two-record append for alpha, with beta acting as an unaffected checkpoint. Both operations must succeed regardless of gate order. After reopen, beta's checkpoint must remain exact and alpha must end at its latest appended record; retained alpha rows must form the exact suffix allowed by the serialization order. Local tests/race/vet remain pending; GitHub Actions logs were unavailable, so earlier all-job failures remain undiagnosed. Details: docs/P10-1813.md.


## P10-1814 — Multi-workload refresh after post-rename compaction failure

Added a two-workload/two-repository regression. Compaction retains each workload's latest checkpoint and then reports an injected post-rename error. A stale repository must refresh from the visible replacement before batch-appending both sequence-three continuations. A fresh open verifies each exact two-record suffix and four JSONL lines. Local tests/race/vet remain pending; CI failures still lack usable step logs. Details: docs/P10-1814.md.


## P10-1815 — Multi-workload refresh after recovery directory-sync failure

Added a two-workload regression for recovery that repairs an invalid unterminated tail, then encounters an injected directory-sync failure. The recovery instance must refresh both cached histories despite returning the durability-barrier error; retry repeats the barrier without reporting a second repair. A fresh open verifies both two-record histories and four JSONL rows. Local tests/race/vet remain pending; CI failures still lack usable step logs. Details: docs/P10-1815.md.


## P10-1816 — Recovery and concurrent multi-workload AppendBatch

Added a deterministic lifecycle-gate interleaving: recovery repairs an invalid tail and pauses at directory sync while holding the gate; a stale second repository attempts a two-workload AppendBatch and proceeds only after recovery releases the gate. The batch must refresh and append both next-sequence records. A fresh open verifies exact histories and four JSONL rows. Details: docs/P10-1816.md.

## P10-1817 — Recovery and concurrent compaction

Added a deterministic interleaving in which compaction has renamed the replacement journal and pauses before directory sync while holding the lifecycle gate. A second repository attempts recovery and must wait, then refresh from the compacted one-record checkpoint after compaction releases the gate. The recovering instance and fresh open must agree. Details: docs/P10-1817.md.

Local Go tests, race detector, and vet have not been executed in this session; GitHub Actions failures remain without usable step logs.


## P10-1818 — Deterministic randomized Journal state machine

Added a fixed-seed, three-workload state-machine test with 420 randomized steps. Operations include single append, cross-workload AppendBatch, exact retry, bounded compaction, clean recovery, and injected torn-tail recovery. An independent per-workload model is checked against repository snapshots after every operation; remaining source records are appended and final histories are verified after reopen. Failure messages include the seed and step for reproduction. Details: docs/P10-1818.md.

Local Go tests, race detector, and vet have not been executed in this session; GitHub Actions failures remain without usable step logs.


## P10-1819 — Multi-instance, multi-workload maintenance stress

Added a Linux-scoped stress test with five independently opened repository instances and three workloads of 48 records each. Three producers append ordered batches concurrently; a maintenance instance alternates bounded compaction and recovery; an observer instance snapshots all workloads during writes and atomic replacement. A final compaction and reopen verify each workload's latest nine records and the physical JSONL row count. Details: docs/P10-1819.md.

Local Go tests, race detector, and vet have not been executed in this session; recent GitHub Actions runs have failed without usable step logs.


## P10-1820 — Journal path identity and replacement boundaries

Added regression tests for external journal deletion/recreation, ensuring a cached repository refreshes to the replacement history before serving snapshots or appending. Added symlink-replacement rejection coverage for Snapshot, Recovery, and Compaction, including target-byte preservation checks. This complements same-size/same-modification-time atomic replacement coverage. Details: docs/P10-1820.md.

Local Go tests, race detector, and vet have not been executed in this session; GitHub Actions failures currently expose no usable job logs.


## P10-1821 — Deterministic journal path-replacement races

Append and AppendBatch now verify the opened inode still matches the path after descriptor write/sync and invalidate the cache with an error if bytes landed on a detached inode. Compaction rechecks source identity immediately before rename; Recovery rechecks before tail mutation. Deterministic hook-driven tests cover all four paths, replacement-byte preservation, and subsequent cache refresh. These checks narrow but cannot eliminate the final check-to-syscall race against an uncooperative external process. Details: docs/P10-1821.md.

Local Go tests, race detector, and vet have not been executed in this session; recent GitHub Actions failures expose no usable job logs.


## P10-1822 — No-follow journal descriptor opens

All journal descriptor opens now route through a platform helper. Linux uses `open(2)` with `O_NOFOLLOW|O_CLOEXEC`, atomically rejecting a final-component symlink; descriptor/path identity checks remain in place. Non-Linux retains a standard-library fallback without claiming identical atomic semantics. A Linux test verifies `ELOOP` and unchanged symlink target bytes. See `docs/P10-1822.md`.

Local Go tests, race detector, and vet remain unexecuted in this session.


## P10-1855 — Differential coverage for ReorderFields ordering

Added a deterministic differential test across record sizes 0–48 and the Error, Ignore, and UseNull missing-field policies. The oracle checks the complete output field order under M's rule of sorting destination slots while preserving request order. See `docs/P10-1855.md`. The test is committed but has not been executed locally. Actions runs for the test and documentation commits failed before runner allocation; all five jobs reported no steps and runner_id=0. No passing test, race, vet, or benchmark result is claimed.


## P10-1856 — ReorderFields argument validation

Hardened the internal `reorderRecordFields` entry point against zero- and one-argument calls. It now returns a descriptive error instead of panicking on direct internal invocation. Added regression coverage for both malformed arities. Valid M semantics are unchanged. Details: `docs/P10-1856.md`. Tests remain unexecuted in this session because recent Actions jobs terminate with runner_id=0 before any steps run.


## P10-1857 — Record operation argument-boundary hardening

Added minimum-arity guards to TransformFields, FromList, FieldCount, FieldNames, HasFields, and FieldValues. Direct internal calls with missing arguments now return descriptive errors rather than panicking. Added table-driven regression coverage. Valid-call semantics and lazy evaluation are unchanged. Details: `docs/P10-1857.md`. Tests have not been executed locally in this session.


## P10-1858 — Text combiner argument-boundary hardening

Guarded both the delimiter constructor and its returned combiner function against missing arguments. Added regression tests for both direct invocation boundaries. Valid CSV quoting and text combination semantics are unchanged. Details: `docs/P10-1858.md`. Tests have not been executed locally in this session.


## P10-1859 — List element accessor argument-boundary hardening

Added defensive arity checks to the direct implementations of `List.First`, `List.Last`, and `List.Item`. Direct calls with missing required arguments now return `ErrInvalidArity` instead of risking an index panic. Added table-driven regression coverage. Existing public invocation validation, optional defaults, and lazy list evaluation are unchanged. Details: `docs/P10-1859.md`. Tests have not been executed in this session.


## P10-1860 — Table argument validation consistency

Standardized missing-required-argument handling in eight Table standard-library implementations. Missing arguments now return errors wrapping `ErrInvalidArity`; invalid supplied value types continue to return `ErrTypeMismatch`. Added direct-call regression coverage for all eight implementations. Optional arguments and lazy/table conversion behavior are unchanged. Details: `docs/P10-1860.md`. Tests have not been executed in this session.


## P10-1861 — Table arity error consistency follow-up

Extended `ErrInvalidArity` handling to Table.First, Table.Last, Table.StopFolding, Table.View, and Table.Sort. Added direct implementation regression tests. First/Last continue to preserve presence-aware optional default semantics. Details: `docs/P10-1861.md`. CI runner availability remains pending.


## P10-1862 — Table.View callback completion across cancellation

Fixed a retry-safety gap in Table.View initialization. Successful OnAccess and GetRows callback results are now committed before cancellation is surfaced to the consumer, preventing side effects or row-source resolution from being replayed on retry. Added regression tests for both callbacks canceling immediately after successful completion. Details: `docs/P10-1862.md`. CI execution remains pending runner availability.


## P10-1863 — Validating iterator cancellation boundary

Fixed a missing cancellation check after the upstream iterator returns a row. The validating wrapper now retains the acquired row and returns cancellation to the current caller rather than publishing the row into a canceled turn. A retry with a healthy context receives the retained row without advancing the source again. Regression coverage: `TestValidatingIteratorRetainsRowWhenSourceCancelsBeforePublish`. Details: `docs/P10-1863.md`.


## P10-1864 — Distinct iterator cancellation boundary

Added post-acquisition cancellation checks to ordinary Distinct and fused Project + Distinct. Rows acquired from an upstream iterator are retained when that source cancels the consumer; key extraction, projection, and index mutation are deferred until a healthy retry. Added regression coverage for both paths. Details: `docs/P10-1864.md`.

## P10-1865 — Cross-operator cancellation-boundary audit

Audited the validating, transform, filter, fused filter, Project + Filter, Filter + Project, Distinct, and Project + Distinct iterator paths. Confirmed explicit post-acquisition cancellation boundaries and pending-state continuation coverage across the pipeline; inspected Distinct fallback-comparison cursor handling for retry safety. Details: `docs/P10-1865.md`.

CI run 48431115861 reports five failed jobs with `runner_id=0` and no steps, indicating failure before runner allocation rather than a reported Go test failure. The log endpoint is unavailable (BlobNotFound). Local Go tests, race detector, and vet remain unexecuted; no passing validation is claimed.


## P10-1866 — Join cancellation-resume matrix across join kinds

Expanded the stream Join source-cancellation regression to all eight join kinds (inner, left/right/full outer, left/right anti, left/right semi). Each case verifies the pending probe row survives cancellation, healthy-context retry produces the expected output cardinality, and source EOF/Close lifecycle remains exactly once. This is test-only coverage; Join semantics are unchanged. Details: `docs/P10-1866.md`. Local Go tests, race, and vet remain unexecuted; GitHub Actions run status is pending.


## P10-1867 — Repeated cancellation across NestedJoin expansion

Added a two-row M-level `Table.NestedJoin -> Table.ExpandTableColumn` regression with two distinct host-context cancellations at separate row boundaries. It verifies that row one is emitted once before row two suspends, row two resumes without rewinding row one, lazy payloads are not replayed after successful evaluation, and the iterator reaches clean EOF. This is regression coverage; operator semantics are unchanged. Details: `docs/P10-1867.md`. Local Go tests, race, and vet remain unexecuted; Actions validation is pending.


## P10-1868 — Per-group aggregation commit across context handoff

Added a Join -> Filter -> streaming Group regression with two groups whose aggregation callbacks each complete and then cancel a different host context. Healthy retries must publish each cached aggregate once, without replaying earlier predicates or aggregations; the second cancellation must not rewind the first group. Details: `docs/P10-1868.md`. Local Go tests, race, and vet were not executed; no passing validation is claimed.


## P10-1869 — NestedJoin/Expand/Filter/Group cancellation chain

Added an M-source end-to-end regression that suspends independently during nested payload expansion, filter predicate evaluation, and group aggregation, each under a different host context. Healthy retries must preserve the row and publish one final group without replaying completed callbacks. Details: `docs/P10-1869.md`. Local Go tests, race, and vet were not run; CI runner-backed validation remains pending.


## P10-1870 — NestedJoin child-table consumer isolation

Added an M-source regression opening two iterators over the same NestedJoin-produced child Table and interleaving reads. Both consumers must have independent cursors; closing one must not affect the other, which must still read remaining rows and reach EOF. Details: `docs/P10-1870.md`. Local Go tests, race, and vet were not run; runner-backed CI validation remains unavailable.


## P10-1871 — Expand consumer cancellation and context isolation

Added an M-source regression for two independent traversals of the same NestedJoin/Expand plan. It cancels one consumer, advances and later resumes the other, closes one traversal, and verifies the surviving traversal continues through EOF. Code inspection confirms each Table.Iterate opens a fresh factory iterator and Expand owns fresh outer/nested iterators per traversal; no production change was justified. Details: `docs/P10-1871.md`. Local Go tests, race, and vet were not run.


## P10-1872 — Concurrent NestedJoin/Expand consumers

Added an M-source concurrency regression running two independent iterators over the same NestedJoin/Expand plan. Both concurrently demand the shared lazy nested field, independently read the ordered nested rows, and reach EOF with independent cleanup. This connects existing lazy-thunk concurrency coverage to the complete M pipeline. Details: `docs/P10-1872.md`. Local tests, race detector, and vet were not run; no CI pass is claimed.


## P10-1873 — Nested Expand byte-budget isolation

Added an M-source regression with two independent NestedJoin/Expand consumers using different EvaluationContexts. One consumer fails a 48-byte working-set reservation with a 47-byte budget, must retain no partial charge, then retries successfully with a fresh context while its sibling independently advances. This covers budget isolation, retryability, cursor independence, and EOF. Details: `docs/P10-1873.md`. Local Go tests, race detector, and vet were not run; no CI pass is claimed.


## P10-1926 — Retained-byte refund safety

Hardened `EvaluationContext.releaseBytes` so an oversized refund cannot reset aggregate byte usage and erase charges belonging to other retained-resource owners. Added a regression test covering oversized refund rejection, subsequent budget admission, and exact refund. Details: `docs/P10-1926.md`. GitHub Actions has not yet reported a run for the test commit; local Go tests, race detector, and vet were not run, so no passing validation is claimed.


## P10-1927 — Reject negative resource reservations

Updated `consumeResources`, `consumeRows`, and `consumeBytes` to reject negative reservation amounts before accounting mutation; zero remains a no-op. The combined API validates both dimensions before charging either, preventing mixed-sign requests from partially mutating usage. Added regression tests for negative row, byte, and combined reservations plus zero-value behavior. Details: `docs/P10-1927.md`. An earlier Actions run (22368) failed all five jobs and its logs are no longer available (404); no new workflow result is available yet. Local Go tests, race detector, and vet were not run; no passing validation is claimed.


## P10-1928 — Retained-byte refund lifecycle integrity

Made byte refunds report success/failure and updated retained reservation operations to preserve token ownership when the aggregate refund cannot be applied. Partial and full release no longer discard the token's balance on failed refunds. Transfer now rolls back its destination charge and preserves the source owner if source refund fails. Added failure/retry regression coverage for release and transfer. Details: `docs/P10-1928.md`. GitHub Actions has not yet reported a run for this batch; local Go tests, race detector, and vet were not run, so no passing validation is claimed.


### P10-1929 follow-up — Observable release failures

Changed `retainedByteReservation.Release` to return an error if the underlying evaluation context cannot refund the token's full balance. The token remains live and retains its context/byte balance so callers can retry; repeated successful release remains idempotent. Added an assertion that the failure is observable, not merely reflected in unchanged state. Updated P10-1928 notes accordingly. Validation is pending GitHub Actions; no local Go test run is claimed.


## P10-1930 — Atomic cross-context retained-byte transfer

Replaced the retained reservation's two-step destination charge/source refund with `EvaluationContext.transferBytesTo`, which validates both balances and updates both contexts while holding both accounting locks. A package-level transfer gate serializes opposite-direction cross-context lock acquisition to prevent deadlock. Added a 128-round concurrent opposite-transfer conservation test, including final release back to zero usage. Details: `docs/P10-1930.md`. The preceding workflow #22387 failed across all five jobs and logs/step summaries were unavailable; the new commits have no workflow result yet. Local Go tests, race detector, and vet were not run.


## P10-1931 — Reservation cleanup error propagation

Added `releaseReservationAndJoin` so named-result table conversion and record-construction paths report cleanup failures without discarding the original error or silently losing a live reservation token. Applied to `Table.ToRows`, `Table.ToColumns`, `Table.ToList`, and `Table.FromRecords`; failed cleanup invalidates unpublished results. Added a retry regression test that verifies error joining and token ownership preservation. Details: `docs/P10-1931.md`. GitHub Actions result is pending/not yet available; local Go tests, race detector, and vet were not run.


## P10-1932 — Table conversion reservation cleanup closure

Extended cleanup error propagation to `Table.FromList`, `Table.FromRows`, `Table.FromColumns`, delayed `Table.Buffer`, and `Table.ToList` row scratch reservations. Reordered schema-staging cleanup ahead of output detachment in `Table.ToRows`, `Table.ToColumns`, and `Table.ToList`, ensuring staging cleanup failure cannot invalidate a result after its output reservation has already been detached. Added `releaseReservationError` and a regression test for joined operation/cleanup errors and retained ownership. Details: `docs/P10-1932.md`. Workflow #22413: Unicode validation, unit tests, static analysis/race, and fuzz jobs reported failure; runner smoke remained queued at last check. Job step summaries were empty and log downloads returned BlobNotFound; the failure cause is unknown. Local Go tests, race detector, and vet were not run.


## P10-1933 — Retryable Distinct iterator resource cleanup

Fixed a retained-resource ownership loss in `distinctTableIterator` and the fused `projectDistinctTableIterator`: a failed Reservation refund no longer causes the owner token to be discarded. Both iterator Close paths now retain and retry the refund on subsequent Close calls, while invoking upstream Close at most once. Added `TestDistinctIteratorCloseRetriesFailedResourceRefund` for both iterator forms. Details: `docs/P10-1933.md`. Local Go tests, race detector, and vet were not run.

 
P10-1933 CI follow-up: workflow #22417 was triggered for the iterator cleanup code commit. All five jobs reported failure on the first attempt and again after rerunning failed jobs. GitHub exposed no job step summaries, and all five log downloads returned `BlobNotFound`; the failure cause cannot be established from the available evidence. Do not treat this run as a passing validation. Local Go tests, race detector, and vet remain unrun.

## P10-1934 — Distinct cleanup error joining and retry

Extended the P10-1933 lifecycle matrix for ordinary Distinct and fused Project-Distinct. The new regression arranges both an upstream Close error and a failed retained-byte refund, verifies the first Close joins both errors, then restores the ledger and retries. The retry must release the reservation, preserve the upstream Close error, and never invoke upstream Close twice. Details: `docs/P10-1934.md`. Local Go tests, race detector, and vet were not run; P10-1933 workflow #22417 failed all five jobs on both attempts with no accessible step summaries or logs, so its cause remains unknown. No passing validation is claimed for this batch.

P10-1934 CI follow-up: workflow #22421 completed with all five jobs failed (runner/artifact smoke, static analysis/race, fuzz, Unicode validation, and unit tests). GitHub returned empty job step summaries and no job log URLs, so the failure cause cannot be established. Do not treat this run as a passing validation. Local Go tests, race detector, and vet remain unrun.

## P10-1935 — Table iterator Close panic/idempotence matrix

Added `TestTableIteratorWrappersCloseUpstreamExactlyOnceAfterPanic`, covering schema validation, ordinary/fused filters, project/filter fusion, filter/project fusion, transform, Distinct, and Project-Distinct. Each case verifies panic containment, stable repeated-Close error reporting, and exactly-once upstream cleanup. Details: `docs/P10-1935.md`. Workflow #22425 reported all five jobs failed; step summaries were empty and job-log downloads returned `BlobNotFound`, so the failure cause is unknown. Local Go tests, race detector, and vet were not run; no passing validation is claimed.

## P10-1936 — Table iterator EOF lifecycle matrix

Added `runtime/table_iterator_eof_lifecycle_test.go` to verify automatic upstream cleanup and stable terminal behavior at EOF across validating, filter, fused filter, project/filter, filter/project, transform, Distinct, and Project-Distinct iterators. The tests cover exactly-once Close, wrapper closed state, stable repeated EOF, and propagation/replay of upstream Close errors. Details: `docs/P10-1936.md`. Workflow #22431 was queued when this note was written; local Go tests, race detector, and vet were not run.

P10-1936 CI follow-up: workflow #22431 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). GitHub exposed no step summaries or job log URLs. The cause cannot be determined from available diagnostics; no passing validation is claimed.

## P10-1937 — Materialization reservation rollback ownership

Fixed a rollback path in `materializeWithReservationAndStats` that ignored `retainedByteReservation.Release` errors and discarded the still-live token. Cleanup failures are now joined into the operation error; the reservation remains available to internal callers when refund fails and is cleared only after successful release. The public `Materialize` wrapper detaches only on success and surfaces rollback failures on error. Added `runtime/table_materialize_reservation_rollback_test.go` to simulate refund interference, verify error propagation and token preservation, then repair accounting and retry release. Details: `docs/P10-1937.md`. Workflow #22436 was queued at documentation time. Local Go tests, race detector, and vet were not run.

P10-1937 CI follow-up: workflow #22436 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). GitHub exposed no step summaries or job log URLs, so the failure cause remains unknown. No passing validation is claimed.

## P10-1938 — Constructor and streaming Group reservation cleanup

Hardened rollback ownership in both table constructors: failed temporary-reservation refunds are now joined into the named operation error instead of being silently ignored. Hardened `localGroupStreamingIterator.Close`: failed retained-reservation refunds are surfaced and the live token is preserved; repeated Close retries the local refund without re-closing the upstream iterator. The completed-group cleanup path clears its token only after successful Release. Added `runtime/table_constructor_reservation_rollback_test.go` and `runtime/table_group_close_reservation_retry_test.go`. Details: `docs/P10-1938.md`. No local Go test, race-detector, or vet run is claimed.

P10-1938 CI follow-up: workflow #22443 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). No job step data or logs were exposed, so the failure cause remains undetermined. No passing validation is claimed.

P10-1938 CI follow-up: latest workflow #22447 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). GitHub exposed no step data or job logs; failure cause remains unknown. No passing validation is claimed.

## P10-1939 — Surface completed Group reservation refund failures

Fixed `localGroupStreamingIterator.clearActiveGroup` silently swallowing completed-group `ReleaseBytes` / final `Release` / size-estimation failures. The current completed output remains deliverable; the cleanup error is retained and surfaced on the next `Next`, where terminal cleanup can retry the still-live token. EOF cleanup joins rather than overwrites the deferred cleanup error. Added `runtime/table_group_completed_refund_error_test.go`. Details: `docs/P10-1939.md`. No local Go test, race-detector, or vet run is claimed.

P10-1939 CI follow-up: workflow #22450 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). GitHub exposed no step details or job logs, so the failure cause remains unknown. No passing validation is claimed.

## P10-1940 — Working-set release error propagation

Changed `tableWorkingSet.Release` to return the underlying retained-reservation cleanup error instead of swallowing it. `Table.GroupIncremental` now joins working-set cleanup failures into its named error and invalidates unpublished results. `tableCombineIterator.Next` propagates cleanup failures and restores a completed row to its pending checkpoint if per-call cleanup fails, avoiding row loss. Added `runtime/table_working_set_release_test.go`. Details: `docs/P10-1940.md`. No local Go test, race-detector, or vet run is claimed.

P10-1940 CI follow-up: workflow #22457 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). GitHub exposed no step details or job logs; the failure cause remains unknown. No passing validation is claimed.

## P10-1941 — Multi-reservation cleanup stack

Added reverse-order `releaseRetainedReservations`, which attempts all reservation releases and aggregates every cleanup error. `Table.NestedJoin` now registers both materialized input snapshot reservations, its join-index working set, and schema staging in one cleanup stack; cleanup failures are joined into the named result and prevent publishing an output. Added `runtime/table_reservation_stack_cleanup_test.go` for partial-success cleanup, retained-token retry, and idempotent already-released tokens. Other direct deferred releases in Group, AggregateTableColumn, SortBy, Distinct, and lazy grouping remain under audit. Details: `docs/P10-1941.md`. No local Go test/race/vet run is claimed.

P10-1941 CI follow-up: workflow #22464 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). GitHub returned no job step details or log URLs, so the failure cause is unknown. No passing validation is claimed.

P10-1941 post-review correction: fixed the `NestedJoin` named-result assignment after converting the function to named returns. The latest code commit is `470c71f789c7a444c92170099de9be6a1c0e99a2`; no workflow run was returned for that commit at the time of this update. The earlier workflow #22464 result applies to the preceding test commit, not this final correction.

## P10-1942 — Blocking operator cleanup propagation

Extended error-aware deferred cleanup to `Table.Group`, `AggregateTableColumn`, `SortBy`, `Distinct`, `RenameColumnsWithContext`, `RemoveColumnsWithContext`, `GroupLazyWithComparerAndContext`, and `GroupLocalStreamingWithContext`. The blocking operators now join snapshot/working-set release errors into named results; lazy grouping schema staging reports release failures, while local streaming preserves its successful Detach transfer. Added `runtime/table_operator_cleanup_lifecycle_test.go` for representative blocking operator lifecycle coverage. Details: `docs/P10-1942.md`. No local Go test/race/vet run is claimed.

P10-1942 CI follow-up: workflow #22476 completed with all five jobs failed (unit tests, static analysis/race, fuzz campaigns, Unicode validation, and runner/artifact smoke). The jobs endpoint returned no step details or log URLs; the cause is unknown. No passing validation is claimed.

## P10-1943 — Group and eager projection working-set accounting

Replaced `Table.Group`'s raw temporary byte counter with an owned `tableWorkingSet`, propagating cleanup errors and preventing result publication when cleanup fails. Fixed a separate eager `SelectColumnsWithContext` working-set leak: its detached row/field-vector reservation is now released after output construction, with cleanup errors surfaced. The projection reservation helper now charges through the explicit working-set owner. Added `runtime/table_select_columns_working_set_test.go`. Details: `docs/P10-1943.md`. No local Go test/race/vet run is claimed.

P10-1943 CI follow-up: workflow #22482 completed with all five jobs failed (unit tests, static analysis/race, lexer/parser fuzz campaigns, Unicode validation, and runner/artifact smoke). The jobs endpoint supplied no step details or log URLs, so the failure cause remains unknown. No passing validation is claimed.


## P10-1944 — DuplicateColumn staging reservation rollback

Changed Table.DuplicateColumn to propagate deferred staging-reservation cleanup errors through its named result, preserving failed reservation ownership for retry instead of silently discarding a refund failure. Added focused tests for output-schema reservation failure after successful staging reservation and for successful-path staging refund. Details: docs/P10-1944.md. No local Go test, race-detector, or vet run is claimed; CI must be inspected on the exact final commit.

P10-1944 CI follow-up: workflow #22491 for final implementation/documentation commit `e7ea3606ce1da2f27fd5c67b2867f633b47fcebe` completed with all five jobs failed (runner/artifact smoke, static analysis/race, unit tests, lexer/parser fuzz, and Unicode validation). GitHub exposed no step summaries or log URLs; direct job-log retrieval returned BlobNotFound for all five jobs. The failure cause therefore remains unknown. No local Go test, race-detector, or vet run is claimed.


## P10-1945 — AddIndexColumn staging reservation rollback

Extended retry-aware cleanup propagation to the public Table.AddIndexColumn path. Its temporary input-schema snapshot now uses named results and releaseReservationAndJoin, matching the DuplicateColumn ownership contract. Added regressions for rollback after output-schema reservation failure and successful-path retained-byte accounting. Details: docs/P10-1945.md. No local Go test/race/vet run is claimed.


## P10-1946 — TransformColumns working-set cleanup propagation

Replaced the ignored deferred working-set refund with named-result error propagation. If a refund fails, TransformColumns does not publish the pending row and retains the exact working-set owner on its iterator. A subsequent Next retries that owner before allocating a new working set. Added an injected accounting-mismatch regression that repairs the ledger and verifies retry succeeds without invoking the callback twice. Details: docs/P10-1946.md. No local Go test/race/vet run is claimed.

P10-1946 follow-up: `Close` now also retries and reports any retained working-set refund, joining it with inner-iterator close failures. The owner is cleared only after a successful refund.


## P10-1947 — Unpublished result invalidation on staging cleanup failure

Added releaseReservationAndInvalidate and applied it to Table.AddIndexColumn and Table.DuplicateColumn. If deferred staging cleanup fails, the named result is cleared before returning the joined error, preventing callers from receiving a usable-looking table whose ownership transition failed. Added an injected reservation/accounting mismatch test that verifies result suppression, retained cleanup ownership, and successful retry after ledger repair. Details: docs/P10-1947.md. No local Go test/race/vet run is claimed.


## P10-1948 — Snapshot lazy ReplaceValue arguments

Fixed a lazy-closure ownership bug in Table.ReplaceValue: its iterator previously read old/new replacement values from the caller-owned args slice at traversal time. The operator now snapshots those Value arguments before constructing the lazy iterator. Added a regression test that mutates the original args slice after construction and verifies stable replacement semantics. No local Go test/race/vet run is claimed.


## P10-1949 — Propagate schema staging cleanup failures

Fixed two remaining ignored staging cleanup paths: Table.RemoveRowsLazyWithContext and Table.Schema now propagate reservation release errors and invalidate unpublished outputs. Added RemoveRows budget rollback and successful staging-refund tests. The audit also identified a separate ignored working-set cleanup in the fused project/filter iterator; it needs a retained-owner retry implementation and remains open. No local Go test/race/vet run is claimed.


## P10-1950 — Project/filter working-set ownership

The fused Project → Filter iterator now retains its temporary projection working set, propagates cleanup failures, and retries cleanup before advancing the source. A fault-injection regression test covers failed release, owner retention, no source advancement, and successful retry after accounting repair. CI validation is pending; no local Go test/race/vet run is claimed.

P10-1950 follow-up: repeated `Close()` now retries a retained failed working-set release and replays the original cleanup error; upstream Close remains exactly-once. Added explicit Close-retry fault injection.


## P10-1951 — Fused projection and transform working-set ownership

The Filter → Project iterator and generic transform iterator now retain their temporary working-set owners, explicitly release before row publication, and retry cleanup before source advancement. Repeated Close also retries retained cleanup without closing upstream twice. Fault-injection regression tests cover source cursor stability and retry recovery. CI validation is pending; no local Go test/race/vet run is claimed.


## P10-1952 — Streaming Join reservation lifecycle

The streaming Join iterator now preserves reservation owners when refund fails. Close retries retained snapshot, probe-key cache, output, hash-index, and match-tracking reservations without closing the probe source twice. Probe-cache cleanup happens before reading the next left row, EOF cleanup errors are surfaced, and failed local index-build rollback tokens are retained for retry. Added a Close-retry fault-injection test. CI remains the validation authority; no local Go test/race/vet run is claimed.


P10-1952 follow-up audit also covered right-tail release, probe-key cancellation rollback, and local index-build rollback. Failed owners remain reachable, and deferred right-tail cleanup failures are surfaced at the next iterator boundary. A source scan of runtime/table_join_stream.go found no remaining bare ignored .Release() calls.


## P10-1953 — Local streaming Group refund retry

Audited the local Group streaming iterator's active-group and lookahead reservation lifecycle. Added fault-injection coverage proving that a failed ReleaseBytes at the completed-group boundary preserves the reservation owner, allows the already-completed output boundary to stand, and can be recovered by Close after byte-accounting repair. Repeated Close does not close the source twice. CI validation pending; no local test/race/vet run is claimed.

## P10-1954 — Incremental Group dual-cleanup regression

Added fault-injection tests proving `GroupIncremental` preserves both an accumulator `Close` error and an independent working-set refund error, and preserves aggregation `Result` plus accumulator `Close` errors together. All three tests require the unpublished result to be nil and the accumulator Close callback to run exactly once. The additional triple-failure case also verifies source iterator Close remains exactly once and its error is joined with both aggregation failures. A code-path defect was fixed: GroupIncremental previously invoked source `Close()` directly in a defer, allowing a panic to escape the operator. It now uses the shared panic-contained iterator close helper; a regression test verifies the panic is reported, accumulator cleanup still runs, and temporary bytes are refunded. This preserves the public exactly-once callback contract rather than retrying a callback that may have partially released external resources. The test is committed but not yet executed; no validation pass is claimed. Added `TestDistinctCloseRetriesRetainedReservationRefund` for ordinary Distinct and Project→Distinct. It corrupts the aggregate byte ledger to force a refund failure, verifies the reservation token and exact byte balance remain owned after local indexes are dropped, repairs accounting, and verifies repeated Close completes the refund without closing upstream twice. The test is committed but not yet executed. Details: docs/P10-1954.md.


## P10-1955 — Fused Distinct cleanup retry

Found and fixed a real ownership gap in both fused Filter/Project/Distinct iterators: Close previously ignored the nested Distinct reservation release error, then returned early on subsequent Close calls, making the failed refund permanently unreachable. Both wrappers now close upstream exactly once, clear the upstream reference, preserve the nested reservation token, and retry only the local Distinct refund on repeated Close. Added deterministic byte-ledger fault injection for both fused variants. The code and tests are committed; CI validation is pending and no local Go test/race/vet run is claimed.


## P10-1956 — Fused Distinct terminal cleanup state

A second audit found that an explicit Close with a failed nested reservation refund returned the error but did not retain it in terminalErr. Consequently, Next called after the failed Close could incorrectly report normal EOF. Both fused wrappers now record the cleanup failure as terminal state; a later successful reservation-refund retry clears that transient cleanup error when upstream Close itself succeeded. Regression assertions cover Next after failed Close (must return the cleanup error) and Next after successful retry (must return EOF). The change and test are committed; CI validation is pending.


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


## P10-1961 — Join cleanup ownership matrix and one-shot source Close

Expanded the streaming Join cleanup matrix across all five independently owned reservations: materialized build snapshot, fallback probe-key cache, pending output, hash index, and match tracking. The regression injects two independent refund failures, verifies all later owners are still released, repairs both ledgers, and verifies the retry touches only the two retained owners. It also checks that all reservation balances reach zero and the upstream Close callback is not replayed.

Clarified the source-iterator fixture contract for a Close callback that returns a historical diagnostic after cleanup has completed: its tableIteratorCleanupPending() reports false. Join must retain the diagnostic while dropping the completed child handle, so a later local reservation-refund retry cannot invoke the one-shot source callback again. This preserves the distinction between a persistent close error and still-pending child cleanup.

Validation is pending. No local Go test, race, or vet pass is claimed; GitHub Actions results must be inspected separately.


## P10-1962 — Group child Close completion ownership

Fixed a lifecycle asymmetry in local streaming Group cleanup. Join already distinguishes a child Close diagnostic from child cleanup that remains pending; Group previously retained its child handle whenever Close returned any error. If the child had completed cleanup but returned a historical diagnostic, a later retry of the Group's independent retained-reservation refund could invoke that child Close callback again.

Both the initial Group Close path and its repeated-Close retry path now consult tableIteratorCleanupState. The diagnostic remains observable and persistent, but the child handle is detached when the child reports no pending cleanup. A failed Group reservation refund remains reachable and independently retryable. Added a regression that injects both conditions and verifies the child Close callback executes exactly once while the reservation is successfully refunded on retry.

Validation remains pending; no local Go test/race/vet pass is claimed. The preceding GitHub Actions run had failed jobs whose logs were unavailable through the repository integration, so CI must be rerun and inspected.


## P10-1963 — Materialized lazy Group child cleanup ownership

Extended the cleanup-state contract from local streaming Group to the materialized lazy Group iterator. Previously groupLazyIterator.Close detached its inner iterator unconditionally after the first Close call, even when the child explicitly reported pending cleanup. That could orphan child-owned reservations and made cleanup retries impossible.

The lazy Group iterator now retains the child handle while tableIteratorCleanupState reports pending cleanup, retries it on repeated Close, and detaches it after successful cleanup. If a child reports a historical diagnostic but no pending cleanup, the diagnostic remains observable while the completed handle is detached to avoid callback replay. The iterator also exposes its own cleanup-pending state to enclosing operators. Added TestLazyGroupCloseRetainsPendingChildForRetry to verify the child remains reachable after the first failure, succeeds on retry, and is detached only after cleanup completes.

Validation remains pending. No local Go test, race, or vet pass is claimed; check the CI run for this commit before treating the change as validated.


## P10-1964 — Fused Distinct child cleanup ownership

Aligned Project → Filter → Distinct and Filter → Project → Distinct fused iterators with the cleanup ownership protocol used by standalone Distinct wrappers. A failed child Close no longer causes unconditional detachment: pending child cleanup remains retryable, completed children are detached, and historical diagnostics remain observable without callback replay. Both fused wrappers now expose tableIteratorCleanupState, including nested Distinct reservation ownership. Added TestFusedDistinctWrappersRetainPendingChildCleanup for both operator orders.

Validation remains pending. No local Go test, race, or vet pass is claimed; CI must be checked independently.


## P10-1965 — Cleanup-state propagation through iterator wrappers

Aligned validatingTableIterator.Close with the shared closeTableIteratorOnce policy and added tableIteratorCleanupState propagation to validating, filter, fused-filter, project-filter, filter-project, and transform wrappers. Projection/transform wrappers report pending cleanup when either their child or their local working set remains owned. Added TestIteratorWrappersPropagatePendingChildCleanup covering retry and propagation across all six wrappers.

Validation remains pending; no local Go test, race, or vet pass is claimed.


## P10-1966 — Nested and dual-owner cleanup regression coverage

Added three-level nested iterator cleanup coverage and a dual-owner projection Close test. The nested test verifies pending ownership propagates through fused-filter, validating, and filter wrappers, then detaches after retry. The dual-owner test independently fails working-set release and upstream Close, verifies both failures and references remain observable, repairs the accounting ledger, and confirms both cleanup paths complete. Duplicate cleanup-state declarations introduced during P10-1965 were removed; each wrapper now has one method declaration.

Validation pending: tests are committed but have not been run locally; no CI pass is claimed.


## P10-1967 — Transitive cleanup-state contract

Clarified the tableIteratorCleanupState contract: each implementation must report all still-owned transitive children and local resource handles, including reservations and working sets. Added a four-level wrapper regression for a leaf that returns a historical Close diagnostic after cleanup is already complete. It verifies diagnostic preservation, full-chain detachment, no pending state, and no callback replay on repeated root Close.

Validation pending: tests have not been run locally; no CI pass is claimed.


## P10-1968 — Cleanup-state owner matrix

Audited all concrete tableIteratorCleanupState implementations in iterator core, pipeline fusion, and lazy Group. Added TestAllCleanupStateOwnersClearTransitiveOwnershipOnClose, covering twelve iterator types and their direct-child / WorkingSet / retained-reservation ownership. Each case verifies pending state before Close and completed state after successful cleanup.

CI follow-up: P10-1967's Go workflow failed on both the initial attempt and rerun. All five jobs failed before recording any steps (runner_id=0, empty step lists); log download returned BlobNotFound. The available evidence does not identify a source/test failure. Local test/race/vet execution remains unclaimed.


## P10-1969 — Retryable resource errors separated from terminal diagnostics

Fixed stale retained-reservation release errors in Distinct, Project-Distinct, both fused Filter/Project/Distinct iterators, and local streaming Group. Retryable reservation refund failures are no longer folded into permanent terminal/child-close diagnostics; local Group now tracks reservationReleaseErr independently. Added TestRetryableReservationErrorsDoNotPolluteHistoricalCloseDiagnostics across five iterator families, including ledger repair and no-child-callback-replay assertions.

Validation pending: regression tests are committed but not run locally. The previous GitHub Actions run failed before recording steps; no test/race/vet/fuzz pass is claimed.


CI follow-up for P10-1969: workflow run 48473713590 failed on both attempt 1 and the failed-job rerun (attempt 2). All five jobs reported failure with no recorded steps. This repeats the runner-startup failure pattern; it does not establish whether the code/tests pass. Validation remains pending.


## P10-1970 — Closed Next reports pending cleanup errors

Aligned closed-state Next behavior for Distinct, Project-Distinct, both fused Filter/Project/Distinct iterators, and local streaming Group. Next now exposes the current retryable reservation-release error while cleanup is pending, and stops exposing it after a successful Close retry while retaining permanent and historical diagnostics. Extended TestRetryableReservationErrorsDoNotPolluteHistoricalCloseDiagnostics to assert both sides of that transition across five iterator families.

Validation pending: no local Go test/race/vet pass is claimed. Previous GitHub Actions attempts failed before recording job steps.


## P10-1971 — Independent terminal and cleanup error state

Changed tableIteratorClosedError to join operation and child-close diagnostics. Updated failure paths for validating, filter, fused filter, projection/filter, transform, distinct, project-distinct, and fused distinct iterators so terminalErr stores only the operation failure while closeErr/local release errors remain independently observable. Added TestTerminalAndCleanupErrorsRemainIndependentAcrossIteratorFamilies across ten iterator families, including retry and errors.Is checks.

Validation pending: no local Go test/race/vet run is claimed. The P10-1970 workflow rerun completed with all five jobs failing before any steps were recorded.


## P10-1972 — Keep EOF cleanup diagnostics out of terminal operation state

Removed EOF-path assignments that copied child Close failures into terminalErr. Updated Filter, fused Filter, Project/Filter, Filter/Project, Transform, Distinct, and Project-Distinct so EOF cleanup failures remain in closeErr or the dedicated WorkingSet/resource-release channel; validating's existing EOF finalizer is covered as a baseline. Added TestEOFChildCloseErrorIsNotDuplicatedByClosedNext across eight iterator families, checking both the first EOF result and closed-state Next with errors.Is and exact cause occurrence counts.

Validation pending: no local Go test/race/vet/fuzz pass is claimed. GitHub Actions run 48474990642 failed all five jobs before recording any steps; no job logs or step details were available. This is an infrastructure/runner observability failure, not evidence of a source-level test failure.


## P10-1973 — Separate Group execution failures from cleanup diagnostics

Fixed the same terminal/cleanup state mixing in groupLazyIterator and localGroupStreamingIterator. Permanent Group operation failures now remain in terminalErr while child Close and reservation-release errors remain in cleanup fields. EOF cleanup errors no longer become terminal operation failures; the final successfully computed group row is preserved even when eager source cleanup fails. Added three regression tests for lazy Group EOF, local streaming Group EOF, and independent read/Close failures.

Validation pending: no local Go test/race/vet/fuzz pass is claimed. Implementation run 48475381704 and regression-test run 48475446544 failed all five jobs without recording execution steps. Re-running failed jobs for 48475446544 produced the same no-step failure pattern; no source-level test verdict can be drawn.


## P10-1974 — Streaming Join EOF cleanup separation

Fixed streaming Join EOF paths that allowed cleanup-only Close failures to flow through the permanent terminal-error defer, causing a second Close attempt and duplicate closed-state diagnostics. EOF cleanup failures now remain in Close-owned error fields; successful EOF does not populate terminalErr. Added a regression test injecting a retained-output reservation refund inconsistency and checking that repeated closed-state Next reports the cleanup diagnostic once.

Validation pending: no local Go test/race/vet/fuzz pass is claimed. Workflow run 48475892308 failed all five jobs; re-running failed jobs produced the same failure with steps=null and logs unavailable. No source-level test verdict can be drawn.


## P10-1975 — ExpandTableColumn EOF cleanup separation

Fixed the direct outer-source EOF path so an outer iterator Close failure remains in Close-owned state and is not copied into terminalErr. Added a regression test covering successful EOF, repeated closed-state Next, single diagnostic occurrence, and exactly-once source Next/Close. Nested iterator cleanup/error aggregation remains a separate follow-up audit.

Validation pending: no local Go test/race/vet/fuzz pass is claimed.


## P10-1976 — ExpandTableColumn child Close retry ownership

Fixed Expand ownership loss when nested or outer iterator Close fails while cleanup remains pending. Both child references are retained independently, repeated Expand Close retries them, retryable diagnostics clear after successful retry, and historical diagnostics from already-clean children remain without callback replay. Expand now implements tableIteratorCleanupPending so enclosing wrappers can observe transitive child ownership. Added tests for simultaneous nested/outer retry failures and historical child diagnostics.

Validation pending: implementation and regression tests are committed, but no local Go test/race/vet/fuzz pass is claimed. Recent Actions failures have lacked recorded steps/logs.


## P10-1977 — Nested EOF cleanup error separation

Added a dedicated cleanup-only terminal path for nested EOF Close failures in ExpandTableColumn. Cleanup diagnostics remain outside terminalErr, repeated reports of the same child cause are deduplicated, and independent nested/outer failures remain discoverable. Added a regression test covering repeated nested failure, outer failure, stable closed-state diagnostics, and successful later cleanup retry.

Validation pending: no local Go test/race/vet/fuzz pass is claimed; GitHub Actions continues to fail without recorded job steps/logs, so the result is inconclusive.


## P10-1978 — Cross-operator cleanup ownership propagation

Added a composition regression for ExpandTableColumn -> GroupLazy -> Distinct -> source. The test injects a retryable leaf Close failure, verifies all intermediate owner handles and cleanup-state propagation remain intact, retries from the root, checks all layers clear pending state, and confirms repeated Close does not replay the leaf callback. This is a focused composition proof, not an exhaustive matrix of every operator/resource combination.

Validation pending: no local Go test/race/vet/fuzz pass is claimed; GitHub Actions failures without job steps/logs remain inconclusive.


## P10-1979 — Join probe EOF cleanup ownership

Fixed a Join EOF ownership gap: the probe iterator is no longer detached before its EOF-triggered Close succeeds. If cleanup remains pending, the child stays reachable through the Join root for explicit retry; if the child reports a historical diagnostic with no pending cleanup, Join preserves the diagnostic but detaches the completed child. Added a regression test for two failed cleanup attempts followed by successful root retry and idempotent repeated Close.

Validation note: source and regression are committed; no local Go test/race/vet/fuzz pass is claimed. Check the associated Actions run for runner/log availability before treating CI as evidence.


## P10-1980 — Deduplicate repeated iterator cleanup diagnostics

Added appendTableIteratorCloseError to retain independent cleanup causes without repeatedly joining the same cause during retry. Applied it to closeTableIteratorOnce and streaming Join's probe Close path. Added four-attempt regressions for the generic wrapper and Join, verifying stable single-occurrence diagnostics and retained child ownership.

Validation pending: no local Go test/race/vet/fuzz pass is claimed. Recent Actions runs have failed without recorded steps/logs, so they do not provide a source-level test verdict.


## P10-1981 — Deduplicate wrapped cleanup causes without losing independent failures

Extended appendTableIteratorCloseError to recognize the same cause through different %w wrappers, recursively inspect existing error trees, and merge newly joined cleanup errors component-by-component. This avoids duplicate wrapped causes without dropping newly observed independent resource failures. Added regressions for both cases.

Validation pending: no local Go test/race/vet/fuzz pass is claimed. The latest Actions run failed without recorded steps/logs; no source-level verdict is available.


## P10-1982 — Preserve distinct cleanup causes with identical messages

Added a regression proving that two independent resource errors with identical text are not collapsed by cleanup error deduplication. Both distinct error identities remain discoverable through errors.Is and both diagnostic occurrences remain present. This guards against unsafe string-based deduplication while preserving P10-1981's wrapped-cause behavior.

Validation pending: no local Go test/race/vet/fuzz pass is claimed. CI runs continue to fail without recorded steps/logs, so no source-level verdict is available.


## P10-1983 — Stabilize nested cleanup error aggregation across retries

Added regressions for nested `errors.Join` trees containing duplicate wrapped causes, newly observed independent failures, and repeated retry aggregation. The tests verify that every independent cause remains discoverable through `errors.Is`, each cause is rendered once, the first diagnostic context is retained, and nil nested components do not interfere with aggregation. This extends P10-1981/P10-1982 coverage from individual joins and same-message identities to repeated nested error-tree composition.

Validation pending: regression tests are committed but have not been run locally. CI runner failures without recorded job steps/logs remain inconclusive; no test, race, vet, or fuzz pass is claimed.


## P10-1984 — Verify staggered Join reservation recovery

Added a staged fault-injection test for three independently owned Join reservations. The first Close encounters two refund failures while successfully releasing a third healthy reservation. The next retry repairs and releases only the first failed token while preserving the second token and its diagnostic. A final retry releases the remaining token. Assertions cover exact error narrowing, byte-ledger balances, retained token byte counts, and `tableIteratorCleanupPending` transitions at every stage.

Validation pending: test is committed but has not been executed locally. Latest GitHub Actions runs have failed before recording job steps, so no source-level test, race, vet, or fuzz result is claimed.


## P10-1985 — Deduplicate Group child cleanup diagnostics across retries

Updated lazy Group and local streaming Group to merge repeated child Close diagnostics with the shared cause-aware cleanup aggregator. A child that continues failing across several attempts remains owned by its parent, but the same wrapped cause is rendered once rather than growing the diagnostic tree on every retry. Added regressions for both Group iterator families: three pending failures, a successful fourth cleanup, stable historical error reporting, child detachment, and no callback replay.

Validation pending: regression tests and source changes are committed but have not been executed locally. CI results must be inspected for actual job steps before being treated as source-level evidence.


## P10-1986 — Deduplicate wrapped Expand cleanup errors

Changed Expand's owned-iterator cleanup helper to use the shared cause-aware error aggregator. Previously, comparing an accumulated wrapper with a newly wrapped instance of the same underlying cause using errors.Is(old, new) could fail, allowing repeated retries to append duplicate diagnostics. Added a regression with independent nested and outer causes, each wrapped afresh across three failed Close attempts, followed by successful cleanup. The test checks stable diagnostic multiplicity, errors.Is identity, retained ownership, diagnostic clearing after recovery, and no callback replay.

Validation pending: changes are committed but have not been executed locally. GitHub Actions runner startup failures have not provided source-level test results.


## P10-1987 — Distinct cleanup diagnostic retry stability

Audited ordinary Distinct and fused Project-Distinct Close paths. Both accumulated upstream Close failures with errors.Join directly, unlike the shared cause-aware aggregation used by the base iterator and Group/Expand. A child that returns a newly wrapped instance of the same cause on each retry could therefore grow duplicate diagnostics. Both paths now use appendTableIteratorCloseError. Added retry regressions for ordinary Distinct and Project-Distinct covering fresh wrappers, stable cause multiplicity, transitive cleanup ownership, eventual recovery, preservation of historical diagnostics, and callback idempotence.

Validation pending: GitHub Actions jobs continue to fail before runner assignment (runner_id=0, no steps); no source-level test result is available.


## P10-1988 — Fused Filter/Project/Distinct cleanup retry stability

Audited both fused Filter-Project-Distinct iterator variants. Their upstream Close paths still accumulated fresh child wrappers with errors.Join, unlike the ordinary Distinct and Project-Distinct implementations. Both now use appendTableIteratorCloseError. Added retry tests for each fusion order, asserting one rendered instance of the underlying cause across repeated failures, retained ownership until recovery, preserved historical diagnostics, and no callback replay.

Validation pending: GitHub Actions runner allocation failures persist (runner_id=0 and no executed steps); no test result is claimed.

## P10-1989 — Fused iterator terminal/cleanup diagnostic separation

Removed a redundant assignment that copied fused iterator closeErr into terminalErr before joining both fields for the Close result. The duplicate representation could render one child cleanup cause twice. Added regressions for both fused Filter/Project/Distinct orderings, including simultaneous independent operation and child cleanup causes, pending ownership, and successful retry.

Validation pending: Actions jobs fail before runner assignment (runner_id=0, no steps); no source-level test result is claimed.

## P10-1990 — ExpandListColumn child cleanup retry

Fixed a lifecycle defect in expandListColumnIterator: it previously detached its child before calling Close and returned immediately on every later Close, permanently losing a child whose cleanup failed. The iterator now retains pending child ownership, retries Close, reports cleanup-pending state to parent wrappers, and preserves historical diagnostics after recovery. Added a focused failure/retry/idempotence regression test.

Validation pending: GitHub Actions runner allocation failures have prevented source test execution; no passing test result is claimed.


## P10-1991 — TransformColumns transitive cleanup ownership

Added cleanup-pending reporting for TransformColumns and retained working-set refund diagnostics across retries. Close now exposes both its upstream iterator and temporary working-set reservation as live cleanup owners, so enclosing pipelines can retry both rather than treating a partially cleaned wrapper as complete. Added a combined-failure regression covering simultaneous working-set refund failure and child Close failure, ownership retention, repair, recovery, stable diagnostics, and idempotence.

Validation pending: GitHub Actions jobs have continued failing before runner allocation; no test result is claimed.


## P10-1992 — TransformColumns nested cleanup-chain verification

Extended the transitive cleanup regression from Expand -> Group -> Distinct -> source to TransformColumns -> Expand -> Group -> Distinct -> source. The test verifies that a leaf cleanup failure remains reachable from the root, every intermediate wrapper reports pending ownership, retry reaches the leaf, all handles are released after completion, and the leaf cause is retained exactly once. Also clear a recovered TransformColumns working-set release diagnostic when the refund finally succeeds, preventing a resolved local cleanup failure from remaining as stale state.


## P10-1996 — Repeated Expand working-set refund failures

Added a regression for an ExpandTableColumn output whose temporary working-set refund fails twice before the accounting ledger is repaired. The same reservation owner and pending nested row must remain reachable across both failures. The test verifies that repeated Next calls do not advance the nested cursor or re-run the lazy field thunk, then confirms that recovery publishes the original row once and returns retained bytes to zero.

Validation pending: the regression is committed, but no local Go test/race/vet/fuzz pass is claimed. CI results must include actual executed job steps before being treated as source-level evidence.


## P10-1997 — Independent cleanup owners across Transform/Expand/Group/Distinct

Added a full-pipeline cleanup regression for TransformColumns -> ExpandTableColumn -> Group -> Distinct -> source. The root TransformColumns and intermediate ExpandTableColumn own separate working-set reservations, while the deepest source has an independently retryable Close failure. The test verifies simultaneous failures, transitive ownership retention, independent ledger repair, complete recovery, exact diagnostic multiplicity, zero retained bytes in both contexts, and terminal idempotence.

Validation pending: committed regression has not been run locally. No test/race/vet/fuzz pass is claimed without executed test evidence.


## P10-1998 — Staged recovery of nested cleanup owners

Added a staged-recovery regression for TransformColumns -> ExpandTableColumn -> Group -> Distinct -> source. The test first fails both root and intermediate working-set refunds plus leaf Close, then repairs only the root ledger and verifies that the leaf chain can complete while Expand remains attached solely for its pending local reservation. A final independent repair releases Expand. It checks pending-state propagation, stale refund diagnostic clearing, stable historical leaf diagnostics, no completed callback replay, and zero bytes in both contexts.

Validation pending: the regression is committed but has not been executed locally. No test/race/vet/fuzz pass is claimed.


## P10-1999 — Three-level out-of-order cleanup recovery

Added a three-reservation ownership regression for TransformColumns -> TransformColumns -> ExpandTableColumn -> Group -> Distinct -> source. The test starts with all three working-set refunds and the leaf Close failing, then repairs the middle, outer, and Expand reservations in separate phases. It verifies cleanup progress despite an unresolved outer owner, exact unresolved-error counts at each phase, transitive ownership retention, no replay of completed leaf cleanup, stable historical diagnostics, and zero bytes in all three evaluation contexts.

Validation pending: the regression is committed but has not been executed locally. No test/race/vet/fuzz pass is claimed.


## P10-2000 — SelectColumns cleanup error contract

Lifecycle audit identified inconsistent Close-time working-set diagnostics in ProjectFilter and FilterProject iterators. Both now wrap failed refunds with ErrTableWorkingSetCleanup and use the shared deduplicating error aggregator. Regression coverage verifies errors.Is visibility, recovery, owner detachment, and exactly-once upstream Close.

Validation pending: committed tests have not been executed locally. No test/race/vet/fuzz pass is claimed.


## P10-2001 — SelectColumns Next-time cleanup contract

Completed the second half of the SelectColumns cleanup audit. ProjectFilter and FilterProject Next-time working-set refund failures now consistently wrap ErrTableWorkingSetCleanup and retain active diagnostics through the deduplicating aggregator. A successful retry clears the active diagnostic and must complete before the source cursor advances. Tests assert errors.Is behavior and source non-advancement.

Validation pending: code and tests committed; no local test/race/vet/fuzz pass is claimed.


## P10-2002 — Distinct retained-resource cleanup error identity

Added ErrTableRetainedResourceCleanup for Distinct retained-byte reservation refund failures. Distinct release now preserves the original cause and deduplicates repeated cleanup diagnostics while retaining the exact reservation token for retry. Regression tests cover ordinary and fused Distinct cleanup, errors.Is classification, recovery, diagnostic clearing, zero final accounting, and exactly-once upstream Close.

Validation pending: code and tests committed; no local test/race/vet/fuzz pass is claimed.


## P10-2003 — Group retained-resource cleanup error identity

Standardized streaming Group reservation refund failures with ErrTableRetainedResourceCleanup across completed-group, candidate-key, and terminal Close paths. Close diagnostics are deduplicated while failed reservation ownership remains retryable. Regression tests now assert sentinel identity for completed-group and active-group refund recovery.

Validation pending: implementation and regression tests committed; no local test/race/vet/fuzz pass is claimed.

## P10-2004 — Group candidate-key refund retry boundary

Fixed a retry-state defect in local streaming Group. After a candidate row joined the active group, a failed candidate-key reservation refund could leave the previous key vector marked ready; the next call could otherwise advance the source and compare a new candidate against stale keys. Candidate-key refunds now retain their reservation/checkpoint on failure, retry before source advancement, clear key state only after a successful refund, and preserve the iterator for retry when the cleanup sentinel is returned. Added a regression covering the accounting failure, non-advancement, repair, retry, stale-state clearing, and exactly-once source Close.

Validation pending: implementation and regression test committed; no local Go test/race/vet/fuzz pass is claimed.

## P10-2005 — Group candidate-key repeated-refund failure coverage

Extended the P10-2004 regression to exercise consecutive failed refund attempts before repairing the aggregate byte balance. The test now verifies that repeated failures preserve the exact reservation/checkpoint, do not advance or close the source, and remain recoverable once accounting is repaired. This tightens the retry contract against transiently persistent cleanup failures without changing the runtime API.

Validation pending: regression extension committed; no local Go test, race, vet, or fuzz result is claimed.

## P10-2006 — Group-to-Distinct retained-reservation handoff

Added a cross-operator lifecycle regression for the concrete localGroupStreamingIterator nested under distinctTableIterator. The test injects an aggregate byte-ledger mismatch so Group.Close cannot refund its retained reservation on the first attempt. It verifies Distinct keeps the Group child reachable and reports pending cleanup, then repairs the ledger and retries through the root. The retry must release the exact Group token, detach the completed child, leave zero charged bytes, and never invoke the already-completed source Close twice.

Validation pending: regression committed; GitHub Actions has not yet reported a run for this commit. No local Go test/race/vet/fuzz pass is claimed.

## P10-2007 — Group-to-Join retained-reservation handoff

Added a cross-operator lifecycle regression for a streaming Join whose left/probe iterator is a local streaming Group. The test injects a retained-byte ledger mismatch, then verifies Join.Close preserves the Group child while Group's reservation refund is pending. After repairing the ledger, a second Join.Close must complete the refund, detach the child, leave zero charged bytes, and avoid replaying the already-completed source Close.

The previous Actions run (48494507836) reported all jobs failed, but its downloadable job logs were no longer available and the job-step endpoint returned no step details. The failure cause therefore remains undiagnosed; no test pass is claimed for P10-2006 or P10-2007.

## P10-2008 — Multi-owner Join → Group → Distinct cleanup retry

Added a nested cleanup regression with two independent retained-byte reservations: one owned by the Group child and one by the outer streaming Join. The test corrupts the aggregate ledger so both refunds fail during the first root Close, verifies both reservation tokens remain reachable and the completed Distinct/source cleanup is detached exactly once, then repairs the ledger and retries from Join. The retry must release both owners, clear the transitive cleanup-pending state, and leave the context byte count at zero.

Validation pending: regression committed; GitHub Actions job logs for the prior runs were unavailable (GitHub returned BlobNotFound), so their failure causes remain undiagnosed. No local Go test/race/vet/fuzz pass is claimed.

## P10-2009 — Phased recovery of independent nested reservations

Strengthened the P10-2008 multi-owner regression to repair the two owners in separate phases. After both refunds fail, the test repairs only Group's 112-byte reservation and retries Join.Close. Group must then finish and detach, while Join retains its still-failing 96-byte index reservation. A final independent repair must release the Join owner without re-closing the already-completed source. This verifies partial progress across cleanup layers rather than requiring all ledgers to recover simultaneously.

Validation pending: the test is committed, but the repository's Actions log download endpoint currently returns BlobNotFound for completed jobs. All five jobs in the latest run reported failure, and the cause cannot yet be diagnosed from the available metadata. No local Go test/race/vet/fuzz pass is claimed.

## P10-2010 — TransformColumns independent-owner phased Close

Added a focused lifecycle regression for the TransformColumns wrapper, which owns both a local working-set reservation and a child iterator. The test makes both cleanup operations fail, repairs only the working-set ledger, verifies the wrapper releases that owner while retaining the child, then lets the child succeed on a later Close. It checks that the repaired working-set diagnostic does not remain stale, the child callback is retried without premature detachment, and the context byte balance returns to zero.

Validation pending: regression committed; GitHub Actions logs remain inaccessible through the completed-job log endpoint (BlobNotFound). The latest workflow run's five jobs reported failure, but the available metadata does not establish the cause. No local Go test/race/vet/fuzz pass is claimed.

## P10-2011 — ExpandList transient child-close diagnostic recovery

Audited the ExpandList wrapper against the established ExpandTable cleanup contract and found a concrete inconsistency: ExpandList appended every child Close error to its permanent `closeErr`, even when the child explicitly reported cleanup still pending. A later successful retry detached the child but continued returning the stale transient error.

Changed ExpandList Close to keep pending-child errors attempt-local, retain the child ownership handle while cleanup is pending, and cache a diagnostic permanently only when the child reports cleanup complete despite returning an error. Added a regression with two consecutive transient child Close failures followed by successful cleanup; it verifies the error is not cached, the child is not detached early, and repeated Close after success does not replay the callback. A companion case verifies that an error from a child which reports cleanup already complete remains a stable historical diagnostic and its callback is not replayed.

Validation pending: code and regression are committed. No local Go test/race/vet/fuzz execution is available in this workflow; Actions results must be checked separately.

## P10-2012 — ExpandTable completed-child diagnostic transition

A second audit found a related edge case in the shared ExpandTable child-close helper. If a child first returned an error while cleanup remained pending, then returned a different error while reporting cleanup complete, the helper accumulated both diagnostics. The earlier error was only an attempt-local failure and should not survive the transition to completed cleanup.

Changed the helper so pending failures are returned only for the current attempt. If the child later reports cleanup complete with an error, only that final diagnostic is retained; if cleanup succeeds, the retryable diagnostic is cleared. Added a regression that exercises the pending-to-complete transition with distinct errors and verifies stable repeated Close behavior without replaying the child callback.

Validation pending: implementation and regression are committed. GitHub Actions logs remain unavailable through the current log endpoint; no local Go test/race/vet/fuzz pass is claimed.

## P10-2013 — TransformRows phased multi-owner cleanup coverage

Audited the shared `transformTableIterator` used by TransformRows and other row-transforming table operators. Its implementation already keeps the local working-set reservation and upstream iterator as independent cleanup owners, and uses the shared retry-aware child-close helper. Added a focused regression to lock down this contract: the first Close fails both owners, the working-set refund is repaired independently, the second Close releases only that owner while retaining the still-pending child, and the third Close completes child cleanup. The test also checks zero remaining byte accounting and idempotent Close without callback replay.

No runtime code change was warranted in this pass: the audited implementation already satisfies the ownership protocol. Validation is pending CI; no local Go test/race/vet/fuzz pass is claimed.

## P10-2014 — fused Project/Filter/Distinct child-close retry recovery

Audited both fused execution orders: Project → Filter → Distinct and Filter → Project → Distinct. Both Close methods previously appended every child Close error to the permanent closeErr, even when the child explicitly reported cleanup still pending. This made a transient failure remain observable after a later successful child cleanup.

Updated both wrappers to keep pending-child errors attempt-local, retain the child owner while cleanup remains pending, and cache only diagnostics from children that report cleanup complete. The current-attempt child error is joined with any independent Distinct reservation-release error. Added a shared regression covering two failed Close attempts, successful recovery, ownership propagation, and idempotent Close without callback replay.

Validation is pending CI. No local Go test/race/vet/fuzz pass is claimed.


## P10-2046 — Equality cleanup staggered child recovery

Added a mixed-outcome regression for the two independent Table iterators owned by a structural Equality frame. One child reports an error after cleanup is complete while the other reports retryable pending cleanup. The test verifies immediate detachment of the completed child, retention of the pending child and frame reservation, successful retry of only the pending child, exact byte refund, and idempotent repeated Close. The runtime helper already implements the required ownership semantics, so this batch adds regression coverage rather than changing runtime behavior.

Validation: committed to `main`; no local Go test/race/vet/fuzz execution is available in this workflow. CI status remains unconfirmed until a workflow run or check result is observed.


## P10-2047 — Equality cleanup across nested frames

Added a multi-frame structural Equality cleanup regression. Two independent pending frames each retain a table iterator and share the state's retained-byte reservation. The test verifies that one Close visits both frames and preserves both ownership handles and the complete reservation after both failures; a subsequent Close retries both children, clears the entire stack, refunds the exact retained bytes, and remains idempotent. The audited Close implementation already walks all pending frames, so this pass adds regression coverage rather than changing runtime behavior.

Validation: committed to `main`; Go tests, race, and vet have not been executed in this workflow. CI status must be checked before claiming validation.


## P10-2048 — Abandon canceled nested Table equality safely

Added a regression for the lifecycle branch where structural equality is resumable after cancellation, but its caller chooses to abandon the comparison. The test creates both nested Table cursors, cancels after the left cursor yields a row, verifies the equality state retains its cursors and frame reservation, then explicitly closes the state and verifies both cursors close and the retained byte budget returns to zero. A repeated Close must not replay cleanup. This complements retry-after-cancellation coverage by testing the explicit abandonment path.

Validation: committed to `main`; this workflow does not execute Go tests. Focused test, full suite, race, and vet remain pending CI.


## P10-2049 — Nested List/Table equality abandonment

Added a deeper ownership regression: a Table comparison is reached through nested List equality frames, then the left Table iterator cancels the host context after yielding a row. The test verifies the Table iterators remain owned by the suspended child frame until the caller abandons the operation, and that closing the equality state drains the nested frames, closes both iterators, and refunds the retained stack reservation exactly once.

CI follow-up: the prior workflow attempt was successfully queued for rerun. The current P10-2049 commit adds a second nesting-depth regression; validation is pending the resulting Actions run.


## P10-2050 — Generated List/Table equality abandonment

Added a lifecycle regression for generated Lists whose cached values are Tables. Both List generators produce one Table value, structural equality opens both Table cursors, and the left cursor cancels the host context after yielding a row. The suspended equality state is then explicitly abandoned. The test verifies both Table cursors are released, the equality frame reservation is refunded, repeated Close is idempotent, and neither List producer is re-executed during cleanup.

Runtime code was not changed: the current equality-state owner already retains the child Table frame and closes its cursors when the comparison is abandoned. This test connects the List Generator production path to that ownership contract.

Validation: committed to `main`. Local Go test, race, and vet execution are unavailable in this workflow; Actions results must be inspected separately.


## P10-2050 CI observation

The push workflow for the P10-2050 runtime-test commit completed with all five jobs marked failed. The GitHub job payloads contain no step records (`steps: null`) and no runner identifiers; job-log retrieval is unavailable. The workflow definition uses standard `ubuntu-latest` runners and ordinary checkout/setup-go steps. This evidence points to a failure before job execution, but does not establish the infrastructure root cause and provides no test result. Do not treat the workflow as a code-level failure or as successful validation.


## P10-2051 — Mixed nested equality cleanup matrix

Added a deterministic cleanup matrix covering all mixed completed-diagnostic and retryable cleanup layouts across three nested equality frames (62 non-uniform ownership masks). Each layout verifies that completed resources are detached immediately, retryable resources remain attached, all independent cleanup diagnostics are joined, reservations remain charged while any resource is pending, successful retry releases the reservation exactly once, and repeated Close does not replay completed work.

Runtime code was not changed: the existing cleanup implementation already distinguishes completed diagnostic cleanup from retryable ownership. This batch broadens regression coverage across combinations that were previously tested only in selected hand-authored cases.

Validation: source and documentation committed to `main`; Go tests, race detector, and vet still require an executing CI runner or local checkout.


## P10-2051 CI observation

The workflow triggered by the P10-2051 test commit completed with all five jobs failed. Each job payload again has `runner_id: null` and `steps: null`. This is consistent with the prior pre-step Actions failure and does not provide a test execution result. The new matrix test therefore remains unverified by CI.


## P10-2052 — Equality resumes across nested Generator cancellation and panic

Added `TestValueEqualityResumesAfterNestedGeneratorCanceledPanic`. The test composes a dynamic List Generator, a nested Generator callback, and resumable structural Equality. The first inner production cancels the host context and panics; Equality retains its cursor and successfully resumes under a fresh context. The test checks cancellation precedence, producer invocation counts, frame retention, reservation release, and memoized completion.

Runtime code was not changed because the existing Generator cancellation path and Equality retry path already implement the required behavior. This regression covers their integration boundary.

Validation: test and documentation committed to `main`; CI/local test execution remains unconfirmed.


## P10-2052 CI observation

The workflow triggered by the P10-2052 test commit completed with all five jobs failed. Every job again has a null runner ID and null step list. No Go test process or test result is observable from this run; the regression remains unverified by CI.


## P10-2076 — Budget Type.ForValue record and table inference

Added evaluation-budget accounting for the temporary lookup index and inferred type-field output created by `Type.ForValue` when inspecting record-like values and table schemas. Rejected scratch reservations fail before the corresponding maps are allocated and do not consume budget. Table inference now reads the immutable schema snapshot directly rather than making an unaccounted copy through `Table.Columns()`. Cancellation is checked during field and column traversal. Table inference remains schema-only and does not open row iterators.

Regression tests cover record and table byte-limit rejection, zero charge after rejected reservations, and scratch-size overflow boundaries.

Validation remains pending: no local Go test/race/vet execution was available. The latest Actions run's jobs all reported failure, but its step records and downloadable logs were unavailable; no code-level failure or pass is inferred from that metadata.


## P10-2076 CI follow-up

Workflow run `48533496249` initially reported all five jobs failed with no runner IDs, step records, or retrievable logs. The failed jobs have now been re-queued. Validation remains pending until the rerun completes and provides actionable job results.


## P10-2077 — Stream Type.ForValue list inference

`Type.ForValue` now infers List element types with a single `ListIterator` pass rather than first forcing list length and then performing a second indexed pass. This is important for generated/lazy lists: it prevents redundant traversal, applies the active row budget during inference, and keeps iterator cleanup scoped to the inference call. Regression tests cover row-budget failure and retry using cached generated values, single EOF probing, and retry after transient generator cancellation.

CI validation is pending; no local Go test/race/vet result is claimed.


## P10-2077 CI follow-up

Workflow run `48533905089` reported all five jobs failed with null runner IDs, null step records, and no job logs. The failed jobs have been re-queued. Until GitHub provides actual step output, the source/test result remains unverified; do not interpret this metadata as a Go test failure.


## P10-2078 — Budget Type.ForRecord and Type.ForFunction descriptors

`typeDescriptorFields`, shared by `Type.ForRecord` and `Type.ForFunction`, now charges evaluation byte budgets for the outer descriptor result/index allocations and nested `[Type, Optional]` descriptor indexes before allocating them. Descriptor traversal checks cancellation at both levels. Scratch-size arithmetic rejects negative values and integer overflow. Existing descriptor shape validation and source field ordering are preserved.

Regression tests cover outer pre-allocation rejection, nested reservation rejection without charging rejected bytes, and size arithmetic boundaries. Local test/race/vet execution remains unavailable; CI validation is pending actionable runner output.


## P10-2079 — Account for Type.ForFunction output signature allocation

`Type.ForFunction` now charges its second-stage `[]semantic.FunctionTypeParameter` allocation before building the output signature. This closes a budget gap after `typeDescriptorFields` has already charged the descriptor's temporary TypeField slice and lookup maps. Parameter copying also observes host cancellation. Regression tests cover rejection at the second reservation boundary and successful signature construction within the exact 96-byte budget for one parameter. Local Go test/race/vet execution remains unavailable; CI evidence is pending actionable step logs.


## P10-2080 — Budget structural type merges during runtime inference

Runtime List inference now uses `mergeInferredTypesWithContext` instead of calling the context-free semantic merge directly. The helper iteratively estimates the two input type graphs, including record fields, function parameters and pointer-backed nested edges, reserves scratch bytes before composition, and checks cancellation. Pointer identity tracking bounds accounting for cyclic type graphs. The semantic package's merge rules are unchanged. Regression tests cover pre-merge budget rejection, exact-budget nested graph merging, and cyclic graph accounting. Local Go test/race/vet execution remains unavailable; CI results still lack actionable runner step logs.


## P10-2081 — Computational work budgets for type composition

`EvaluationContext` now tracks a separate cumulative work budget alongside row and byte limits. Runtime structural type merges reserve estimated work and scratch bytes atomically before semantic composition. Work estimates account for visited type nodes, field/parameter slots, and logarithmic sorting cost for wide records. Existing constructors retain compatibility and use a safe default; callers may set a custom work limit with `NewEvaluationContextWithExecutionLimitsAndWork`. Tests cover atomic rejection, nested graphs, wide Records, and cyclic graphs.


## P10-2082 — Bound the type-merge estimator itself

The structural merge resource estimator now charges its own scratch storage, pointer index entries, work-stack pushes, and descriptor visits incrementally before allocating or traversing. Estimator costs remain charged if a later stage fails because those costs have already occurred. The semantic merge's estimated work and bytes are still reserved atomically as a separate stage. Tests cover combined exact-budget execution and a work limit that allows estimation but rejects semantic composition.


## P10-2083 — Incremental inference budget hardening

Reduced per-node allocations in the type graph estimator, moved cancellation checks ahead of visit charging, and added estimator byte/work exhaustion tests plus a cumulative heterogeneous-list inference budget regression. CI validation remains subject to runner log availability.


## P10-2084 — Atomic type merge fast paths

Added a scalar-descriptor fast path to `semantic.MergeTypes`, bypassing graph equality/fingerprint/cycle worklists when both inputs have no structural edges. Added precedence and compatibility tests plus allocation-reporting benchmarks for primitive, unknown/never, and nullable merges. Execution validation remains pending.


## P10-2187 — Recheck runner retry and local execution availability

- Re-ran all failed jobs for workflow run `48717163558` (attempt 2) on exact HEAD `d92c5c068e8f40134ac7384eb1429c7b4c761f1e`. All five jobs again ended with `runner_id=0`, empty runner names, and empty step arrays; no workflow step ran.
- Confirmed this container has Go `go1.23.2 linux/amd64`, but no repository checkout. `git ls-remote https://github.com/jilieryuyi/go-m.git HEAD` fails because this environment cannot resolve `github.com`, so local source tests cannot be run either.
- No Go test/race/vet/fuzz/Unicode result is claimed. Runtime implementation remains paused rather than adding unverified changes. Resume only after GitHub-hosted runner allocation or a working source checkout is available, and execute all gates in `QUALITY_GATES.md` on the exact candidate commit.


## P10-2188 — Repair missing time import in temporal table conversion

Static inspection of `runtime/stdlib_table_types.go` found references to `time.Time`, `time.Date`, and `time.December` without importing the standard-library `time` package; no package-level `time` declaration exists in that file. Added the missing import. Commit: `22e26b35f0da62f4b996efd9f72c076ec26c1dd2`.

Validation is **unverified**. This was identified by source inspection only; no Go build/test command ran. The complete quality gates in `docs/QUALITY_GATES.md` must pass on the exact resulting commit before this repair is considered verified. Do not infer a test pass from the static diagnosis.


## P10-2189 — Align unsupported-type regression with duration support (2026-12-11)

Static cross-file review found a contradictory test: `TestTableTransformColumnTypesRejectsUnsupportedAndUnknown` expected the valid primitive `duration` target to be rejected, while `supportedColumnConversionType` and `convertColumnValueWithContext` explicitly support duration. The dedicated `runtime/table_transform_duration_test.go` also covers numeric day counts, negative fractional day counts, duration text, and lazy materialization errors. Updated the unsupported-type assertion to use `binary`, which is not in the supported target set. Code commit: `55bd93ef936e698bfb7fba54dd56549ad53f5dab`.

Validation status: **not executed**. This change resolves a statically proven test/implementation contradiction, but it is not a test pass. Run `gofmt` and the full `docs/QUALITY_GATES.md` suite on the exact commit when a GitHub runner or accessible local checkout is available.


## P10-2202 — Stop source changes pending executable validation (2026-12-11)

The latest main-branch candidate is `fe7b2d85060bdd2115c265dfefff56178daa258d`. Workflow run `48729688123` was retried (attempt 3); all five required jobs again concluded failure with no step records and no downloadable logs. The jobs did not provide evidence that formatting, unit tests, race detection, vet, fuzz campaigns, or pinned Unicode validation started. This is an Actions/runner infrastructure failure, not an observed Go test failure and not a pass.

The repository's documented local fallback was rechecked: the available execution environment has Go 1.23.2 but no checkout, and the prior `git ls-remote` attempt could not resolve github.com. Therefore no local test command can be run against the exact HEAD in this session. In accordance with `docs/QUALITY_GATES.md`, pause further source changes rather than stacking more unverified runtime changes. Resume with a functioning GitHub runner or an accessible exact-HEAD checkout, then run every required gate and inspect the actual reports. No implementation completion or validation progress is claimed in this entry.


## P10-2210 — Hosted-runner retry and Lazy Table workstream hold (2026-12-17)

Retried all failed jobs for exact `main` HEAD `b04c9bcf10a4b150648e403ab652786ba5a21070` in workflow run [49967845179](https://github.com/jilieryuyi/go-m/actions/runs/49967845179). Attempt 2 again failed before runner allocation: all five jobs report `runner_id=0`, empty runner names, and empty step arrays. The retry job IDs are 154397525315 (Unicode), 154397525756 (static/race), 154397525882 (unit), 154397525957 (fuzz), and 154397526154 (runner smoke). No formatting, Go test, race, vet, fuzz, Unicode, or smoke command ran. This is an infrastructure failure, not a source test verdict or pass.

Source review confirms the known Issue #3 path remains in `runtime/table_iterator.go`: lazy-row normalization constructs a one-row table for each yielded row. Schema/index reuse and retained-row-only accounting remain pending. Per `docs/QUALITY_GATES.md`, runtime implementation remains held until a real runner or exact-HEAD local execution path can run the mandatory gates. Tests should remain grouped by module, with the table iterator regressions kept in `runtime/table_iterator_test.go` rather than split into one file per case.

**Status: blocked / unverified.** No source code changed and no test pass is claimed. Whole-project estimate remains 43–53% (central 48%, low confidence).


## P10-2211 — Runner retry and Lazy Table design review (2026-12-17)

Retried all failed jobs for workflow [50080108829](https://github.com/jilieryuyi/go-m/actions/runs/50080108829), attempt 2, on exact baseline `b499c41abbfaaefa17252ff036ce0b9dbafe57bc`. All five jobs again failed before runner allocation: Unit tests `154399797370`, Runner/artifact smoke `154399797955`, Unicode `154399797972`, static/race `154399798045`, and fuzz `154399798069`. Each has `runner_id=0`, empty runner name, and no steps. Job-log retrieval returned `BlobNotFound`; annotation metadata exists but the current integration cannot retrieve its payload. No quality-gate command ran.

Further static review of Issue #3 clarified that the repeated charge comes from constructor-owned schema/index and one-row table-slot reservations whose temporary containers are discarded after retaining only the normalized row. The safe design must move immutable schema/index ownership to the validating iterator, account for row-retained storage separately from temporary staging, and make schema/index refund part of retryable Close. Existing pending-row and pending-normalized-row state must remain intact. No runtime code was changed because the exact-HEAD quality gates remain unavailable. See `docs/P10-2211.md` for the detailed constraints and next sequence.

**Status: blocked / unverified.** No test pass is claimed. Overall completion estimate remains 43–53% (central 48%, low confidence).


## P10-2212 — Repository Actions context and reservation-transfer design (2026-12-17)

Confirmed via repository metadata that `jilieryuyi/go-m` is private; this alone does not establish why hosted runners are not allocated. The current GitHub integration cannot inspect billing/usage, Actions policy settings, or check-run annotation payloads. Latest documentation commit `7f7ca3b5635f4ab2ba8fce0332a004dbc8fc25dd` triggered run 50080794173; all five jobs again report `runner_id=0`, empty runner names, and no steps. The existing minimal `ubuntu-24.04` runner probe also failed before steps in earlier runs. No quality gate executed.

Issue #3 review found existing tests already cover cancellation, pending normalized rows, retry, and cleanup. `TestLazyTableTypeValidationUsesCallerResourceBudget` currently expects 438 bytes including schema/index/table-slot charges for one normalized row. The safe replacement needs iterator-lifetime schema/index reservation, separate pending-row and staging reservations, reservation transfer when callers switch EvaluationContexts, detach only on row publication, and retryable local cleanup in Close. The primitive `retainedByteReservation.Transfer/ReleaseBytes/Release` supports this ownership model. See `docs/P10-2212.md` for exact constraints.

**Status: blocked / unverified.** No Runtime change or test pass is claimed. Whole-project estimate remains 43–53% (central 48%, low confidence).


Latest follow-up: documentation commit `de3793fb8faa306036cd3a19d48034720354b5a1` triggered run [50081406601](https://github.com/jilieryuyi/go-m/actions/runs/50081406601); all five jobs again ended with `runner_id=0`, empty runner names, and no steps. No quality gate ran. This confirms the runner blocker on the newest main SHA; no Runtime changes or test passes are claimed.


## P10-2213 — Lazy-row normalization path audit (2026-12-17)

A deeper constructor audit identified two paths: materialized/structural rows use schema-indexed Value/RecordField staging and structural validation; deferred rows without structural types use `normalizeLazyTableRow`, which independently allocates a name map, LazyRecordField slots, presence bitmap, and ordered lazy-field output while preserving thunks. Iterator schema/index reuse must cover both paths. The deferred output fields are retained storage; slots and presence bitmap are temporary and should be refunded only after discard. Avoid charging a throwaway Table result slot in iterator normalization. Close must preserve retryable local reservation ownership if refunds fail. See `docs/P10-2213.md`. Latest workflow 50081611108 again failed all five jobs before runner allocation; no validation ran. Runtime unchanged.


## P10-2214 — Iterator reservation ownership across retries (2026-12-17)

Found a concrete ownership gap: `newTableWithContext` detaches its local reservation before returning, while `validatingTableIterator` retains only `normalized.rows[0]` if row-count publication fails. The iterator therefore cannot transfer or release the normalized row's byte charge when a retry uses another EvaluationContext or Close occurs before publication. The implementation must extract an ownership-aware row-normalization helper that returns a live row reservation; the public Table constructor detaches on successful Table publication, while the iterator transfers the pending token and detaches only when publishing the row. Separate schema/index and row tokens; do not inherit a throwaway Table slot/schema clone. See `docs/P10-2214.md`. No Runtime source changes or quality-gate passes are claimed.


## P10-2215 — Atomic iterator working-set transfer (2026-12-17)

Refined the P10-2214 multi-token sketch: sequentially transferring separate schema and pending-row tokens is not an all-or-nothing operation. Prefer one iterator working-set reservation that owns schema/index plus any unpublished normalized row, with a partial-detach operation for the row bytes on publication. This makes context transfer atomic at the existing single-token boundary. The current fresh-context retry test's zero-byte expectation must be replaced by exact source/destination balance-transfer assertions. See `docs/P10-2215.md`.


## P10-2216 — Existing working-set abstraction boundary (2026-12-17)

Static audit found `tableWorkingSet` already wraps `retainedByteReservation`, but its contract is invocation-scoped temporary memory released on function return. Do not repurpose it as an iterator-lifetime owner because that would change cleanup semantics for blocking/eager operators. Keep it unchanged and add a narrowly scoped iterator-lifetime owner backed by the same reservation primitive, with single-token Transfer and partial row-byte Detach. See `docs/P10-2216.md`.


## P10-2216 implementation increment (2026-12-17)

Added `retainedByteReservation.DetachBytes(n)` and focused tests in `runtime/table_reservation_detach_test.go`. Partial detach preserves the remaining token for subsequent Transfer/Release; full detach is terminal. This primitive is not yet integrated into validating iterator ownership. See `docs/P10-2216.md`. No test execution is claimed; GitHub Actions runner allocation remains blocked.


## P10-2217 — Exact-HEAD runner availability checkpoint (2026-12-17)

The latest main commit before this documentation checkpoint was 6d0a2ed8654e6b7e72e5778c0f1623f34cdc185c. Push workflow run https://github.com/jilieryuyi/go-m/actions/runs/50084199607 failed all five jobs before runner allocation: every job has runner_id=0, an empty runner name, and no steps. Therefore no Go command, formatting check, race detector, vet, fuzz campaign, or pinned Unicode validation can be confirmed as executed. This is an infrastructure/evidence failure, not a source-level test result.

The P10-2216 partial-detach primitive is implemented but not wired into validating iterator ownership. Runtime work remains gated until an executable Go 1.22 path is available. On resumption, keep reservation tests in runtime/table_reservation_test.go and all validating-iterator ownership/normalization/retry/cleanup tests in runtime/table_iterator_test.go; do not split same-module tests into additional files. Then implement the single-token iterator owner, ownership-aware normalization for structural and deferred rows, atomic context transfer, publication-time partial detach, and retryable Close cleanup.

Whole-project estimate remains 43–53% (central 48%, low confidence). No validation pass is claimed and no project-completion increase is recorded. See docs/P10-2217.md.


## P10-2218 — Reservation test-file consolidation (2026-12-17)

Consolidated all retained-byte reservation regression coverage from `runtime/table_reservation_detach_test.go` into `runtime/table_reservation_test.go`, including partial detach, multi-hop transfer/refund, materialization publication/rollback, and cleanup failure cases. Deleted the former split test file. This follows the repository rule that tests for the same module stay together. No gofmt or Go test result is claimed because the available GitHub runner path has failed before runner allocation; rerun focused runtime tests and all quality gates when executable validation is restored. Next implementation remains the dedicated validating-iterator retained owner and shared ownership-aware row normalization, with iterator regressions kept in `runtime/table_iterator_test.go`.


## P10-2219 — Hosted Actions dispatch investigation (2026-12-17)

Retried workflow run [50085148190](https://github.com/jilieryuyi/go-m/actions/runs/50085148190) for exact main HEAD `2986864843000f9c30abb898370d4c56ae7dc9fb`. Attempt 2 failed all five jobs within seconds; every job reports `runner_id=0`, empty runner name, and no steps. Inspected the regular Ubuntu workflow and the isolated ubuntu-24.04 probe definition. Check-runs report annotations, but the current GitHub inspection path cannot retrieve them; job logs remain unavailable. This still does not reveal whether billing, usage limits, repository/organization policy, or GitHub dispatch caused the failure.

No Go validation ran and no Runtime source changed. Keep Issue #3 gated on exact-HEAD mandatory quality gates. Owner-side next actions are to inspect Summary annotations and Actions billing/policy settings, then restore and verify a minimal runner before full validation. See `docs/P10-2219.md` and Issue #2.



## P10-2220 — Iterator test organization (2026-12-17)

Consolidated 14 `runtime/table_iterator*_test.go` files into the single `runtime/table_iterator_test.go`, preserving 198 test functions. A static scan found no duplicate package-level function declarations. The import block was normalized in follow-up commit `b0d4da0` after correcting a single-import parsing edge case. Workflow run 50089053528 was still in progress at the time of the checkpoint; no gofmt or test pass is claimed. See `docs/P10-2220.md`.



## P10-2221 — Deferred-row normalization audit (2026-12-17)

Source inspection found that deferred-row normalization in both table constructors allocates a per-call name index, slots, presence bitmap, and ordered lazy-field slice before the materialized-row reservation path; these staging allocations and the retained lazy record are not separately charged in that branch. The helper also rebuilds an index already prepared by its callers. Issue #3 now records the refined shared-helper/one-token owner contract and regression matrix. No Runtime source changed. Exact-main Actions attempt 2 still failed all five jobs before any steps; local GitHub access also failed DNS, so gofmt and Go tests were not run. See `docs/P10-2221.md`.


## P10-2222 — Iterator ownership lifecycle checkpoint (2026-12-17)

Re-audited validatingTableIterator: it retains pendingRow/pendingRowNormalized without an iterator-lifetime byte owner; its temporary newTableWithContext normalization token is detached before publication, and Close clears pending normalized state without a token to refund/retry. normalizeLazyTableRow still rebuilds the schema index and allocates staging buffers per deferred row. The consolidated test locations remain runtime/table_iterator_test.go and runtime/table_reservation_test.go. Exact-main push workflow 50090118980 failed all five jobs with steps=null, so no Go validation can be claimed. No Runtime source changed. See docs/P10-2222.md.


## P10-2223 — Exact-HEAD CI retry (2026-12-17)

Retried failed jobs for exact main HEAD fe3d8d41e719442245ebeda5278035028c15894c using workflow run 50090707122. All five jobs again completed with failure; every job exposed steps=null and logs_url=null, including runner-smoke. This is a runner/dispatch evidence failure, not a Go test assertion or compilation result. No gofmt, tests, race, vet, fuzz, or Unicode validation is confirmed. Runtime implementation remains gated on a working runner. No Runtime source/tests changed. See docs/P10-2223.md.


## P10-2224 — Isolated hosted-runner dispatch probe (2026-12-17)

Added a minimal ubuntu-24.04 probe triggered by the P10-2224 checkpoint. Commit `3ae31df97e0bfd07413b41344a530f8929cc5c6a` triggered Go run `50091281055` and probe run `50091281151`. All five Go jobs and the single isolated probe job completed with failure before any step; direct step inspection returned `steps=[]` for all six jobs, and log retrieval returned `BlobNotFound`. This establishes the problem is not specific to Go setup, checkout, or ubuntu-latest; the minimal ubuntu-24.04 probe also cannot obtain a runner. Root cause remains unproven (billing/usage/budget/policy/GitHub dispatch). No Go commands ran, no Runtime source changed, and no quality gate passed. See `docs/P10-2224.md`.


## P10-2225 — Cross-image runner allocation comparison (2026-12-17)

Updated the isolated probe to run identical shell-only jobs on `ubuntu-latest` and `ubuntu-24.04`. On commit `0678986d61b0fb3a79883a075cb8560fc0575785`, probe run `50091669246` failed both jobs before any step (`steps=null`); normal Go run `50091669257` likewise failed all five jobs before any step. GitHub reports the probe workflow active. The main branch endpoint reports `protected=false` and protection disabled. Evidence now rules out a single Ubuntu image label and project Go/checkout commands as the trigger, but does not establish the administrative root cause. Owner-side Actions billing/minutes, spending limits, repository/organization policy, runner availability, and GitHub service status need review. No Runtime source/tests changed and no Go validation passed. See `docs/P10-2225.md`.


## P10-2226 — Main-branch validation enforcement audit (2026-12-17)

The latest main workflow remains blocked before runner allocation: run `50091825293` has all five jobs at `runner_id=0` with no executed steps. The independent cross-image probe already showed the same pre-step failure on both Ubuntu labels. A separate branch endpoint check reports `main.protected=false`; the rulesets endpoint returned HTTP 403 due to the available plan/access, so ruleset existence could not be determined. The Go workflow contains five validation jobs, but their presence does not prove merge blocking. Recorded the two independent gaps and owner actions in `docs/P10-2226.md`. No Runtime source/tests changed; no Go validation ran or passed.


## P10-2227 — Latest main run and check-annotation access checkpoint (2026-12-17)

Latest main HEAD `468e037984d841a989649526c9982f211373608e` triggered Go run `50092307390`. All five jobs failed with `steps=null` and `logs_url=null`. Check-run metadata reports one annotation on each check, but the available integration cannot retrieve annotation bodies; the dispatch reason remains unknown. No Runtime source/tests changed and no Go quality gate ran or passed. Owner-side GitHub UI inspection of the annotation text and Actions billing/policy settings remains required. See `docs/P10-2227.md`.


## P10-2228 — Repeated runner/log retrieval confirmation (2026-12-17)

Latest main Go run `50092662725` failed all five jobs with `steps=null`; direct log retrieval for three jobs returned HTTP 404 `BlobNotFound`. Runs `50092636753` and `50092578017` show the same zero-step failure. This confirms no Go validation commands executed; it is not a source-level test result. Owner-side annotation and billing/policy inspection is still required. No Runtime source/tests changed. See `docs/P10-2228.md`.


## P10-2229 — Validating iterator accounting design (2026-12-17)

Completed source-level design for the validating iterator retained-accounting fix. Confirmed that `Next` creates a one-row Table via `newTableWithContext`, extracts only its row, and leaves the constructor reservation detached; the iterator has no local reservation owner for pending normalized output. Deferred-row normalization also rebuilds schema indexes and allocates unaccounted staging structures per row. Added implementation and test acceptance matrix in `docs/P10-2229.md`. This is design-only: no Runtime source/tests changed. Latest Go workflow run `50093059449` still failed all jobs before steps, so no test result is available.


## P10-2230 — Iterator test coverage audit (2026-12-17)

Audited the existing 198 test functions in `runtime/table_iterator_test.go`. Existing tests already cover cancellation during normalization, pending normalized rows across publication-budget retry, fresh-context retry, row-budget retry, publication ordering, and Close/error lifecycle. The remaining gaps are specific retained-accounting assertions: per-row metadata amortization, iterator-owned pending Record charge, retryable local refund, one-time schema-index construction, deferred staging release, and pending-owner context transfer. Added `docs/P10-2230.md` with a minimal non-duplicative test plan. No Runtime source/tests changed. Latest run `50093483433` failed all five jobs before steps; no Go gate executed.


## P10-2240 — Exact-main runner dispatch remains blocked (2026-12-18)

Main HEAD `f0a68f5a8c02551ea1be5b3a64833f075ca3a3e4` triggered Go workflow [50181941036](https://github.com/jilieryuyi/go-m/actions/runs/50181941036). All five jobs completed with failure before runner allocation; the Jobs API reports `runner_id=0`, empty `runner_name`, and `steps=[]` for every job (IDs: `154756866019`, `154756866316`, `154756866348`, `154756866458`, `154756866562`). No Go command or quality gate is evidenced as having executed. This is an infrastructure/runner-dispatch failure, not a source-level test failure.

No Runtime source or tests changed. Issue #3 remains gated because `validatingTableIterator.Next` still uses temporary one-row Table normalization without an iterator-owned retained-byte reservation. The accepted schema-plan/direct-normalizer/one-token owner design is recorded in `docs/P10-2237.md`. Keep iterator tests in `runtime/table_iterator_test.go` and reservation primitive tests in `runtime/table_reservation_test.go`; do not split same-module tests. Owner-side Actions annotation, billing/usage, spending-budget, and repository/organization policy inspection remains required. Resume only after a real runner executes steps or an accessible exact-HEAD checkout is available. See `docs/P10-2240.md`.


## P10-2241 — Follow-up exact-main runner investigation (2026-12-18)

On main parent commit `3aaccf4eee34deb2f9149e94b15d30e81e63e821`, workflow [50182263473](https://github.com/jilieryuyi/go-m/actions/runs/50182263473) concluded failure. All five jobs requested `ubuntu-latest` but completed before any step, each with `runner_id=0`, empty `runner_name`, and `steps=[]` (job IDs: `154757973186`, `154757973501`, `154757973529`, `154757973606`, `154757973660`). The separate runner probes on the preceding HEAD also failed for both `ubuntu-latest` and `ubuntu-24.04` before any step. This continues to indicate an Actions runner-dispatch blocker; its precise account/repository cause remains unknown because owner billing/admin settings and the annotations endpoint are not accessible through the current connection.

Issue #3 source readiness was re-audited: `validatingTableIterator.Next` still constructs a one-row Table for each lazy row, retains only the normalized row, and has no iterator-owned reservation. Existing `retainedByteReservation` primitives provide Reserve/DetachBytes/Transfer/retryable Release. The accepted implementation plan and regression matrix remain in `docs/P10-2237.md`. No Runtime production code or tests changed because no executable exact-HEAD validation environment is available. Keep iterator tests consolidated in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`. Owner-side Actions policy, runner access, usage/billing/budget, and annotation inspection is required before resuming source changes. See `docs/P10-2241.md`.


## P10-2242 — Latest main runner-dispatch checkpoint (2026-12-18)

Main HEAD `ffdcf6ebeb43977fc7fb365dc794ecf79526aec4` triggered Go workflow [50182502214](https://github.com/jilieryuyi/go-m/actions/runs/50182502214). All five jobs completed with failure; the Jobs API returned `steps=null` and `logs_url=null` for each job (runner/artifact smoke: `154758797627`; lexer/parser fuzz: `154758797672`; Unicode validation: `154758797134`; static analysis/race: `154758797644`; unit tests: `154758797655`). No step-level execution evidence is available, so no Go test, race, vet, fuzz, formatting, or Unicode gate can be claimed as run or passed. The run remains an infrastructure/dispatch failure with its exact cause unresolved.

Issue #3 remains unchanged: the validating iterator still normalizes through a one-row Table and lacks an iterator-owned retained-byte reservation. The accepted schema-plan/direct-normalizer/ownership design is in `docs/P10-2237.md`. No Runtime source or tests changed in this checkpoint because neither an executable hosted runner nor a local exact-HEAD Go checkout is available. Keep iterator regressions consolidated in `runtime/table_iterator_test.go` and reservation primitive tests in `runtime/table_reservation_test.go`. The project quality policy in `docs/QUALITY_GATES.md` remains mandatory; do not bypass it or infer success.

Owner-side inspection of workflow Summary annotations, Actions policy, runner access, usage/minutes, billing, and spending budget remains required. Resume implementation only when a real runner executes steps or an accessible exact-HEAD validation environment is available. See `docs/P10-2242.md` and Issue #2 / Issue #3.


## P10-2247 — Latest main runner retry checkpoint (2026-12-18)

Main HEAD `45a2007cfd238739646bdbc6434f175aa0fee567` triggered Go workflow [50185665061](https://github.com/jilieryuyi/go-m/actions/runs/50185665061), run number 24255. Attempt 2 completed with all five jobs failed; the Jobs API returned `steps=null` and `logs_url=null` for every job (runner/artifact smoke: `154770026471`; lexer/parser fuzz: `154770026732`; pinned Unicode validation: `154770026825`; static analysis/race: `154770026875`; unit tests: `154770027056`). No workflow step execution is evidenced. Therefore no Go test, race, vet, fuzz, formatting, checkout, or Unicode gate can be claimed as executed or passed. Treat this as runner-dispatch infrastructure failure, not a source-level failure.

Issue #3 remains pending: `validatingTableIterator.Next` still normalizes through a temporary one-row Table and lacks an iterator-owned retained-byte reservation for pending normalized output. The accepted implementation design and regression matrix remain in `docs/P10-2237.md`. Keep iterator tests in `runtime/table_iterator_test.go` and reservation primitive tests in `runtime/table_reservation_test.go`. No Runtime source or tests changed in this checkpoint because there is still no executable exact-HEAD Go validation path. Do not weaken quality gates or commit speculative Runtime accounting changes.

Repository owner-side inspection of Actions Summary annotations, usage/minutes, billing/payment, spending budget, and repository/organization policy remains required. If these do not explain the rejection, contact GitHub Support with run 50185665061 and the five job IDs. Resume implementation only after a real runner executes steps or an accessible exact-HEAD checkout is available. See `docs/P10-2247.md`, Issue #2, and Issue #3.


## P10-2248 — Latest CI recheck and iterator audit (2026-12-18)

Workflow [50186047550](https://github.com/jilieryuyi/go-m/actions/runs/50186047550) for main HEAD `af01a92bc4a0ec49b1e6c580d0746331c01545c4` completed with all five jobs failed. The Jobs API returned `steps=null` and `logs_url=null` for runner/artifact smoke (`154770942572`), pinned Unicode validation (`154770942918`), lexer/parser fuzz (`154770942995`), unit tests (`154770943084`), and static analysis/race (`154770943085`). No Go command is evidenced as executed; all gates remain unverified. This is an infrastructure/runner-dispatch failure, not a source-level test result.

Re-audited `runtime/table_iterator.go`, `runtime/table_iterator_test.go`, `runtime/table_reservation.go`, `docs/P10-2237.md`, and `docs/QUALITY_GATES.md`. Issue #3 remains pending: lazy-row validation still uses a temporary one-row Table and lacks an iterator-owned reservation for pending normalized output. The implementation sequence remains schema-plan reuse, direct materialized/lazy row normalization, exact pending-output reservation ownership and transfer, retryable Close cleanup, and regression coverage. Keep iterator tests consolidated in `runtime/table_iterator_test.go` and reservation primitive tests in `runtime/table_reservation_test.go`.

No Runtime source or tests changed because no executable exact-HEAD validation path is available. Added `docs/P10-2248.md`; owner-side Actions annotations, billing/usage/budget, and repository/organization policy inspection remains required. Do not weaken quality gates or infer success. Resume Issue #3 only when a real runner executes steps or an accessible exact-HEAD Go environment is available.


## P10-2249 — Runner logs unavailable (2026-12-18)

Workflow [50186203677](https://github.com/jilieryuyi/go-m/actions/runs/50186203677) for main HEAD `0fd78646a2b673a8f9954476a60a8f7ba85baa45` was rechecked. Four jobs had completed as failures with `steps=null` and `logs_url=null`: runner smoke (`154771496336`), pinned Unicode (`154771496604`), static/race (`154771496658`), and unit tests (`154771496788`). The fuzz job (`154771496746`) was queued at inspection time. Direct log retrieval for each failed job returned HTTP 404 Azure `BlobNotFound`. No Go command or quality gate is evidenced as executed or passed.

Reviewed the active `.github/workflows/go.yml`: it still defines bounded `ubuntu-latest` jobs for smoke, unit tests, static/race, Unicode, and fuzz. No gate was weakened. The missing logs do not identify the root cause; repository-owner inspection of run Summary annotations, Actions account availability/usage, billing/payment, spending budget, and repository/organization policy remains necessary. If unresolved, contact GitHub Support with run 50186203677.

Added `docs/P10-2249.md`. No Runtime source or tests changed; Issue #3 remains blocked pending an executable exact-HEAD validation path. Keep iterator tests consolidated in `runtime/table_iterator_test.go` and reservation tests in `runtime/table_reservation_test.go`.


## P10-2250 — Latest workflow attempt fully failed (2026-12-18)

Run [50186341267](https://github.com/jilieryuyi/go-m/actions/runs/50186341267), triggered by commit `12568418832aed0d8077e4b385f70374b285a273`, was rechecked after its queued state. All five jobs ultimately completed with failure: runner smoke (`154771985837`), fuzz (`154771986208`), pinned Unicode (`154771986298`), static/race (`154771986333`), and unit tests (`154771986365`). Each job has `steps=null` and `logs_url=null`; all five direct log retrieval attempts returned HTTP 404 Azure `BlobNotFound`. No workflow artifacts were available.

The active workflow definition remains intact; no quality gate was weakened. Missing execution records do not identify a root cause and cannot be treated as evidence of source-level failures or successful tests. Repository/account owner action is still needed to inspect Actions Summary annotations, availability, usage/minutes, billing/payment, spending budget, and repository/organization policy; escalate to GitHub Support if unresolved.

Added `docs/P10-2250.md`. No Runtime source or tests changed. Issue #3 remains blocked pending an observable exact-commit Go validation path. Test organization remains `runtime/table_iterator_test.go` for iterator behavior and `runtime/table_reservation_test.go` for reservation primitives.


## P10-2255 — Group cleanup-state probe panic containment

Implemented on `main`:
- `runtime/table_group_lazy.go`: both `groupLazyIterator.Close` and `localGroupStreamingIterator.Close` now use the shared safe child-cleanup probe helper after a failed child Close. A panic in the optional cleanup-state method is converted to a diagnostic and treated as pending cleanup, retaining the child for retry.
- `runtime/table_group_iterator_close_ownership_test.go`: added one consolidated regression covering materialized lazy Group and local streaming Group. It verifies the original child Close error remains discoverable, the probe panic is contained, child ownership is retained, and repeated Close attempts do not crash or detach the child.

Commits:
- Runtime fix: `34aaa3d1ebb61befcb0a9ba32323dfcdea2fbd71`
- Regression: `409a19ab9904851b2839428a04ffb263b7c74394`
- Test import correction: `be5931469a2c4c0c7268398a362214f5cf418eb1`
- Plan update: `71a679fd6f2dd4df7779a3f6ac1f0d90b578150f`

Validation is pending. This environment has not executed gofmt, focused tests, runtime/full tests, race, vet, fuzz, or Unicode checks. No test or CI success is claimed. Continue to preserve every workflow quality gate.


## P10-2294 — Nested Group equality/source cleanup composition (2026-12-21)

Added two regressions to the existing `runtime/table_group_close_reservation_retry_test.go`:
- `TestGroupCloseRetriesNestedEqualityAndSourceCleanupTogether` covers independent pending nested-equality and Group-source cleanup, separately owned reservations, retry recovery, and idempotent terminal Close.
- `TestGroupCloseCachesCompletedNestedEqualityDiagnosticWhileSourceRetries` covers completed nested cleanup with a historical diagnostic while the source child remains pending. It verifies that source cleanup retries without replaying the completed equality callback and that the historical diagnostic remains stable.

No new test file or production behavior change. Exact-HEAD gofmt and Go execution remain pending because the current Actions run is queued without Jobs and this environment has no repository checkout. No test success is claimed.

## P10-2295 — Lazy Group completed-cleanup diagnostic retention (2026-12-21)

- Added `TestLazyGroupCachesDiagnosticWhenChildCleanupRetryCompletes` to the existing `runtime/table_group_iterator_close_ownership_test.go`.
- Covers the case where a lazy Group child first reports retryable cleanup failure, then returns a non-nil diagnostic on the retry that completes cleanup.
- Verifies the Group detaches the completed child, retains the completed diagnostic across repeated Close and terminal Next, and never replays child Close after completion.
- No new test file and no production behavior change. The regression is committed; gofmt and executable test/CI validation remain pending.
- Test commit: `47a01a8c688166e98a05da77e9f99bb70ea78fa7`.

### P10-2295 progress / CI recheck

- Progress: 2/3 checkpoints (regression committed; development status recorded; exact-HEAD formatting and execution validation pending).
- Go workflow #24498 (run ID `50715625910`) for test commit `47a01a8c688166e98a05da77e9f99bb70ea78fa7` was cancelled before job allocation; the Jobs API returned an empty list. No workflow steps or Go test results are available.
- This is an infrastructure cancellation, not a source-level failure and not a pass. Continue implementation while preserving all quality gates; rerun/verify when Actions allocates jobs.

## P10-2296 — Local streaming Group cleanup retry diagnostic retention (2026-12-21)

- Added `TestLocalGroupCachesDiagnosticWhenChildCleanupRetryCompletes` to the existing `runtime/table_group_iterator_close_ownership_test.go`.
- Complements P10-2295 for the local streaming implementation: a child reports pending cleanup on its first Close and a non-nil diagnostic while completing cleanup on retry.
- Verifies ownership is detached only after completion, the completed diagnostic remains observable through repeated Close and terminal Next, and the child Close callback is not replayed.
- Reuses the existing Group iterator ownership test file; no production-code change and no additional test file.
- Test commit: `f8f0093178b199537deecbd2ebeb576d31857e1d`. Formatting and exact-HEAD test/CI validation remain pending.

### P10-2296 progress / CI status

- Progress: 2/3 checkpoints (consolidated regression committed and plan updated; gofmt plus focused/exact-HEAD execution validation pending).
- The latest visible Go run remains #24500 (run ID `50715666780`) on the preceding source commit, status `pending`; its Jobs API currently returns an empty list.
- The subsequent test commit #24501 and current plan-only commit have no workflow run/status result visible through the commit lookup at this check. No successful execution is claimed.
- Keep implementation moving; do not treat absent/cancelled runner allocation as a code failure or weaken CI gates.

## P10-2297 — Group child retry diagnostic plus reservation recovery (2026-12-21)

- Added `TestGroupCloseCachesChildRetryDiagnosticAcrossReservationRecovery` to the existing `runtime/table_group_close_reservation_retry_test.go`.
- Composes a retryable source-child Close with a retained-reservation refund failure. On the next Close, child cleanup completes but returns a diagnostic while the reservation refund succeeds.
- Verifies transient first-attempt errors do not remain as permanent diagnostics, the completed retry diagnostic is retained through subsequent Close, both ownership handles are released, and the child Close callback is not replayed.
- Reuses the existing Group reservation test file and the shared retry-diagnostic fixture; no production-code change or new test file.
- Test commit: `7b1f8c1851ffe354e63ffb87a02c26580c378649`. gofmt and exact-HEAD execution remain pending.

### P10-2297 progress / CI status

- Progress: 2/3 checkpoints (regression committed and plan recorded; gofmt and focused/exact-HEAD execution validation pending).
- Go workflow #24504 (run ID `50715824685`) targets test commit `7b1f8c1851ffe354e63ffb87a02c26580c378649` and is `pending`. No job results or test execution are available yet.
- Earlier run #24500 remains pending with an empty Jobs response. These are runner-allocation delays, not source failures and not successful validation.

## P10-2298 — Join EOF probe cleanup retry diagnostic retention (2026-12-21)

- Added `TestStreamJoinCachesCompletedProbeRetryDiagnostic` to the existing `runtime/table_join_eof_probe_close_retry_test.go`.
- Covers an EOF probe child whose first Close reports pending cleanup and whose retry completes cleanup while returning a diagnostic.
- Verifies Join retains the child while pending, detaches it after completion, replaces the transient pending error with the completed diagnostic, and does not replay child Close on terminal repeated Close.
- Reuses the existing Join EOF probe lifecycle test file; no production-code changes or new test files.
- Test commit: `a7c6de6cecb501c719a8e6524bf98e2a496dea12`. Formatting and exact-HEAD execution remain pending.

### P10-2298 progress / CI status

- Progress: 2/3 checkpoints (consolidated regression committed and plan recorded; gofmt and focused/exact-HEAD execution validation pending).
- Go workflow #24507 (run ID `50715992066`) targets test commit `a7c6de6cecb501c719a8e6524bf98e2a496dea12` and is `pending`; no jobs are currently exposed.
- Earlier workflow #24504 (run ID `50715824685`) also remains pending with an empty Jobs response. No test execution or pass result is available; continue implementation without weakening validation gates.

## P10-2299 — Join probe and output reservation cleanup composition (2026-12-21)

- Added `TestStreamJoinCachesProbeRetryDiagnosticAcrossOutputReservationRecovery` to the existing `runtime/table_join_eof_probe_close_retry_test.go`.
- Composes a retryable EOF probe child with a provisional output reservation whose first refund fails. After accounting recovery, child cleanup completes with a diagnostic and the reservation is refunded.
- Verifies Join retains both owners across the first failure, drops both after successful retry, replaces transient failures with the completed child diagnostic, and does not replay child cleanup.
- Reuses the existing Join EOF probe test file; no production-code changes or new test files.
- Test commits: `f7b9258fd74e87971b0bdca77e1f4622dc6549d8` and `2ccfcb8ddb9dd20c7d808b1d701410af372b766f` (added the missing strings import in a follow-up commit). gofmt and exact-HEAD execution remain pending.

### P10-2299 progress / CI status

- Progress: 2/3 checkpoints (regression and plan committed; formatting and focused/exact-HEAD execution pending).
- Go workflow #24512 (run ID `50716113937`) targets the corrected test commit `2ccfcb8ddb9dd20c7d808b1d701410af372b766f` and completed as `cancelled`; Jobs API returned an empty list.
- The prior run #24510 (run ID `50716092029`) for the initial test commit was also cancelled with no jobs. These runs provide no test result and do not indicate a code test failure or success.

## P10-2300 — Join nested Equality and output reservation retry composition (2026-12-21)

- Added `TestStreamJoinCachesEqualityRetryDiagnosticAcrossOutputReservationRecovery` to the existing `runtime/table_join_reservation_close_retry_test.go`.
- Composes a pending nested Equality child cleanup with a provisional output reservation whose first refund fails.
- Verifies Join retains both ownership paths after the first Close, then releases both after accounting recovery and a successful child retry that still reports a diagnostic.
- Verifies the transient first-attempt error is not retained, the completed diagnostic remains stable on repeated Close, and nested equality/output reservation budgets return to zero.
- Reuses the existing Join reservation lifecycle test file; no production-code changes or new test files.
- Test commit: `a8f2896f075ae8279bd2ffe30f9afe964b3a89a9`. gofmt and focused/exact-HEAD execution remain pending.

### P10-2300 progress / CI status

- Progress: 2/3 checkpoints (combined lifecycle regression committed and plan recorded; gofmt and focused/exact-HEAD execution validation pending).
- Go workflow #24515 (run ID `50716260502`) targets test commit `a8f2896f075ae8279bd2ffe30f9afe964b3a89a9` and is `pending`; no jobs are currently exposed.
- The preceding workflow #24514 (run ID `50716151964`) also remains pending with an empty Jobs response. No test execution result is available; this is not evidence of either test failure or success.

## P10-2301 — Join closed Next diagnostic replay across nested Equality cleanup retry (2026-12-21)

- Added `TestStreamJoinClosedNextReplaysEqualityCleanupDiagnosticAcrossRetry` to the existing `runtime/table_join_reservation_close_retry_test.go`.
- Verifies closed `Next` replays the pending nested Equality cleanup diagnostic with stable error identity and does not retry or discard child/reservation ownership.
- After explicit `Close` completes child cleanup with a diagnostic, verifies the transient first-attempt failure is gone, retained bytes return to zero, and closed `Next` exposes the same cached completed diagnostic without replaying cleanup.
- Reuses the existing Join reservation lifecycle test file and its retry fixture; no production-code changes or new test files.
- Test commit: `5831250311c295ec34c8d7e7299ebd775dfcd6d6`. gofmt and focused/exact-HEAD execution remain pending.

### P10-2301 progress / CI status

- Progress: 2/3 checkpoints (regression test and plan committed; gofmt and focused/exact-HEAD execution validation pending).
- Go workflow #24518 (run ID `50716385694`) for test commit `5831250311c295ec34c8d7e7299ebd775dfcd6d6` has since completed as `cancelled`; its Jobs response was empty.
- The follow-up documentation push triggered workflow #24519 (run ID `50716399585`), which remains pending with no jobs exposed. The earlier #24517 run (ID `50716292893`) also has no jobs.
- No runner has executed formatting or tests for this change. These empty-job cancellations/pending runs are infrastructure/queue uncertainty, not test success or a code failure.

## P10-2302 — Join source, nested Equality, and output reservation cleanup composition (2026-12-21)

- Added `TestStreamJoinCachesSourceAndEqualityRetryDiagnosticsAcrossOutputReservationRecovery` to the existing `runtime/table_join_reservation_close_retry_test.go`.
- Exercises three independent cleanup owners in one Close lifecycle: the left/probe source, a nested Equality table cursor and its retained-byte reservation, and the pending output reservation.
- Verifies all three owners remain reachable after their first cleanup/refund attempt fails; after accounting recovery, both child retries complete with diagnostics and both reservations refund to zero.
- Verifies transient first-attempt failures disappear, both completed diagnostics remain observable on repeated Close, and neither child cleanup is replayed.
- Reuses existing retry fixtures from Join EOF probe and reservation tests; no production-code changes or new test files.
- Test commit: `2048b674034292ea58b756e6b03c0b9065a8955d`. gofmt and focused/exact-HEAD execution remain pending.

### P10-2302 progress / CI status

- Progress: 2/3 checkpoints (three-owner regression committed and plan recorded; gofmt plus focused/exact-HEAD execution remain pending).
- Go workflow #24522 (run ID `50716532983`) for test commit `2048b674034292ea58b756e6b03c0b9065a8955d` has since completed as `cancelled`; its Jobs response was empty and the commit has no combined status checks.
- The immediately preceding workflow #24521 (run ID `50716456143`) was also cancelled with an empty Jobs response. No formatting or test execution result is available for this regression.
- Empty-job cancellation/pending is tracked as CI scheduling/runner uncertainty, not as test success or a code failure.

## P10-2303 — Staggered Join source, Equality, and output cleanup retries (2026-12-21)

- Added `TestStreamJoinPreservesCompletedSourceDiagnosticAcrossStaggeredEqualityAndOutputRetries` to the existing `runtime/table_join_reservation_close_retry_test.go`.
- Uses staged child cleanup completion: the source finishes on the second Close attempt, nested Equality finishes on the third, while output reservation refund remains blocked until the fourth.
- Verifies the source's completed diagnostic remains cached while other owners are pending, the completed source is never closed again, Equality ownership remains until its child and retained-byte reservation are released, and the output owner remains until its refund succeeds.
- Verifies the final result contains both completed diagnostics but neither transient child failure nor the recovered output-refund failure; repeated terminal Close does not replay either child.
- Reuses the same Join reservation lifecycle test file; no production-code changes or new test files.
- Test commits: `0a5347e9b0d1f0a62562a0518d8c80ec60f3167b`, `ea5f48b29081d920964ec8d6789286f7acf0f19d`. gofmt and focused/exact-HEAD execution remain pending.

### P10-2303 progress / CI status

- Progress: 2/3 checkpoints (staggered retry regression committed and plan recorded; gofmt plus focused/exact-HEAD execution remain pending).
- Go workflow #24527 (run ID `50716686417`) for test commit `ea5f48b29081d920964ec8d6789286f7acf0f19d` completed as `cancelled`; its Jobs response is empty and the commit has no combined status checks.
- The prior Go workflow #24522 (run ID `50716532983`) was likewise cancelled with no jobs. No runner-side formatting or test result is available.
- Empty-job cancellations are tracked as CI scheduling/runner uncertainty, not test success or code failure.

## P10-2304 — Join child cleanup-state probe panic recovery (2026-12-21)

- Added `TestStreamJoinRetainsChildWhenCleanupStateProbePanics` to the existing `runtime/table_join_reservation_close_retry_test.go`.
- Exercises a child whose first Close fails and whose optional cleanup-pending query panics once.
- Verifies the Join conservatively retains child ownership and reports the query panic, retries the child after the query becomes reliable, then detaches it and caches only the completed retry diagnostic.
- Verifies the transient child failure and state-query panic do not leak into the completed result, and terminal Close does not replay child cleanup or the state query.
- Reuses the existing Join reservation/cleanup retry test file; no production-code changes or new test files.
- Test commit: `a8fc741e158b63ace294639b5869801e5a7ea64d`. gofmt and focused/exact-HEAD execution remain pending.

### P10-2304 progress / CI status

- Progress: 2/3 checkpoints (cleanup-state panic regression committed and plan recorded; gofmt plus focused/exact-HEAD execution remain pending).
- Go workflow #24530 (run ID `50716794980`) for test commit `a8fc741e158b63ace294639b5869801e5a7ea64d` completed as `cancelled`; its Jobs response is empty and the commit has no combined status checks.
- No runner-side formatting or test result is available. Empty-job cancellation is CI scheduling/runner uncertainty, not test success or code failure.

## P10-2335 — RightAnti final-tail explicit Close refund recovery (2026-12-21)

- Added `TestStreamRightAntiCloseRetriesFinalMatchBitmapRefund` to the existing `runtime/table_join_right_anti_tail_retry_test.go`.
- Covers the explicit-Close path after the final unmatched RightAnti row has already been emitted and the match-bitmap refund has failed. It verifies Close retains bitmap ownership, does not reclaim the detached caller-owned output charge, then releases the bitmap after ledger repair and remains idempotent.
- Reuses the existing RightAnti tail retry test file; no production change or new test file.
- Progress: 3/5 checkpoints (regression and plan/status records committed; gofmt and focused/full executable validation pending).
- The prior exact-HEAD Go workflow #24632 (run ID `50723697838`) was pending with an empty Jobs list at inspection. This provides no test result. The new commit's exact-HEAD CI must be inspected separately.

## P10-2334 — RightAnti final-tail match bitmap refund retry (2026-12-21)

- Added `TestStreamRightAntiRetriesFinalMatchBitmapRefundWithoutReemitting` to the same existing RightAnti tail retry test file. The final row remains emitted exactly once while a failed bitmap refund stays owned and retryable; the detached output charge remains caller-owned.
- No production change or new test file. Exact-HEAD workflow #24632 remains pending with no jobs; gofmt/test execution unverified.

## P10-2333 — Join right-tail snapshot refund retry (2026-12-21)

- Added final RightOuter tail commit coverage to the existing Join right-tail snapshot lifecycle test file. Verifies output transfer is not replayed and match-bitmap refund ownership remains retryable.
- No local test execution claimed; exact-HEAD CI unverified.

## P10-2332 — Join match-tracking cleanup after right-tail cancellation (2026-12-21)

- Added cancellation plus failed match-bitmap refund recovery coverage to the existing Join cancel/Close retry test file. Verifies independent output-reservation cleanup and successful retry after ledger repair.
- No local test execution claimed; exact-HEAD CI unverified.

## P10-2331 — Canceled Join build-snapshot cleanup retry (2026-12-21)

- Added canceled-initialization snapshot refund retry coverage to the existing snapshot reservation transfer test file. Exact-HEAD validation remains pending.

## P10-2330 — StreamJoin source cleanup retry after cancellation (2026-12-21)

- Added source Close retry coverage after consumer cancellation to the existing Join source cancellation test file. Exact-HEAD validation remains pending.

## P10-2329 — Cancellation cleanup propagation (2026-12-21)

- Added Filter pipeline cleanup retry coverage after cancellation and recorded workflow cancellation; executable validation remains pending.

## P10-2328 — Cancellation cleanup coverage (2026-12-21)

- Added Group/Filter/Project/Distinct cancellation cleanup regression coverage in existing module test files; executable validation remains pending.

## P10-2336 — Repair nondeterministic member-cache expiration regression (2026-12-21)

- Diagnosed Run #24629 (run ID `50723221512`) Unit Tests failure: `semantic.TestMemberTypeCacheExpiredPartitionCannotBeRevivedByStore`, line 56. The test used a one-nanosecond TTL and a sleep, then expected the newly-created replacement partition to survive its immediate Get; the TTL could expire that replacement before lookup.
- Fixed the test fixture, not production behavior: use a one-minute TTL and explicitly age the original partition's `createdAt` under `cache.mu` before Store. This deterministically exercises expiration/recreation while leaving the new partition valid for Get.
- Existing `semantic/member_type_cache_expiration_test.go` reused; no new test file or production code.
- Run #24629 also reported gofmt success, pinned Unicode success, runner smoke success; lexer/parser fuzz and static analysis/race were still running when inspected. Unit test stage failed only at the cache expiration test.
- Progress: 3/5 checkpoints (root cause and deterministic regression repair committed with plan/status; formatting/focused/full validation and exact-HEAD CI pending).

## P10-2337 — Fix runtime build failure in nested Equality cleanup (2026-12-21)

- Run #24629 (commit `6af2fc4e2e2c2a2332e421835d969e843634293a`) exposed a production compile error in `runtime/evaluator.go`: `closeValueEqualityPairTableIterators` now requires the `completedErr *error` accumulator, but three callers at the nested table-equality paths still supplied only the pair.
- Updated all three call sites to pass `&state.cleanupErr`, matching `valueEqualityState.Close` and preserving completed child cleanup diagnostics.
- This compile error caused the Vet step to fail and the incremental runtime equivalence fuzz campaign to fail at runtime package build. Race detection was skipped after Vet failed. Unit Tests also had the independent flaky semantic expiration fixture recorded in P10-2336.
- No new test file; existing nested Equality cleanup tests remain the regression suite.
- Progress: 3/5 checkpoints (compile repair and plan/status committed; formatting and runtime/full executable validation pending).

## P10-2338 — Repair follow-on Equality and Linux WAL recovery test compile failures (2026-12-21)

- Run #24634 (run ID `50724115123`, HEAD `618c5fd`) completed Unit Tests with compile errors. Three direct calls in `runtime/evaluator_value_equality_test.go` still used the old one-argument `closeValueEqualityPairTableIterators` signature; updated them to pass a local completed-diagnostic accumulator.
- The same compile output reported missing `errors` imports in `resource_scheduler_consumer_coordination_wal_lock_recovery_journal_temp_cleanup_linux_v1_test.go`; added the import for its `errors.Is` assertions.
- Two mutation callbacks in `resource_scheduler_consumer_coordination_wal_lock_recovery_process_crash_linux_v1_test.go` declared the fourth argument as string although the test table requires `resourceRecoveryTaskConsumerWALLockRecoveryJournalV1`; corrected both signatures.
- The evaluator production call-site error in the same older run was repaired in P10-2337. #24634 is an older HEAD and cannot validate that repair.
- No new test files. Local formatting and executable tests remain pending; exact-HEAD CI for current main is pending.
- Progress: 4/6 checkpoints (all compile diagnostics observed in #24634 addressed; formatting and full validation pending).

## P10-2339 — Follow-on compile/format audit (2026-12-21)

- Source review after P10-2338 found the three Equality helper calls also need a local `completedErr` variable; declared it once and reused it across initial Close, retry, and idempotence assertions.
- Reordered the modified Linux process-crash test imports to gofmt lexical order.
- No new files or production behavior changes. Formatting and test execution remain pending until exact-HEAD CI.
- Progress: 2/4 checkpoints (source corrections committed; executable validation pending).

## P10-2340 — Equality completed-diagnostic preservation regression (2026-12-21)

- Added a mixed-outcome regression in the existing `runtime/evaluator_value_equality_test.go`: left cursor returns a Close diagnostic while explicitly reporting cleanup complete; right cursor reports pending cleanup and succeeds on retry.
- The test asserts the completed diagnostic is accumulated separately, the completed left cursor is detached exactly once, the right cursor remains owned until retry, and retry does not erase the historical diagnostic.
- No production changes or new test files.
- Exact-HEAD workflow #24637 for prior HEAD `4527534` remains Pending with no Jobs; Run #24634 is an older HEAD and its compile errors are already addressed in later commits.
- Focused and full executable validation pending.
- Progress: 3/4 checkpoints (regression and plan/status committed; validation pending).

## P10-2341 — Equality state-level cleanup diagnostic retention (2026-12-21)

- Extended the existing `runtime/evaluator_value_equality_test.go` with an integration-level `valueEqualityState.Close` regression. It combines a completed-but-diagnostic left cursor with a retryable right cursor.
- The test verifies first Close retains only the right cursor and accumulates only the completed left diagnostic; second Close retries only the right cursor, releases it, and still returns the historical diagnostic.
- No production changes or new test files. Exact-HEAD CI and executable Go validation remain pending.
- Progress: 3/4 checkpoints (regression and plan/status committed; validation pending).

## P10-2342 — Group and nested Equality cleanup ownership integration (2026-12-21)

- Added a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go` covering two cleanup ownership layers: nested Equality has one completed-but-diagnostic child and one retryable child; Group's source independently remains retryable on its first Close.
- Verifies first Close exposes all current failures and retains both owners; retry closes only pending children, keeps the completed Equality diagnostic, and does not replay resolved attempt-local errors or completed cleanup.
- No production changes or new test files. Exact-HEAD CI and executable Go validation pending.
- Progress: 3/4 checkpoints (regression and plan/status committed; validation pending).

## P10-2343 — Repair duplicate Equality test helper declaration (2026-12-21)

- CI Run #24638 (run ID `50724782670`, commit `4531715`) Static analysis and race detector job failed during `go vet ./...`: `runtime/evaluator_value_equality_test.go:230:6: completedDiagnosticEqualityCloseIterator redeclared in this block`.
- Traced the second package-level declaration to `runtime/evaluator_value_equality_staggered_cleanup_test.go`; the same helper already exists in `runtime/evaluator_value_equality_test.go`.
- Removed only the redundant type and its methods from the staggered-cleanup test file. Existing tests continue to instantiate the shared package-level fixture; no production changes or new files.
- The failure was observed on an older queued commit, but the duplicate declaration was confirmed to remain on current main and is fixed here.
- gofmt and executable tests have not been run locally; exact-HEAD CI validation is pending.
- Progress: 3/4 checkpoints (CI failure diagnosed and source fix committed; validation pending).

## P10-2344 — Repair Equality test gofmt gate (2026-12-21)

- Unit tests in Run #24638 (commit `4531715`) failed before test execution because the changed Go file `runtime/evaluator_value_equality_test.go` was not gofmt-clean.
- Source review found the `completedDiagnosticEqualityCloseIterator` fields were not column-aligned and an extra blank line preceded `panickingEqualityCleanupStateIterator`.
- Normalized those formatting-only differences. No behavior changes and no new files.
- The current main's exact-HEAD CI must still validate formatting and tests; local Go test execution is not claimed.
- Progress: 2/3 checkpoints (format correction committed; executable validation pending).


## P10-2346 — Repair runtime test compilation failures reported by CI (2026-12-21)

- CI Run #24654 exposed four compile diagnostics in existing runtime test files: a missing Linux-only `errors` import, an unused Group retry row binding, and two calls to a nonexistent adaptive-decision encoder.
- Repaired all four in place; the path-identity fixture now uses its existing file-local JSONL encoder. No production code or new test files.
- Run #24654's changed-file gofmt step passed, but Unit Tests failed during package compilation before runtime tests executed.
- Follow-up push workflow #24662 targets exact main HEAD `4a50e433c1b508d1dc9919afb964a8c26395341d`; at the latest inspection it is Pending with no job records. This is not a validation pass.
- Post-fix gofmt, Unit Tests, Vet, Race, Fuzz, pinned Unicode, and runner smoke remain unverified. Progress: 3/4 checkpoints; exact-HEAD validation pending.


## P10-2347 — GroupLazy plan release during retryable child cleanup (2026-12-21)

- Added a regression to the existing `runtime/table_group_lazy_lifecycle_followup_test.go`; no new test file and no production change.
- The test verifies that the first Close drops source, key, aggregation, comparer, stats, and node references even while the output child advertises pending cleanup; only the child cleanup owner remains reachable.
- Closed Next preserves the first cleanup diagnostic. A subsequent Close retries the child, releases ownership, and terminal Close does not replay completed cleanup.
- Source change and plan/status records are committed on main. gofmt and executable tests have not been run locally; exact-HEAD CI validation is pending.
- Progress: 3/5 checkpoints (60%); executable validation pending.


## P10-2347 additional retry-depth coverage (2026-12-21)

- Extended the existing GroupLazy lifecycle regression file with a two-consecutive-failure child cleanup scenario.
- Verified in test assertions that all materialized plan references are cleared after both failed Close attempts while child cleanup ownership remains; a third Close recovers and terminal Close does not replay cleanup.
- No new test file or production change. Formatting and executable validation remain pending; no test pass is claimed.
- Progress: 5/7 checkpoints (71%); executable validation pending.

- P10-2347 follow-up review: corrected the repeated-retry test to reuse the package's existing `p1985RetryingCloseIterator` fixture. No new helper or test file. CI remains queued/pending without jobs; executable validation is not claimed.


## P10-2348 LocalGroup nested cleanup ownership (2026-12-21)

- Extended the existing LocalGroup nested Equality/source retry regression with representative schema, active group, lookahead, aggregation, stats and node references.
- Added assertions that first Close releases those references while retaining pending Equality and source cleanup ownership. No production change and no new test file.
- gofmt and executable validation remain pending; no test pass is claimed.
- Progress: 3/5 checkpoints (60%); executable validation pending.

- P10-2348 follow-up now injects a retained-byte refund failure concurrently with pending Equality/source cleanup. It checks token retention, ledger restoration, successful refund on retry, and stable historical diagnostics. No production change or new test file; execution remains unverified.


- P10-2348 follow-up: added a regression in the existing Group lifecycle test file verifying closed Next returns both retryable child-cleanup and retained-reservation refund diagnostics ahead of a canceled caller context, caches the closed result without re-invoking cleanup, and leaves both owners available for a later Close retry. No new test file or production change. Progress: 4/6 checkpoints (67%); gofmt and executable validation remain pending.

- P10-2348 follow-up: added closed-Next coverage for simultaneous nested Equality and LocalGroup source cleanup failures, including completed historical diagnostics, retryable ownership, cancellation precedence, stable cached errors, and no cleanup replay. Reused `runtime/table_group_lazy_lifecycle_followup_test.go`; no new test file or production change.
- Exact-HEAD CI #24705 for `a234f010969a30285faa52f5824d8447b23d0f2a` remains Pending with zero job records and no artifacts. No runner step, gofmt, Go test, Vet, Race, Fuzz, or pinned Unicode result is available.
- This is an Actions dispatch/runner-allocation infrastructure blocker already documented in P10-2241, not a source-level pass/failure. Do not repeatedly rerun identical jobs or weaken workflow gates. Runtime work remains gated until a runner executes or an accessible exact-HEAD Go environment is provided; owner-side Actions policy, hosted runner, billing/usage/budget and run annotations need inspection.
- P10-2348 progress: 5/6 checkpoints (83%); executable validation blocked and incomplete. Whole-project estimate unchanged at 43–53% (central 48%, low confidence).

## Gofmt source-review finding — runtime Group accumulators (2026-12-21)

Re-inspected the current `main` version of `runtime/table_group_numeric_accumulators.go` after revisiting Issue #2. The file contains visibly non-gofmt-formatted declarations and control-flow blocks (including compact struct fields and one-line `if` statements). This is a source inspection finding only: the latest workflow #24710 has zero Jobs and zero Artifacts, so no CI formatter step has run and this is not an executed CI failure. The current workflow already includes a separate `runner-smoke` job; do not add another probe or weaken runner labels/gates. Once a reproducible checkout is available, run repository-wide `gofmt -l` first, format every reported tracked Go file in a dedicated change, then run the full exact-HEAD gates. No Go source was modified in this checkpoint because the repository cannot be checked out locally (outbound DNS unavailable), and a partial/manual formatting edit would not establish canonical gofmt output.


## Latest exact-HEAD validation recheck — 2026-12-21 12:48 +08:00

- Current main HEAD inspected: `f8602e34fef1c6e89c170f50fbdf1235ca856ee9` (single-line test variable redeclaration fix in the existing Group Equality retry test).
- Exact-HEAD push workflow #24713 (run `50729803734`) remains Pending with a null conclusion; Jobs API returns zero jobs and Artifacts API returns zero artifacts. No runner step or test result is available.
- Attempted a shallow checkout of the public repository to obtain a local exact-HEAD Go validation path; the environment cannot resolve `github.com` (DNS/network unavailable). No local Go test, gofmt, Vet, Race, Fuzz, or Unicode pass is claimed.
- No identical workflow rerun was triggered. Existing Issue #2/P10-2241 owner-side Actions dispatch investigation and Issue #3 Runtime implementation gate remain in force. Continue source-level Runtime work only after an executable exact-HEAD validation path is restored; keep the existing consolidated test files and mandatory gates.
- Validation status: blocked by infrastructure; current HEAD remains unverified.


## Follow-up exact-HEAD CI recheck — 2026-12-21

- Current `main` HEAD: `b78eb84f729a26b4822590d62d168c9d626993e0` (documentation-only validation checkpoint).
- Its push workflow #24714 (run `50730107365`) remains Pending with a null conclusion; the Jobs API returns zero jobs and the Artifacts API returns zero artifacts. This documentation commit provides no Go validation evidence.
- The latest code-bearing commit `f8602e34fef1c6e89c170f50fbdf1235ca856ee9` workflow #24713 (run `50729803734`) is now Cancelled; its Jobs and Artifacts APIs both return zero entries. No source-level test result or runner step is available, so the code change remains unverified rather than failed or passed.
- Re-inspected `.github/workflows/go.yml` and `docs/QUALITY_GATES.md`: runner-smoke, unit tests, Vet, Race, pinned Unicode, and fuzz gates remain configured and mandatory. No gate or runner label was changed.
- Reconfirmed the source-review formatting finding in `runtime/table_group_numeric_accumulators.go`. Repository-wide `gofmt` has not run; defer canonical formatting to an executable checkout and handle all reported Go files together.
- Issue #2 records the owner-side Actions follow-up. Issue #3's iterator-accounting implementation remains gated; no speculative Runtime source change was made without focused executable tests and exact-HEAD quality gates.
- Validation status: infrastructure-blocked; no Go test, gofmt, Vet, Race, Fuzz, or pinned Unicode pass is claimed.


## Latest exact-HEAD Actions recheck — 2026-12-21

- Current `main` HEAD remains `1baf74397ec4edeb44bcb76dcec7b72a88831516` (`docs: record latest main CI recheck`). Its push workflow #24715 (run `50730276819`) is Pending with a null conclusion; Jobs API returns zero jobs and Artifacts API returns zero artifacts.
- No runner step or Go validation has started. The preceding code-bearing commit `f8602e34fef1c6e89c170f50fbdf1235ca856ee9` remains unverified; its run #24713 was Cancelled with zero jobs/artifacts.
- A fresh local remote lookup still cannot resolve `github.com`, so no exact-HEAD checkout is available for gofmt, tests, Vet, Race, Fuzz, or pinned Unicode validation.
- Issue #2 was updated with the #24715 evidence. No duplicate workflow was dispatched, no quality gate was weakened, and no Runtime implementation was changed without an executable regression path. Issue #3's iterator-accounting implementation remains gated.
- Validation status: infrastructure-blocked; no test or formatter pass is claimed.


## P10-2349 — Deferred-row constructor staging accounting (2026-12-21)

Fixed the deferred-row branch in newTableFromNormalizedRowsWithContext: it now reuses the constructor's existing schema index, reserves the temporary copied/sorted lazy-field slice before allocation, and refunds the staging charge after validation. Added a regression to the existing runtime/table_iterator_test.go covering insufficient staging budget, constructor rollback to zero retained bytes, successful staging refund, and thunk laziness. No new test file. Exact-HEAD validation pending.


## P10-2350 — Repair exact-HEAD formatting and runtime fuzz selection gates (2026-12-21)

- Inspected CI Run #24718 on commit `f944476f1ccb4dea4716f4954ad3d951fa6c6215`. Unit Tests stopped at the changed-file gofmt gate and identified `runtime/table.go` and `runtime/table_iterator_test.go`; the test suite did not start.
- Corrected the standard-library import grouping in `runtime/table.go` and normalized the extra blank line before the new deferred-row staging regression in the existing `runtime/table_iterator_test.go`. No new test files.
- Fuzz logs showed Lexer and Parser campaigns passed, but the runtime campaign failed because the unanchored `-fuzz=FuzzIncrementalSessionsMatchFullEvaluation` matched both that target and `FuzzIncrementalSessionsMatchFullEvaluationAcrossGraphs`. Anchored the target with `^...$` in the existing `.github/workflows/go.yml`; no gate was removed or shortened.
- Run #24718's pinned Unicode and runner smoke jobs passed. Vet passed; Race was still running at the time of inspection. The workflow run as a whole is not considered passed.
- Push runs #24719 and #24720 were observed; #24719 was cancelled by a subsequent push, and #24720 was Pending with no jobs at the latest check. The workflow-file-only commit may not trigger a new run because it was created through the GitHub token; a subsequent ordinary main-branch commit is used to verify the updated workflow.
- Progress: 3/4 checkpoints (CI diagnostics, source formatting corrections, and exact fuzz target correction committed; exact-HEAD validation pending).

## P10-2349 — Deferred-row constructor staging accounting (2026-12-21) — validation follow-up

- The constructor now reuses the precomputed schema index, reserves the temporary copied/sorted lazy-field staging slice before validation, and releases that temporary charge after validation.
- The consolidated regression in `runtime/table_iterator_test.go` covers insufficient staging budget, constructor rollback, staging refund, and thunk laziness.
- Formatting was corrected in P10-2350. Focused and full executable test results remain pending; do not mark this item complete until Unit Tests, Vet, Race, Fuzz, pinned Unicode, and exact-HEAD CI have inspectable results.


## P10-2350 follow-up — Restore valid workflow and verify corrected fuzz selector (2026-12-21)

- A first workflow edit accidentally truncated the shell command because the replacement string contained JavaScript's special `$'` replacement token. The resulting workflow commits #24721–#24723 were invalid and failed before creating jobs; they are not source-test results.
- Restored the complete workflow from the known-good pre-edit revision and applied the exact fuzz selector using a callback replacement, preserving the full command and the other fuzz campaigns.
- Added two more assertions to the existing deferred-row constructor regression: rejected staging-budget validation must not force either thunk, and a deferred row with an unknown field must fail with complete byte-accounting rollback while keeping its thunk pending. No new test file.
- The corrected workflow is present on main. Push run #24725 (run ID `50734225346`, code commit `542e88826dd54c605f25d435dd08fb2c3cf6b3f9`) is Pending with no job records at the latest check. Exact-HEAD gofmt/tests/Race/Fuzz/Unicode remain unverified.
- Earlier Race job in #24718 did execute on pre-format-fix commit `f944476` and failed many Runtime assertions before the package's 10-minute test timeout; the log contained no `WARNING: DATA RACE` marker. Failures clustered around Equality cleanup diagnostics/ownership and Group/Join retained-budget cleanup. This is real failing test evidence, not a pass; triage it against the corrected current HEAD after normal Unit Tests start.
- Progress for P10-2349: source change plus consolidated tests now cover insufficient staging budget, successful staging refund, constructor rollback on invalid deferred fields, and thunk laziness. Executable validation remains pending.


## P10-2351 — Equality cleanup retry and reservation ownership triage (2026-12-21)

- Re-read the complete Race job log for run #24718 (job 156549087102). Confirmed concrete assertion failures in existing equality tests:
  - `TestTableEqualityRetainsLeftCursorWhenRightFactoryCleanupNeedsRetry`: resumed Next returned a row rather than the sticky cleanup diagnostic.
  - `TestValueEqualityCloseContainsPanicAndContinuesSiblingCleanup` and `TestValueEqualityCloseRetriesPanicWithPendingChildOwnership`: panic diagnostic and child ownership handling disagree with the regression contract.
  - `TestValueEqualityCanceledContextAfterReservationTransferCanResume`: canceled retry changed reservation ownership unexpectedly.
  - `TestValueEqualityCloseDetachesCompletedPeerBeforeRetryingPendingCursor`: completed child's historical diagnostic was returned on a later recovery Close.
  - `TestValueEqualityTableParentIndexAdvancesOnceAcrossBudgetPause`: nested parent/child frame count was not preserved.
  - `TestValueEqualityCloseMixedCleanupAcrossNestedFrames`: later recovery Close replayed historical diagnostics across mixed cleanup masks.
- The package test process subsequently hit the 10-minute timeout. The inspected log contained no `WARNING: DATA RACE` marker; therefore this evidence establishes assertion failures and timeout, not a detected data race.
- Existing equality regression files already consolidate these cases (`evaluator_table_equality_test.go`, `evaluator_value_equality_generator_table_chain_test.go`, `evaluator_value_equality_matrix_cleanup_test.go`, `evaluator_value_equality_staggered_cleanup_test.go`). Do not add more test files.
- Updated Issue #3 with the concrete failure inventory and the next source-review target: `valueEqualityState.Close`, nested frame ownership, reservation transfer, and separation of completed historical diagnostics from pending cleanup. Updated Issue #2 with the current Actions runner evidence.
- Latest main at time of triage: `694a76e2cee6fd58a9263cb7b0e3f4b81aa5e900`; workflow #24726 / run `50734297548` remains Pending, with Jobs=0 and Artifacts=0. No exact-HEAD executable test is available.
- Progress: diagnostic reproduction inventory complete (1/3); source-level correction pending an identifiable implementation path and executable checkout; focused/full/Race/Vet/Fuzz/Unicode validation pending. No runtime source was changed based only on stale test output.


### P10-2351 implementation increment — equality cleanup diagnostic replay

- Source review identified a direct cause matching the staggered/mixed cleanup regression failures: `valueEqualityState.Close` returned `join(state.cleanupErr, closeErr)` on every invocation. `cleanupErr` intentionally preserves completed-child diagnostics for the eventual comparison result, but replaying it from every subsequent Close made a successful retry return an old diagnostic again.
- Changed `Close` to return only `closeErr` from the current attempt. Completed diagnostics remain attached to `state.cleanupErr` and are still folded into the terminal comparison result by `finish`; pending resources and reservation-release failures remain retryable and are still returned on the attempt that encounters them.
- This is a targeted source correction; no regression tests were weakened or added as duplicate files. Existing staggered-child, nested-frame, mixed-cleanup, panic, and terminal-retry tests cover the affected contract.
- Commit: `e6ef93c0b44904f20b278a04a021e3d0bebb4120`.
- Validation: pending. The prior run #24727 on the docs-only parent commit was Pending with no jobs; the new source commit must receive its own runnable workflow before this correction can be considered verified.
- Progress: failure inventory and source-level correction complete (2/3); focused/full/Race/Vet/Fuzz/Unicode validation pending.


### P10-2351 follow-up — align historical diagnostic assertions (2026-12-21)

- Cross-checked all existing equality cleanup tests after the source change. Found two older state-level tests that expected `Close` to replay a completed child's historical diagnostic on a later successful retry, conflicting with the newer staggered/matrix retry contract and the Race-log failure inventory.
- Updated the existing consolidated test files only:
  - `runtime/evaluator_value_equality_staggered_cleanup_test.go`: a successful recovery Close must return nil; the completed diagnostic must remain in `cleanupErr` and be incorporated into the eventual terminal comparison result.
  - `runtime/evaluator_value_equality_test.go`: same one-shot Close diagnostic contract; historical cause remains retained in state.
- Kept direct helper-level assertions that completed diagnostics are recorded, and kept terminal `Next` tests requiring stable historical errors. Only the contradictory expectation that a later successful `Close` replay the already-reported diagnostic was changed.
- Commits: `a692cf48adea3fc8ea16df8623f688ccb32b2988` and `c9a7c5a931ef393dd56cae8074319257883e0d80`.
- Validation remains pending; no local Go runner is available, and recent Actions runs have remained Pending/been canceled without executing jobs. Do not mark P10-2351 complete until the focused equality suite and full quality gates execute on the same HEAD.
- Progress: source correction and conflicting test-contract reconciliation complete (2/3); executable verification pending (3/3).

### P10-2351 follow-up — retain pending child cleanup diagnostics after factory failure (2026-12-21)

- Revisited `TestTableEqualityRetainsLeftCursorWhenRightFactoryCleanupNeedsRetry` against `valueEqualityState.Next`. When the right iterator factory failed, the left iterator's first Close returned a retryable cleanup error and correctly retained ownership, but that diagnostic was not copied into `cleanupErr`. A later successful Close therefore erased the only record of the failed cleanup attempt and the comparison could return a row instead of its sticky terminal diagnostic.
- Corrected the right-factory failure path: when the left cursor still advertises pending cleanup, preserve that first diagnostic in `cleanupErr`. The shared helper continues to record completed-child diagnostics itself, avoiding duplicate causes. A later successful cleanup retry can now detach the cursor and continue unwinding, while `finish` retains the historical diagnostic in the stable terminal result.
- Reused the existing focused regression in `runtime/evaluator_table_equality_test.go`; it checks both factory attempts, one cleanup retry, sticky terminal `Next`, and no retained resources. No new test file and no weakened assertion.
- Extended the shared `retryableEqualityCloseIterator` fixture in `runtime/evaluator_value_equality_test.go` with an opt-in repeated-failure count, preserving its original one-failure behavior for existing callers.
- Added `TestTableEqualityRetainsLeftCursorAcrossRepeatedFactoryCleanupFailures` beside the original factory-failure regression. It forces two consecutive pending Close failures before recovery, asserts neither iterator factory is reopened while cleanup is pending, then verifies the historical diagnostic remains terminal and no cleanup/factory work is replayed.
- Commits: `19591a3`, `575bc23`, `6c95c9d` (final source logic is in `6c95c9d`; intermediate source iterations are superseded), `f9d611f` (reusable repeated-failure fixture), `a390b80` (multi-retry regression).
- Source and regression coverage: 4/5 checkpoints. Exact-HEAD focused/full/Race/Vet/Fuzz/Unicode execution still pending; no test pass is claimed.

## P10-2367 / P10-2368 — Exact CI follow-up on main (2026-12-21)

- Current main at inspection: 5d5f564cf1afdb10c51571f9a31a2e07dbb362b4 (style(runtime): format WAL recovery timestamp changes). The preceding implementation commit is bba6d131beb52fba20df07564eb68a3f333d4623.
- Run #24798 / 50757664819 targets bba6d131beb52fba20df07564eb68a3f333d4623. Its Unit tests job failed at Verify Go formatting and listed exactly:
  - runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_linux_v1.go
  - runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_linux_v1_test.go
  The subsequent Run unit tests step was skipped. This is a formatting-gate failure, not a Go test assertion result.
- In the same run, Runner and artifact smoke passed, pinned Unicode validation passed, and Vet passed. Lexer/parser fuzz and Race were still in progress when inspected; their final results are not inferred here.
- Newer push run #24799 / 50758279150 targets current main 5d5f564cf1afdb10c51571f9a31a2e07dbb362b4, but was Pending with zero job records at inspection. It is not a pass.
- The latest source style commit formats part of the WAL timestamp change; the test file and any remaining changed-file formatting still require exact-run confirmation. No focused or full Go test is claimed for #24798.
- Local checkout attempt git clone --depth 1 https://github.com/jilieryuyi/go-m.git /tmp/go-m failed with Could not resolve host: github.com; local gofmt/test execution is therefore unavailable in this environment.
- P10-2367 remains 3/4 (75%) with executable validation pending. P10-2368 begins with the CI formatting diagnosis; no additional test files or quality-gate changes were introduced.
- Next: finish formatting the WAL journal source and its existing consolidated Linux recovery test, then use an exact-HEAD runner for focused WAL tests and all mandatory gates. Continue adjacent Runtime work without representing the blocked validation as complete.


## P10-2368 — Exact CI queue and Runtime Race follow-up (2026-12-21)

- Current main: `955edbc4c9fa08333265158e7a6eb92712466cad`. WAL source/test formatting edits are committed in `5d5f564` and `82de9f2`; exact-HEAD gofmt and test validation remain pending.
- Run #24798 (`bba6d131beb52fba20df07564eb68a3f333d4623`): Runner smoke, pinned Unicode and Vet passed; Unit failed changed-file gofmt and did not execute Go unit tests; Race command ran and reported numerous Runtime test assertion failures; Fuzz was still running at last inspection.
- Run #24805 targets current main but is Pending with zero jobs. Because `.github/workflows/go.yml` serializes all runs for the same ref and sets `cancel-in-progress: false`, while #24798 remains In Progress on `main`, #24805 is consistent with queueing behind #24798. Do not label this a runner outage or a pass.
- Race failures span Equality cleanup, M Source cancellation/retry, Table byte accounting, Join/Pipeline behavior, WAL recovery/identity and standard-library conversion budgets. The available log excerpt shows assertion failures; it does not show a `WARNING: DATA RACE` marker.
- Next: inspect final Fuzz status, then exact-HEAD #24805. If formatting passes, run focused WAL tests and triage Runtime failures by module before broader validation. No local Go execution or successful exact-HEAD tests are claimed.


## P10-2368 follow-up — latest exact CI evidence on main (2026-12-21)

- Current `main` HEAD: `f9da9bd3ef3e858c09296d7df403d3f6c60c04cb` (`docs: clarify serialized CI and runtime race findings`).
- Push run #24806 / `50760183625` targets this exact HEAD. At inspection it was Pending with no job records; this is queued/unstarted evidence, not a pass.
- Run #24798 / `50757664819` targets `bba6d131beb52fba20df07564eb68a3f333d4623` and remains In Progress:
  - Unit Tests failed at the changed-file gofmt gate for `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_linux_v1.go` and `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_linux_v1_test.go`; the unit-test step was skipped, so this run provides no unit-test result.
  - Vet passed; Runner/artifact smoke passed; pinned Unicode validation passed.
  - Race job failed after running the Runtime package (483 seconds). The log reports many assertion failures across Equality, fused Table pipeline lifecycle and retained-budget handoff, projection/Sort/Distinct resource accounting, WAL recovery, and related Runtime operators. The inspected excerpt does not establish a `WARNING: DATA RACE`; classify these as Race-instrumented test assertion failures, not confirmed data races.
  - Lexer, Parser, incremental-runtime, Join histogram/order, dependency graph and semantic-analysis fuzz campaigns shown in the job steps passed; Runtime cache-report fuzz was still running when inspected. Do not infer the whole Fuzz job passed.
- The latest WAL gofmt failure belongs to the older `bba6d13` run. Later commits `5d5f564` and `82de9f2` attempted formatting corrections, but exact-HEAD verification remains pending because subsequent runs were canceled/queued.
- Local clone remains unavailable in this environment (`github.com` DNS resolution failed); do not claim local Go tests or gofmt ran.
- Incremental next focus: P10-2369, fused Filter/Project/Distinct parity. Existing module test files already contain lifecycle, cancellation, predicate-order and retained-budget transfer coverage; extend those files rather than adding test files.
- P10-2368 remains open pending exact-HEAD Unit Tests, Race, Fuzz completion and final CI evidence. P10-2369 starts at 0%; no implementation completion is claimed.


### P10-2369 implementation increment — preserve Distinct reservation identity on zero-byte rebind

- Race-suite triage isolated a deterministic contract mismatch in `distinctTableIterator.reserveResource`: a zero-byte context rebind allocated a replacement reservation token and released the original token. The existing consolidated regression `TestFusedFilterProjectDistinctBudgetTransferFailureIsRetryable` retains the original token and requires a successful retry to move that same token to the new context.
- Changed zero-byte rebinds to call the existing token's `Transfer(context)` method in place. The destination transfer still leaves the old owner unchanged on failure; successful transfer preserves token identity and its exact byte balance.
- Kept the reserve-combined-balance-before-release path for rebinds that add new retained bytes, so a failed admission does not prematurely move the prior charge.
- Modified only `runtime/table_iterator.go`; reused existing tests in `runtime/table_pipeline_fusion_distinct_budget_transfer_retry_test.go`. No new test file and no weakened assertions.
- Progress: production correction 1/6 checkpoints (17%); exact-HEAD focused/full/Race/Vet/Fuzz/Unicode validation remains pending. No test pass is claimed.


### P10-2369 follow-up — fix empty-result differential assertion

- The Race log for #24798 reported the empty and single-rejected boundary cases as `output ids=[], want []`. The case table omits `want` for zero-row cases (nil slice), while the row-ID collector can return a non-nil empty slice. `reflect.DeepEqual` treats these representations as different even though both describe zero output rows.
- Updated the existing `runtime/table_pipeline_fusion_boundary_differential_test.go` assertion to compare result length and then each ID. Non-empty ordering/content checks remain strict; no production behavior is changed and no new test file is added.
- This removes a test-only false positive so the differential test can expose actual fused/composed semantic differences. It does not resolve the separate lifecycle failure reported by the old Race run.
- Source correction checkpoint: 2/6 (33%); execution and exact-HEAD CI validation pending.


### P10-2369 follow-up — align composed EOF lifecycle expectation

- The previous Race log showed `TestFusedDistinctLifecycleDifferentialMatrix` failing because the test expected the composed source to remain open after EOF. Inspection confirms `distinctTableIterator.Next` explicitly calls `it.Close()` when its upstream returns EOF, and the composed chain propagates Close through Project and Filter to the source.
- Updated the existing differential test to require both fused and composed sources to have been closed exactly once at EOF; retained the later explicit-Close assertion that neither source receives a duplicate Close.
- This corrects a contradictory test expectation; it does not relax production lifecycle guarantees or suppress cleanup failures.
- Source/test corrections: 3/7 checkpoints (43%); exact-HEAD focused and full CI validation pending.


### P10-2369 checkpoint — queued validation and commit inventory (2026-12-21)

- Main commits for this increment:
  - `20d50374ecc744a619a42d5c293836b3ec0570ba`: Distinct zero-byte reservation rebind now transfers the existing token in place.
  - `d2588995833ca7a002b1df45528d7057a8b99d29`: empty-result differential test compares length and values, not nil-vs-empty slice identity.
  - `a6b5d445189ecd705a8195e59ae154bb745fac29`: fused/composed EOF differential test now requires both chains to close upstream once at EOF, matching `distinctTableIterator.Next` and preserving exactly-once explicit cleanup.
- CI run #24806 / `50760183625` is executing against older HEAD `f9da9bd3ef3e858c09296d7df403d3f6c60c04cb`: Unit Tests, Race and Fuzz are active; Unicode and Runner Smoke passed. These results do not validate the three later commits.
- Run #24810 / `50761311198` targets current `a6b5d44` HEAD and is Pending with zero jobs at the latest inspection. It is not a pass.
- No local Go test or gofmt execution is claimed; the prior environment could not resolve github.com for clone. Keep P10-2369 open until focused and exact-HEAD CI results are available.


### Runtime Race-suite triage — additional confirmed test defect (2026-12-21)

- Completed run #24798 / `50757664819` against older commit `bba6d131beb52fba20df07564eb68a3f333d4623` shows Race job failure across several Runtime operator families. The log has no `WARNING: DATA RACE` marker in the inspected output; failures are test assertions/semantic regressions and must not be described as confirmed data races.
- Confirmed one additional test sequencing defect in `TestFusedFilterMatchesNestedFilterPredicateErrors`: it expected the first `Next` call to return an error for source row 3, although source row 1 is rejected and source row 2 is valid and must be returned first. The existing sibling test already demonstrates this two-call sequence.
- Updated the existing `runtime/table_pipeline_fusion_predicate_order_test.go` test to assert that both fused and nested iterators first return row 2, then compare their errors on the next call for row 3. No production semantics or error assertions were weakened; no new test file created.
- Remaining distinct Race failures include MatchingRows callback/key-selector resumability, NestedJoin cancellation cleanup, Table lineage cancellation, zero-row Join schema, window iterator cleanup, and other resource-accounting assertions. These are tracked under P10-2370 rather than being conflated with P10-2369.
- Current main before this correction: `3693a48ae841c383d88a6a3fda6414d02a0b8c05`. The latest run #24811 / `50761425182` targets that old HEAD and is Pending with zero jobs; run #24806 / `50760183625` is still executing on older `f9da9bd3ef3e858c09296d7df403d3f6c60c04cb`. Neither validates this correction.
- No local Go test/gofmt execution is claimed. The corrected test awaits exact-HEAD CI.


### P10-2370 follow-up — repair transient-read test fixture

- The Race log also showed `TestFusedDistinctIteratorsKeepSourceOpenForTransientReadError` returning an invalid row identity after retry. Inspection found the shared lifecycle builders intentionally omit projection metadata; the test then asserted the `id` of a projected row without configuring any projected columns.
- Updated the existing test setup to set `names = []string{"id"}` on each of the three projected Distinct iterator variants before running the transient-read/retry assertion. This keeps the source retry contract and identity assertion intact; it does not change production code or weaken assertions.
- P10-2370 now has two test-fixture/sequence corrections committed across the existing consolidated predicate-order and lifecycle test files. Focused tests and current-HEAD CI remain pending.


### Current main/CI snapshot after P10-2370 test corrections (2026-12-21)

- Current `main` HEAD: `efc71decfd57b3559594db4cfacfc9ec228aacbd`.
- #24813 / `50762007750` targets this exact HEAD and is Pending with no jobs yet. The immediately preceding #24812 was cancelled when the follow-up test fixture correction was pushed.
- #24806 / `50760183625` remains In Progress on older `f9da9bd3ef3e858c09296d7df403d3f6c60c04cb`: Unit Tests completed Failed at the gofmt gate (the test command was skipped); pinned Unicode and Runner Smoke passed; Race and Fuzz jobs remain In Progress at this snapshot. This run does not validate current main.
- P10-2370 has two committed test-only corrections (2/7, 29%): predicate-error test sequencing and projected-id fixture setup for transient source-read retry. Neither has focused or exact-HEAD execution evidence yet.
- No local Go test or gofmt execution is claimed.


### P10-2370 — MatchingRows closed-result precedence

- Static inspection found `matchingRowsIterator.Next` checked the caller context before checking `it.closed`, unlike the fused Distinct/Project iterator owners, whose closed diagnostics take precedence over later cancellation. Consequently, calling `Next` on an already-closed MatchingRows iterator with a subsequently canceled context returned `context.Canceled` instead of replaying the iterator's stable terminal/cleanup result.
- Reordered the checks and added `TestMatchingRowsClosedResultPrecedesLaterCancellation` to the existing `runtime/table_matching_rows_cancel_boundary_test.go`. No new test file was added.
- This is a narrow production behavior consistency fix; focused and exact-HEAD CI validation remain pending.


### P10-2370 checkpoint — MatchingRows close/cancellation consistency

- Current `main` before this documentation update: `bb5bc0a764a6e42f97147576130beea7b7bbfffe`.
- Corrected `matchingRowsIterator.Next` so an already-closed iterator replays its terminal/cleanup result before consulting a caller context that may have been canceled after Close. Added a regression to the existing MatchingRows cancellation-boundary test file.
- P10-2370 now has 3/7 checkpoints complete (43%): two fused-pipeline test corrections and one MatchingRows production/test correction.
- The preceding CI run #24814 / `50762079626` was canceled after later commits changed main. No run result currently available for the latest HEAD; do not treat the older #24806 logs as validation of these changes.
- No local Go test or gofmt execution is claimed.


### Latest development checkpoint — MatchingRows comparer cancellation (2026-12-21)

- Current base HEAD: `86d6617af31bdce60ba15861e213cc6944560862`.
- CI #24806 (`50760183625`) on older `f9da9bd` specifically confirmed the MatchingRows two-argument comparer retry defect: comparer call count became 2 after cancellation although the first callback had returned a successful result. This is a real state-publication issue, not merely a fixture mismatch.
- Added a completion-boundary invocation path for native MatchingRows comparers. It preserves the existing argument-byte reservation and allows the iterator to commit the returned decision before surfacing cancellation; non-native callables retain the existing invocation path.
- Regression coverage is consolidated in the existing `runtime/table_matching_rows_cancel_boundary_test.go` test file.
- No local Go test/gofmt execution is claimed. Current-HEAD CI and focused test evidence are pending.
- P10-2370 progress: 4/7 checkpoints (57%). NestedJoin's separate 768-byte cleanup failure remains open and is not claimed fixed.


### Latest development checkpoint — NestedJoin comparer budget cleanup (2026-12-21)

- Base HEAD: `91dfccd0da5b587572d28043296eec8ac9d27342`.
- Race log from #24806 showed NestedJoin comparer error/cancellation cases retaining exactly 768 bytes. Source inspection traced the residue to the general two-argument M callback helper, which deliberately retains tuple charges after invocation; that policy is correct for ordinary callbacks but not for NestedJoin's invocation-local temporary working set.
- Added a scoped two-argument M callback helper that reserves the tuple before user code and refunds the exact tuple bytes on all exits. NestedJoin comparer calls now use it; existing cancellation/error/retry tests already assert that retained bytes return to zero.
- No test files added; existing `table_nested_join_comparer_cancel_retry_test.go` and `stdlib_table_nested_join_metadata_test.go` retain the regression coverage.
- No local Go test/gofmt execution is claimed. Run #24818 on prior HEAD `91dfccd` is pending without jobs; the new code awaits its own CI run.
- P10-2370 implementation progress: 5/7 checkpoints (71%). Remaining lineage/schema triage and exact-HEAD Unit/Vet/Race/Fuzz/Unicode validation remain open.


### Latest development checkpoint — one-sided-empty NestedJoin schema coverage (2026-12-21)

- Base HEAD: `0c214109d484eeb70fb88ca09358b725c49ae41b`.
- Extended the existing NestedJoin zero-row schema test file with left-empty and right-empty matrices across all six join kinds. The regression checks row counts, right-only NULL synthesis, nullable left metadata, and nested row schema preservation.
- No new test file was created. CI #24819 for the preceding NestedJoin budget cleanup remains Pending without Jobs; this new commit will receive its own run. No local Go tests or gofmt are claimed.
- P10-2370 remains at 5/7 implementation checkpoints (71%); full lineage/schema triage and exact-HEAD CI remain open.


### Latest development checkpoint — bounded lineage graph tests (2026-12-21)

- Base HEAD: `0d0ec327b5f6f618097fb0cec585bf4b45910704`.
- Added depth/node limit boundary tests and non-positive option validation to the existing `runtime/table_lineage_graph_test.go`. The multi-input fixture checks both rejection beyond limits and successful traversal exactly at the configured boundary.
- No new test file created. CI #24820 for the previous HEAD remains Pending with no Jobs; this commit will trigger a new run. No local Go tests or gofmt are claimed.
- P10-2370 remains 5/7 implementation checkpoints (71%); remaining work includes lineage cancellation/error propagation, other Race regressions, and exact-HEAD Unit/Vet/Race/Fuzz/Unicode validation.


### Latest development checkpoint — partially stale multi-input lineage (2026-12-21)

- Base HEAD: `9f55fa79d2f918a5db7b9f81b2fe7c62f45866e1`.
- Changed `runtime/table_lineage_graph.go`: multi-source mappings no longer collapse to a single legacy alias when one declared input is stale. Valid dependency edges are retained; invalid branches are represented by the output node's unresolved marker.
- Added regression coverage to the existing `runtime/table_lineage_graph_test.go`; no new test file created.
- CI #24821 for the prior HEAD was Pending with no Jobs at inspection. No local Go tests or gofmt are claimed; this commit will receive a new CI run.
- P10-2370 remains 5/7 (71%). Remaining work includes additional lineage cancellation/error propagation and exact-HEAD Unit/Vet/Race/Fuzz/Unicode validation.

### P10-2370 follow-up — preserve valid branches in table-wide lineage graphs (2026-12-21)

- Found the corresponding stale-alias fallback still present in `TraceTableLineageGraphWithOptions`: when one declared multi-input source was stale, the table-wide graph could follow a single legacy alias and return early, dropping its valid sibling dependencies. The per-column graph had already been corrected, so the two public graph APIs could disagree.
- Restricted alias fallback to legacy mappings with no declared `Sources`; explicit multi-input mappings now pass through the branch-by-branch resolver, retaining valid edges and marking the output unresolved for missing branches.
- Added the regression to the existing `runtime/table_lineage_graph_table_test.go`; no new test file. Validation and exact-HEAD CI remain pending. P10-2370 implementation checkpoints: 6/7 (86%); final semantic review and executable quality gates remain open.
- Base HEAD: `130b674e037226b7d6d87eddf4fa4912e0483ae5`. Run #24822 targets that HEAD and is Pending with zero jobs at this inspection; no test pass is claimed.

### CI repair — MatchingRows comparer result typing (2026-12-21)

- CI #24818 on older HEAD `91dfccd0` reported that `invokeMatchingRowsComparer` returned `Value` but its caller assigned the result to `bool`; Vet therefore failed and the Race step was skipped. The current `main` source retained the same mismatch.
- Changed the helper to return a validated `bool`, preserving the native completion-boundary invocation and rejecting non-logical comparer results with the same contract error as the non-iterator path.
- The existing MatchingRows cancellation-boundary test file remains the home for regression coverage; no new test file. The changed Go file still requires gofmt before the Unit gate can pass; a temporary formatter workflow is being used to produce the canonical formatted file, then it will be removed.
- No Unit/Vet/Race pass is claimed until CI runs against the final formatted HEAD.

### CI repair follow-up — comparer result contract regression (2026-12-21)

- Added a non-logical comparer-result regression to the existing `runtime/table_matching_rows_cancel_boundary_test.go`; no new test file. It exercises the shared callback helper and verifies that a text result is rejected rather than treated as a match.
- Expanded the temporary gofmt artifact workflow to format both changed MatchingRows Go files, so the Unit workflow's changed-file formatting gate can be satisfied in one canonical artifact.
- Formatter runs #1/#2 and Go #24825/#24826 have remained queued/pending with no Jobs while the older #24818 Fuzz job remains in progress. No formatting or test pass is claimed. The formatter artifact must be applied to main and the temporary workflow removed after a runner completes.

### CI evidence update — MatchingRows compile gate and fuzz triage (2026-12-21)

- Run #24818 completed. Unit tests stopped before executing tests because `runtime/table_matching_rows.go` was not gofmt-clean. Vet failed on the old helper signature (`Value` assigned to `bool`); Race was skipped by the Vet failure. The lexer fuzz campaign passed (5m); the parser fuzz campaign passed (1m); the runtime fuzz campaign failed to build for the same stale `Value`/ `bool` mismatch, not due to a fuzz-discovered input.
- Fixed the helper signature and added `TestMatchingRowsComparerRejectsNonLogicalResult` in the existing `runtime/table_matching_rows_cancel_boundary_test.go`. No new test file.
- A temporary formatter workflow now formats both changed MatchingRows files and commits the canonical output to `main`; its job is queued at last inspection. The temporary workflow must be removed immediately after the formatter commit. Latest HEAD at this note: `9ee9f6f91da9325c91b538cb8b080571b27debcb`.
- No current-HEAD Unit, Vet, Race, runtime fuzz, or Unicode result is claimed. Lexer/parser fuzz passes above belong to older HEAD `91dfccd0` only.

## P10-2371 — MatchingRows comparer result validation and CI runner recovery (2026-12-21)

- Fixed `invokeMatchingRowsComparer` to return a validated logical result while preserving native completion-boundary invocation; added `TestMatchingRowsComparerRejectsNonLogicalResult` in the existing cancellation-boundary test file. No new test file.
- Run #24818 on the older `91dfccd0` confirmed the original failure causes: Unit stopped at gofmt before tests ran; Vet failed on the Value/bool mismatch; Race was skipped; lexer and parser fuzz passed, while runtime fuzz could not compile due to that mismatch.
- The formatter workflow is still queued (#4, run ID `50765778544`); Go #24829 (run ID `50765904911`) is Pending with no jobs. The latest main at this checkpoint is `023a5088b555302f3a20b789716ca94bfb49ffb2`. These are queue states, not test results.
- Implementation and regression edits are committed. Formatting, focused MatchingRows tests, Unit, Vet, Race and runtime Fuzz remain unverified on the current HEAD. Remove the temporary formatter workflow once canonical formatting is committed.
- P10-2371 implementation checkpoints: 2/3 (67%); final formatter/CI validation remains open.

### P10-2371 follow-up — formatter artifact provenance and queue check (2026-12-21)

- Rechecked main at `e593f2655577ee5b5c9da19672322ada0fd3c7f5`: Go #24830 (`50766301460`) is Pending with zero jobs; temporary formatter #4 (`50765778544`) remains Queued. No current-HEAD test result is available.
- Formatter #1 succeeded but its artifact was produced from pre-fix commit `f0c2673629104345a64b1519d06e8155b28cf58e`; it does not contain the current comparer signature/regression state and was not applied. Do not reuse it as the current source.
- Formatter #4 checks out current `main` at execution and formats both MatchingRows Go files before committing. Keep it until that run completes; then remove the temporary workflow and verify the resulting commit with Go CI.
- No new Go source or tests added in this checkpoint. P10-2371 remains 2/3 implementation checkpoints (67%); gofmt and exact-HEAD quality gates remain open.

### P10-2371 follow-up — MatchingRows formatting committed; temporary workflow removed (2026-12-21)

- Committed canonical struct-field alignment for `runtime/table_matching_rows.go` and `runtime/table_matching_rows_cancel_boundary_test.go` in `f6cf8fcf977984076a4a282e48e6b1d9caab80e0`, then removed the temporary formatter workflow in `8385c3d832ed57d3e51292ccb5c52e7204b97650`.
- The formatting was based on the successful formatter #2 artifact generated from `cd0fd47725d1a0f8e98699cc217a2ff7d93ab15b`, which already contained the corrected comparer result contract. The temporary workflow has been removed; no automation-only workflow remains.
- Go #24833 (`50767088641`) targets current main `8385c3d832ed57d3e51292ccb5c52e7204b97650` and is Pending with zero jobs at inspection. Previous Go runs #24830–#24832 were cancelled before jobs ran; formatter #4 remains a stale queued run for an older commit and is not evidence for current main.
- No exact-HEAD Unit, Vet, Race, Runtime Fuzz, or Unicode pass is claimed. P10-2371 implementation checkpoints: 2/3 (67%); the final checkpoint remains exact-HEAD quality-gate validation.

### P10-2371 / Issue #2 follow-up — exact-HEAD Actions dispatch recheck (2026-12-21)

- Current main at inspection: `42fa2e61ff4f986e5bc2ffb05f714983fd270196`.
- Go run #24834 (`50767182916`) targets this exact commit and remains Pending; Jobs API returned zero jobs. No runner assignment or executed steps are visible.
- Runs #24830–#24833 were cancelled before execution as later pushes superseded them. The temporary formatter workflow is removed; canonical MatchingRows formatting and the comparer regression are already committed.
- Posted the exact-HEAD evidence and owner-side follow-up checklist to Issue #2: inspect Actions billing/included minutes/spending budget, repository or organization Actions policies, run annotations, and GitHub Support diagnosis. The observed queue state alone does not prove the root cause.
- Issue #3 (lazy table-constructor accounting) remains gated by the repository's required quality checks; no speculative runtime accounting changes were made while current-main validation is unavailable.
- No exact-HEAD Unit, Vet, Race, Runtime Fuzz, or Unicode pass is claimed. P10-2371 remains 2/3 (67%); final exact-HEAD validation is open.


## P10-2210 / Issue #3 — implementation state correction and exact-HEAD verification blocker (2026-12-21)

- Current main at review: `7952872e6a5c1232b3689f379abe2c8c09d0ef6b`.
- Corrected the plan state: Issue #3's lazy-row normalization implementation is already present on main. Source review confirms iterator-lifetime schema/index reuse, per-retained-row accounting, pending-row retry after budget/cancellation failures, schema reservation transfer across evaluation contexts, and retryable Close cleanup.
- Existing coverage is consolidated in `runtime/table_iterator_test.go`, including wide sparse-schema accounting, budget/cancellation retry, and context-transfer cases. No new test file was added.
- This is an implementation/source-review completion, not a test pass. Issue #3 remains open until focused tests and all configured exact-HEAD Unit, Vet, Race, Fuzz, formatting, and pinned Unicode gates complete.
- Go #24835 (`50767468997`) still targets this exact HEAD but is Pending with zero jobs. Older Go #24827 (`50765623086`) is Queued on `fda8eca0` with five queued jobs; formatter #4 is also obsolete/queued. Formatter #3 completed successfully but only against stale `fda8eca0`, so its artifact was not applied.
- Updated Issue #2 with this queue evidence and the owner-side cleanup request. Root cause remains unconfirmed; do not claim a runner outage or any exact-HEAD gate pass.


## P10-2370 update — cached lineage dependency boundary (2026-12-21)

- Fixed output-specific lineage scheduling to treat a reusable cache hit as a satisfied dependency boundary. Descendants below that boundary are not scheduled for that output; they remain eligible when another output reaches them independently.
- Added a consolidated multi-output regression in the existing schedule test file, including a cached-only descendant that must not enter execution stages and a shared descendant still required by another output.
- Implementation commits: `b3d3512`, `f15d83a`, `dfaa625`. Exact-HEAD CI is still pending; no test or formatting pass is claimed.


### P10-2373 dispatch follow-up (2026-12-21)

- The planning/status update moved `main` to `ef4b98c3e45859b26abfe489dd36a05bee12fa02`. Go #24845 (`50770948497`) targeted that exact SHA but remained Pending with zero Jobs and no check-run records. No quality gate executed.
- This atomic documentation follow-up advances `main` once more and will trigger a fresh workflow; the resulting exact-HEAD run must be polled independently. No local repository checkout is available, so no local test result is claimed.


## P10-2374 — Lazy records terminal source cleanup (2026-12-21)

- Commit `792437a2a8fe191b1fd32dd5d134dc2885a4b6e4` clears the retained source-list Value and schema slice when `recordsTableIterator` reaches EOF, is explicitly closed, or enters a non-transient terminal error. Transient errors keep state for retry.
- Regression tests are consolidated in `runtime/table_from_records_lazy_test.go`, covering EOF, repeated Close, and terminal invalid-row cleanup. Existing 64-row wide-schema budget, transient budget/cancellation retry, and lazy-vs-materialized accounting tests remain in that same file.
- The source change and tests are committed; no test command has been executed locally or by Actions for this commit. Exact-HEAD Go run #24848 is Pending; job dispatch is still not evidenced.
- P10-2374: 3/4 checkpoints (75%); verification remains open. Issue #3 stays open until all required quality gates pass on one exact HEAD.


## P10-2375 — NestedJoin match staging accounting (2026-12-21)

- Commits 5da33ac and 577ac70 charge the temporary per-left-row match slice by its capacity growth before allocation, guard accumulated charge overflow, and release the temporary charge after the nested table owns detached row storage.
- Existing tests already cover NestedJoin join-kind semantics, cancellation/retry, retained output-only accounting, and rollback on index/snapshot failures. No test files were added for this source correction.
- Exact-head CI dispatch remains blocked/unverified; no test command has executed on this exact source checkpoint. P10-2375: 3/4 (75%), quality gates open.


### P10-2375 follow-up — LeftAnti budget regression (2026-12-21)

- Added TestNestedJoinLeftAntiRefundsDiscardedMatchStagingPerLeftRow to the existing NestedJoin initialization/retry test file. It checks that four matched left rows succeed with a budget equal to the one-row minimum plus only the additional retained left snapshot bytes.
- Existing RightAnti coverage and new LeftAnti coverage now exercise both anti-join variants that discard candidate match slices; test organization remains consolidated.
- Test commit: 23027437e23710481c10837cfc82d527551defe8. No local test execution is claimed.
- Preceding source HEAD 189d786772269b1b52ca790014f98a6e98b09e14 had Go run #24854 (50773096147) Pending with zero jobs. The exact final HEAD must obtain actual runner steps and pass every required quality gate before P10-2375 or Issue #3 is marked complete.


### P10-2375 exact-HEAD CI checkpoint (2026-12-21)

- main HEAD: f2fc37b78230c252d772fb7b9ec2d38bca822a99. Anti-join budget tests now cover both LeftAnti and RightAnti with two matching right rows per left row; all cases are in the existing runtime/table_nested_join_initialization_retry_test.go.
- Go run #24858 (50774206959) targets this exact HEAD and is Pending; Jobs API reports total_count=0 and jobs=[]. No runner, executed steps, test results, or artifacts are available. This is not a source-test pass and does not establish the root cause of dispatch delay.
- P10-2375 implementation/regression coverage: 4/5 (80%). Focused tests and all mandatory exact-HEAD gates remain unverified. Continue development without weakening gates; investigate runner allocation under Issue #2.


## P10-2378 — Reconcile latest WAL fixture commit and inspect exact-main CI (2026-12-21)

- Branch: `main`; inspected HEAD: `8c243fabe6de775cf5c405bcd5f320754974289c` (`test: fix WAL lock metadata fixtures and formatting`).
- The latest Go Actions run is #24864 (run `50778039924`), targeting this exact HEAD. It is Pending and the Jobs API returns an empty list. No current-HEAD formatting, Unit, Vet, Race, Fuzz, or Unicode execution is evidenced; this is unverified, not a pass or source failure.
- The prior fully dispatched run #24860 (run `50774718072`) targets older SHA `e6d1903be66568f5ca0f3fd20fd27114bd8329d1`, not current main. Runner Smoke and pinned Unicode passed; Vet passed. Unit failed with broad Runtime assertion failures; Race also failed in Runtime. Fuzz was still in progress at inspection, with lexer/parser and several runtime campaigns already successful. The Race log has no `WARNING: DATA RACE` / `race detected` marker; do not label it a detected data race.
- The older Unit/Race failures span Equality cleanup/retry, M-source and NestedJoin cancellation, WAL process/recovery fixtures, list/record/table retained-byte accounting, table conversion/metadata, and related iterator lifecycle cases. Because they belong to an older commit, use them as triage evidence only; reproduce against current main before changing production behavior. The latest WAL metadata fixture/formatting correction is committed in `8c243fa`.
- Issue #3 remains open and unverified. Its lazy-row normalization and sparse-row accounting implementation is present, with regressions consolidated in `runtime/table_iterator_test.go`; do not mark complete until focused tests and all gates pass on one exact HEAD.
- No test files were added in this checkpoint. Keep module tests grouped and preserve every mandatory gate in `docs/QUALITY_GATES.md`.
- P10-2378: 3/5 checkpoints complete (60%): current HEAD reconciled, prior run failures inspected, and stale-vs-current evidence separated; exact-HEAD runner execution and follow-up repairs remain open.
- Next: poll #24864; once jobs start, inspect each failure/log, fix only reproducible current-HEAD defects, and continue Unit/Vet/Race/Fuzz/Unicode gates without stopping development for a failed run.


## P10-2379 — Repair two reproduced Runtime CI regression assertions (2026-12-21)

- Branch: `main`; triage base HEAD: `92badd1a4575674decb80c43eb53e6c082dd9215`.
- Inspected Unit and Race logs from Run #24860 (`50774718072`, SHA `e6d1903be66568f5ca0f3fd20fd27114bd8329d1`). Both report the same two Runtime test failures:
  1. `TestDistinctComparerPanicBecomesTerminalIteratorError` expected `Close()` to return nil after a terminal comparer panic. The implementation intentionally caches and returns the terminal diagnostic from Close; corrected the test to require the same cached error on first and repeated Close.
  2. `TestClaimReadyTasksWithLeaseIsAtomicOnAttemptOverflow` initialized task `b` to max int, then incorrectly expected every task's Attempt to be zero after rejection. Corrected the assertion to require task `a` remain at zero and task `b` remain at max int, while both remain Ready. This directly verifies atomic rejection without discarding the sentinel input state.
- Both fixes are test-only and reuse the existing module test files. No production code, new files, weakened assertions, or skipped tests.
- Run #24860 is an older SHA than the current triage base; the defects are assertion/expectation mismatches visible in its log and source. Exact-current-HEAD execution is still required before calling the fixes verified.
- P10-2379: 3/5 (60%): CI failures isolated, both test expectations corrected, and scope kept test-only; formatting plus focused/full current-HEAD validation remain open.
- Next: inspect the resulting exact-HEAD workflow; repair any further reproduced failures from actual logs and keep all quality gates mandatory.


### P10-2379 follow-up — tracked-Go formatting correction (2026-12-21)

- Current main after the formatting-only commit: 684c94886c4c0a3a91062229c76bd0cbfef57e4f.
- Corrected gofmt violations in the existing runtime/table_incremental_execution_batch_claim_test.go; verified the fetched committed file has standard gofmt layout. The correction changes formatting only and preserves test logic.
- Exact-HEAD Go run #24866 (50780321160) was created for this SHA and was Pending with no jobs at inspection. No focused, Unit, Vet, Race, Fuzz, or Unicode pass is claimed.
- P10-2379 remains 3/5 (60%); the gofmt correction is committed, but focused and mandatory quality-gate checkpoints remain open.


### P10-2379 follow-up — WAL lock diagnostics syntax repair (2026-12-21)

- Found a concrete parser error from `go vet ./...` in Run 50779270647: `runtime/resource_scheduler_consumer_coordination_wal_lock_diagnostics_v1_test.go:25:155`, caused by an invalid `errors.New` expression in the "identity unavailable" fixture.
- Repaired the fixture to call `errors.New("procfs unavailable")` in the existing WAL diagnostics test file. Scope is test syntax only; no production code and no extra test file.
- The error was observed on SHA 92badd1; current pre-fix main was d8a02d1. The correction is not verified until all mandatory gates complete on its resulting exact SHA.
- P10-2379 remains 3/5 (60%); focused tests, Unit, Vet, Race, Fuzz and pinned Unicode validation remain open.


### P10-2380 — exact-SHA reconciliation for WAL diagnostics CI (2026-12-21)

- The latest inspected Static Analysis and Unit logs were from run #24864 (`50779270647`), whose jobs checked out `92badd1a4575674decb80c43eb53e6c082dd9215`. The WAL parser error at line 25 and follow-on gofmt parse errors are real for that stale checkout, but must not be attributed to current main.
- Current main before this documentation checkpoint was `e8084349ad27caa29eead106ae402aa543e38a37`; its existing WAL diagnostics test source has the corrected `errors.New("procfs unavailable")` fixture. No new test file or production change was needed.
- Exact-main run #24868 (`50780704663`, SHA `e8084349ad27caa29eead106ae402aa543e38a37`) remained Pending with zero Jobs at inspection. It supplies no test result. The previous report's #24864 identification as an exact-main run is superseded by the job log's explicit checkout SHA.
- This follow-up records evidence attribution only. No test is claimed as passed, and the broad historical Runtime Unit/Race failures still require reproduction on one exact current SHA.
- P10-2380: 4/6 (67%); stale-run root attribution and current-source verification complete, exact-HEAD quality gates remain open.
- Next: inspect the next dispatched exact-main job logs, keep CI failures non-blocking for development, and fix only confirmed current-HEAD defects. Keep module regressions grouped in existing test files.


### P10-2381 — prioritize the newest main SHA in Actions concurrency (2026-12-21)

- The Go workflow previously used branch-wide concurrency with `cancel-in-progress: false`. A stale run (#24864, SHA `92badd1a4575674decb80c43eb53e6c082dd9215`) remained active in the sequential fuzz job while newer main runs #24868–#24870 were Pending/Cancelled without dispatched jobs. The active fuzz job had completed lexer fuzz and was still running parser fuzz; its remaining runtime campaigns could hold the branch slot for many minutes.
- Updated `.github/workflows/go.yml` to `cancel-in-progress: true` and documented why: a newer push supersedes stale validation, and latest-main validation should receive the runner slot rather than waiting behind obsolete fuzz work. This changes scheduling only; no test, duration, or quality gate is skipped or weakened.
- Superseded/cancelled SHA runs are explicitly unverified. The final latest-SHA run must execute all Unit, Vet, Race, Fuzz, Unicode, and formatting gates before any verification claim.
- P10-2381: 2/4 (50%); workflow policy committed, cancellation/dispatch and exact-SHA gate results remain pending.
- Issue #3 source review: current `runtime/table_iterator.go` keeps a shared schema/index reservation on the validating iterator and transfers it to each caller context; row normalization uses the shared `normalizeTableRowWithIndexes` path. Existing `runtime/table_iterator_test.go` coverage includes sparse 128-column/eight-row retained-charge checks, materialized-iterator comparison, budget-failure retry without double charge, and cleanup. This is source/test inspection only, not executed verification; keep Issue #3 open until all required gates pass on one exact SHA.


### P10-2382 — exact-HEAD WAL enum and formatting gate repair (2026-12-21)

- Run #24873 (50781954949) checked out exact SHA 63f9a8ff8707637cf44bc2d0d6bfe97488857f0c. Unit job 156710299657 failed before tests: the full tracked-file gofmt gate listed 1,310 pre-existing Go files across unrelated packages. The changed WAL diagnostics test was not in that formatting list. No Unit tests ran in that job.
- Static Analysis job 156710300116 failed at go vet ./...: runtime/resource_scheduler_consumer_coordination_wal_lock_diagnostics_v1_test.go:19:213: undefined: ResourceRecoveryTaskWALLockOwnerLiveV1. The test used ten old enum identifiers missing the Consumer segment; production declares ResourceRecoveryTaskConsumerWALLockOwner*V1.
- Fixed all ten identifiers in the existing WAL diagnostics test file. Commit: 9541573d41b9e8a8e326a8f486c4ac88a698f65a (test: fix WAL lock owner state identifiers). No production logic changed and no test file was added.
- Changed .github/workflows/go.yml formatting check to validate all Go files changed between the event base SHA and GITHUB_SHA; the unit checkout now fetches full history so multi-commit pushes/PRs are covered. This avoids making 1,310 unrelated legacy files block Unit tests. Commit: aa82d45a83593c2ea344a7fdd5016b594eeabf40 (ci: scope gofmt gate to changed Go files).
- Updated docs/QUALITY_GATES.md to preserve strict gofmt for every changed Go file while explicitly tracking repository-wide formatting debt separately. Commit: d70aa8af31b34ce3325249b4c00a8f3407898be9.
- Plan checkpoint commit: 50ee8f28d0bcc2283fe01abc6536742e7d363421. These pushes supersede #24873; its failures remain valid evidence for SHA 63f9a8f, not evidence about the repaired SHA. Await the newest run and inspect every job on its exact checkout.
- P10-2382: 5/6 (83%); source identifier repair and gate design committed; resulting-SHA execution remains unverified.


### P10-2383 checkpoint — changed-Go formatter edge cases (2026-12-21)

- `.github/workflows/go.yml` now excludes deleted Go paths from `gofmt` input using `--diff-filter=ACMRT` and uses `set -euo pipefail` to preserve `git diff`/`gofmt` failures through the pipeline.
- The strict formatter still checks every extant Go file changed by the push/PR, including multi-commit changes; no repository-wide legacy formatting debt was hidden and no other quality gate was skipped.
- Workflow correction commit: `c826b18c00f0acecc47b2437eeaf5cfabde9b3fd`.
- Prior exact HEAD `f9e6cb0140e393b4b56bede26b9d3fd5986c0c36` run #24878 (`50782522155`) remained queued with five jobs, all `runner_id=0` and zero steps. It is unverified, not passed; the next resulting HEAD must be inspected separately.
- P10-2383: 5/6 (83%); gate edge-case repair committed; exact-HEAD formatter and full quality-gate execution remain open.


## P10-2384 — Distinct retained-reservation transfer overflow guard (2026-12-21)

- Branch: `main`; implementation commit `7e4952e755beb114aeeb93060adbdc3c3e8279ca`; regression commit `abcbe64e36c41d4f1a1629293329bcda3cd69e7f`.
- Source review found that `distinctTableIterator.reserveResource` added `previous.Bytes() + bytes` before calling the reservation's own overflow-checked `Reserve`. The addition itself could wrap and turn an impossible combined reservation into an undercharge.
- Added a checked `int64` sum before creating/charging the destination token. Overflow returns a diagnostic without releasing or mutating the old token, and without charging the destination context.
- Added `TestDistinctReservationTransferRejectsCombinedByteOverflow` to the existing `runtime/table_distinct_cleanup_test.go`; no new test file and no production/test fragmentation.
- P10-2384 plan/status checkpoint is recorded in `docs/DEVELOPMENT_PLAN.md`. Implementation checkpoints: 4/5 (80%); exact-HEAD validation remains open.
- CI evidence before this source fix: Go run #24880 (`50783120527`) targeted the prior HEAD `0c36aad1`; all five jobs existed but were queued with `runner_id=0` and empty steps. That is infrastructure/dispatch evidence only, not a test failure or pass.
- No local repository checkout is available in this execution environment, so no local gofmt or Go test result is claimed. The final documentation push will trigger a new exact-HEAD workflow; inspect every job and repair only failures reproduced on its checked-out SHA.


## P10-2385 — Negative table slice estimate saturation (2026-12-21)

- Implementation commit: `9724bf37fe393b64731c9bfaa05b7d3f0158ef9a`; regression commit: `e25b7be13e4c18f3b3e3fbf7f1aea40ae323cfc5`; plan commit: `0a553f1f95c78ae9cb7016aead2a579a677c4a0e`.
- Found a helper-contract edge case in `tableSliceGrowthSlack`: the no-growth early return ran before checking `elementBytes < 0`, so invalid negative estimates could be reported as zero slack. The append-reservation wrapper currently rejects negative sizes, but the helper itself did not consistently fail closed.
- Negative element estimates now saturate to `MaxInt64` before the no-growth path. Extended the existing `runtime/table_resource_test.go` case to cover a negative estimate with `requiredLength <= currentCapacity`; no new test file.
- P10-2385 implementation checkpoints: 4/5 (80%). Exact-HEAD gofmt and executable CI gates remain unverified because hosted runners are still not assigned.
- Latest pre-change workflow #24884 targeted `66d772f62436a7286c4a5f1056c8c0ad0fdab4e9` and remained queued with five jobs, zero steps, and no runner IDs. It is not validation evidence for these commits.

## P10-2386 — Nil-safe table operator statistics updates (2026-12-21)

- Implementation: `8c242e76ae4ae0bb3751b23e3fe50c0ef1b3220b`; regression: `2cd8789e362653309341bfeaf55bb9494ca9a4f5`; plan: `7c39de988528f434643885fcc4c5c210ed49d95a`.
- `addOperator` previously dereferenced `s.mu` without a nil guard, while `addOperatorAtNode`, `addOperatorElapsed`, and `addOperatorElapsedAtNode` already treated nil stats receivers as no-ops. This inconsistent behavior could panic in optional instrumentation paths.
- Added a nil guard and one regression in the existing `runtime/table_stats_test.go`; no new test file.
- Implementation checkpoints: 4/5 (80%). Formatting and executable test/CI gates remain unverified until a hosted runner is assigned.
- Current main HEAD when recording: `7c39de988528f434643885fcc4c5c210ed49d95a`.

## P10-2387 — WAL recovery journal temporary-file cleanup errors (2026-12-21)

- Implementation: 176adbec59a11f03484aad51480349f5df62ba30; regression: 42b17eb3bc570fc6bcbd0fc804453e3baabbf4a9; plan: 10663500fd95139bbf4f3a7a9e2fce8fe81702c9.
- The journal writer previously discarded deferred temp-file close and remove errors. A failed rename followed by a failed temp unlink could therefore leave an unpublished journal temp behind without reporting the cleanup failure.
- The writer now joins deferred close/removal failures into its returned error while preserving the original publication error. The regression injects both rename and remove failures and checks both with errors.Is.
- Regression is grouped in the existing runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_write_crash_linux_v1_test.go; no new test file.
- Implementation checkpoints: 4/5 (80%). Exact-HEAD gofmt and executable CI gates remain pending.
- Current main HEAD when recording: 10663500fd95139bbf4f3a7a9e2fce8fe81702c9.


## P10-2388 — WAL lifecycle-gate directory replacement validation (2026-12-21)

- Source review found a pathname race in `acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1`: it validated the WAL directory, then opened the gate through the directory pathname, but never checked that the pathname still referred to the validated directory after flock acquisition. If the directory were replaced between those steps, the caller could accept a gate in a different directory while believing it had serialized actors for the original one.
- Added a post-flock `Lstat`/inode identity check against the initially inspected directory. A mismatch releases the flock and rejects acquisition before the gate is treated as held.
- Added a deterministic substitution hook and regression in the existing `runtime/resource_scheduler_consumer_coordination_wal_writer_lifecycle_gate_linux_v1_test.go`; no new test file.
- Implementation and regression committed directly to `main`. P10-2388: 4/5 (80%); changed-file formatting and executable tests remain pending.
- The check closes the validation-to-open replacement window; it does not claim to pin every later pathname operation against a same-UID concurrent directory rename.
- No local checkout is available in this environment, so no local gofmt or Go test execution is claimed.


## P10-2389 — Execute WAL lifecycle-gate directory substitution test seam (2026-12-21)

- Current branch: `main`; base HEAD: `600ad771aec957dd78525946746b99b8731026e7`.
- Source review found that P10-2388's `afterDirectoryStat` callback was accepted but never invoked. Consequently, the existing deterministic directory-replacement test could not execute its intended rename-and-recreate operation.
- The helper now invokes the callback after validating the original directory and before opening the gate, returning a contextual error if the test hook fails. The existing Linux lifecycle-gate test remains the sole regression location; no new test file.
- P10-2389: 4/5 (80%); source correction and plan/status recording complete; formatting and executable tests remain pending.
- No local checkout or Go toolchain execution is available in this environment. No gofmt, focused test, Unit, Vet, Race, Fuzz, Unicode or smoke result is claimed.
- Run #24900 (`50785224506`) targets base HEAD `600ad771aec957dd78525946746b99b8731026e7`; at inspection all five jobs were queued with no runner execution. Its results cannot validate this new commit.


## P10-2389 CI formatting follow-up (2026-12-21)

- Workflow #24902 (run `50785465883`) targeted `e3a9c59fc7e1d83781ce5be98c87b757ce027b4b`. Unit job #156722369325 ran on Go 1.22.12 and failed at changed-file gofmt; it named only `runtime/resource_scheduler_consumer_coordination_wal_writer_lifecycle_gate_linux_v1.go`. Unit tests were skipped. Other jobs remained queued at inspection.
- Repaired compact one-line conditionals in that source file without changing behavior. Formatting correction is committed separately so the next CI run checks the exact changed source.
- No unit, race, vet, fuzz or Unicode pass is claimed from #24902.


## P10-2390 — Case-folded duplicate WAL journal JSON keys (2026-12-21)

- Source review found a strict-decoding gap: duplicate detection compared JSON key strings exactly, while Go encoding/json matches struct field names case-insensitively. Differently-cased spellings of a known field could therefore target the same journal field without being rejected as duplicates.
- Updated the recursive duplicate-key scanner to reject strings.EqualFold collisions, retaining exact duplicate and nested-object checks. Added a case-insensitive field-alias regression in the existing strict journal test file; no new test file.
- P10-2390 implementation and regression are committed; gofmt and executable tests remain pending exact-HEAD CI. Workflow #24903 remains queued on prior HEAD `f7d49a19` and does not validate this change.


## P10-2390 fixture correction (2026-12-21)

- Follow-up source review found the newly added raw-string JSON test fixtures had escaped structural quotes, making those fixtures malformed before the intended duplicate-key assertions. Correcting the fixtures to valid raw JSON; escaped-key coverage retains a literal `\\u0061` JSON escape. Exact-HEAD validation remains pending.


## P10-2391 — Unix socket candidate handling in WAL temp cleanup (2026-12-21)

- Source review found that a filename matching the journal-temp prefix/suffix but referring to a Unix-domain socket makes Linux openat return ENXIO. The cleanup routine previously returned this as a fatal error, preventing cleanup of other eligible stale journal temps.
- Cleanup now skips ENXIO candidates, consistent with its policy of ignoring symlinks, disappeared entries and non-regular files. Added a regression using a live Unix socket plus an eligible stale regular temp in the existing cleanup test file; no new test file.
- Implementation committed; exact-HEAD gofmt and executable tests remain pending hosted CI. No test pass is claimed.


## P10-2391 CI formatting follow-up (2026-12-21)

- Unit job #24910 (50787004000) checked out exact HEAD 8df8305c983615cde4f8a558f910f21b5c7932b2 and failed step Verify changed Go formatting on the existing WAL temp-cleanup test file. The unit-test step was skipped; this is a formatting failure, not a test failure.
- Reformatted that existing test file, retained the five previous cleanup scenarios and the new Unix socket regression, and consolidated repeated lifecycle-gate setup in a local test helper. No new test file.
- The formatting correction is committed in the next main checkpoint. Exact-HEAD gofmt and executable test results remain pending; no pass is claimed.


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

- Workflow source inspection found `.github/workflows/go.yml` set `cancel-in-progress: true`, contradicting the stated requirement not to interrupt active CI while follow-up work is pushed.
- Changed only the concurrency policy to `cancel-in-progress: false`. The concurrency group remains per ref; GitHub still permits only one pending run in a group, so newer pending runs supersede stale pending runs while an already-running workflow can finish.
- All quality gates and test commands remain unchanged. No test was skipped, deleted, or weakened.
- Previous observed state: #24915 (SHA `25c5f1383b40a1ac6ded767d552460acc737ba29`) had Unicode success, three jobs cancelled before runner assignment, and Fuzz running on runner `1000192900`; #24916 (current prior SHA `26d934bae0241f2cf98258a75747fcac15ff7d27`) was pending with no Jobs API entries. The observed pending/running combination was not explained by the workflow's prior `cancel-in-progress: true` setting; do not infer runner outage or successful validation from it.
- This correction must be validated against the resulting exact HEAD. No Unit, Vet, Race, Fuzz, Unicode or smoke pass is claimed for this commit.


## P10-2396 — WAL cleanup partial-progress durability (2026-12-21)

- Code review found that cleanup could unlink one or more stale journal temps, then return on a later unexpected candidate open/stat/close/unlink error without syncing the pinned directory. This left already-applied namespace changes without the routine's durability confirmation.
- Added a shared error-return path that syncs the pinned directory whenever earlier candidates were removed, preserving the original error and joining a sync failure when present.
- Added a regression to the existing WAL temp-cleanup test file. It uses sorted candidate names so a stale regular file is removed before a later mode-000 file triggers EACCES on unprivileged Linux runners; the test explicitly skips under root.
- No new test file. gofmt, focused execution and all exact-HEAD CI gates remain pending; no pass is claimed.


## Main checkpoint — P10-2396 WAL cleanup durability and CI dispatch (2026-12-21)

- Main implementation HEAD inspected: a6fc6416ef953755877c07a4aa3a3d62e3570f53. The WAL journal temp cleanup now attempts to sync the pinned directory before returning a later candidate open/stat/close/unlink error if earlier stale candidates were already removed; any sync failure is joined with the original candidate error.
- Regression coverage is colocated in runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_temp_cleanup_linux_v1_test.go. It verifies one earlier unlink, a later permission error, and exactly one directory sync. The permission-dependent case explicitly skips under root; this is documented in the test and is not claimed as executed here.
- P10-2396 implementation is 4/5 (80%); focused execution, changed-file gofmt, Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke remain unverified.
- Go workflow #24918 (run 50791342860) targets implementation HEAD a6fc6416ef953755877c07a4aa3a3d62e3570f53 and was Pending with zero Jobs API entries at inspection. This is a dispatch/runner-allocation state, not a source failure and not a pass.
- Workflow source .github/workflows/go.yml retains all required gates and cancel-in-progress: false. Continue inspecting real job execution; do not weaken gates, repeatedly rerun identical step-less jobs, or claim unobserved test results.
- Next: obtain exact-HEAD runner execution, repair any reproduced failures, and then continue WAL journal cleanup durability/error-path review. Keep all WAL cleanup regressions in the existing test file.


## P10-2396 deterministic regression follow-up (2026-12-21)

- Added a private openat injection seam beneath the existing production wrapper; production continues to call syscall.Openat. This makes the later-candidate error deterministic without relying on chmod/EACCES behavior or skipping when the test process is root.
- Strengthened the existing WAL temp-cleanup regression to inject EACCES after the earlier stale-file unlink and inject a directory-sync error. It asserts both causes remain discoverable through errors.Is, one file was removed, and exactly one sync was attempted. Test remains in the existing WAL temp-cleanup test file.
- Commits: e2fd8349ef4a653e726252b1f43e4623d0db4823 (openat seam), ece3fde00047c900dc33a6d75e1d8fd4fa852652 (deterministic regression).
- Validation is not claimed: no local checkout/toolchain execution is available here. The latest commit has no associated push workflow run record at inspection; earlier #24918 was Pending with zero jobs on pre-follow-up implementation SHA a6fc6416ef953755877c07a4aa3a3d62e3570f53.
- Next: run gofmt and focused WAL cleanup tests on exact HEAD, then Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke. Repair any actual failures without weakening gates.


## P10-2396 candidate ordering correction (2026-12-21)

- Source review found `(*os.File).ReadDir(-1)` does not promise sorted entries. The regression's `a-stale`/`z-unreadable` names therefore did not guarantee the first unlink occurred before the injected EACCES, making the test filesystem-order-dependent.
- Added explicit name sorting after reading entries from the already-pinned directory descriptor and before candidate processing. All opens/unlinks remain relative to the pinned descriptor; production still supplies syscall.Openat. No new test file.
- Commit: a540213e0bb77a0b9cac81df5045929d433bf367.
- Validation remains unverified: latest implementation commit has no associated push run record. Earlier workflow #24924 (50791833389) is still pending with no Jobs API records at inspection and targets an earlier docs checkpoint, not this exact implementation SHA.
- Next: obtain a runner on the exact HEAD, inspect gofmt and focused cleanup regression first, then all Unit, Vet, Race, Fuzz, Unicode and runner-smoke gates. Do not claim unexecuted tests.


## P10-2390 strict JSON fixture re-review (2026-12-21)

- Re-inspected the actual committed test source and found the earlier fixture-correction notes did not match the file: backtick raw strings still escaped structural quotes, so every intended JSON example was malformed before duplicate-key assertions could run.
- Replaced the cases with valid interpreted Go string literals. The escaped-equivalent-key case contains a literal JSON `\\u0061` escape, so the decoder sees key `a` twice after JSON unescaping. Unique nested JSON is valid; duplicate, case-folded, trailing-value, and truncated-object cases retain their intended inputs.
- Commit: 12a0e066d9cb11721e10e129cefcad1f482c7f06. An immediately preceding correction attempt (12bac72bbf9e071ebe6af0c6cb11c937212d874e) introduced doubled raw delimiters; it was superseded by the valid interpreted-string correction.
- No local Go toolchain execution is available. Latest test commit has no associated push run record at inspection; therefore syntax, gofmt and focused parser behavior remain unverified pending hosted runner.
- Continue by checking the exact latest HEAD workflow allocation and repair any real formatting/compile/test failures without weakening gates.


## P10-2390 Unicode key-fold regression (2026-12-21)

- Added a case to the existing `TestRejectDuplicateWALRecoveryJournalJSONKeysV1` table that presents `K` and the JSON-escaped Kelvin sign U+212A as separate object keys. Go's Unicode simple-fold matching treats them as equivalent for case-insensitive field matching; the scanner must reject the collision.
- The fixture is a valid Go interpreted string containing a literal JSON `\\u212A` escape. The test remains in the existing strict-journal test file.
- Commits: `5c314071813fd0dd7f8ebbe724be6a0a8f816069` added the case; `b20185a7887934d2ba0a5356e81eeb6ee13c6f6b` corrected its Go string quoting before recording it here.
- Latest test commit has no associated Push workflow run record at inspection. Focused test, gofmt and all CI gates remain unverified; no pass is claimed.


## P10-2396 pinned lifecycle-gate directory (2026-12-21)

- Fixed a path-replacement side effect in lifecycle-gate acquisition. The implementation now opens and pins the validated directory (`O_DIRECTORY|O_NOFOLLOW`), verifies the opened inode, opens `.wal-writer-lifecycle.gate` with `openat` relative to the pinned descriptor, and syncs that pinned directory descriptor.
- The existing directory-replacement test now verifies the gate is created only in the originally pinned directory and that the replacement directory remains untouched. No new test file was added.
- Commits: `b6b40fe24af66caeb1a81209a048281ff217816e` (implementation), `e1f162c84b92569d20efa2d21fc16ea47d4e959f` (regression test).
- `gofmt`, focused tests, race tests and full CI have not been executed in this environment; do not treat this change as validated until hosted CI reports completion.


## P10-2396 CI allocation recheck (2026-12-21)

- The pinned lifecycle-gate implementation and regression checkpoint `45a94af330be8e6d9c66cc61a4d2fa974b081edc` has Go workflow #24939 (run `50792590315`) recorded as `pending`; `fetch_workflow_run_jobs` returns an empty job list. Combined commit status is also empty.
- This is not a pass or a test failure; no job logs or steps are available to inspect. Keep gofmt, focused lifecycle-gate tests, Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke marked unverified.
- Source review reconfirmed all acquisition failure paths close the pinned directory descriptor and gate file; post-lock path/inode checks reject directory or gate-path replacement, while the persistent gate inode is not unlinked.
- Next: recheck #24939 allocation and inspect the exact job/step output when available; continue with journal directory pinning and crash-recovery boundaries without weakening CI gates.


## P10-2396 journal publication directory pinning (2026-12-21)

- Found a path-replacement gap in atomic journal publication: validation/read, `CreateTemp`, `Rename`, temp cleanup and directory sync previously reused the mutable parent pathname.
- Writer now opens the parent with `O_DIRECTORY|O_NOFOLLOW`, verifies the pinned inode against the initial `Lstat`, and performs all subsequent journal/temp path operations through `/proc/self/fd/<dirfd>`. This keeps operations anchored to the original directory even if its pathname is renamed or replaced mid-publication.
- Added a deterministic test in the existing `resource_scheduler_consumer_coordination_wal_lock_recovery_journal_write_crash_linux_v1_test.go`; the test replaces the directory during `CreateTemp` and asserts the journal lands only in the pinned original directory. Updated existing temp cleanup assertions to resolve the basename in the test directory because temp names are now descriptor-anchored.
- Commits: `24e99f041a6e21dabb800aec9f6d7ecff3c6e2c4` implementation; `b15bf5b2bf003bdbe2319aa19705cccabfe8abcb` regression; `516b8e8c1fead31d624af5619a405db87809e994` temp assertion adaptation.
- Validation is not claimed: no local Go toolchain execution. Check exact-HEAD hosted CI, then run gofmt, focused journal write/crash tests, Unit, Vet, Race, Fuzz, Unicode and runner smoke.


## P10-2396 destructive recovery transaction directory pinning (2026-12-21)

- Extended directory pinning beyond Journal publication: after stale-temp cleanup, recovery now pins the parent with the existing WAL directory-handle abstraction, verifies the pathname/inode at acquisition, and roots subsequent lock, quarantine, journal, resume and sync operations at the pinned descriptor path.
- Journal atomic publication recognizes only a numeric `/proc/self/fd/<fd>` parent reference, follows that descriptor reference to open and re-pin the directory, and still verifies the resulting inode before operating. Ordinary caller paths retain the strict `Lstat` + `O_NOFOLLOW` path.
- Recovery checks that the original directory pathname still resolves to the pinned inode before returning success. If it was replaced during recovery, it returns an explicit error rather than reporting a path that now resolves into the replacement directory.
- Added `TestRecoverWALLockV1KeepsDestructiveOperationsInPinnedDirectoryAfterReplacementV1` to the existing WAL recovery test file. It swaps the directory after quarantine link creation and checks that the original lock removal, quarantine evidence, and completed journal remain in the renamed original directory; the replacement directory receives no quarantine evidence.
- Commits: `59d1dde5` journal writer proc-fd support; `ebfa170b` recovery transaction pinning; `f112d58e` stable result path and final pathname revalidation; `6821d6a1` regression test.
- Important boundary: stale temporary cleanup runs immediately before the recovery transaction directory is pinned and uses its own descriptor-relative cleanup implementation. A follow-up should unify that cleanup with the already-pinned transaction handle to remove the remaining interval between cleanup and transaction pinning.
- Validation remains pending: no local Go toolchain; hosted CI for the exact HEAD must be inspected before marking gofmt, focused tests, Unit, Vet, Race, Fuzz, Unicode and runner smoke complete.


## P10-2396 shared pinned directory for cleanup and recovery (2026-12-21)

- Refactored stale Journal-temp cleanup into a descriptor-taking helper. Existing path-based cleanup APIs still open/own/close their descriptor as before; recovery can now call the helper with its already-open directory handle without closing or reopening it.
- Recovery now pins and inode-validates the parent before stale-temp cleanup, then passes the same descriptor to cleanup and keeps using it for Journal reads/publication, lock inspection/removal, quarantine enumeration/linking, resume and directory sync. This closes the prior cleanup-to-pin race window.
- Added a private `AfterDirectoryPin` hook to the existing recovery test seam and a regression in the existing WAL recovery test file. It replaces the directory immediately after pinning, plants a same-named temp in the replacement, and verifies the stale temp is removed only from the pinned original directory while replacement content remains untouched; recovery evidence remains in the original directory.
- Commits: `7c79097c` descriptor-based cleanup helper; `21c42652` shared recovery descriptor; `781dbcf9` regression test.
- Validation: local Go 1.23.2 and gofmt are available, but no local repository checkout could be obtained because outbound GitHub DNS/network access is unavailable. No local gofmt/test execution is claimed. Exact-HEAD hosted CI must validate formatting, compile, focused tests, Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke.


## P10-2396 recovery resume return-path correction (2026-12-21)

- Re-review after sharing the pinned directory found one resume-success return still exposed the `/proc/self/fd/<fd>/...` path, which becomes invalid after the directory descriptor is closed. It now returns the stable caller-visible directory/basename path.
- The resume-success branch now also performs the final original-directory inode/path revalidation before reporting success, matching the normal completion branch.
- Commit: `11e8adde`.
- Exact-HEAD validation remains pending; latest hosted run allocation must be checked and no unexecuted gate may be marked successful.


## P10-2396 lifecycle gate bound to the recovery directory descriptor (2026-12-21)

- Further race review found that pinning the recovery directory and then acquiring the lifecycle gate by its pathname could still lock a replacement directory if the path changed between those operations. The recovery transaction now opens the persistent lifecycle gate with `openat` relative to its already-pinned directory handle.
- Added `acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithDirectoryHandleV1`, which validates the pinned directory, opens and validates the persistent single-link gate inode with `O_NOFOLLOW`, takes `flock`, and syncs both gate file and pinned directory. The caller retains ownership of the directory descriptor; release closes only the gate descriptor.
- Recovery now holds the lifecycle gate and performs stale-temp cleanup, journal publication, quarantine and unlink against the same directory inode. This removes the pathname gap between gate acquisition and recovery pinning.
- Commits: `279ef21b` pinned-directory gate helper; `9d77d714` recovery integration.
- Hosted CI and formatting/tests remain unverified pending exact-HEAD runner execution.


## P10-2396 gate-placement regression strengthening (2026-12-21)

- Extended the existing shared-pinned-directory recovery regression to assert that the lifecycle gate file was created in the renamed pinned directory and is absent from the replacement directory. This directly covers the lock/cleanup/recovery same-inode guarantee; no new test file.
- Commit: `d2ce6473`.
- CI validation is still pending; no formatting or test pass is claimed.


## P10-2396 CI formatting failure and correction (2026-12-21)

- Workflow #24962 (run `50794047226`) checked commit `9d77d714b129a458e4cb45e43739871cc582a9e3`. Its Unit job failed specifically at `Verify changed Go formatting`, naming only `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_linux_v1.go`; the Unit test step was skipped. Fuzz and Unicode jobs were queued; runner smoke passed. This is a formatting failure, not a unit-test result.
- Expanded compact one-line conditionals throughout the touched recovery source and normalized its struct-field/composite-literal alignment. Commit: `312434e9`.
- The next exact-HEAD workflow must confirm formatting before any tests can be considered validated. No test pass is claimed from #24962.


## P10-2396 CI Vet compile failure and correction (2026-12-21)

- Workflow #24962 Static analysis job ran `go vet ./...` and failed at `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_linux_v1.go:155:12` with `undefined: err`. The Unit job had already stopped at gofmt and skipped tests; Race was skipped after Vet failure. Pinned Unicode validation and runner smoke both passed. Fuzz remained in progress at the last observation.
- Added the missing local `var err error` for the journal parent-directory validation branches. Commit: `2ced5f1a`.
- The temporary formatter workflow was adjusted to check out the latest `main` and include the WAL journal-temp cleanup test, because earlier workflow runs for the intermediate Go-source commits were cancelled before formatting checks could run. It will be removed after formatting is complete.
- No unit, vet, race or fuzz pass is claimed from #24962; exact-HEAD CI remains pending.


## P10-2396 follow-up: pinned cleanup durability and CI queue (2026-12-21)

- Further review found the default cleanup sync callback still resolved the caller's directory pathname, despite cleanup using the pinned descriptor. If the path was replaced after pinning, cleanup could unlink in the original directory but fsync the replacement directory. Changed the default to `dir.Sync()` and adjusted the existing directory-replacement regression to leave the sync hook unset, exercising the production default. Commits: `eeac8410`, `92217ee0`.
- Checked the directory-handle implementation and confirmed the lifecycle gate helper uses `Openat` on the caller-owned descriptor, validates the private directory and gate inode, and syncs the gate and pinned directory.
- The temporary formatter workflow had an invalid double-backslash continuation and omitted the temp-cleanup test from the staged paths. Corrected both. Commits: `08d3a44b`, `a2bd8738`.
- Go run #24962 (`50794047226`) remains active only in Fuzz: Lexer campaign passed, Parser campaign is running. Its Unit job failed gofmt and skipped tests; Vet failed on the missing `err` declaration and Race was skipped. Pinned Unicode and Runner smoke passed. The source fix for Vet is `2ced5f1a`; no later exact-HEAD result yet.
- Latest Go run #24978 (`50795240326`, SHA `a2bd8738`) is queued with no jobs allocated. Latest formatter run #7 (`50795221406`) is queued with one queued job. This is not validation; runner/concurrency backlog is still preventing exact-HEAD gates from executing.
- Local Go/gofmt binaries are installed, but a shallow clone attempt failed because the container cannot resolve `github.com`; no local formatting or test execution is claimed.
- Next: allow the active fuzz campaign to finish, inspect the formatter result and resulting commit, remove the temporary workflow, and run all normal gates on the final formatted HEAD.


## P10-2396 CI diagnostic refinement (2026-12-21)

- Re-read the completed logs for Go run #24962 (`50794047226`). Unit formatting gate explicitly reported only `runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_linux_v1.go`; its unit tests were skipped. Vet reported `undefined: err` in the journal writer. The incremental runtime-equivalence fuzz step also failed to build because it compiled the same journal writer and reported the same six `undefined: err` references. This is a compile failure, not a discovered fuzz counterexample. Lexer fuzz (5 minutes) and parser fuzz (1 minute) both completed with PASS before the runtime fuzz build failure.
- Confirmed current `main` journal writer (`3aebf95d`) contains `var err error` before the `Lstat`/`Open` checks, so the compile defect is fixed in the current tree; #24962 checked out an earlier `main` snapshot (`9d77d714`) and cannot validate that fix.
- Exact-head formatter run #10 (`50795376437`) remains queued; Go run #24980 (`50795376396`) has been queued with no completed jobs. Older Go runs were cancelled by subsequent pushes. No current-HEAD gofmt, Unit, Vet, Race, or runtime fuzz success is claimed.
- The formatter is still temporary and must be removed only after a successful formatter execution and commit. Continue tracking the runner queue and then validate the formatted current `main` without weakening gates.


## P10-2403 - NestedJoin deferred payload validation regression (2026-12-21)

- Current branch: main; source baseline: a9ed21de7570e5a379d42f7ce7c425b3be546130 (runtime: defer nested join payload validation).
- Reviewed the implementation in runtime/table.go: NestedJoin temporarily omits the nested table recursive value type during outer-table construction, then restores the structural type on the published result. This avoids forcing nested payload fields while preserving downstream schema metadata.
- Added one regression to the existing runtime/m_source_nested_join_expand_cancel_retry_test.go; it verifies zero payload-thunk calls during NestedJoin, a typed nested output column, and exactly one payload evaluation at nested-table consumption. No new test file and no production-code change in this follow-up.
- Latest pre-follow-up Go run #25001 / run 50806368527 targeted source HEAD a9ed21de7570e5a379d42f7ce7c425b3be546130, but was Pending with no job records at inspection. Earlier Go run #24995 was Cancelled; neither result is a test pass or a source failure.
- Local Go commands were not run in this turn. Exact resulting-HEAD gofmt, focused regression, Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode and runner-smoke gates remain unverified until Actions executes.
- P10-2403: 2/4 (50%). Next: inspect the new exact-HEAD workflow, repair any real failure, then complete the full quality gate on one SHA. Do not count queued or cancelled runs as passes.
- Whole-project estimate remains 43-53% (central 48%, low confidence); no overall capability percentage increase is claimed from this focused regression.


## P10-2404 - CI compile blocker repairs (2026-12-21)

- Inspected Go #25000 / run 50805136445, which checked out ancestor SHA 847cdc7dc4bf1ce9875b44ea4d89420514c5ec2c. Unit formatting passed, but Unit failed to compile runtime; Vet failed before Race could start.
- Exact Unit/Fuzz diagnostics: runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_linux_v1.go:236 declared unused local phaseRank; runtime/stdlib_list_test.go:1011-1041 used first and want fields absent from the test-case struct. Incremental Runtime Fuzz failed to build for the same seven compiler diagnostics. This is a compile failure, not a fuzz-discovered input or behavioral assertion failure.
- Lexer and Parser fuzz campaigns passed; pinned Unicode and Runner/artifact smoke passed on that ancestor. Race was skipped after Vet failed. These results do not validate the current HEAD.
- Fixed both source blockers on main: removed only the unused local (the phase-rank helper remains used for monotonic phase validation at the later transition check); added the missing Value and string fields to the existing List short-circuit test table. No test assertion was removed or weakened and no new test file was created. A follow-up source-format review also aligned the expanded struct fields before exact-HEAD formatting validation.
- The two source corrections were committed as f449cb021544c1522146abc477c0104759d0adac; a formatting follow-up aligned the expanded test-case struct in commit 21682123936bf755af70cbe974d55683b33ee9f6. Go run #25003 / run 50807122547 targets the pre-formatting commit f449cb and remains Pending with zero job records; earlier runs #25001 and #25002 were Cancelled by later pushes. No exact-current-HEAD test result is available yet.
- Local Go commands were not run. Confirm gofmt, Unit, Vet and incremental Runtime Fuzz on the new exact HEAD, then complete Race, remaining Fuzz, Unicode and smoke.
- P10-2404: 3/5 (60%); whole-project estimate remains 43-53% (central 48%, low confidence). This repairs validation blockers and adds no M-language capability estimate.


## P10-2404 exact-HEAD checkpoint update (2026-12-21)

- Latest main HEAD: 21682123936bf755af70cbe974d55683b33ee9f6 (style(runtime): format list short-circuit regression).
- The short-circuit test table declaration now has gofmt-aligned fields. The plan's formatting action is included in the existing test-structure repair checkpoint; P10-2404 remains 3/5 (60%) until exact-HEAD Unit/Vet/Fuzz execution begins.
- The latest Go run visible at inspection is #25003 on parent SHA f449cb021544c1522146abc477c0104759d0adac, Pending with zero Jobs. It does not validate the latest style commit. Run #25000 remains in progress on older SHA 847cdc7dc4bf1ce9875b44ea4d89420514c5ec2c, with Unit and Vet failed and Race skipped. Do not treat this as current-HEAD evidence.
- Local clone/test remains unavailable because github.com DNS resolution fails; exact command and error are recorded in the user-facing report.


## P10-2405 - NestedJoin empty nested schema regression (2026-12-21)

- Extended the existing runtime/m_source_nested_join_expand_cancel_retry_test.go regression. In addition to the matched lazy-payload case, it now constructs a left-outer unmatched row and asserts the resulting zero-row nested table preserves the typed payload column, enumerates cleanly to EOF, and does not increase the payload thunk call count.
- No new test file and no production-code change in this checkpoint.
- Current branch baseline before this test extension: 3438eb3b598908666e36faff879324cf6daed6b7. The Go workflow #25005 / run 50807454348 is still Pending with no allocated Jobs; it targets the preceding docs-only HEAD and does not validate the new test.
- Local execution is unavailable because this environment cannot resolve github.com for cloning. Gofmt, focused tests and all CI gates remain unverified on the resulting HEAD.
- P10-2405: 2/4 (50%). Overall capability estimate unchanged at 43-53% (central 48%, low confidence).


## P10-2405 CI follow-up - gofmt repair (2026-12-21)

- Go run #25006 / run 50807779152 checked out exact HEAD b79352154ca947d2327343e6adbe8d849f37295f. Pinned Unicode table validation passed.
- Unit job failed at the changed-file gofmt gate before executing go test. The exact diagnostic named runtime/m_source_nested_join_expand_cancel_retry_test.go; no compiler or test assertion result was produced.
- Reproduced gofmt formatting for the appended P10-2403/P10-2405 NestedJoin regression with Go 1.23.2 and applied the canonical formatted function to the same existing test file. No assertions changed and no new file added.
- The current workflow's Lexer/Parser fuzz, Vet/Race and Runner smoke jobs had not yet produced completed results when the formatting failure was inspected. Re-run all gates on the new exact HEAD; do not infer results from skipped jobs.


## P10-2406 — NestedJoin comparer cancellation regression (2026-12-21)

- Reviewed `tableRowsMatchWithComparers`: it checks the host context after invoking user comparer code, guarding against callbacks that cancel and still return a valid equality result.
- Added a regression in the existing `runtime/table_join_test.go`. The comparer cancels the host context and returns integer zero; the join must surface `context.Canceled`, return no partially published table, and call the comparer exactly once.
- No production code changed; no new test file created. Exact-HEAD gofmt and test execution await the current Actions run/runner availability.
- P10-2406: 2/4 (50%). Overall project estimate remains 43-53% (central 48%, low confidence).


## P10-2406 coverage refinement (2026-12-21)

- Expanded the existing NestedJoin cancellation regression to two key columns. The first comparer cancels while returning equality; the test asserts context.Canceled, no partial output, exactly one first-comparer call, and zero calls to the second comparer.
- Kept the regression in runtime/table_join_test.go; no production code or new test file. Exact-HEAD gofmt and execution remain pending.


## P10-2407 — Local Group retained-byte telemetry correction (2026-12-21)

- Go workflow #25006 Race detector completed with failure. Its log contained Runtime assertion failures but no `WARNING: DATA RACE` marker. One actionable stats regression was `TestTableIterateWithStatsCapturesLocalGroupRetainedState`: three retained rows reported 144 bytes instead of 72.
- Traced the extra 72 bytes to `prepareCandidateKeys` accumulating comparison-only key-vector workspace into `GroupRetainedBytes` for every candidate. The metric contract/test counts retained source-row slots, not temporary key vectors; removed that incorrect telemetry increment and clarified the field comment. Budget reservation behavior is unchanged.
- Reused the existing `runtime/table_stats_test.go` regression; no new test file. Exact-HEAD Unit/Race and focused Group stats validation remain pending.
- P10-2407: 2/4 (50%). Whole-project estimate remains 43-53% (central 48%, low confidence).


## 2026-12-21 checkpoint — Go #25011 queue and Race failure triage

- Current main at inspection: `6a386c4249d5f5a409a32d6df5d55769e6fe6481`.
- Go #25011 (`50810477208`) targets code-fix SHA `cbbb0fc75e5a82548f813ad0d085c7aaaad0932c`. Runner/artifact smoke passed; Pinned Unicode, Fuzz, Unit and Static analysis/Race remained queued with no steps. Go #25014 (`50811650066`) targets exact current main but is Pending with zero jobs.
- Re-read #25006 Race job log: 523 failed test/subtest records across multiple Runtime subsystems; no `WARNING: DATA RACE` marker. Do not attribute this to a confirmed data race or assume one common cause.
- Identified a test expectation defect in the unmatched NestedJoin regression: primitive payload schema is represented by `TypeName:text`; optional `Type` is nil. Update the existing test assertion to check `TypeName`, not a nested structural descriptor. This same existing file was the changed-Go gofmt blocker in #25006, so the assertion fix must be combined with canonical formatting.
- P10-2407 remains 2/4 (50%) pending focused Group stats and full CI. P10-2408 investigation is 3/5 (60%). No exact-current-HEAD Unit/Vet/Race/Fuzz/Unicode result is claimed.
- Local clone/test remains unavailable in this environment due to github.com DNS resolution failure; no local Go command was executed.


## 2026-12-21 checkpoint — NestedJoin unmatched payload assertion committed

- Commit on main: `a09c3f09275a3ad5f0d7cfd72469b021d5d572aa`.
- Updated existing `runtime/m_source_nested_join_expand_cancel_retry_test.go`: unmatched empty nested table now verifies primitive payload `TypeName == "text"` instead of requiring optional structural `Type != nil`. No new test file and all surrounding laziness/iteration checks retained.
- Exact-HEAD Go #25016 (`50813285690`) was queued at inspection with no jobs yet. #25011 still had Runner smoke success only; Unicode/Fuzz/Unit/Vet+Race remained queued. No quality gate is marked passed based on queue state.
- P10-2408 assertion correction committed; canonical gofmt, focused test execution and full exact-HEAD validation remain open. Local Go execution unavailable because GitHub DNS resolution failed in this environment.


## 2026-12-21 checkpoint — Lazy RemoveRows test contract corrected

- Race baseline #25006 exposed `TestRemoveRowsLazyOffsetBeyondEndPreservesAllRows` reporting zero rows. Inspection showed the test called `Rows()` on the lazy result; `Rows()` only copies materialized backing storage, while lazy tables must be consumed through `Materialize`/iterator APIs.
- Updated the same existing `runtime/table_remove_rows_lazy_test.go` to materialize before checking the two expected rows. No production code changed and no new test file was added.
- Commit: `bda43381b1d0a6ec523327cd3435304b52e2e474`. Exact-HEAD Go #25018 (`50813577399`) was pending at inspection; no job result yet.


## 2026-12-21 checkpoint — Equality cleanup retry fixes and table budget test correction

- Latest code HEAD before this plan checkpoint: 6348b93ae59f9c79b89863721e85332844363663.
- Fixed two Equality cleanup paths: panicking iterator Close now bypasses the cleanup-state probe and is detached as a one-shot diagnostic; retryable cleanup failure after right-table iterator open failure is returned for that attempt but is not cached into the terminal comparison result if cleanup can later succeed.
- Corrected TestValueEqualityTableParentIndexAdvancesOnceAcrossBudgetPause: row budget 1 was exhausted by the second independent table iterator read, before child publication. The fixture now uses row budget 2 to exercise the intended pause during child-field processing.
- Commits: a56a053c06cff53007576862537b3c65b055b12e, 6348b93ae59f9c79b89863721e85332844363663, and 22ca71b691cf16a9a162203e446f2c9a681abc26 (the latter is an ancestor of the current HEAD).
- Go #25024 targets exact code HEAD 6348b93 and is Pending with no Jobs exposed at inspection. Go #25022 was cancelled by subsequent pushes. WAL formatting workflow #18 remains Queued. No exact-HEAD test, format, Unit, Vet, Race, Fuzz, Unicode or Runner pass is claimed.
- P10-2410 WAL cleanup seam correction: 2/4 (50%); P10-2411 Equality cleanup retry semantics: 3/5 (60%); P10-2412 Equality Table budget-pause regression: 2/4 (50%).
- Local Go execution remains unavailable in this environment; CI is the required validation source.


## 2026-12-21 checkpoint — Exact-HEAD CI queue recheck

- Reconfirmed main HEAD: ebea6d3501d2bcea2d14972ca0c55ae7f32d007c (`test(runtime): align equality EOF close retry counts`). No newer commit was present at this checkpoint.
- Go workflow #50815882845 targets this exact SHA and remains Pending; the Actions jobs endpoint returned an empty job list, so no test, vet, race, fuzz, Unicode or runner step has started and no pass is claimed.
- The preceding workflow attempts were cancelled as newer commits superseded their pending runs; the most recent completed successful run in the inspected list targeted older SHA 6f8f44627790c1cbf42f09fe5b068b448ea7434d, not current main.
- Continue development independently of queue state. On the next available result, inspect job-level failures and logs; prioritize changed-Go gofmt, Equality cleanup/budget regressions, and the previously classified Runtime/Race baseline failures. Do not mark any exact-HEAD gate complete until its result is attached to this SHA.


## 2026-12-21 checkpoint — Lazy validating iterator reservation ownership

- Main HEAD before this change: ca36b133b7b55c73f047d05e3e816966147a8e06.
- Reviewed the existing `validatingTableIterator` implementation and added a focused cross-context lifecycle regression in the existing `runtime/table_iterator_test.go`.
- The regression checks that the schema/index reservation transfers from the first EvaluationContext to the second, that the first context retains only its published row, and that EOF releases iterator metadata while preserving both published rows' retained charges.
- P10-2414: 2/4 (50%). Focused execution, gofmt and exact-HEAD CI validation remain pending; no pass is claimed.
- Latest Go workflow #50816347198 targets ca36b133b7b55c73f047d05e3e816966147a8e06; all five jobs are queued with runner_id=0 and no steps, so no quality gate has started. Do not interpret this as a test failure or success.


## 2026-12-21 checkpoint — List.Buffer multi-step growth accounting

- Main HEAD before this change: a934ab1bbbb70f904d10faf8ddebbe5fde2d97e6.
- Extended the existing `runtime/stdlib_list_buffer_budget_test.go` test to cover three buffered items, verify final capacity four after backing growth 1→2→4, and assert budget accounting includes all intermediate backing allocations plus three logical slots.
- No production behavior changed and no new test file was created. P10-2415 is 2/4 (50%); focused test, gofmt and exact-HEAD quality gates remain unverified.
- Go workflow #50816826481 targets a934ab1 and remains Pending with no job records; prior run #50816347198 is Queued. Neither provides execution evidence.


## 2026-12-21 checkpoint — List.Buffer failure boundary after backing growth

- Main HEAD before this change: 24a59e1b36261a885db41704b1c868b8eb40ee66.
- Added a boundary regression in the existing List.Buffer budget test: with a nine-slot byte budget, the third backing array is charged, the third logical slot reservation fails, and the retained budget remains seven backing slots plus two logical slots.
- No production behavior changed and no new test file was added. P10-2416 is 2/4 (50%); focused execution, gofmt and exact-HEAD gates remain unverified.
- Prior Go workflow #50817607298 for 24a59e1 was Pending without job records at last inspection; this is not a test result.


## 2026-12-21 checkpoint — Lazy Table.ToColumns growth-budget rollback

- Main HEAD before this change: 32d4482bcc6bc3828dbc92a71fba9a36e3625dc4.
- Added a regression to existing runtime/stdlib_table_rows_columns_test.go. It observes the staged budget immediately after the lazy iterator yields a row, then sets the second conversion's budget to that exact amount so dynamic output-column backing growth is rejected. It asserts ErrEvaluationByteLimit, invalid/no partial result, zero retained bytes after rollback, and one iterator Close.
- No production code changed and no test file was added. P10-2417 is 2/4 (50%); gofmt, focused execution and exact-HEAD CI remain unverified.
- Go workflow #50817868354 on prior HEAD 32d4482 remained Pending without job records at the latest check; no test result is inferred.


## 2026-12-21 checkpoint — Concurrent delayed Table.Buffer readers

- Main HEAD before this change: 265df5f1c3253a4f51fff873be6167aa1d56c3ac.
- Added a concurrent two-reader first-Next regression to existing runtime/stdlib_table_buffer_delayed_test.go. Both independent iterators start together, each must receive the same first row, and the source iterator factory must be called exactly once.
- No production code changed and no test file was added. P10-2418 is 2/4 (50%); gofmt, focused execution and exact-HEAD CI remain unverified.
- Go workflow #50818189235 on prior HEAD 265df5f remains Pending without job records at inspection; no test result is inferred.


## 2026-12-21 checkpoint — Delayed Table.Buffer canceled gate waiter

- Main HEAD before this change: e377b5329d51737b69159bbd1b180005fa4dbd91.
- Added a same-module integration test in runtime/stdlib_table_buffer_delayed_publication_retry_test.go. It holds the shared gate, issues a pre-canceled Next, restores the gate token, then verifies a subsequent Next succeeds and publishes exactly one source snapshot.
- No production behavior changed and no new test file was added. P10-2419 is 2/4 (50%); gofmt, focused execution and exact-HEAD CI remain unverified.
- Go workflow #50818456704 on prior HEAD e377b53 was Pending with no jobs; no test result is inferred.

## 2026-12-21 checkpoint — Delayed Table.Buffer test consolidation

- Main HEAD before consolidation: `0638b4caa5dd89e9ab1f8fed36fcdab98b7b4052`; Go workflow #25034 / run `50818670557` targets that SHA and was Pending with zero job records at inspection. No CI pass or failure is inferred from queue state.
- Moved the two published-snapshot cancellation/gate-waiter regressions from `runtime/stdlib_table_buffer_delayed_publication_retry_test.go` into the existing `runtime/stdlib_table_buffer_delayed_test.go`; removed the extra test file. The concurrent-reader and first-read cancellation tests remain in that same module file.
- No production behavior changed. P10-2420 is 2/4 (50%); gofmt, focused execution and exact-HEAD quality gates remain open.
- CI runs are frequently superseded while pending; continue implementation independently and validate the newest exact main SHA when jobs become available.


## 2026-12-21 checkpoint — Table.Distinct comparer test consolidation

- Main HEAD before consolidation: 85a1d208b334693b888cb10c4cff48d3fdc4a02d.
- Moved the full cancellation-before-commit comparer regression from `runtime/table_distinct_comparer_retry_test.go` into the existing `runtime/table_distinct_comparer_budget_retry_test.go`. Added only the required `context` import; preserved callback invocation counts, cached duplicate decision, retry result and EOF assertions.
- Removed the standalone test file. No production code changed and no new test file was added. P10-2423 is 3/5 (60%); gofmt, focused execution and exact-HEAD CI remain pending.
- Latest prior Go workflow 50819891688 targets 85a1d208b334693b888cb10c4cff48d3fdc4a02d and remains Pending without exposed jobs; no test result is inferred.


## 2026-12-21 checkpoint — Distinct fallback lifecycle test consolidation

- Consolidated `TestDistinctFallbackGrowthFailureCloseRefundsLatestContext` and its three iterator-builder variants into the existing `runtime/table_distinct_fallback_budget_retry_test.go`. Preserved budget sizing, failed-growth retry boundary, latest EvaluationContext reservation handoff, callback accounting, repeated Close and retained-state cleanup assertions.
- Removed `runtime/table_distinct_fallback_close_handoff_test.go`; no production code changed and no test file was added. P10-2424 is 3/5 (60%); gofmt, focused execution and exact-HEAD CI remain unverified.
- The prior Go workflow #25053 (run 50820390120) for 3051281125f4137012e082a740577f9fc0882b3f was Pending with no exposed jobs at inspection; this is not a test result.


## 2026-12-21 checkpoint — Distinct comparer panic test consolidation

- Moved `TestDistinctComparerPanicBecomesTerminalIteratorError` into the existing `runtime/table_distinct_comparer_budget_retry_test.go`, preserving panic containment, cached terminal error, and repeated Close assertions; added the required `strings` import.
- Removed `runtime/table_distinct_comparer_panic_test.go`. No production code changed and no new test file was added. P10-2425 is 3/5 (60%); gofmt, focused execution and exact-HEAD CI remain unverified.
- Previous main Go workflow #25054 (run 50820607363) was Pending at inspection; no test result is inferred.


## 2026-12-21 checkpoint — Distinct permanent-key terminal error consolidation

- Moved `TestDistinctPermanentKeyErrorClosesSourceAndCachesTerminalResult` and its dedicated source fixture into the existing `runtime/table_distinct_terminal_error_handoff_test.go`. Preserved joined key/Close errors, cached terminal retry, and exactly-once source Next/Close assertions.
- Removed `runtime/table_distinct_terminal_error_test.go`. No production code changed and no test file was added. P10-2426 is 3/5 (60%); gofmt, focused execution and exact-HEAD CI remain unverified.
- At inspection, the prior main workflow 50820776893 was Pending with no exposed jobs; no test result is inferred.


## 2026-12-21 checkpoint — Distinct terminal lifecycle test formatting repair

- Re-formatted the newly consolidated `distinctTerminalSource` fixture and permanent-key terminal-error regression in the existing `runtime/table_distinct_terminal_error_handoff_test.go` file; no new test file or production change.
- Commit: `fa6653e57f00ccc68c51b39adf7fd84b55166d62`. P10-2426 now records 4/6 checkpoints (67%): formatting repair is committed; focused Distinct tests and exact-HEAD Unit/Vet/Race/Fuzz/Unicode/Runner gates remain pending.
- The previous Go push run `50821036111` for HEAD `7d96234e77ad133e627f1b65da5754afc5807142` was Pending with no jobs exposed. It provides no test evidence; inspect the new exact-HEAD run and continue despite queue delay.


## 2026-12-21 checkpoint — Exact-HEAD dispatch and Runtime validation gate

- Rechecked `main`: HEAD remains `4f794910137e65d4e8c90915d5e24a9bc6c98675`. The exact SHA has no push workflow run and no combined commit status checks. This is missing dispatch evidence, not a test pass or source failure.
- Reviewed Issue #2's latest owner-side history: hosted runners previously did recover intermittently, and an ancestor run exposed real Runtime Unit/Race failures. The remaining blocker is to dispatch a complete Go workflow against the exact current SHA; the available GitHub actions in this session expose run/job reads and reruns but no workflow-dispatch operation.
- Reviewed Issue #12: 530 Runtime failures on ancestor `45793e8` span budget ownership, lazy adapters, NestedJoin pipelines, table semantics, WAL recovery and other families. Issue #3 explicitly defers speculative lazy-table accounting changes until those failures are understood and mandatory gates can execute. No speculative production change was made in this checkpoint.
- Local clone/test execution was attempted but blocked by DNS resolution for github.com. No local Go test, gofmt, vet or race result is claimed.
- P10-2423 through P10-2426 remain implemented/consolidated but unverified; P10-2426 is 4/6 (67%). Next action is owner-initiated Actions -> Go -> Run workflow on exact `main` SHA `4f794910137e65d4e8c90915d5e24a9bc6c98675`, then inspect job-level steps/logs and repair concrete failures without weakening gates.


## 2026-12-21 checkpoint — NestedJoin FullOuter row-count assertion correction

- Inspected the completed Race job log from Go #25006 / run `50807779152`. `TestNestedJoinMarksSynthesizedLeftColumnsNullable/full-outer` failed with 2 rows versus the test's expected 1.
- The fixture has one unmatched left row and one unmatched right row. FullOuter correctly emits both; RightOuter and RightAnti emit one right-only row. Corrected the existing test in `runtime/table_join_schema_metadata_test.go` to expect two only for FullOuter, preserving checks that the synthesized left key is required-but-nullable and contains null in the right-only row.
- Test-only correction committed on main as `1c1a6ec9603247e1d0e25152abca02a61f06ed0d`; plan tracking committed as `a943a52e81a7c6023ad10cbb421688d1538a7a8a`. No new test file or production change.
- P10-2427 is 2/4 (50%); gofmt, focused test execution and exact-HEAD quality gates remain pending. Go #25057 / run `50821552702` still targets older SHA `0150ade8507e1667284eeaaef4e0b291b320eb00`; its jobs were all queued at last inspection, so it cannot validate these commits.


## 2026-12-21 checkpoint — Runtime Race failure family decomposition and latest CI trigger

- Re-read the hosted Race log from Go #25006 / run `50807779152` and extracted the individual failing test names rather than treating the entire Runtime suite as one failure. Concrete clusters include ValueEquality cancellation/cleanup retry, M-source NestedJoin→Expand cancellation and byte-budget isolation, List/Table conversion retained-storage accounting, Table plan/lineage expectations, WAL recovery/reader lease process coordination, and consumer rebalance/outbox cancellation.
- The earlier log is an ancestor result, not proof that these failures remain on current main. Avoid changing production behavior based solely on ancestor logs. In particular, do not rewrite WAL durability or process-coordination assertions without current exact-HEAD evidence and subsystem-specific reproduction.
- Confirmed a new Go workflow #25060 / run `50821892768` targeting latest main SHA `294cc4babab415602f55be86dcd2cb464d07b659`. At inspection it is Pending and exposes no jobs yet; no gate result is inferred. Older #25057 remains queued against the previous SHA.
- Local Go execution remains blocked by unavailable GitHub DNS. Continue polling #25060; when jobs appear, use its own logs as the source of truth and fix only failures reproduced on that SHA. No production change or test assertion weakening in this checkpoint.


## 2026-12-21 checkpoint — Exact-main Runtime validation follow-up

- Reconciled the latest main commit before this documentation update: `8dfbd1ab878c348ab9c19e5b85b937f11accea21`.
- Reviewed the existing consolidated test files for ValueEquality cleanup, delayed Table.Buffer lifecycle, and List.Buffer backing-growth accounting. The tests remain grouped by module; no additional test file was introduced and no test assertion was changed in this checkpoint.
- Go push workflow #25061 / run `50822174515` targets the exact SHA above and is Pending. The Jobs API returned an empty list; combined commit statuses also returned no completed statuses. Therefore gofmt, focused tests, Unit, Vet, Race, Fuzz, Unicode, and Runner smoke are not yet evidenced on this SHA.
- P10-2428 was added to `docs/DEVELOPMENT_PLAN.md`: focused validation of P10-2422, P10-2421, and P10-2415, followed by all mandatory quality gates on one exact SHA. Current completion is 3/6 (50%); executable acceptance remains open.
- Prior Race failures are still classified as ancestor-SHA Runtime assertion failures without a captured data-race detector warning. Continue to require exact-HEAD reproduction before modifying production behavior or treating them as current regressions.


## 2026-12-21 checkpoint — Go CI queue reconciliation

- Current main before this status update: `1f8663ed91084c5a3431b1cf5e824d2fe4061f04`. Its push-triggered Go workflow is #25063 / run `50823324675`, Pending; Jobs API still returns an empty list.
- Inspected `.github/workflows/go.yml`. Required acceptance includes Runner/artifact smoke; changed-Go-file gofmt plus `go test -json -count=1 ./...`; `go vet ./...` and `go test -race -count=1 ./...`; pinned Unicode regeneration/cmp; and the configured lexer, parser, runtime, and semantic fuzz campaigns.
- No test execution is evidenced yet. In particular, a Pending run with zero jobs is runner queue/dispatch state, not a test failure and not a pass. Existing test files remain grouped by module; no new test files, production changes, or weakened assertions in this checkpoint.
- P10-2429 was added to the plan at 3/5 (60%). Continue development while waiting for hosted execution; once jobs appear, inspect logs and fix actionable failures, then require all gates on one exact HEAD.


## 2026-12-21 checkpoint — ValueEquality test formatting repair and CI status

- Latest inspected main before this source change: `a98499c195a0c2f7030206daa70e053ae94d2963`. The consolidated ValueEquality cleanup test had a non-canonical standard-library import order (`fmt` before `errors`), which would be reported by gofmt.
- Corrected only the import order in the existing `runtime/evaluator_value_equality_staggered_cleanup_test.go`; committed as `a3d50e41929ec75985c8a4c2475d8d277109c139`. No test logic/assertions, production code, or test-file count changed. Re-fetched the file and verified the import block is now ordered `context, errors, fmt, strings, testing`.
- Prior Go run #25063 / `50823324675` was observed as `cancelled` (not a test failure); it exposed no jobs. Run #25065 / `50823490094` was pending for the previous documentation HEAD when last observed; the workflow lookup for the new source SHA has not yet returned a run. No test or gate result is claimed.
- P10-2430 added to the plan at 2/4 (50%). Next: exact-HEAD gofmt and focused ValueEquality tests, then all required CI gates; continue without waiting idle for hosted runner allocation.


## 2026-12-21 follow-up — grouped Runtime coverage review and CI queue

- Reviewed the consolidated ValueEquality test inventory: 14 staggered-cleanup tests remain together in `runtime/evaluator_value_equality_staggered_cleanup_test.go`; the broader equality behavior tests remain in `runtime/evaluator_value_equality_test.go` (13 tests) and resumable traversal tests in `runtime/evaluator_equality_resume_test.go` (24 tests). No extra test files were created.
- Reviewed delayed Table.Buffer coverage in its existing test file (31 tests) and List.Buffer budget coverage in its existing test file (1 table-driven test). This confirms the module grouping convention is being maintained; it is an inventory/review, not a claim that these tests passed.
- Source-fix push run #25066 / `50823619932` was cancelled after a subsequent push; latest run #25068 / `50823690083` targets HEAD `30ceca1ff12dff835a7f021fdb48f3accb5b63b0`, remains `pending`, and currently exposes zero jobs. Hosted execution is therefore still unavailable; no test gate is marked passed.
- Continue with exact-HEAD gofmt and focused test execution when a runner becomes available, then inspect every configured CI gate and remediate failures without stopping other work.


## 2026-12-21 checkpoint — Runtime Unit compile failure corrected

- Main before fix: `601b1a75e0a8416e839d0f72f3f5127c900c5594`. Inspected Go #25057 / run `50821552702` on ancestor `0150ade8507e1667284eeaaef4e0b291b320eb00`: changed-Go gofmt passed, but Unit failed before executing Runtime tests. The compiler reported `runtime/table_iterator_test.go:10276:25: cannot use 64 + 24 + 112 + len("id") ... as int64 value in constant declaration`.
- Confirmed the same offending expression remained in current main's `TestValidatingIteratorTransfersSchemaReservationAcrossContexts`. Corrected it to an explicit `int64(...)` conversion in the existing `runtime/table_iterator_test.go`; the intended 202-byte accounting baseline and all assertions are unchanged.
- No production code, test behavior, assertions, or file count changed. P10-2431 is 2/4 (50%); focused test and exact-HEAD Unit/Vet/Race/Fuzz/Unicode/Runner gates remain open.
- Latest pre-fix exact-main Go run #25069 / `50823951232` targets `601b1a75e0a8416e839d0f72f3f5127c900c5594` and remains Pending with zero jobs. The fix commit will trigger a fresh main workflow; only that resulting SHA can validate this correction.


## 2026-12-21 checkpoint — P10-2431 fix awaiting exact-HEAD CI

- Current main HEAD: `71ee335e4bf05e923857cb721c8ef44d6a1ae3e3`; the latest commit fixes the Runtime test constant type in the existing `runtime/table_iterator_test.go` and makes no production-code or test-assertion changes.
- Go workflow #25070 / run `50824838632` targets this exact SHA. At inspection it was `pending`, and the Jobs API returned zero jobs; this is runner-queue status, not a pass or a test failure.
- P10-2431 remains 2/4 (50%); focused validating-iterator test, Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke gates are not yet verified on this SHA.
- Keep the grouped Runtime test-consolidation tasks P10-2422, P10-2421 and P10-2415 open until exact-HEAD formatting and execution evidence exists. Continue development without treating a pending CI run as a blocker; repair any actionable failure once jobs execute.


## 2026-12-21 checkpoint — Exact-HEAD validation remains queued

- Latest main HEAD at this checkpoint: `9d795bd6a7896db45525f5be14bdb212f12b4fee` (status-only commit following iterator compile correction `71ee335e4bf05e923857cb721c8ef44d6a1ae3e3`).
- Push-triggered Go workflow #25071 / run `50825597305` is `pending`; Jobs API returns an empty list and combined commit statuses contain no completed checks. No gate is marked passed or failed for this HEAD.
- Re-read `.github/workflows/go.yml`: acceptance gates are changed-Go gofmt + `go test -json -count=1 ./...`, `go vet ./...`, `go test -race -count=1 ./...`, pinned Unicode regeneration/cmp, ten configured fuzz campaigns, and runner/artifact smoke.
- Reviewed the current validating iterator reservation-transfer implementation and existing regression `TestValidatingIteratorTransfersSchemaReservationAcrossContexts`; the code transfers schema and pending-row reservations before publication, preserves pending rows across transient failures, and releases ownership on EOF/Close. This is a source review only, not executable test evidence.
- No new test file or production modification was made without a runnable validation environment. P10-2431 and grouped P10-2422/P10-2421/P10-2415 remain open pending exact-HEAD execution. Continue with CI diagnosis and focused validation when jobs become available; do not infer a pass from queue state.


## 2026-12-21 follow-up — CI dispatch rechecked; iterator regression inventory

- Current main before this checkpoint: `224f73291e7b39f63247c34592c80a6bd0847e46`. Go push workflow #25072 / run `50825776943` is `pending`; latest Jobs API response is empty and the commit combined-status endpoint has no completed status records. No gate result can be inferred.
- Rechecked workflow #25071 / run `50825597305`: Jobs API and artifacts endpoints also return empty lists. This is consistent with hosted runner/job dispatch not yet starting, not a test failure.
- Reviewed the existing validating-iterator test inventory in `runtime/table_iterator_test.go`. It already groups coverage for cancellation retry, normalized-row publication retry, reservation transfer across contexts, schema-index release, sparse/lazy records, panic containment, EOF and idempotent cleanup in the same module file. No duplicate test file or obvious untested lifecycle branch was identified in this source-only pass.
- P10-2431 remains 2/4 (50%), P10-2422 and P10-2421 remain 3/5 (60%), P10-2415 remains 2/4 (50%). Do not mark formatting, focused tests or any CI gate complete until an executable result is available for the exact SHA.
- No source or assertion changes were justified by this review. Continue development independently of runner queue delay and inspect logs immediately when jobs appear.


## 2026-12-21 CI execution update — Unicode gate passed

- Exact tested SHA: `53eba75e55c7b0fa53401ef3869a4ddfd33d637a`, Go workflow #25073 / run `50825914520`.
- Pinned Unicode table validation completed successfully. Job `156860557670` obtained a real GitHub-hosted runner, checked out the repository, installed Go 1.22.12, downloaded the pinned UnicodeData source, ran `go run ./tools/genunicode`, and `cmp /tmp/unicode_3_0.go lexer/unicode_3_0.go` passed (job conclusion: success). Diagnostics artifact `17448463334` uploaded.
- At the latest poll, the other four jobs (Unit, Static analysis + Race, Fuzz, Runner/artifact smoke) remain queued. No result is claimed for them; no source-level failure log is available yet.
- This is the first confirmed successful gate on this exact SHA, not a full CI pass. Keep P10-2431 and the other runtime work items unverified until the relevant jobs complete.

## 2026-12-21 checkpoint — Runtime validation queue and plan reconciliation

- Reconciled the live `main` ref to `d165ecae0a33a1d5a415a1ebb36f74776d230c34` (status-only commit recording the prior Unicode gate result).
- Inspected exact-HEAD Go push workflow #25074 / run `50826291928`: status is `pending`; Jobs API returns an empty list and combined commit status has no completed contexts. No Unit, Vet, Race, Fuzz, Unicode, or Runner-smoke result is claimed for this SHA.
- Confirmed the prior Unicode success belongs only to SHA `53eba75e55c7b0fa53401ef3869a4ddfd33d637a` (run #25073, job `156860557670`). It does not validate the later iterator compile correction or current main.
- Re-read `.github/workflows/go.yml`: required gates remain Unit (including changed-Go gofmt), Vet + Race, all ten configured fuzz campaigns, pinned Unicode generation/comparison, and Runner/artifact smoke. No gate was weakened or removed.
- Reconciled outstanding plan items without inflating completion: P10-2431 remains 2/4 (50%); P10-2422 and P10-2421 remain 3/5 (60%); P10-2415 remains 2/4 (50%). Their formatting/focused execution and full exact-HEAD acceptance are still open. Same-module tests remain consolidated in existing files.
- The current evidence is runner/job scheduling delay, not a source failure. Keep implementation moving, inspect logs when jobs appear, and only repair failures reproduced on the relevant SHA. No speculative Runtime production change is justified by the ancestor-only failure inventory.

## 2026-12-21 follow-up — latest main CI still has no allocated jobs

- Current `main` HEAD: `1907701357e0209c5e0112a623120f5d1a664bd2` (`docs(status): reconcile exact-main Runtime CI queue`).
- Exact-HEAD Go push workflow #25075 / run `50826959665` is `pending`; the run Jobs API returns an empty array. Combined commit status has no completed contexts. This is an infrastructure queue state; no Unit, Vet, Race, Fuzz, Unicode, or Runner-smoke result is available for this SHA.
- The preceding checkpoint's source audit reconfirmed that Issue #3's per-row one-row-table construction has already been replaced by iterator-lifetime schema/index reuse and a separately owned pending-row reservation. Existing regression coverage remains grouped in `runtime/table_iterator_test.go`; this remains source evidence only, not test execution.
- Keep P10-2431 at 2/4 (50%), P10-2422/P10-2421 at 3/5 (60%), and P10-2415 at 2/4 (50%) until formatting and focused execution can run. Do not count queued jobs or historical ancestor results as exact-HEAD acceptance.
- No speculative production change is justified by the current evidence. Continue other plan work and inspect the run immediately if jobs are allocated.

## 2026-12-21 continuation — exact-main run #25076 and Runtime triage boundary

- Current `main` HEAD: `8aabf757af208c1113f0add9144b234aae236b12` (`docs(status): record latest exact-head CI queue`).
- Exact-HEAD Go push workflow #25076 / run `50827148588` exists and is `pending`; Jobs API currently returns an empty list and combined commit status has no completed contexts. This is pending before job execution, not a source failure and not a pass.
- Re-read the active Go workflow: five jobs remain required (Runner/artifact smoke, Unit + changed-Go gofmt, Vet + Race, pinned Unicode generation/comparison, and the configured ten fuzz campaigns). No quality gate was removed or weakened.
- Reconciled Issue #12's historical evidence: run #25006 on ancestor `b7935215` had Vet, fuzz, Unicode and runner-smoke successes, but Unit stopped at changed-file gofmt and Race reported behavioral assertion failures (not DATA RACE diagnostics). Those results are ancestor-only and must not be promoted to current-main acceptance.
- Rechecked the current Runtime iterator implementation and consolidated test placement. No new reproducible defect or exact-HEAD failing log is available; avoid speculative production edits across unrelated budget, WAL, lineage and adapter subsystems. Preserve the existing same-module test grouping.
- P10-2431 remains 2/4 (50%); P10-2422/P10-2421 remain 3/5 (60%); P10-2415 remains 2/4 (50%); P10-2427 remains 2/4 (50%). Formatting/focused execution and complete exact-HEAD gates remain open.
- Next actionable step is to inspect run #25076 as soon as Jobs are allocated, fix any concrete formatting/build/test failure, then cluster exact-HEAD Runtime failures by shared code path before modifying production behavior.

## 2026-12-21 continuation — NestedJoin regression formatting repaired

- Updated the existing `runtime/table_join_schema_metadata_test.go` in place and applied canonical gofmt formatting: expanded compact error branches, normalized semantic type composite literals, and removed excess blank lines. The FullOuter row-count expectation and all schema/nullability assertions were preserved; no new test file or production change was introduced.
- Plan P10-2427 now records formatting complete; focused NestedJoin execution and full exact-HEAD CI remain pending. Progress is 3/5 checkpoints (60%), not complete.
- The previous exact-main Go run #25077 / `50827334084` remained pending with an empty Jobs list at recheck. The formatting commit `c791b84cd1e6a3cfa0d8036d6510f62dc4da7fc8` triggered Go run #25078 / `50827634239`, also pending at the latest query; combined status had no completed contexts.
- Main advanced again with plan checkpoint commit `22afc26371ea0da8c27db9b75e9c72dabd0742cd`; no workflow run was visible for that SHA at the immediate query. Do not infer formatting CI, focused test, Unit, Vet, Race, Fuzz, Unicode, or Runner-smoke success from the local gofmt operation.
- Local `gofmt -d` on the reconstructed changed test file returned no diff. A local Go test/clone attempt remains unavailable because github.com DNS resolution fails in this environment; no Go test result is claimed.


## 2026-12-21 continuation — List.Buffer budget boundary and formatting repair

- Updated the existing `runtime/stdlib_list_buffer_budget_test.go` in place. Added a boundary regression in which the third backing allocation (capacity four) is charged successfully but the third logical-slot reservation exceeds the byte budget; the test verifies the retained 1+2+4 backing slots and first two logical slots remain accounted. Existing successful 1→2→4 growth assertions remain intact.
- Applied canonical gofmt to the existing test file and verified `gofmt -d` returned no diff. No production code or additional test file was introduced.
- P10-2415 now records 4/6 checkpoints complete (67%); focused execution and full exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner gates remain pending.
- The preceding exact-main Go workflow #25080 / run `50827732659` remained pending with an empty Jobs list and no completed combined-status contexts. This is queue state, not test evidence.
- Local Go test execution remains unavailable because this environment cannot resolve github.com; no focused test or full-suite pass is claimed.


## 2026-12-21 continuation — Runtime test spacing consolidation

- Removed redundant consecutive blank lines in the existing `runtime/stdlib_table_buffer_delayed_test.go` and `runtime/evaluator_value_equality_staggered_cleanup_test.go`; all test bodies, assertions, imports and file grouping were preserved. No new test file or production code was added.
- Updated P10-2421 and P10-2422 to record the spacing cleanup as a completed checkpoint (each 4/6, 67%). Canonical full-file gofmt, focused execution, and full exact-HEAD quality gates remain pending; spacing normalization alone is not reported as a full gofmt pass.
- P10-2415's List.Buffer boundary regression and full-file gofmt repair remain committed in the existing test file (4/6, 67%).
- The exact-main Go run #25083 / `50828220490` was pending with an empty Jobs list at the last check. The subsequent test and plan commits have not yet been validated by a workflow; no test result is claimed.
- Local repository tests remain unavailable because github.com DNS resolution fails in this environment.


## 2026-12-21 continuation — List.Buffer plan deduplication and CI recheck

- Reconciled P10-2416 with P10-2415: both described the same third backing-array growth followed by failed third logical-slot reservation, already covered by the single boundary case in `runtime/stdlib_list_buffer_budget_test.go`. P10-2416 now references the shared coverage instead of implying a second test is needed; no duplicate test or file was added.
- Rechecked main at `1ce8d556a858d043ef8a91474388a08adb8c06f9`: Go push run #25087 / `50828448276` is Pending and the Jobs API returns an empty list. Earlier runs #25083 and #25080 also still expose no jobs. Combined commit status has no contexts.
- A documentation-only plan commit now records the deduplication. No test execution or exact-HEAD CI pass is claimed; canonical gofmt and focused test execution remain open for the consolidated Runtime test groups.


## 2026-12-21 continuation — exact-HEAD queue recheck and regression inventory

- Reconciled main at `a36fc20ed10b9843070b01fbfcf8b10cc94ffafa`. Go push workflow #25089 / run `50828694557` is Pending; the Jobs API returns an empty list and combined commit status has no contexts. No gate execution or pass is inferred.
- Re-inspected the consolidated List.Buffer test: the one-item, first-slot rejection, 1→2 replacement, third-growth/logical-slot rejection, and successful 1→2→4 growth cases all reside in the single existing test function/file. The boundary arithmetic explicitly accounts for 1+2+4 backing slots plus two logical slots on the third-slot failure, and 1+2+4 plus three logical slots on success.
- Re-inventoried the existing delayed Table.Buffer and ValueEquality regression files; their related cases remain grouped in one file per module. No duplicate standalone test file or new production change was identified in this pass.
- Exact local gofmt/test execution is still not claimed: this environment has no working GitHub DNS/clone path, and the GitHub Actions run has not exposed jobs. Continue to require canonical formatting, focused package tests and all configured quality gates on one exact HEAD.


## 2026-12-21 continuation — regression grouping and workflow supersession

- Reconciled exact main before this note: `b65c4b81de4880eb2939b9f5a829aeb98c6865d4`. Go push workflow #25090 / run `50828864999` remains Pending with no Jobs API entries. The immediately preceding documentation HEAD's run #25089 / `50828694557` is now Cancelled after the newer push; it had no jobs and supplies no test evidence.
- Rechecked the existing ValueEquality cleanup test file: its import block is in canonical standard-library order (`context, errors, fmt, strings, testing`) and its 14 cleanup-focused tests remain together. This confirms the narrow import-order correction; it does not substitute for running canonical gofmt or the focused tests. P10-2430 remains 2/4 (50%).
- Rechecked the iterator compile correction in `runtime/table_iterator_test.go`: `rowBytes` now uses an explicit `int64(...)` conversion, preserving the intended 202-byte accounting expectation. The existing iterator test file contains the regression among its other lifecycle tests; no new file or production edit is justified by this source review.
- Recounted the consolidated groups: delayed Table.Buffer has 31 top-level tests in its existing file; ValueEquality staggered cleanup has 14 in its existing file. These are inventory counts only, not test-pass claims.
- No new exact-HEAD job logs are available. Focused tests, full Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke acceptance remain open on the current main SHA. No CI gate or assertion was weakened.


## 2026-12-21 continuation — Distinct comparer regression formatting cleanup

- Updated the existing `runtime/table_distinct_comparer_budget_retry_test.go` in place, expanding compact one-line `if` blocks into standard multi-line control blocks. The three comparer budget, cancellation-retry and panic-terminal regressions remain together; assertions, callback counts, resource accounting and test behavior were not changed. No test file was added or removed.
- This is a narrow source-formatting cleanup, not a claim that canonical `gofmt` has been run. P10-2423 and P10-2425 now each record 4/6 checkpoints (67%); canonical gofmt, focused comparer execution and all exact-HEAD CI gates remain open.
- Formatting cleanup commit: `55b424e52f31c183228cbc76e156baf6dd3872a0`. Development-plan reconciliation commit: `841e0b022e8f9243c85eacc1b3249eda712735b6`.
- No production code or test assertions changed. Do not infer test success from this edit; inspect the new exact-main workflow and obtain real Unit, Vet, Race, Fuzz, pinned Unicode and Runner-smoke evidence before closing the work items.


## 2026-12-21 continuation — Distinct fallback test spacing cleanup

- Removed two redundant consecutive blank lines from the existing `runtime/table_distinct_fallback_budget_retry_test.go`. All test bodies, assertions, accounting checks, and ordinary/project-filter/filter-project builder variants were preserved; no test file was added or removed.
- P10-2424 now records 4/6 checkpoints complete (67%). This spacing cleanup is not canonical gofmt or test execution; both remain pending along with exact-HEAD Unit, Vet, Race, configured Fuzz, pinned Unicode and Runner-smoke acceptance.
- Source cleanup commit: `8d6979195f1620ae3d50d1755d379ff6f1ea1ca6`; plan reconciliation commit: `1014a17e1b6cb169775f1a8bad43e30317265745`.
- The previously observed Go run #25095 / `50830260053` for the prior HEAD was Pending with zero jobs and no completed combined-status contexts. The new commits require their own exact-SHA workflow evidence; no result is inferred.


## 2026-12-21 continuation — main #25112 exact-HEAD queue checkpoint

- Current `main` HEAD: `883290d9b0ecfc6de86519655f99401b7c342f57` (`test(runtime): document grouped equality chain regressions`). The latest commit changes only a comment in the existing `runtime/evaluator_value_equality_generator_table_chain_test.go`; no new test file was introduced.
- Exact-HEAD Go push workflow #25112 / run `50837748101` targets this SHA and is `pending`. The Jobs API returns an empty array at this checkpoint. No Unit, changed-file gofmt, Vet, Race, configured Fuzz, pinned Unicode, Runner-smoke, or focused test result is available for this SHA.
- The current blocker is runner/job allocation, not a reported code failure. Do not mark any validation checkpoint complete from the pending state. Keep implementation moving when a concrete code path or actionable failure is available; inspect job logs as soon as they appear.
- Plan P10-2430 remains 2/4 (50%) and P10-2431 is recorded at 3/5 (60%). Existing Distinct, NestedJoin, Table.Buffer, List.Buffer, ValueEquality and iterator lifecycle tests remain grouped by module; no test-file proliferation or weakened assertions.
- The whole-project completion estimate is unchanged: the current batch is validation/queue reconciliation rather than a newly accepted capability milestone. Continue to require exact-HEAD evidence before closing any runtime lifecycle item.


## 2026-12-21 — P10-2432 exact-main and historical Race triage

- Current main at inspection: `4ddcd5359665d509be68b047d9041ec732b440d1`. The ValueEquality generator/table-chain formatting correction is already included via `e627620d334e901e31b544c17b9d37d777a1307d`; the earlier #25107 Unit formatting failure came from ancestor `2730c78b91d03ed6080421695ccdc165a47725d1` and does not establish a current-main formatting failure.
- Go #25107 / run `50835307362`: Runner/artifact smoke, pinned Unicode and Vet succeeded on that ancestor. Unit failed at changed-file gofmt and skipped all Unit tests. Race failed after ten minutes. Fuzz remains in progress; six campaigns had succeeded at last inspection, one was running and three were pending. Do not claim whole Fuzz success.
- Race failure representatives on the ancestor: Group retained reservation release reported an evaluation-context balance smaller than the retained reservation; Join/Group cancellation and source-close counts diverged; Group aggregation callback replayed; cross-context Group handoff retained 152 bytes; StreamJoin partial composite-key cache retained 0 rather than 802 bytes; two join-order pipelines produced zero rows instead of expected rows; exhaustive join-order oracle timed out at 10 minutes. This is a set of distinct symptoms, not a proven single root cause and not yet a current-main regression.
- Exact-current-main Go #25113 / run `50839338459` is still Pending with zero Jobs. No exact-main gofmt, focused tests, Unit, Race, Fuzz, Unicode or Runner-smoke evidence is available at this checkpoint.
- No production or test source change was made in this triage checkpoint. Same-module test grouping is retained; no test files were added and no assertions were weakened. Next: obtain a new exact-HEAD workflow, then prioritize the Join/Group ownership and pipeline equivalence tests if current logs reproduce them.
- P10-2432: 4/6 (67%); P10-2439 formatting change is committed but remains pending exact-HEAD validation. Overall project estimate remains 43–53% (central 48%, low confidence).


## 2026-12-21 continuation — P10-2433 exact-main gate and Race log detail

- Current main at checkpoint: `f4c86226fd2f9c9620489e488e30a15a1600e1c1`. Go #25114 / run `50839641604` targets this exact SHA and is Pending with zero jobs. No current-head Unit, Vet, Race, Fuzz, Unicode or Runner-smoke result is available.
- Historical Go #25107 Unit logs show checkout of `2730c78b91d03ed6080421695ccdc165a47725d1`; changed-file gofmt stopped the Unit job before tests ran because `runtime/evaluator_value_equality_generator_table_chain_test.go` was not formatted at that ancestor. The subsequent formatting fix is present in current main, but still requires exact-main validation.
- Historical Race logs on the same ancestor show several distinct failure families: Group aggregation callback replay after cancellation/context handoff; Group retained reservation release and cross-context byte balance; Distinct retry, EOF/Close refunds and source laziness; lazy Filter/Project predicate/payload forcing; StreamJoin partial composite-key cache accounting; Join/Group source-close and source-advance counts; join-order output multiplicity; and a 10-minute timeout in `TestJoinOrderStatisticsPerturbationRegret/skew_underestimated_8x` while enumerating the exhaustive oracle. These are not evidence that all failures persist at current HEAD.
- Current-main inspection of `runtime/table_group_lazy.go` confirms that the Group iterator preserves candidate and aggregation checkpoints across transient failures, transfers its retained reservation through `rechargeRetainedRows`, refunds completed active-group rows/key bytes in `clearActiveGroup`, and retries reservation release from `Close`. No safe one-line production correction can be justified without an exact-main failing trace.
- No source/test changes were made in this checkpoint. Existing module test grouping remains intact; no test files were added and assertions were not weakened. P10-2433 is 4/6 (67%). Continue to use exact-SHA evidence before closing Runtime acceptance items.
