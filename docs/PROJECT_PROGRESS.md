## 2026-12-21 — ValueEquality formatting repair checkpoint

- Corrected the changed-Go formatting failure reported by Go #25107 in the existing `runtime/evaluator_value_equality_generator_table_chain_test.go`; no test files were added.
- Commit: `e627620d334e901e31b544c17b9d37d777a1307d`.
- Exact-HEAD formatting, focused test execution, and full CI validation remain pending because no workflow run/status contexts are currently attached to the new SHA.
- Previous run #25107: Vet, Runner smoke and Unicode passed; Unit stopped before tests on formatting; Race and Fuzz were still running at last poll.

## 2026-12-21 — ValueEquality row-budget boundary

- Traced the row accounting: the root equality pair consumes one row, then each validating table cursor consumes one row on publication. The focused table parent/child pause therefore needs a limit of 3 to let both cursors publish exactly one row and pause on the child frame's next row charge.
- Updated only the existing grouped test; preserved assertions for one read per cursor, parent index 1, and the retained child frame. No production row-budget logic changed.
- Exact-HEAD validation remains pending.

## 2026-12-21 — ValueEquality sticky cleanup retry correction

- Corrected the follow-up implementation after examining exact Unit failure output: retryable iterator Close diagnostics must be retained just like completed-but-diagnostic Close failures. On a later successful cleanup retry, the Table Equality comparison now terminalizes with the historical cleanup error rather than reopening tables and returning success.
- Restored the original pending-child ownership assertion for Close panic and the original row-budget boundary; the previous edits were not justified by the failure evidence. Kept the EOF right cursor as completed-but-diagnostic while the left cursor exercises retryable cleanup.
- No new test files. Exact-HEAD validation remains outstanding.

## 2026-12-21 — ValueEquality cleanup and budget test reconciliation

- Updated the Table Equality retry path to preserve a failed left-cursor cleanup diagnostic when opening the right lazy iterator fails. If the next call successfully retries cleanup and resumes comparison, the historical cleanup failure still remains visible in the comparison result.
- Corrected conflicting test setup/expectations in existing grouped tests: Close panics follow the shared one-shot detach contract; row budget allows the two table cursor reads before pausing at child-frame evaluation; EOF right-cursor diagnostic uses a completed-cleanup fixture while the left cursor tests retry.
- No additional test files. Runtime behavior change is narrowly scoped to error preservation in the Table Equality retry path. Exact-HEAD validation is pending.

## 2026-12-21 — StreamJoin test-helper lifecycle root cause

- Traced repeated StreamJoin Unit diagnostics to a shared test helper, not 33 independent Join runtime defects: after `validatingTableIterator.Close`, the wrapper intentionally sets `inner=nil`; tests then inspect resource ownership through a helper that still demanded a live `*streamJoinIterator`.
- Updated `runtime/table_join_memory_estimate_test.go` helper paths to recognize closed/nil child as a completed lifecycle boundary, report zero retained join-owned bytes, and preserve the strict post-Close context-refund checks.
- Test-only change; no production edits or extra test files. Exact-HEAD focused/full CI execution is still required.

## 2026-12-21 — Delayed Table.Buffer cancellation test contract correction

- Corrected the existing grouped test to match `CountRows` preflight cancellation semantics: a context already cancelled before iteration opens no source iterator; the next live retry opens the source once, and subsequent cached scans do not reopen it.
- Trigger: Unit log on parent SHA `153a1c942e58fa56c4abd94adb3ffb6495759de2` reported `opens after cancelled attempt=0, want 1`. Source trace confirmed CountRows checks cancellation before first Next.
- Test-only correction; production behavior and cancellation checks are unchanged. Focused tests, gofmt and all exact-HEAD quality gates still require execution.

## 2026-12-21 — Runtime inventory and CI dispatch checkpoint

- Exact main SHA reviewed: `3d89e19d484a35ee7c608a8ca97c5c8b13ee97da`. Go #25100 was Pending with zero jobs; predecessor #25099 has now allocated jobs, including a successful pinned Unicode validation and Unit job startup.
- Source review reconfirmed module-grouped Runtime regressions for Iterator, ValueEquality, delayed Table.Buffer, List.Buffer and Distinct. No production behavior was changed and no additional test file was added.
- Quality gates remain configured; Unit/gofmt, Vet/Race, configured Fuzz and Runner smoke have not yet completed on the source-equivalent parent SHA. The current exact HEAD still needs its own validation.
- Overall project estimate remains 43–53% (central 48%, low confidence); this checkpoint adds no new M-language capability.

## 2026-12-21 — P10-2409 lazy RemoveRows test contract correction

- Corrected the existing RemoveRows lazy regression to consume the lazy result with `Materialize` before inspecting rows. This aligns the test with `Table.Rows()` semantics and does not mask a production bug.
- Commit: `bda43381b1d0a6ec523327cd3435304b52e2e474`; Go #25018 pending, no exact-HEAD test evidence yet.

## 2026-12-21 — P10-2408 NestedJoin assertion correction committed

- Commit `a09c3f09275a3ad5f0d7cfd72469b021d5d572aa` updates the existing NestedJoin cancellation/retry test file: unmatched primitive payload schema is checked via `TypeName == "text"`, not optional structural `Type`.
- No additional test file created. Laziness and iterator checks remain intact.
- Exact-HEAD Go #25016 was queued with zero jobs at inspection. #25011 had Runner smoke success; Unicode, Fuzz, Unit and Vet/Race were still queued. Formatting/focused execution/full CI remain unverified.

## P10-2408 — Race baseline classification and NestedJoin schema assertion review (2026-12-21)

- Go #25006 Race log contains 523 failed test/subtest records across Equality cleanup, M-source nested pipelines, WAL recovery/process coordination, List/Record/Table resource accounting and other Runtime paths. No `WARNING: DATA RACE` marker was found; failures are behavioral under race instrumentation, not confirmed data races.
- Found an incorrect expectation in the unmatched NestedJoin regression: the primitive payload column is typed by `TypeName:text`; `Type` is an optional nested structural descriptor and is nil here. Correct the assertion to check `TypeName == "text"` in the existing test file.
- The same test file was the exact gofmt blocker in #25006. Combine assertion correction with canonical gofmt; preserve all other checks and avoid a new test file.
- Current #25011 has only Runner/artifact smoke completed; Unicode, Fuzz, Unit and Vet/Race are queued. #25014 exact-main run is Pending with zero jobs. P10-2407 remains 2/4; P10-2408 investigation 3/5. Whole-project estimate remains 43–53% (central 48%, low confidence).

## P10-2401 — Runtime Unit baseline triage (2026-12-21)

## P10-2402 — Runtime Race baseline evidence (2026-12-21)

- The ancestor Go run #24980 now shows both Unit and Race failures: 530 unique Runtime Unit failures and 529 failed Runtime test/subtest lines under `go test -race -count=1 ./...`.
- Race job `156756175485` completed after 479.455s; `go vet ./...` passed in the same job. The log contains no race detector warning marker, so no data race is confirmed; behavior assertions still fail under race instrumentation.
- Pinned Unicode and Runner/artifact smoke passed on ancestor `45793e8`; eight fuzz campaigns passed while the overall Fuzz job remained in progress.
- Current main at the prior checkpoint was `9093f0d2b4c75273fb59773bf6160bbb5ea6b78d`; exact-HEAD Go run `50800120489` was Pending with zero jobs. All exact-current-head gates remain unverified.
- Whole-project estimate remains **43–53% (central 48%, low confidence)**. This adds validation evidence only, not M-language capability.

- Go #24980 provides real runner evidence on ancestor `45793e8`: changed-Go formatting, Vet, pinned Unicode and Runner/artifact smoke passed; Unit failed with 530 unique Runtime tests.
- Failure families span budget/reservation ownership, lazy iterator retry/cancellation, nested M pipelines, table conversion/planning, WAL recovery/process behavior and other runtime semantics. The retrieved log confirms concrete failures in pending-child cleanup ownership, Join/Expand retry, ListBuffer byte accounting and inode replacement checks.
- Added [Issue #12](https://github.com/jilieryuyi/go-m/issues/12) for root-cause grouping and repair.
- Fixed two confirmed test-only defects in existing WAL test files: shortened an over-limit Unix socket path, and made three inode-replacement tests deterministic by holding the original inode open across unlink/replacement. No assertion was weakened and no production runtime code changed.
- Current main is `2ffc735196fc989a2109b0892175ff28a35743f0`; exact-HEAD Go run `50799457610` is Pending with zero jobs. The two WAL test fixes and all other current-head gates remain unverified.
- Whole-project completion remains **43–53% (central estimate 48%, low confidence)**. This is a diagnostic/validation checkpoint, not a new M-language capability milestone.

## P10-2400 — WAL formatting gate made non-mutating (2026-12-21)

- Replaced temporary formatter bot rewrite/commit/push with strict `gofmt -l` verification over seven WAL recovery files.
- Avoids detached-HEAD push failures and unvalidated follow-up commits. Permissions are read-only and checkout is pinned to triggering SHA.
- Aligns with `docs/QUALITY_GATES.md`: CI verifies formatting; CI does not silently rewrite source.
- Runtime implementation/tests unchanged. Matching-path dispatch and full exact-HEAD gates remain pending.

## P10-2398 rationale correction (2026-12-21)

Earlier notes attributed a possible second formatter run to the formatter bot's own push. This is not established: GitHub generally suppresses workflow runs for pushes authenticated with `GITHUB_TOKEN` (except supported dispatch events). The verified benefit of the path filter is avoiding formatter dispatches on docs-only and unrelated main pushes. The actual formatter script failure is tracked separately under P10-2399.

## P10-2399 — WAL formatter failure correction (2026-12-21)

- Inspected formatter #4 job log (run 50794871673 / job 156754054697): hosted runner was allocated, checkout and Go setup succeeded, then `gofmt` failed with `stat \\: no such file or directory`.
- Found the staging list also omitted the final WAL temp-cleanup test.
- Formatter now uses one Bash array for all seven target files in both gofmt and git add, eliminating fragile continuations and keeping the staged set aligned.
- Checkout is pinned to the triggering `${{ github.sha }}`, preventing queued jobs from operating on a later moving main HEAD.
- CI-only correction; no Runtime source or test change. Actual formatter execution and full quality gates remain pending. Whole-project estimate unchanged at 43–53% (central 48%, low confidence).

## Main checkpoint — P10-2398 temporary formatter dispatch correction (2026-12-21)

- Base main HEAD: `95958c2e8623f1c5519c996a3f6182aebbbcbbe1`.
- Diagnosed that the temporary WAL formatter was triggered on every main push and that its own bot commit triggered another formatter run. This caused documentation-only pushes to enqueue an unrelated job and could produce a redundant second run after formatting.
- Updated the workflow to trigger only when one of its seven target WAL recovery Go files changes, and added a formatter-specific concurrency group that cancels obsolete pending formatter runs.
- No runtime source or tests changed. The workflow correction itself still requires exact-HEAD execution evidence; queued jobs are not passes.
- Current Go run #24982 is Pending with no job records; formatter #12 is Queued. Earlier Go runs were cancelled by subsequent pushes, not failed source tests.
- Whole-project completion remains **43–53% (central estimate 48%, low confidence)**. This is workflow hygiene/validation progress only.
- Next: inspect the resulting exact-main runs, formatter diff and bot follow-up; then execute focused WAL regressions and every required quality gate on one SHA.

## Main checkpoint — P10-2397 WAL recovery CI queue and source review (2026-12-21)

- Current `main` HEAD: `0a93cbde0575c9694da7d8e57e24720c468880dc`.
- Go #24981 (`50795651875`) targets this exact SHA but is Pending with no job records or executed steps. Temporary WAL formatter #11 (`50795651795`) is Queued with one queued job. Neither provides test evidence.
- Reviewed the WAL temp cleanup implementation and existing consolidated regression file: sorted pinned-directory enumeration, descriptor-relative no-follow/nonblocking candidate opens, ENXIO socket skipping, one pinned-directory sync after partial removals, and joined candidate/sync errors are present. No new test file or source edit in this checkpoint.
- Previous Vet compile and formatter command issues have later source corrections, but exact-HEAD confirmation remains open. Focused WAL tests, gofmt, Unit, Vet, Race, all configured Fuzz campaigns, pinned Unicode and runner smoke are not yet verified on one exact SHA.
- Next: inspect the current run as jobs are allocated; accept the formatter result only after its actual completion, remove the temporary workflow afterward, and finish all mandatory gates on the resulting exact HEAD.
- Whole-project completion remains **43–53% (central estimate 48%, low confidence)**. This checkpoint changes validation evidence only and does not increase M-language capability completion.

## Main checkpoint — exact-HEAD Actions dispatch still blocked (2026-12-21)

- Current `main` before this documentation checkpoint: `115728b0ca96d0a3dee2a6edf35386ccb6739cc7`.
- P10-2376 reconciled the remote branch against the prior observed checkpoint: 66 commits ahead, no divergence. The latest Go push workflow #24859 (`50774289444`) targets that exact SHA but remains Pending with zero Jobs and zero check-runs; annotations are unavailable (404).
- Issue #2 remains open; billing/usage/budget, repository/organization Actions policy, and GitHub Support diagnosis are owner-side actions not evidenced as completed. The root cause is still unknown.
- Local shallow clone failed because this environment cannot resolve github.com. No local Go command or exact-HEAD quality gate was run. Pending/cancelled/zero-job workflows are not passes.
- Whole-project progress remains **43–53% (central 48%, low confidence)**. P10-2376 is an infrastructure/validation workstream at 4/7 (57%), not a measure of M-language capability. P10-2362/2363/2367/2368/2370/2371 and Issue #3 remain subject to exact-HEAD validation.
- Next: obtain a real runner/diagnosis without adding duplicate probes, then complete formatting, Unit, Vet, Race, maintained Fuzz, pinned Unicode and focused regressions on one SHA; repair real source failures without weakening gates.

## Main checkpoint — cached-lineage scheduling fix committed; exact-HEAD CI still pending (2026-12-21)

- Lineage-fix source checkpoint HEAD: `071bcaa65875985623798cd8870d8ab2bc855b25`; subsequent planning commits and dispatch follow-ups are recorded below.
- Fixed execution-schedule traversal at reusable cached lineage nodes; a cached intermediate now satisfies that output dependency without scheduling descendants that no other output needs. Shared descendants remain scheduled when independently reachable from another output.
- Focused multi-output regression and cached-only descendant fixture are consolidated in the existing schedule test file. Commits: `b3d3512`, `f15d83a`, `dfaa625`, `071bcaa`; plan/status documentation checkpoint: `edac734`.
- Exact-HEAD Go run #24842 (`50769900341`) is Pending with zero Jobs and no check-run/status records. No workflow step or quality gate has executed; this is an infrastructure/dispatch blocker, not a source-level failure and not a pass.
- P10-2373: 3/6 checkpoints (50%). All mandatory exact-HEAD gates remain open. Continue dispatch diagnosis and source development that is independent of unverified validation; do not claim verification or weaken quality gates.

## Main checkpoint — exact-HEAD Actions dispatch still blocked (2026-12-21)

- Current main before this documentation checkpoint: `ed56fde9d5b80615e8989e9aedd6c54c6d73e828`.
- Go #24836 (`50768316201`) targets this exact HEAD but is Pending with zero jobs; no job has produced executed steps or gate output. Recent runs #24828–#24835 are cancelled/queued/pending, not passing validation.
- Issue #2 remains the active infrastructure blocker. Historical evidence shows jobs failing before runner assignment, but billing/policy/GitHub dispatch root cause is not confirmed. Issue #3's lazy-row implementation and tests remain present but unverified pending real exact-HEAD execution.
- No source change was made in this isolated checkpoint; no local gofmt, Unit, Vet, Race, Fuzz, or Unicode command was run. All mandatory quality gates remain open.
- Whole-project progress unchanged at **43–53% (central estimate 48%, low confidence)**. P10-2372 infrastructure/validation workstream is 3/6 (50%); do not conflate it with whole-project completion.

## Main checkpoint — exact-HEAD Actions dispatch still pending (2026-12-21)

- Current main at this checkpoint: 42fa2e61ff4f986e5bc2ffb05f714983fd270196.
- MatchingRows comparer result validation and its regression test are committed; both existing Go files have canonical gofmt alignment. Temporary formatter workflow removed.
- Go #24834 (`50767182916`) targets this exact HEAD but remains Pending with zero Jobs; no runner/step execution has occurred. Runs #24830–#24833 were cancelled before execution as newer commits superseded them.
- Added an exact-HEAD evidence update to Issue #2, requesting owner-side review of Actions billing/minutes/budget, repository/organization policies, run annotations, and GitHub Support diagnosis. Root cause remains unconfirmed.
- Issue #3 lazy table-constructor accounting remains blocked on reliable quality-gate execution; no speculative runtime change made.
- No exact-HEAD Unit, Vet, Race, Runtime Fuzz, or Unicode pass is claimed. P10-2370 remains 6/7 (86%); P10-2371 remains 2/3 (67%).



P10-2345 — Added a two-frame Equality cleanup regression covering completed diagnostic retention across a later frame's retry. Verifies no callback replay, retained reservation ownership/accounting, diagnostic persistence after recovery, and repeated Close idempotence. Existing test file reused; no production code or new test files. Validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2342 — Added cross-layer Group/nested Equality Close regression: completed diagnostic in one equality child, retryable equality sibling, and independently retryable Group source. Verifies ownership retention, retry isolation, diagnostic persistence, and no cleanup replay. Existing Group lifecycle test file reused; validation pending. Project estimate unchanged (43–53%, central 48%, low confidence).

P10-2341 — Added a state-level Equality Close regression for completed-but-diagnostic and retryable sibling outcomes. Verifies state cleanup accumulator, retained ownership, retry-only behavior, and historical error visibility. Existing test file reused; no production changes. Validation pending; project estimate unchanged (43–53%, central 48%, low confidence).

P10-2340 — Added mixed-outcome Equality cleanup coverage: completed-but-diagnostic left child plus retryable right child. Verifies historical diagnostic retention, ownership detachment, and no replay after retry. Existing test file reused; no production changes. Validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2339 — Completed-diagnostic accumulator now declared and reused in the direct Equality helper regression; reordered imports in the modified Linux WAL process-crash test. No new files or production changes. Validation pending; project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2338 — Repaired three stale Equality helper calls in tests, added a missing errors import to the Linux WAL journal-temp cleanup test, and corrected two process-crash mutation callback parameter types. Existing test files reused; no new files. Validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2337 — Fixed a runtime build error found by CI: three nested Equality cleanup call sites omitted the required completed-diagnostic accumulator argument. All now pass the owning `state.cleanupErr`. Existing Equality cleanup tests reused; validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2336 — Fixed the flaky semantic member-cache expiration regression: replaced a one-nanosecond wall-clock TTL/sleep race with deterministic aging of the existing partition under its mutex, keeping the fresh partition valid for the immediate lookup. Existing semantic expiration test file reused; no production change. Validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2335 — Added explicit-Close recovery coverage for a RightAnti final-tail match-bitmap refund failure. The emitted row's output charge remains caller-owned while Close retries bitmap release after ledger repair. Existing RightAnti tail retry test file reused; no new file or production change. Validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2334 — Added RightAnti final-tail bitmap refund retry coverage; verifies no row re-emission and preserves the detached output charge. Existing test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2333 — Added Join RightOuter final-tail match-bitmap refund retry coverage after the final row commit. Existing lifecycle test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2332 — Added Join right-tail cancellation plus match-tracking refund retry coverage, including independent provisional output cleanup. Existing Join cancellation test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2331 — Added canceled Join build-snapshot refund retry coverage. Existing snapshot reservation transfer test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2330 — Added StreamJoin source Close retry coverage after consumer cancellation. Existing source cancellation test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2329 — Added cancellation cleanup propagation retry coverage for the Join/Filter pipeline. Existing module test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2328 — Added Group/Filter/Project/Distinct cancellation cleanup coverage. Existing module test file reused; validation pending; estimate unchanged at 43–53% (central 48%, low confidence).

P10-2324 — Added repeated-failure explicit-close coverage for the real Group→Filter→Project→Distinct pipeline; two consecutive cleanup failures must remain retryable before the third succeeds. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2323 — Added a real Group→Filter→Project→Distinct explicit-close retry regression with a transient leaf Close error, asserting ownership survives the first failure and subsequent cleanup is idempotent. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2322 — Added multi-attempt leaf cleanup coverage to the existing ExpandList→Group→Distinct chain, requiring ownership retention across two consecutive Close failures before final release. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2321 — Added repeated-root-Close assertions to the Distinct→Group reservation refund-recovery chain, checking detached ownership, one-time leaf cleanup, and zero residual budget. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2320 — Extended cross-context Join→Distinct→Group refund-retry coverage to assert repeated Close after successful repair is idempotent and cannot refund twice or revisit leaf sources. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2319 — Added Join→Filter→Group explicit-close coverage after cancellation, asserting original Join source cleanup occurs exactly once across repeated Group Close. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2318 — Added deeper nested-table Equality cancellation/resume coverage, checking outer and deepest LazyTable factories remain single-shot. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2317 — Added asymmetric nested Equality cleanup retry coverage: a successful sibling must not be closed again when its peer needs a retry. This complements P10-2316's dual-failure case. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2316 — Added transient dual-child nested Equality cleanup failure/retry coverage using the existing Group test fixture. The regression checks error aggregation, successful cleanup retry, factory stability, and final Close idempotence. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2315 — Added right-side nested Equality cancellation coverage to complement the left-side and post-Close cancellation boundaries. Retry must preserve the asymmetric cursor frontier and avoid factory/cleanup replay. Existing module test file reused; no production changes. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2314 — Added regression for cancellation triggered by nested Equality iterator cleanup after the comparison result is complete but before Group commits it. Retry must consume cached equality exactly once without reopening lazy factories or replaying iterator cleanup. Existing module test file reused; no production changes. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2313 — Added coverage for an already-canceled Next with simultaneous Group and nested Equality reservations. Verifies cancellation wins before either ownership transfer, source remains untouched, and Close releases both origin-owned reservations. Existing test file reused; no production code changes. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2312 — Added combined dual-failure coverage: Group destination refund mismatch plus retryable nested Equality child cleanup after partial transfer. Asserts both owners survive first Close, both reservations release after accounting repair, attempt-local child failure clears, historical Group refund diagnostic persists, and source Close is not replayed. Existing test file reused; no production changes. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2311 — Added combined partial-handoff and nested Equality child cleanup retry coverage. The Group token releases from the destination on first Close; Equality token remains attached to origin until the child retry completes. Reuses existing Group/Equality test file and existing Equality cleanup fixture; no production change or new test file. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2310 — Added direct-Close coverage after a partial Group/Equality reservation handoff. The Group token belongs to the destination while Equality remains with the origin; Close must release both and remain idempotent. Existing test file reused; no production change or new test file. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2309 — Corrected the partial Group/Equality handoff fixture to include both active and candidate key-vector retained bytes (96-byte Group token) before testing the independent Equality frame transfer failure. Existing Group Equality test file reused; no production change or new test file. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2308 — Added partial ownership-handoff coverage across a Group retained checkpoint and its independent nested Equality frame reservation. The first destination accepts only the outer token; a later context accepts both, and final publication refunds both. Existing Group Equality test file reused; no production change or new test file. Validation pending; whole-project estimate unchanged at 43–53% (central 48%, low confidence).

P10-2307 — Added a combined Group/Equality cleanup regression: a completed nested Equality Close diagnostic must survive independently while Group retained-reservation refund retries. Existing Group nested-key Equality test file reused; no production change or new test file. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2306 — Added candidate-key refund abandonment coverage to the existing Group candidate-key test file. Failed Next refund followed by failed Close must retain ownership; after ledger repair Close releases the token without replaying source cleanup. Validation pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2305 — Added a Group retained-reservation lifecycle regression for failed transfer followed by failed Close and later successful cleanup after source-ledger repair. The test stays in the existing transfer test file; no production change or new test file. Validation remains pending; overall estimate unchanged at 43–53% (central 48%, low confidence).

P10-2304 — Keep failed Group reservation transfers retryable

Fixed transfer-error classification to preserve the retained checkpoint and permit retry after source-ledger repair; strengthened the existing transfer regression.

P10-2303 — Retry Group reservation transfer after source-ledger mismatch

Added a regression to the existing Group reservation-transfer test file, checking atomic failure and retry after source-accounting repair.

P10-2302 — Preserve terminal diagnostics across Close-to-Next retries

Extended the existing completed-group refund retry test to cover diagnostic stability through Close recovery followed by Next, and source cleanup idempotency.

P10-2301 — Cover completed-group partial reservation refund failure

Added focused coverage for clearActiveGroup's failed partial refund and subsequent Close recovery. The test checks exact token ownership, stable cleanup diagnostics, and one-time source Close.

P10-2300 — Preserve Group reservation refund diagnostics after retry

Group Close now retains the first failed reservation refund diagnostic after a later successful release, while dropping the released reservation handle. The existing retry test also checks repeated Close stability and source idempotency.

P10-2299 — Preserve cleanup diagnostics across Equality frames

Added multi-frame coverage for a completed nested cursor panic followed by independent retry of a later Equality frame and Group source. Includes two-frame reservation accounting and terminal Close idempotency. Kept in the existing Group retry test file.

P10-2298 — Preserve completed Equality sibling cleanup diagnostics

Fixed a real lifecycle diagnostic-loss path: a completed nested Equality cursor Close panic could be lost when the sibling cursor remained pending and the Equality owner had to be retried. Completed child diagnostics are now cached in the Equality state independently from retryable sibling failures. Added one combined Group regression in the existing Group retry test file; no new test file.

P10-2297 — Group nested Equality Close-panic isolation

Added a Group/Equality regression covering a nested cursor Close panic alongside an independently retryable Group source. It verifies completed-panic diagnostics are cached, panicking cleanup is not replayed, and reservation release remains independent. The test is in the existing Group close retry test file; no production change or new test file was needed.

P10-2296 — Group nested Equality cleanup-state panic recovery

Added a focused Group/Equality lifecycle regression for a nested cursor cleanup-state probe panic, composed with an independently retrying Group source and separate Group/nested Equality reservations. The test remains in the existing Group retry test file. This extends coverage of nested ownership propagation without changing production behavior or increasing the whole-project conformance estimate.

P10-2295 — Join cleanup-state probe panic recovery

Added targeted Join lifecycle regressions for a panic in an optional child cleanup-state probe, including composition with an independent output-reservation refund failure. This strengthens resource-ownership and retry diagnostics coverage without adding a new test file or changing production behavior. It does not justify increasing the whole-project compatibility estimate: retain 43–53% (central 48%, low confidence) until broad conformance evidence and the complete exact-HEAD validation matrix are available.

P10-2204 — Generic unification shape walker cycle guard

Fixed `genericUnificationCallbackShapePath` to track active type-pointer pairs and skip revisited pairs, preventing infinite recursion on recursive record/list generic graphs. The semantic test suite now completes in about 11 seconds. Local validation: `gofmt -w`, `go test ./semantic/ -count=1 -timeout 90s` passed, `go test -race ./semantic/ -count=1 -timeout 120s` passed, `go vet ./...` passed. `runtime` package still has pre-existing failures confirmed on clean HEAD. Whole-project estimate remains 43–53% (central 48%, low confidence).

P10-2201 — Remove redundant SelectColumns and RemoveRows snapshots

`Table.SelectColumns` and the M `Table.RemoveRows` adapter now validate and retain the immutable table payload directly rather than calling `Value.Table()` and deep-copying all source rows before creating lazy plans. Their locally created lazy results are transferred with `tableValueOwned`. Added pointer-identity regression tests for both operators. Connector-provided SelectColumns results continue to use the defensive `TableValue` path because their ownership contract is distinct. Source review only; automated tests have not been confirmed as executed.

P10-2200 — Remove redundant Table.Combine snapshots

`Table.Combine` now reads each validated immutable Table payload directly instead of calling `Value.Table()`, which deep-copied every input table before the lazy operator consumed it. Malformed KindTable values with nil payloads are rejected explicitly. Both the empty eager result and the newly constructed lazy result are returned with `tableValueOwned`, avoiding an unnecessary clone of locally created results. Added ownership regression coverage asserting that Combine plan sources retain the exact Value payload pointers, plus malformed-payload rejection. Source review only; automated tests have not been confirmed as executed.

P10-2199 — Transfer ownership of newly built Expand plans

The three Expand adapters now return freshly constructed lazy result tables through `tableValueOwned` rather than `TableValue`. The latter creates a detached table clone, redundantly cloning the just-created output schema and lazy-plan metadata (including lineage and plan source slices). These result tables are local to the adapter and have no other owner, so ownership transfer is safe. Combined with P10-2197, Expand plan construction no longer clones either the full input rows or its own newly built output plan. Source review only; automated tests have not been confirmed as executed.

P10-2198 — Harden malformed nested-table expansion

Added a regression for a nested value tagged as Table but missing its underlying payload. `Table.ExpandTableColumn` must now return a descriptive iterator error rather than dereferencing a nil table or panicking. The check exercises deferred lazy execution (planning succeeds; materialization rejects the malformed nested value). Source review only; Go test execution remains unconfirmed because Actions runner jobs have no step/log records.

P10-2197 — Eliminate whole-table clones in Expand operators

The standard-library adapters for `Table.ExpandTableColumn`, `Table.ExpandListColumn`, and `Table.ExpandRecordColumn` now retain the immutable table payload already held by the input Value instead of calling `Value.Table()` and cloning all materialized source rows during lazy-plan construction. The nested-table expansion iterator likewise reads the nested table payload directly before opening its iterator, with a defensive nil-payload check. Added a regression asserting all three expansion plans retain the exact input payload. This is an ownership/performance correction; no test execution is claimed.

P10-2196 — Remove whole-table clones from schema metadata helpers

`Table.ColumnNames`, `Table.HasColumns`, and `Table.ColumnsOfType` now read the immutable schema on the table payload held by the input Value rather than calling `Value.Table()`. That accessor intentionally returns a detached deep clone, including materialized rows, which was wasteful and occurred before these operations could enforce their output budgets. The helpers validate a missing table payload defensively. Added coverage for ColumnNames not opening a lazy source and for malformed table Values across schema-only entry points. Source review only; automated Go validation is still unconfirmed.

P10-2195 — Eliminate unbudgeted Table.Schema source/result clones

The schema-only path now reads the immutable source table held by the input Value directly instead of calling `Value.Table()`, which deep-cloned the entire source table (including row storage) before any schema budget admission. The newly constructed result is transferred with `tableValueOwned` rather than cloned again through `TableValue`. Together with P10-2194's pre-allocation staging reservation, this removes two avoidable whole-table copies from `Table.Schema`. Existing end-to-end schema tests cover result shape and ensure the lazy source iterator is not opened. Source review only; Go test, race, vet, fuzz, and Unicode validation are not confirmed.

P10-2194 — Budget Table.Schema intermediate row construction

`Table.Schema` now reserves its eager row slots and per-row record working set before allocating them. This closes a gap where the detached input-schema snapshot was budgeted, but the temporary `[]Value` and per-column `RecordField` staging could be allocated before the result table constructor charged retained output. The implementation also transfers freshly built field slices through `recordValueOwned` instead of making an unnecessary second field-slice copy, and now propagates record construction errors rather than discarding them. Added a constrained-budget rollback regression. Source-reviewed only; Go tests, race, vet, fuzz, and Unicode checks remain unverified.

P10-2193 — Make nullable column conversion depth-independent

Changed `supportedColumnConversionType` and `convertColumnValueWithContext` to unwrap nullable type wrappers iteratively instead of recursively. This protects host-supplied semantic types with unusually deep nullable nesting from consuming the Go call stack, while preserving null acceptance and rejecting malformed nullable nodes without an underlying item. Added a 20,000-layer regression covering support detection, numeric conversion, null passthrough, and malformed input. Source-reviewed only; Go tests, race, vet, fuzz, and Unicode validation remain unverified until a runner actually executes them.

P10-2192 — Preserve primitive schema kind through nested nullable wrappers

Hardened `schemaKind` for public host-supplied semantic types. The canonical nullable constructor flattens wrappers, but callers can construct nested `semantic.Type` values directly; the previous one-level unwrap reported such a nullable primitive as `Any`. The implementation now unwraps nullable layers iteratively, preserves the underlying primitive kind, and treats a malformed nullable node with a missing item as nullable Any. Added focused regressions for both cases. Source-reviewed only; no Go compiler or test execution is claimed while Actions runner allocation remains unavailable.

P10-2191 — Cover Table.ColumnsOfType request edge semantics

Added focused regression cases for repeated requested types, an empty requested-type list, and rejection of non-type request values. Repeated requested types must not duplicate matching schema columns; an empty request returns an empty list; invalid request members remain errors. This complements the recent exact-output-budget and cancellation tests. Source and test changes are committed, but they are **not verified**: the latest push workflow has five jobs failing before runner execution (runner_id=0, no steps), so no Go tests, race detector, vet, fuzz, or Unicode validation have run.

P10-2190 — Budget Table.ColumnsOfType output and remove lookup-map growth

Reworked `Table.ColumnsOfType` to validate requested type values, count matching schema columns, reserve the exact retained result-slice budget, and then fill a fixed-size owned output slice. It no longer builds an unbudgeted target map or grows an unbudgeted result slice. Cancellation is checked before materializing requested types and during both schema passes. Added exact/one-byte-short budget and pre-canceled-context tests. The budget assertions account for the requested-type list snapshot separately from the returned name list. The changes are source-reviewed only; they have not been compiled or executed because the current Actions run is queued and previous runs failed before runner allocation.

P10-2189 — Remove unbudgeted lookup allocation from Table.HasColumns

Reworked `Table.HasColumns` to avoid building a temporary Go map over the resident table schema. It now performs direct name comparisons, checks host cancellation before scanning and during both loops, and preserves empty-request/repeated-name/missing-name semantics. Added regression coverage for already-canceled contexts and those request edge cases. This trades a temporary map allocation for O(requested names × schema columns) comparisons; it is appropriate for this metadata-only check but may be slower for very wide schemas. No test execution is claimed: GitHub Actions has continued to fail before allocating runners.

P10-2188 — Budget Table.ColumnNames result storage

Moved the `Table.ColumnNames` standard-library adapter into a context-aware helper. It now checks cancellation, reserves the retained `Value` slice before allocation, reads only declared schema metadata (without opening table rows), and transfers the completed slice directly into the result list instead of routing through `ListValue` and an extra copy. Added exact-budget and one-byte-short regression coverage. This is a source-level implementation and test addition; **the tests have not been executed**. The current Actions environment still fails before runner allocation, so no compile, unit, race, vet, fuzz, or Unicode pass is claimed.

P10-2187 — Repair Record.FieldNames standard-library argument forwarding

A focused call-site audit found that the helper signature had been changed to accept the full `[]Value` argument list, but the standard-library adapter still passed only `a[0]`. Corrected the adapter to pass `a`, matching the helper contract and preserving the adapter's ownership transfer into `listValueOwned`. This was a statically identified compile-time/API mismatch. It has **not** been confirmed by a Go compiler or test run: GitHub Actions continues to fail before runner allocation, and no local checkout is available. The full test and static-analysis gate remains mandatory.

P10-2186 — Synchronize FieldNames budget test with the corrected helper contract

Follow-up review found one stale assertion in `TestRecordFieldNamesReservesOutputBeforeAllocation`: after `recordFieldNames` was changed to return `[]Value`, the test still treated its result as a `Value` and called `.List()`. Updated the test to inspect the returned slice directly while preserving the one-byte-short rejection, zero-partial-charge, exact-budget acceptance, field ordering, and non-forcing assertions. This is a test-source consistency repair, **not a test pass**. The push-triggered run for this exact commit again failed all five jobs before runner allocation (`runner_id=0`, empty step arrays). Neither unit tests nor race/vet/fuzz/Unicode checks ran. The validation gate remains open.

P10-2185 — Repair Record.FieldNames result contract and ownership

Corrected an internal API mismatch: `recordFieldNames` now returns the `[]Value` slice expected by its direct conformance tests and callers, rather than wrapping it as a `Value` prematurely. The standard-library registration now transfers that already-budgeted slice directly into the returned list, removing an unnecessary second allocation/copy. Existing coverage checks declaration order, lazy-field non-forcing, byte-budget rejection without partial charge, and the M-source `Record.FieldNames` surface. The change is committed, but its tests are **not executed**: the exact-HEAD Actions run still failed before runner allocation (`runner_id=0`, no steps), and local GitHub DNS remains unavailable. No test pass is claimed; overall capability estimate remains **43–53% (central 48%, low confidence)**.

P10-2184 — Independent validation attempt and rerun outcome

Retried all failed jobs from run 48724646057 (attempt 2). All five jobs failed again in about three seconds with `runner_id=0`, blank runner names, and empty step arrays. The workflow YAML was inspected: jobs use the standard `ubuntu-latest` hosted runner and have ordinary steps; there is no repository-level custom runner label in this workflow. This still does not prove the cause (account billing/Actions policy/service allocation must be checked in repository settings by an authorized owner).

An independent local validation attempt was also made. The execution environment has Go 1.23.2 and Git 2.47.3, but `git clone https://github.com/jilieryuyi/go-m.git` failed before checkout because DNS resolution for `github.com` is unavailable (`Could not resolve host`). Consequently the local environment did not obtain the source tree and did not execute any Go tests. No test, race, vet, fuzz, or Unicode result is claimed. The mandatory quality gate remains: run the full validation matrix against the exact candidate commit and fix every failure before marking it complete.

P10-2183 — Reconfirmed runner allocation failure after checkpoint commit

The push-triggered run for checkpoint commit `c12e2cf5194877e8260b9a5a272e53418632a842` (run 48724646057) reproduced the same failure: all five jobs completed as failures in approximately two seconds, each with `runner_id=0`, empty `runner_name`, and `steps=[]`. This confirms that the workflow did not reach any declared step; it does not identify the underlying GitHub-hosted runner service cause. Unit tests, race detector, vet, fuzz campaigns, and Unicode validation remain **not executed**, not passed. No runtime code change is accepted on the basis of this run.

P10-2182 — Exact-HEAD runner allocation failure checkpoint

Inspected the exact HEAD `30ae7a609ddce7016abbf0ec640e74f4aa8353e2` Actions run (run 48724432240). All five jobs (unit tests, runner/artifact smoke, fuzz, Unicode validation, and static analysis/race) ended in failure with empty job-step lists. Job-log retrieval returned Azure `BlobNotFound`; there is no step output or test report. This is consistent with failure before runner steps, but the precise platform cause is not proven. Therefore no Go test, race, vet, fuzz, or Unicode check is counted as executed or passed. The latest changes remain unvalidated. No compatibility percentage increase is claimed; whole-project estimate remains **43–53% (central estimate 48%, low confidence)**. Next gate: obtain a workflow run that allocates a runner and exposes steps/logs, then execute the complete validation matrix before accepting further runtime changes.

P10-2181 — Account for distinct scalar key payloads

Corrected CountDistinct accumulator retained-byte accounting so long scalar text keys contribute their encoded payload length to the working-set estimate. Added regression coverage. This improves resource-budget correctness but does not change the overall compatibility estimate: 43–53% (central 48%, low confidence) pending broad validation.

P10-2180 — Exact numeric equality in incremental distinct aggregation

Added exact-rational distinct-key conformance coverage across equivalent numeric spellings, a distinct rational, text-vs-number, and duplicate null. No runtime feature completion is claimed; overall estimate remains 43–53% (central 48%, low confidence) until broader M compatibility and real test execution are established.

P10-2179 — Release lineage test barriers on every exit path

Hardened both barrier-based lineage concurrency tests so early timeout/failure paths release waiting workers and do not leak goroutines. This is test reliability work only; overall estimate remains 43–53% (central 48%, low confidence).

P10-2178 — Deterministic lineage concurrency-bound regression

The execution-engine concurrency-bound regression now synchronizes the first two concurrent evaluator starts rather than relying on a 10 ms scheduling window. This strengthens regression reliability but adds no runtime capability; overall estimate remains 43–53% (central 48%, low confidence).

P10-2177 — Deterministic concurrent lineage failure selection

The lineage concurrent-failure regression now uses explicit synchronization rather than a sleep to establish that both evaluators have started before release. This improves test determinism but does not add runtime capability. Whole-project estimate remains 43–53% (central estimate 48%, low confidence). All validation remains pending until a runner executes the checks.

P10-2176 — Harden deterministic lineage failure-order regression

Hardened the parallel lineage failure-order regression with a bounded sibling-start wait and a settling interval before the schedule-first evaluator returns. Test-only; capability coverage and the whole-project estimate remain unchanged at 43–53% (central estimate 48%, low confidence). Validation is pending because GitHub Actions jobs have runner_id=0, no runner name, and no steps.

## P10-2175 — Exact-HEAD CI artifact diagnosis

Inspected the second attempt for P10-2174. All five jobs failed without step records; individual step/log retrieval returned `BlobNotFound`. No test-stage result is available, so no validation pass or failure is inferred. This is validation-infrastructure investigation only and does not change capability coverage. Whole-project estimate remains **43–53% (central estimate 48%, low confidence)**.

## P10-2174 — Deterministic parallel lineage failure selection

Added a regression that deliberately reverses evaluator completion order within a parallel stage and verifies error selection remains deterministic in schedule order. It also asserts failed-stage atomicity and execution statistics. This strengthens runtime reliability evidence but does not increase M-language feature coverage. Whole-project estimate remains **43–53% (central estimate 48%, low confidence)**. The test is committed but unexecuted; exact-HEAD CI validation remains open.

## P10-1944 — DuplicateColumn staging reservation rollback

Hardened Table.DuplicateColumn's temporary schema-snapshot reservation cleanup: deferred refund failures now join the operation error and preserve the reservation token. Added failure-path rollback and successful-path retained-byte accounting tests. This closes one concrete cleanup gap but does not materially change broad language/API conformance. Whole-project estimate remains **43–53% (central estimate 48%, low confidence)**; the estimate is not increased because validation remains unavailable and this is a narrow lifecycle correction. Details: docs/P10-1944.md.

## P10-1711 — Source-index signature cache access-pattern benchmark

Added a steady-state benchmark comparing prepared source-index signature caching with uncached reads for hot-index and round-robin access across five candidate counts (16–4096). Candidate construction and cache warm-up are excluded from timing. No production policy changed and no performance gain is claimed. CI execution remains unverified because the latest Actions run failed before runner steps. Whole-project estimate remains **43–53% (central estimate 48%, low confidence)**; benchmark-only work does not justify a capability-completion increase.

## P10-1710 — Join signature workspace differential coverage

Added deterministic randomized differential coverage across 512 generated DP-state shapes and reverse map insertion order. This strengthens correctness evidence for the existing reusable signature workspace but does not change whole-project capability coverage. Whole-project estimate remains **43–53% (central estimate 48%, low confidence)** from the last capability-weighted baseline; no percentage increase is claimed for test-only coverage. Execution remains unverified while Actions jobs fail before runner allocation.

## P10-1700 — Runtime standard-library correctness checkpoint

Fixed nullable-record behavior for `Record.FieldOrDefault` and added M-source regression coverage. The milestone is implemented and documented; Go execution remains unverified.

### Whole-project progress estimate

**Estimated completion: 43–53% (central estimate 48%, low confidence).** This is a capability-weighted engineering estimate, not a count of implemented APIs or commits. It reflects substantial existing parser/evaluator/List/Record/Table/host foundations, while full M specification conformance, broad standard-library parity, cross-host compatibility, and release hardening remain incomplete. The range is deliberately wide because there is not yet a complete machine-checked acceptance inventory.

| Capability area | Weight | Estimated completion |
|---|---:|---:|
| Lexer and tokenization | 10% | 70% |
| AST and grammar/parser | 10% | 55% |
| Semantic analysis and types | 10% | 45% |
| Evaluator, values, lazy runtime | 20% | 60% |
| Standard library | 15% | 40% |
| Table/query engine | 15% | 55% |
| Specification compatibility/conformance | 10% | 15% |
| Host integration | 5% | 45% |
| Release and validation hardening | 5% | 20% |

These per-area figures are provisional estimates based on repository structure and recent implementation records. They must be replaced by a traceable feature-by-feature conformance inventory before being treated as a reliable progress measurement.

### Current workstream

Runtime and standard-library semantic compatibility. P10-1700 is complete as a code/documentation batch; its test execution gate is still open. Next work should continue through M source-level behavior, with particular attention to record/list/table composition and specification-defined error/laziness behavior.

## P10-1375 — Selected Join lineage validation

Extended Explain report validation to require a complete selected lineage,
contiguous ordinals, unique signatures and relation indexes, matching relation
names, exact path prefixes, and valid predicates connecting each added
relation to the prior prefix. Added mutation-based regression tests. This
checks report structure and input references, not independent cost
recalculation. Tests not yet executed locally. Details: `docs/P10-1375.md`.

## P10-1374 — Join Explain ancestry identity validation

Strengthened Explain validation: the final retained parent ancestry step
must match the immediate parent's signature and estimated rows/work; retained
Pareto dominator ancestry must stay inside the candidate relation subset and
must not repeat relation indexes. Added mutation-based regression tests for
both invariants. No optimizer or schema behavior changes. Tests not yet
executed locally. Details: `docs/P10-1374.md`.

## P10-1373 — Join Frontier Explain semantic validation

Added opt-in `ValidateJoinOrderFrontierExplainReport` to validate bounded
Explain reports against their source relations and predicates. It checks
candidate parent prefixes, retained ancestry, predicate connectivity,
retention counters, rejection reasons, and strict Pareto estimate dominance.
No optimizer selection or Explain schema changes. Tests are committed but
not yet executed locally. Details: `docs/P10-1373.md`.

## P10-1372 — Complete decision graph self-edge regression coverage

Expanded builder regression coverage to all five edge kinds: selected path,
candidate ancestry, candidate parent, dominator ancestry, and Pareto
dominance. Every case verifies one omitted self-edge, valid builder output,
and no emitted self-reference. No schema or optimizer behavior changes.
Tests are committed but not locally executed. Details: `docs/P10-1372.md`.

## P10-1371 — Join decision graph self-edge regression

Fixed a builder/validator contract gap: repeated signatures in lineage or
ancestry no longer produce self-referential edges. Such edges are omitted and
counted in `OmittedEdges`; external self-loop graphs remain invalid. Added
regression tests for analyzer rejection and builder validity. Tests remain
unverified pending CI. Details: `docs/P10-1371.md`.

## P10-1370 — Join decision graph self-edge validation

The public graph validator now rejects self-referential edges across all
relationship kinds. Added malformed-input coverage; schema and builder output
remain unchanged. Tests are committed but unverified because CI logs remain
unavailable. Details: `docs/P10-1370.md`.

## P10-1369 — Join Frontier graph concentration metrics

Added largest weak-component size and maximum in/out degree to decision-graph
statistics. Self-loops contribute to both degree maxima. Extended tests for
component concentration and degree semantics. CI logs remain unavailable;
tests are committed but unverified. Details: `docs/P10-1369.md`.

## P10-1368 — Join Frontier graph component and cycle diagnostics

Extended decision-graph analysis with weakly connected component counts and
directed DFS back-edge counts (not distinct mathematical cycle counts). The
analyzer remains opt-in and non-mutating, with O(V+E) traversals. Added tests
for disconnected components, directed cycles, isolated nodes, and self-loops.
CI jobs failed, but their logs were unavailable. Details: `docs/P10-1368.md`.

## P10-1367 — Join Frontier decision graph structural analysis

Added opt-in `AnalyzeJoinOrderFrontierDecisionGraph`. It validates the
schema-v1 graph before reporting node/edge totals, root/leaf/isolated node
counts, edge-kind counts, and omitted-item counters. The analysis is
non-mutating and does not change the graph schema or optimizer hot path.
Tests cover topology, edge categories, truncation metadata, and invalid
input. Go execution validation remains unverified because the previous
Actions log download returned BlobNotFound. Details: `docs/P10-1367.md`.

## P10-1365 — Join Frontier decision graph

Unified Explain schema v2 now carries a deterministic graph that merges
selected DP lineage, rejected-candidate ancestry, Pareto dominator ancestry,
and Top-K generation paths. Nodes deduplicate by stable state signature;
typed directed edges distinguish selected path, candidate ancestry,
dominator ancestry, candidate generation, and Pareto dominance. Graph size
is capped at 4,096 nodes and 8,192 edges with unique omitted-item and ancestry-depth counters. Legacy
schema-v1 APIs remain unchanged. Added graph connectivity, determinism, and
node-budget tests. Details: `docs/P10-1365.md`. Go execution validation
remains unverified because Actions job steps are not exposed.

## P10-1364 — Bounded rejected-candidate ancestry

Added ordered ancestry snapshots for rejected Join candidates and their actual
Pareto dominators. Each path is capped at eight steps with omitted-depth
accounting; the 256-record decision budget remains unchanged. Ancestry is
materialized only for retained diagnostic records and unified Explain deep
copies nested predicate slices. Tests cover ordering, identity, estimates,
dominator linkage, and truncation. Actions exposed no job steps and log
downloads returned BlobNotFound, so Go execution validation remains pending.
Details: `docs/P10-1364.md`.

## P10-1363 — Candidate rejection source lineage

Enriched bounded Frontier rejection decisions with their generating parent
state, relation-order prefix, added relation, connecting predicate indexes,
and parent estimates. Capacity rejections include deterministic rank and
retention budget; Pareto decisions retain the actual dominance witness. The
256-decision hard cap remains, and unified Explain deep-copies the new slices.
Tests cover ancestry, predicate connectivity, and capacity semantics. See
`docs/P10-1363.md`. Go execution validation remains pending runner availability.

## P10-1362 — Selected Join DP lineage

Added immutable parent-linked DP lineage for diagnostic optimizer runs. The
unified Explain report now exposes the final selected path, including each
added relation, connecting predicate indexes, relation-order prefix, estimated
rows, and cumulative work. Normal optimizer runs do not allocate lineage
nodes. Integration assertions validate path/order/predicate consistency.
See `docs/P10-1362.md`. Go test execution is pending runner availability.

## P10-1361 — Unified Join optimizer Explain (schema v2)

Added `BuildJoinOrderExplainReportWithFrontier` and
`ExplainJoinOrderWithFrontierJSON`. The new schema-v2 report combines the
selected optimizer plan, stage cardinality/evidence, feedback diagnostics,
frontier budget decisions, and bounded candidate rejection records. Existing
schema-v1 APIs remain compatible. Added integration, stable JSON, round-trip,
and invalid-feedback tests. Full Go execution validation is pending runner
availability. See `docs/P10-1361.md`.

## P10-1360 — Bounded candidate-level Frontier explanations

Added individual candidate-level removal records at the real DP Pareto and
Top-K boundaries. Pareto removals include a deterministic dominance witness;
capacity removals distinguish rank cutoff from reservation displacement.
Records include stable signature, relation order, rows/work, and reason, and
are sorted deterministically. A hard 256-record cap bounds memory and omitted
records are counted. Tests were authored; Go execution validation remains
unverified. See `docs/P10-1360.md`.

## P10-1359 — Pareto frontier decision diagnostics

Instrumented the real Join DP path to distinguish dominance pruning from
capacity truncation. Added a versioned report API that returns the exact
selected plan plus per-subset retention decisions, budgets, candidate counts,
work spreads, and boundary gaps. Candidate identities are not fabricated:
the existing Top-K implementation discards them, so individual candidate
reasons remain a follow-up. Tests were added; Go execution validation remains
unverified. See `docs/P10-1359.md`.

## P10-1358 — Join optimizer explain projection

Added a typed, versioned explain report that joins the logical table plan,
selected optimizer plan, per-stage cardinality evidence/coverage, and exact
prefix feedback diagnostics. The report includes stable fingerprints, relation
order, estimated work, heuristic/fallback metadata, and a deterministic JSON
serializer. Returned plan data is detached; the API does not run or alter
optimization. Tests were authored; Go execution validation remains unverified.
See `docs/P10-1358.md`.

## P10-1357 — Explainable planner diagnostics for Join stage feedback

Added a side-effect-free diagnostic projection from feedback evidence onto an
explicit candidate plan. It classifies exact matches as applicable, decayed,
zero-weight, expired, unknown-time, or future-time, and separates unmatched
fingerprints. Each record carries age, stage ordinal, and original/effective
weights; summary counters are deterministic and mutually exclusive. This is a
what-would-apply projection, not a claim about historical execution. Tests were
authored; Go execution validation remains unverified. See `docs/P10-1357.md`.

## P10-1356 — Deterministic batch Join feedback quality assessment

Added a side-effect-free batch API for stage feedback quality. Per-stage assessments
are returned in stable fingerprint order with machine-readable rejection reasons
and aggregate counts by reason. Duplicate stage fingerprints and malformed
entries fail explicitly; the input batch is not mutated. This adds diagnostics
only and does not change planner acceptance or defaults. Tests were authored but
Go execution, race, vet, and benchmark validation remain unverified.
See `docs/P10-1356.md`.

## P10-1319 — Include summary construction in Pareto benchmark comparisons

Extended cached-summary benchmarks with a per-comparison summary-construction
variant, allowing cached, uncached-reordered, and recomputed-summary costs to
be compared. Added explicit differential coverage for tiny, wide, and many
narrow Histogram layouts; each case must reach a positive dominance result.
No Go tests or benchmarks have been executed successfully in this run; CI
continues to provide no step-level failure diagnostics. See `docs/P10-1319.md`.

## P10-1318 — Reuse per-candidate Pareto comparison summaries

Added immutable per-candidate structural summaries for Distinct,
MaxFrequency, and nested Histogram bucket counts. Ordinary and partitioned
incremental pruning retain summaries alongside their frontier slices and
order exact checks by estimated traversal work. Summaries never establish
dominance; exact key/value checks remain authoritative. Added exhaustive
256×256 ordered-pair differential coverage, nested-bucket accounting tests,
and cached-vs-uncached benchmarks across four data shapes. CI jobs continue
to fail without step details; local Go tests/benchmarks remain unverified.
See `docs/P10-1318.md`.

## P10-1317 — Benchmark dominance checks across statistics shapes

Added shape-specific dominance benchmarks for distinct-heavy, max-frequency-
heavy, many-histogram, and few-wide-histogram states. A companion test checks
that both reordered and measured-reference predicates actually traverse the
statistics and agree on dominance. No cached summary fields were introduced;
benchmark evidence is needed before accepting their memory/lifecycle cost.
CI remains unverified due to runner failures before job steps. See
`docs/P10-1317.md`.

## P10-1316 follow-up — Keep reordered checks allocation-conscious

Refactored the staged map comparisons into small standalone helpers instead
of capturing closures. The comparison order and exact semantics are
unchanged; the change avoids closure state in the hot comparison path.

## P10-1316 — Order dominance checks by statistics-map width

The experimental dominance predicate now checks the smallest top-level
statistics map first, allowing cheap shape mismatches to reject candidates
before larger map traversals. Exact scalar, key, and value checks remain
mandatory; the production measured predicate is unchanged. Added a
deterministic 256-state all-pairs equivalence test against that measured
predicate. CI remains unverified because Actions fails before job steps.
Details: `docs/P10-1316.md`.

## P10-1315 — Remove temporary map from Incremental Pareto pruning

Incremental now keeps its Pareto frontier as an ordered key slice and removes
rejected candidates from the original map after scanning the complete input.
This eliminates its temporary frontier map and copy-back pass. The large
frontier benchmark now compares Incremental as well, at 1,024–4,096
candidates. Production batch pruning remains unchanged. CI is still
unverified because Actions fails before job steps are recorded. See
`docs/P10-1315.md`.

## P10-1314 — Remove temporary maps from partitioned incremental pruning

Partitioned Incremental now uses an ordered frontier-key slice and deletes
rejected candidates in place after each group, removing per-group frontier
maps, the global retained-state map, and the final copy-back pass. Added
large-frontier allocation benchmarks at 1,024, 2,048, and 4,096 candidates.
The production batch algorithm remains unchanged. CI remains unverified due
to jobs failing before step execution. Details: `docs/P10-1314.md`.

## P10-1313 — Avoid grouping overhead for small Pareto frontiers

Adaptive dispatch now selects Pairwise immediately below the existing size
threshold, avoiding unnecessary compatibility fingerprints and group
allocations. Larger frontiers build compatibility groups once and reuse them.
Production pruning and thresholds remain unchanged. CI runner failure remains
unresolved. Details: `docs/P10-1313.md`.

## P10-1312 — Reuse compatibility groups in adaptive Pareto dispatch

Adaptive dispatch now fingerprints candidate statistics once and reuses the
deterministically ordered compatibility groups in Partitioned Incremental
pruning, eliminating a redundant full grouping pass. Standalone grouping and
group-count paths share the same builder. Added membership, determinism,
group-count, and Pairwise-oracle tests. Production pruning remains unchanged.
CI pending. Details: `docs/P10-1312.md`.

## P10-1311 — Differentially verify every Pareto pruning strategy

Added 300 deterministic generated differential cases comparing Incremental,
Partitioned Incremental, and Adaptive with the Pairwise oracle. Small value
domains intentionally create ties and duplicate states; nil/empty histograms
and lineage flags are covered. Test-only change; no production strategy or
threshold change. CI status remains unresolved because Actions jobs expose no
step logs. Details: `docs/P10-1311.md`.

## P10-1270 — Stratify adaptive Join budgets by topology

The seeded graph experiment now combines sparse/dense edge-count bands with
maximum-degree topology labels (low-degree, hub, distributed). Group summaries
include mean maximum degree and cycle rank alongside budget expansion,
cutoff-gap benefit, and completed-plan Regret outcomes; DP-stage breakdowns
remain available inside each represented group. These coarse descriptors and
16 seeds are descriptive only, not a complete topology taxonomy or grounds
for changing production policy. CI pending. Details: `docs/P10-1270.md`.

## P10-1269 — Compare adaptive Join budgets across graph densities

The 16 seeded connected graphs are now partitioned into sparse (at most eight
edges) and dense (more than eight) groups. Group and density-by-DP-stage
summaries compare expansion events/slots, cutoff-gap narrowing and gap benefit
per slot, plus complete-plan Regret outcomes against fixed capacity. Logs are
deterministically ordered and classification invariants cover density/stage
groups. This coarse six-relation edge-count split is descriptive only; it
does not control topology, skew, or selectivity. No production policy/default
change. CI pending. Details: `docs/P10-1269.md`.

## P10-1268 — Quantify stage-level adaptive budget efficiency

Per-stage adaptive frontier summaries now include total cutoff-gap reduction,
non-narrowing expansion count, average extra retained slots per event, gap
reduction per extra slot, and narrowed-event permille. New invariants verify
complete gap-outcome classification and positive expansion accounting.
These remain boundary-proxy diagnostics, not runtime/memory costs or proof of
plan-quality gains; complete-plan Regret associations are not stage-local
causal effects. Production policy/defaults unchanged. CI pending.
Details: `docs/P10-1268.md`.

## P10-1267 — Stage-level adaptive Join budget outcomes

The 16-seed adaptive frontier experiment now groups budget expansions by DP
subset cardinality. Each stage summary reports expanded seeds, events, extra
retained slots, cutoff-gap narrowing events, and the complete-plan Regret
outcome for seeds expanded at that stage. The output is deterministically
ordered and checks per-stage outcome accounting. These are descriptive
associations: complete-plan Regret is associated with each expanded stage in
a seed, not measured as stage-local causal effect. Production policy/defaults
remain unchanged. CI pending. Details: `docs/P10-1267.md`.

## P10-1266 — Correlate adaptive Join expansion with per-seed plan regret

The deterministic 16-seed experiment now records expansion events and extra
retained slots per run, then classifies expanded runs by whether adaptive
Plan Regret beats the fixed-capacity baseline. Summary counters report
expanded slots spent in runs without a regret win, with accounting invariants
for both event and run classifications. This is descriptive association,
not causal attribution; retained slots are a search-work proxy rather than
runtime/memory measurements. Production policy/defaults unchanged. CI pending.
Details: `docs/P10-1266.md`.

## P10-1265 — Measure marginal value of adaptive Join frontier budgets

Extended the seeded adaptive-frontier experiment with a retained-slot cost
proxy and event classification: expansions that narrow the cutoff gap versus
expansions that do not, plus contraction slot totals and gap-widening counts.
Added an accounting invariant for expansion classification. These are
descriptive frontier-cost proxies, not runtime/memory measurements; plan
regret remains a separate outcome. Production policy/defaults are unchanged.
CI pending. Details: `docs/P10-1265.md`.

## P10-1264 — Classify adaptive Join frontier boundary movement

Extended the deterministic 16-seed experiment to count narrowed, widened, and
unchanged Top-K cutoff gaps after adaptive budget changes, including the total
magnitude in each direction. These descriptive event-level measures complement
P10-1263 and are kept distinct from per-run plan-regret outcomes; correlated
events are not treated as independent samples. Production policy/defaults are
unchanged. CI pending. Details: `docs/P10-1264.md`.

## P10-1263 — Compare Join frontier cutoff gaps before and after adaptation

Per-retention diagnostics now capture both the baseline Top-K cutoff gap and
the final cutoff gap after adaptive budgeting. The seeded 16-graph experiment
checks both values against the candidate work spread, preserves the legacy
`BoundaryGap` meaning as the final gap, and aggregates before/after gap totals.
This exposes whether budget changes move the cutoff to a smoother or sharper
cost boundary. Production policy/defaults are unchanged. CI pending.
Details: `docs/P10-1263.md`.

## P10-1262 — Measure adaptive Join frontier budget deltas

Extended the deterministic 16-seed random-graph regret experiment to validate
and aggregate each adaptive retention event's baseline and final budget.
Coverage now counts expansions, contractions, and unchanged decisions, while
checking candidate-count, global-cap, and 2x expansion bounds. Production
defaults remain unchanged; this is test-only instrumentation and evidence
collection. CI validation is pending. Details: `docs/P10-1262.md`.

## P10-1261 — Preserve adaptive Join frontier budget decisions in diagnostics

Per-retention-event diagnostics now retain the feedback-derived baseline budget
(after explicit global/stage ceilings) alongside the final budget (after
adaptive adjustment and the hard-cap recheck). Added an 8-relation dense-graph
regression that validates positive budgets, candidate-count bounds, the 2x
adaptive expansion bound, and the configured global ceiling. The adaptive
policy remains opt-in; default optimizer behavior is unchanged. No local Go
test/race/vet/benchmark run is claimed; CI must be checked separately.
Details: `docs/P10-1261.md`.

## P10-1260 — Harden adaptive Join frontier budget bounds

Fixed the sharp-boundary contraction branch for small budgets (including the base-budget-4 regression) while preserving a minimum budget of one. Added deterministic coverage for contraction at budgets 1/4/5, global lower/upper bounds across a matrix of frontier sizes, and candidate-slice immutability. Adaptive policy remains opt-in; production defaults unchanged. No local Go test/race/vet/benchmark execution claimed. Details: `docs/P10-1260.md`.

## P10-1259 — Add bounded boundary-gap adaptive Join frontier budgeting

Added an opt-in internal Join optimizer entry point that adjusts the feedback-derived retention budget using the relative Work Gap at the candidate cutoff. Ambiguous/flat boundaries expand capacity by up to 50%; pronounced gaps contract it by up to 25%. Explicit global/per-stage ceilings are applied before and after adjustment, so the policy may contract below a cap but can never exceed it. Existing optimizer entry points remain unchanged. Added deterministic unit cases and extended the 16-seed exhaustive-oracle comparison to fixed, hand-authored stage, and adaptive (global cap 64) policies, reporting regret and candidate-generation costs. Experimental heuristic only; not a production default. Local Go tests/race/vet/benchmarks not executed. Details: `docs/P10-1259.md`.

## P10-1259 — Add bounded boundary-gap adaptive Join frontier budgeting

Added an opt-in internal Join optimizer entry point that adjusts the existing feedback-derived retention budget using the relative Work Gap at the candidate cutoff. Ambiguous/flat boundaries expand capacity by up to 50%; pronounced gaps contract it by up to 25%. Adjustments are bounded by available candidates and remain subject to global/per-stage caps. Existing optimizer entry points remain unchanged. Added deterministic unit cases and extended the 16-seed exhaustive-oracle comparison to fixed, hand-authored stage, and adaptive policies, reporting regret and candidate-generation costs. This remains an experimental heuristic, not a learned model or production default. Local Go tests/race/vet/benchmarks not executed. Details: `docs/P10-1259.md`.

## P10-1258 — Compare stage frontier policy across statistics profiles

Extended the statistics-profile exhaustive-oracle experiment to compare fixed capacity 32 with the same 8/16/24/32/48/64/64 stage ceilings across low-NDV uniform, high-NDV uniform, and high-skew profiles. Each comparison reports oracle Regret, generated candidate volume, peak frontier, and stage-cap events. This tests policy transfer across synthetic statistics profiles; it does not establish a production adaptive model or universal default. Test-only; Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1258.md`.

## P10-1257 — Evaluate stage-based Join frontier policy on seeded graphs

Extended the 16-seed, eight-relation deterministic connected-graph experiment to compare fixed capacity 32 with stage ceilings 8/16/24/32/48/64/64 for subset sizes 2–8. Each run compares both plans with the exhaustive oracle and records regret, candidates generated before retention, and peak frontier. Aggregate output reports dynamic wins/ties/losses plus mean regret/candidate volume and peak frontier. Test-only; no production default change. Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1257.md`.

## P10-1256 — Add experimental per-stage Join frontier ceilings

Added an internal optimizer path with optional DP subset-cardinality ceilings. Effective retention budget is the minimum of the existing feedback-derived budget, optional global cap, and configured positive stage cap; the existing diagnostics entry point delegates without stage overrides. Added exhaustive-oracle comparisons of fixed capacity 32 versus a non-uniform 2–6 relation stage policy across chain, star, cycle, and dense fixtures, reporting plan work/regret and peak frontier candidates. Experimental only; no default policy change or public API. Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1256.md`.

## P10-1255 — Compare Join frontier regret across graph topologies

Extended the exhaustive-oracle topology matrix (chain, star, cycle, dense) to run diagnostic optimization across capacities 1–256. Per topology/capacity, logs now report absolute and oracle-normalized regret, peak candidates, pruning/capacity-limit counts, and retention events by DP subset size. Event masks, stage sizes, candidate/budget relationships, boundary-gap bounds, and aggregate event counts are validated. This complements the 16-seed random-graph experiment; results remain fixture-specific and do not justify a universal capacity policy. Test-only; Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1255.md`.

## P10-1254 — Expand Join frontier regret study across deterministic seeds

Expanded the random connected-graph exhaustive-oracle regression to 16 deterministic seeds and added capacity 256. Per capacity, the test aggregates run-level zero-regret/mean/max regret and capacity-limited events; it also groups retention boundary-gap, work-spread, candidate-count, and budget observations by DP subset cardinality. Relation-permutation invariance remains checked for every seed/capacity. Event observations remain clustered within runs and are not treated as independent samples. Test-only; no production budget change. Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1254.md`.

## P10-1253 CI follow-up

GitHub Actions run `48154735336` completed with all five jobs marked failed, but all five returned empty step lists; no test output or executed steps are available. This is consistent with a pre-step runner/startup failure and does not establish a source-level failure or a passing validation result. A successful Go test run remains outstanding. Details: `docs/P10-1253.md`.

## P10-1253 — Aggregate Join frontier retention diagnostics by DP stage

Extended the statistics-profile exhaustive-oracle experiment with stage-size aggregation. For each profile/capacity, logs now include retention event count, mean/max Top-K boundary gap, max candidate work spread, and mean candidate/budget counts grouped by the number of relations in the truncated subset. This is descriptive, not causal or statistically independent evidence; adaptive allocation remains disabled. Test-only change; Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1253.md`.

## P10-1252 — Attribute Join frontier observations to DP subsets

Added the relation subset mask to each opt-in frontier retention event, allowing candidate spread and Top-K boundary gaps to be tied to the DP stage that was truncated. The statistics-profile exhaustive-oracle regression validates mask range and subset cardinality alongside existing event invariants. This improves attribution but does not prove event-level causality for final plan regret. No production ranking/budget/API changes. Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1252.md`.

## P10-1251 — Preserve per-event Join frontier cost observations

Extended opt-in Join frontier diagnostics with per-retention-event candidate count, budget, EstimatedWork spread, and Top-K boundary gap. The statistics-profile exhaustive-oracle regression validates event counts and arithmetic invariants and reports event count/mean boundary gap beside final-plan regret. Events within one optimizer run share one outcome and are clustered, not independent samples; no correlation/significance or adaptive-budget claim is made. Production selection and public API are unchanged. Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1251.md`.

## P10-1250 — Compare frontier cost gaps with plan regret

Extended the existing exhaustive-oracle statistics-profile regret test to report, per profile/capacity, final EstimatedWork regret alongside maximum candidate work spread, maximum Top-K boundary gap, and boundary-gap event count. This creates an initial comparative data set without changing optimizer decisions. Metrics are aggregated maxima, not paired per-retention-event observations; they cannot establish statistical correlation or causality and must not yet drive adaptive budgets. Go tests/race/vet/benchmarks not executed locally. Details: `docs/P10-1250.md`.

## P10-1249 — Frontier candidate cost distribution diagnostics

Added opt-in internal diagnostics for maximum candidate EstimatedWork spread, maximum Top-K retention boundary gap (cheapest excluded minus most expensive retained), and boundary-event count. The helper sorts a temporary cost slice only when diagnostics are requested; optimizer selection behavior and public API are unchanged. Added tests for distribution, boundary arithmetic, aggregation, ties, and boundary conditions. These metrics are observational only and are not yet used to adjust budgets; correlate them with exhaustive-oracle regret first. Go tests/race/vet/benchmarks not executed. Details: `docs/P10-1249.md`.

## P10-1248 — Frontier budget coverage endpoints and CI runner diagnosis

Added endpoint property tests across confidence values 0/1/25/50/75/99/100 and subset candidate counts 1/2/3/7/40/257/1024. Zero coverage must preserve legacy 128, full coverage must reach the global confidence target, and overfull matched counts must clamp to full coverage. Test-only change. CI run 48153047073 shows all five jobs failing within ~2 seconds, each with runner_id 0 and no steps; no artifacts, logs unavailable (BlobNotFound). This strongly suggests failure before job execution/runner startup, but does not prove source correctness. Go tests/race/vet/benchmarks not executed. Details: `docs/P10-1248.md`.

## P10-1247 — Adaptive frontier budget policy invariants

Inspected the production budget path in `runtime/table_join_plan.go`: global confidence selects a 32..256 target, while per-subset matched-feedback coverage moves from legacy 128 toward that target. Added a deterministic property-style test spanning confidence 0..100 (5-point increments) and matched counts 0..40. It verifies bounds, legacy fallback when no paths match, monotonic movement toward the confidence target as coverage increases, and nondecreasing budget as confidence increases at fixed coverage. Test-only change; no production policy/API changes. Go tests/race/vet/benchmarks not executed; no pass claimed. Details: `docs/P10-1247.md`.

## P10-1246 — Extended statistics error stress and determinism

Expanded the perturbation matrix to fourteen profiles, adding independent 8x NDV and MaxKeyFrequency under/over-estimation alongside existing 2x/4x cases, accurate baseline, and conflicting errors. Every profile/capacity pair (K=0/1/2/4/8/16/32/64/128) now executes twice and checks identical estimated work, heuristic status, and relation order. Per-profile exhaustive oracle and regret logging remain. Test-only change; production policy/API/dependencies unchanged. Go tests/race/vet/benchmarks remain unexecuted; no pass is claimed. Details: `docs/P10-1246.md`.

## P10-1245 — Join statistics error sensitivity sweep

Expanded the dense eight-relation statistics perturbation matrix from 6 to 10 profiles: NDV and MaxKeyFrequency are independently underestimated/overestimated by 2x and 4x, plus accurate baseline and conflicting errors. Expanded frontier capacities to K=0/1/2/4/8/16/32/64/128. Each profile retains its own exhaustive connected-order oracle; regret is measured, not assumed monotonic. Test-only change; no production policy/API/dependency changes. Go tests/race/vet/benchmarks remain unexecuted; no pass is claimed. Details: `docs/P10-1245.md`.

## P10-1244 — Join search under statistics perturbation

Added a deterministic dense eight-relation regret matrix with accurate, 4x NDV under/over-estimation, 4x MaxKeyFrequency under/over-estimation, and conflicting-error profiles. Each perturbed profile is compared with its own exhaustive connected-order oracle at adaptive K=0 and explicit K=1/4/16/32/64/128. The test checks complete plans and adaptive-capacity diagnostics while logging regret; it deliberately does not assert monotonic regret. Test-only change; production policy and API unchanged. Go tests/race/vet/benchmarks remain unexecuted; no pass is claimed. Details: `docs/P10-1244.md`.

## P10-1243 — Join statistics quality boundary profiles

Added deterministic regression coverage for absent, empty, explicit-zero, mixed-validity, and out-of-range NDV/MaxKeyFrequency profiles on a connected seven-relation graph. Each profile is run twice at K=0/1/4/16/64; tests require complete plans and repeatable relation order, estimated work, and heuristic status without incorrectly equating malformed and valid statistics. Test-only change; production behavior and public APIs unchanged. Go tests/race/vet/benchmarks remain unexecuted; no pass is claimed. Details: `docs/P10-1243.md`.

## P10-1242 — Join statistics map insertion-order invariance

Added an eight-relation complete-graph regression with per-edge NDV and maximum-frequency statistics. An equivalent statistics snapshot is reconstructed with reverse lexical insertion order for both `DistinctKeys` and `MaxKeyFrequency`. Adaptive K=0 and explicit frontier ceilings K=1/4/16/32/64/128 must preserve estimated work, heuristic status, and relation-name order. Production behavior and public APIs are unchanged. Go tests/race/vet/benchmarks remain unexecuted; no pass is claimed. Details: `docs/P10-1242.md`.

## P10-1241 — Join statistics-profile permutation invariance

Added an eight-relation complete-graph regression carrying per-edge NDV and maximum-frequency statistics. For adaptive K=0 and explicit frontier ceilings K=1/4/16/32/64/128, seven deterministic bijective relation-index permutations must preserve estimated work, heuristic status, and the complete relation-name order. Production behavior and public APIs are unchanged. Go tests/race/vet/benchmarks remain unexecuted; no pass is claimed. Details: `docs/P10-1241.md`.

## P10-1240 — Frontier regret across cardinality and skew profiles

Added a dense eight-relation end-to-end regret matrix with three statistics profiles: low-NDV near-uniform, high-NDV near-uniform, and elevated largest-bucket skew. Each profile compares the adaptive production budget (diagnostic K=0) with explicit K=1/4/16/32/64/128 against the exhaustive connected-order oracle. Logs plan regret, heuristic status, peak candidate count, explicit capacity clamps, zero-regret count, aggregate regret, and maximum regret. The oracle intentionally excludes max-frequency ranking evidence, isolating changes to bounded-search behavior rather than claiming a physical-skew cost model. No production retention policy changed. Go tests/race/vet/benchmarks remain unexecuted locally. Details: `docs/P10-1240.md`.

## P10-1239 — Seeded graph frontier-capacity regret and pruning observability

Added test-only diagnostics for frontier prune events, capacity-limited events, peak candidate count, and candidate totals before/after retention. Expanded end-to-end regret coverage to eight deterministic seeded eight-relation connected graphs with varying density, tested at K=1/4/16/32/64/128 against the exhaustive connected-order oracle. Tests require evidence that pruning occurred and that K=1 actually constrained a frontier; every graph/capacity pair also checks relation-index permutation invariance. No production retention policy changed. Go tests/race/vet/benchmarks remain unexecuted locally. Details: `docs/P10-1239.md`.

## P10-1238 — End-to-end Join frontier capacity regret

Added an unexported diagnostic frontier-capacity ceiling; zero preserves the existing production budget, while positive values clamp only the computed subset budget. Added six-relation chain/star/cycle/dense tests at K=1..256 that execute the real optimizer transition engine and compare completed-plan estimated work with the independent exhaustive connected-order oracle. Logs absolute plan regret and heuristic-pruning status. Regret is intentionally not required to be monotonic in K. Public optimizer behavior remains unchanged. Go tests/race/vet/benchmarks remain unexecuted locally. Details: `docs/P10-1238.md`.

## P10-1237 — Exhaustive Join frontier signal-allocation oracle

Added an independent test-only exhaustive subset selector for the six reservation signals: baseline, minimum rows, per-key maximum NDV, and per-key minimum normalized skew. For K=2..8 it enumerates all subsets that preserve baseline, maximizes distinct signal coverage, then minimizes total estimated work. Tests compare production retention against the oracle and log coverage/work regret; an independent exact-ratio implementation and candidate-order permutation test guard oracle determinism. This is a bounded synthetic signal objective, not an end-to-end Join-plan oracle; no production policy changed. Go tests/race/vet/benchmarks remain unexecuted locally. Details: `docs/P10-1237.md`.

## P10-1236 — Join frontier reservation capacity allocation matrix

Added a nine-candidate capacity matrix for K=2..8 covering baseline, minimum rows, per-key maximum NDV, and per-key minimum normalized skew. Added candidate-order permutation invariance and K=2/4/8 allocation benchmarks. No production policy changed: the matrix documents the current priority order and exposes signal starvation under tight budgets. Corrected prior fixtures to model one non-feedback baseline and feedback-applied alternatives, matching the production helper's baseline-protection semantics; also fixed the missing seeded-random import. Tests/race/vet/benchmarks remain unexecuted locally; Actions diagnostics unavailable. Details: `docs/P10-1236.md`.

## P10-1235 — Skew-aware Join frontier reservation

Extended bounded Join frontier retention with a per-key low-skew reservation. Candidates are compared by the normalized largest-bucket ratio `maxFrequency*NDV/rows`, using exact integer cross-products rather than raw frequency counts. Candidates lacking positive row/NDV/frequency evidence are ignored. Added positive retention, 64-permutation determinism, and normalized-ratio regressions; retained P10-1234 cost benchmarks. This remains a heuristic and no performance gain is claimed. Tests/race/vet/benchmarks have not been executed locally. Details: `docs/P10-1235.md`.

## P10-1234 — Join frontier cost and skew-signal characterization

Added a deterministic regression documenting that existing Top-K + baseline + minimum-cardinality + per-key maximum-NDV reservations can omit a low-maximum-frequency candidate when it is not otherwise selected. Added Pareto-pruning benchmarks for 32/64/128/256/512 deliberately incomparable states and Top-K versus diversity-retention benchmarks for 256/1,024/4,096 candidates with allocation reporting. No production policy changed; synthetic benchmark results have not been collected. Go tests/race/vet remain unverified and the Actions failure root cause remains unresolved. Details: `docs/P10-1234.md`.

## P10-1233 — Join frontier continuation diversity

Added regressions against the production Top-K + baseline + cardinality/NDV reservation composition. A capacity-four fixture verifies retention of the cheapest baseline, minimum-cardinality continuation, and per-key maximum-NDV continuations across two Join Keys; 64 seeded candidate permutations must preserve the same representatives. A Pareto integration case verifies dominated-state removal and preservation of an incomparable work/NDV trade-off through all-fit retention. No production policy changed. Go tests/race/vet remain unverified. Latest Actions run failed all five jobs, including runner-only smoke; no step summaries/artifacts were available, so root cause is unresolved. Details: `docs/P10-1233.md`.

## P10-1232 — Frontier capacity permutation invariance

Added a deterministic 768-candidate/192-signature regression that checks K=16/32/64/128/256 under baseline reservation. Twenty-four seeded permutations must produce deeply identical retained frontiers at every capacity, covering duplicate signatures, late improved representatives, work/order ties, and feedback lineages. No production policy changed. Tests, race, vet, and benchmarks remain unverified; hosted Actions jobs currently fail before step summaries and their logs return BlobNotFound. Details: `docs/P10-1232.md`.

## P10-1231 — Join frontier capacity and diversity matrix

Added a deterministic 4,096-candidate/1,024-signature frontier experiment comparing bounded retention with an independent full-sort reference at K=16/32/64/128/256, with baseline reservation enabled. The regression verifies exact retained representatives and reports retained signatures, distinct starting relations, order-endpoint diversity, feedback lineages, and minimum retained work. Added allocation-reporting benchmarks for each capacity. This isolates Top-K retention; it does not establish end-to-end plan-quality gains from larger K. Tests, race, vet, and benchmarks remain unverified pending execution. Details: `docs/P10-1231.md`.

## P10-1230 — Join frontier regret matrix

Added deterministic six-relation chain, star, cycle, and complete-graph fixtures. Each fixture compares bounded Join planning with the independent exhaustive connected-order oracle and logs complete-order coverage, estimated-work regret, and regret basis points. The test rejects model inconsistencies (bounded work below oracle work) and incomplete plans, while allowing non-zero regret to remain visible for future frontier-policy tuning. It does not claim runtime CPU/memory regret or skew-distribution coverage. Tests, race, vet, and benchmarks remain unverified: the P10-1229 Actions run failed in five jobs and its job logs currently return BlobNotFound. Details: `docs/P10-1230.md`.

## P10-1186 — Skip heap setup when the complete frontier fits

Ranked frontier retention now directly deduplicates into the result map when candidate count is at most the requested limit, avoiding heap and positions-map setup when no eviction is possible. Duplicate representatives still use the existing comparator; baseline reservation remains satisfied because all unique candidates fit. Added all-fit parity coverage and 8/16/32/64-candidate allocation benchmarks. Tests and benchmarks have not been executed in this environment. Details: `docs/P10-1186.md`.

## P10-1185 — Reuse signature sorting scratch and broaden Join graph benchmarks

Canonical signature encoding now reuses one value-key sorting scratch slice across multi-value distributions, allocating it only when a bucket actually needs sorting; singleton distribution paths remain allocation-free. Added 8/10/12-relation star and sparse connected-graph benchmarks with allocation reporting, alongside the existing chain cases. Tests and benchmarks have not been executed in this environment. Details: `docs/P10-1185.md`.

## P10-1184 — Reduce signature allocations and scale Join planning benchmarks

`joinOrderStateSignature` now bypasses temporary sorting slices for singleton distinct-key maps, singleton exact-frequency maps, and singleton value buckets; multi-entry canonical ordering is unchanged. Added nil/empty and singleton signature regression coverage, plus deterministic 8/10/12-relation chain planning benchmarks with allocation reporting. Tests and benchmarks have not been executed in this environment. Details: `docs/P10-1184.md`.

## P10-1183 — Reuse canonical signatures during Join DP frontier pruning

The optimizer now collects each subset map's existing canonical signature alongside its state and passes pre-ranked entries directly to heap-based frontier retention, avoiding a second signature encoding pass. Feedback budget selection also uses the matched-candidate count gathered during collection. The signature-generating wrapper remains for existing tests. Added parity tests for ranked retention and count-based budgets. No benchmark or test pass is claimed pending execution. Details: `docs/P10-1183.md`.

## P10-1182 — Reuse Join DP frontier candidate storage

Join DP now reuses one optimizer-local scratch slice when collecting subset states for frontier pruning, avoiding a fresh candidate-slice allocation at each pruning event. The bounded frontier policy, signature semantics, ranking, baseline reservation, and retained-map ownership are unchanged. P10-1181's 12-relation regression and allocation benchmark exercise this path. No measured speedup or test pass is claimed pending execution. Details: `docs/P10-1182.md`.

## P10-1181 — Twelve-relation Join DP pressure coverage

Added a maximum-size (12 relation) connected-chain optimizer regression test and an allocation-reporting planning benchmark. The test checks full, unique relation ordering and intermediate row/NDV estimate counts. Production planning semantics are unchanged pending benchmark execution. Hosted Actions remains blocked before runner startup; no test or benchmark pass is claimed. Details: docs/P10-1181.md.

## P10-1180 — Join frontier signature and duplicate-state regression coverage

Fixed a remaining float64-to-uint64 work-field fixture in the frontier equivalence test. Added nil/empty-map signature normalization and feedback-bit distinction coverage, plus duplicate-heavy allocation benchmarks at 128/512/2048 candidates. Production retention semantics are unchanged. Hosted Actions remains blocked before runner startup; no test or benchmark pass is claimed. Details: docs/P10-1180.md.

## P10-1179 — Heap versus sorted-reference frontier benchmarks

Added a sorted-reference baseline and paired allocation benchmarks for 128, 512, and 2048 candidates at K=128. Both paths use the same generated candidates and canonical signature calculation. Runtime measurements remain pending because hosted Actions jobs fail before executing steps. Details: docs/P10-1179.md.

## P10-1178 — Join optimizer compile-time fixes

Fixed two compile-time defects: missing strconv import for AppendUint and incorrect float64 assignment to uint64 work in the frontier benchmark. CI jobs still fail before executing steps, so tests and static analysis are not yet verified. Details: docs/P10-1178.md.

## P10-1177 — Randomized differential verification for Join DP Frontier

Added deterministic randomized differential coverage (300 candidate sets × 8 limits × 2 baseline modes) against a simple sorted reference. The test verifies canonical-state deduplication and representative selection. GitHub Actions currently fails before runner steps; execution remains pending. Details: docs/P10-1177.md.

## P10-1176 — Deduplicate Join DP candidates before Top-K retention

Added a signature index to the bounded heap. Duplicate statistical states no longer consume multiple frontier slots; a better-ranked duplicate updates the retained representative and repairs the heap. Baseline reservation remains intact. Added sorted-reference equivalence coverage. Go tests/race/vet remain unverified pending CI runner recovery. Details: docs/P10-1176.md.

## P10-1175 — Bounded Join DP frontier selection

Frontier retention now selects the best K candidates with a bounded max-heap and sorts only the retained set. Baseline feedback exploration remains reserved. Added semantic equivalence tests and scaling benchmarks; execution is pending CI recovery.

## P10-1174 — Reduce Join DP frontier ranking work

Decorated frontier candidates with one precomputed canonical signature and reused it for ordering and retained-map insertion. Preserved ranking semantics and added determinism coverage. CI runner failure diagnosis recorded; test execution still unverified.

## P10-1173 — Reduce signature scratch allocations

Reused a single scratch slice while sorting value-frequency keys in the canonical Join DP signature encoder. Added determinism coverage for equivalent maps with different insertion orders. Validation pending.

## P10-1172 — Persistent Join DP metric history

Candidate states now share immutable metric-history prefixes rather than copying rows, NDV, and skew slices at every transition. Public plan arrays are materialized once for the winner. Validation pending.

## P10-1171 — Reuse immutable singleton statistics

Removed redundant per-start clones of the initial NDV and max-frequency maps. These maps are shared only while immutable; transitions clone before mutation, preserving branch isolation. Validation pending.

## P10-1170 — Share immutable exact Join distributions

The Join DP now copies an exact propagated value-frequency distribution once per transition and shares the immutable bucket map between its left/right key identities. Initial caller-provided statistics remain copied to preserve ownership. Added a clone-isolation regression and allocation benchmark; performance claims await measurement.

## P10-1169 — Canonical Join DP signatures use compact encoding

State signatures now use a canonical length-prefixed byte encoding rather than repeated fmt formatting. Sorting remains explicit, so signatures stay deterministic across map iteration orders. Added a benchmark and collision-oriented regression. Performance impact awaits measurement.

## P10-1168 — Local feedback coverage controls Join DP frontier

Moved from a single global frontier budget to a per-subset budget. Unmatched feedback no longer reduces unrelated subsets' search budgets; matched-state coverage scales the global confidence budget relative to the 128-state legacy baseline. Added tests for zero, partial, and full coverage. Exact-HEAD validation pending.


## P10-1167 — Confidence aggregation ignores inactive Join feedback

Updated the adaptive DP budget to exclude zero-weight feedback records from its confidence mean. This prevents inactive records from shrinking the search frontier when positive-confidence observations are present. An all-zero feedback set still receives the low-confidence exploration floor. Added regression coverage for both cases. Fingerprint matching remains exact and is not claimed to be precomputed by this change. Validation pending.


## P10-1166 — Zero-weight Join feedback lineage

Corrected the feedback-aware Join DP so a matching observation with zero confidence is not treated as consumed feedback. It no longer changes the state's feedback lineage or marks the plan heuristic, and it leaves estimated cardinality unchanged. Added a regression that compares the zero-weight plan with the no-feedback baseline. The P10-1165 frontier budget remains unchanged: the low-confidence exploration floor is still part of the explicit search policy. Exact-HEAD validation remains pending.


## P10-1137 — Managed persistent Join accuracy lifecycle

Added a managed persistent tracker that restores validated state at startup, automatically saves after a configurable number of accepted executions, supports explicit Flush and final Close, and exposes current accuracy evidence to adaptive Join optimization. A missing snapshot is now distinct from a corrupt snapshot or unrelated storage failure. Failed saves retain the accepted in-memory observation and dirty count for retry, and report that durability is pending. Tests cover autosave, restart, deduplication, retry, close, corruption, and concurrent calls. Multi-process transactions and full repository validation remain outstanding; no test pass is claimed.

## P10-1136 — Durable Join accuracy snapshots

The Join accuracy tracker now supports versioned deep export and validated restore, including its rolling samples, eviction order, and recent execution-ID deduplication. A pluggable store interface and a standard-library JSON file adapter provide restart persistence. File writes use restricted permissions and same-directory atomic replacement; reads enforce size limits and strict JSON validation. The adapter is single-process and requires external coordination for multiple writers. Added ObserveStats to connect the tracker to the existing TableExecutionStatsSnapshot contract, validating exact plan fingerprint and optimizer relation order and consuming explicitly attributed Join node IDs. The caller supplies observation time because snapshots expose elapsed duration rather than a wall-clock completion timestamp. Full repository validation remains blocked by hosted runners failing before workflow steps execute.


## P10-1135 — Bounded automatic Join stage accuracy tracking

Added a concurrency-safe in-memory Join accuracy tracker with explicit memory bounds. It consumes plan-scoped execution feedback, maps observed rows to the corresponding estimated Join stages, calculates relative error using overflow-safe integer arithmetic, and aggregates rolling per-stage accuracy summaries. Full statistics-aware fingerprints isolate histories when base statistics or distributions change. A tracked optimizer entry point now supplies these summaries to the existing adaptive feedback gates and baseline regression guard. Added tests for aggregation, identity validation, zero cardinalities, rolling eviction, detached snapshots, and statistics drift. The tracker is process-local; durable persistence and cross-process aggregation remain open. The new tracker source/tests were gofmt-formatted and passed an isolated race-enabled harness with stand-in surrounding API types; this does not replace repository integration tests. CI validation remains unverified pending a runner that executes steps.


## P10-1134 — Accuracy-gated adaptive Join feedback and baseline protection

Added a new adaptive Join optimizer API requiring historical per-stage accuracy summaries. Mean absolute relative estimation error scales feedback influence; missing or undersampled accuracy evidence disables that feedback. Existing statistics-rich stage fingerprints prevent stale accuracy evidence from authorizing feedback after a statistics/distribution change. The API evaluates a feedback candidate against the no-feedback baseline and returns the baseline when estimated work regresses beyond the configured tolerance, with an explicit diagnostic reason. This guard concerns estimated work only; automatic accuracy-summary persistence and measured runtime resource-cost protection remain future work. Tests were added, but execution is unverified pending a functioning CI runner.


## P10-1133 — Statistics-bound stage identity and feedback freshness

Stage identities now include input row counts, complete available join-statistics snapshots, equality keys, rational residual selectivity, and residual value-frequency distributions. Histogram bucket order is canonicalized. Execution feedback can carry caller-supplied timestamps; calibration records timestamp bounds only when every sample is timestamped, and adapted feedback uses the oldest sample time. A new optimizer entry point applies deterministic linear age decay and ignores unknown/expired evidence while rejecting future timestamps. Test cases were added, but CI execution remains unverified because hosted runners have failed before executing steps.


## P10-1132 — Stage-scoped execution feedback in Join DP

Implemented prefix-and-predicate stage fingerprints and an explicit calibration adapter. The new feedback-aware Join optimizer applies cardinality observations only to exact matching DP prefixes, before calculating downstream work and retaining candidate states. Unmatched evidence is ignored, applied feedback marks the plan heuristic, and the original optimizer entry point remains unchanged. Timestamp-based decay and full CI validation remain outstanding.


## P10-1131 — Plan-scoped calibrated cardinality blending

Added a fingerprint-gated, sample-weighted cardinality blending boundary. Stable, sufficiently sampled execution medians can contribute a bounded share to detached stage estimates; malformed, mismatched, or rejected feedback cannot produce adjusted estimates. Blending is overflow-safe and does not mutate base statistics or optimizer plans. Direct DP candidate-transition integration and time decay remain follow-ups; the latter requires trustworthy timestamps. Hosted Actions remains blocked before workflow steps; no Go validation pass is claimed.


## P10-1130 — Join calibration acceptance policy

Added a configurable acceptance assessment for repeated Join execution observations. It validates sample/execution identity and stage consistency, requires minimum sample count, and rejects unstable stage distributions using overflow-safe relative spread calculations. Results remain advisory and detached from optimizer plans and base statistics. Exact plan fingerprint binding remains an integration-boundary requirement. Hosted validation is still blocked before workflow steps start; no test pass is claimed.


## P10-1129 — Multi-execution Join cardinality calibration

Added a read-only, plan-scoped aggregation of repeated Join execution feedback. It validates unique execution identity and consistent stage shape, then reports per-stage min/median/max cardinalities with deterministic execution ID ordering. It does not overwrite source statistics or automatically retrain the optimizer. Added malformed-input, overflow, and detached-ownership tests. Hosted validation remains blocked before workflow steps start; no test pass is claimed.


## P10-1128 — Strict Join execution report feedback adapter

Added an explicit adapter from builder-validated Join execution reports to optimizer feedback. The conversion preserves plan/execution identity and ordered stage cardinalities, validates stage/relation/node/predicate correspondence and exact output observations, and returns detached feedback. Added positive multi-stage, malformed-report, and alias-isolation tests. CI remains unverified because hosted jobs fail before starting any steps; no local Go validation is claimed.


## P10-1035 — Remove the redundant Sort input row snapshot

Changed eager Table.SortBy to iterate the immutable source table row slice directly while building its ranked vector. Removed the detached Rows() copy and its temporary per-row byte reservation; ranked/key storage, output row slice, lazy-row materialization, and final table ownership accounting remain separately charged. Added an exact-budget regression proving Sort succeeds without the former extra input snapshot. Local Go tests/race checks remain unverified; recent Actions failures occur before workflow steps start.

## P10-1034 — Avoid redundant record-field copies in table constructors

Added an internal read-only materialized-record field view and used it in both table constructor validation paths, avoiding detached Fields() slices that were immediately discarded. The normalizing constructor now transfers its exact schema-ordered field slice with recordValueOwned rather than copying it again through RecordValue. Existing type/schema/optional-column validation and reservation rollback remain intact. Added tests for view aliasing restrictions and detached normalized output. Local Go tests/race checks remain unverified; recent Actions failures occur before workflow steps start.

## P10-1033 — Transfer detached fields into sorted output records

Removed a redundant full-field-slice copy in Table.Sort's lazy-row output path. FieldsWithContext already returns detached storage owned by the sort operation, so the output record now adopts that slice via recordValueOwned while retaining duplicate-field validation and the existing working-set rollback path. Added coverage for one-time lazy payload evaluation and fully materialized output storage. Local Go tests/race checks are not verified; recent Actions failures occur before workflow steps start.

## P10-1032 — Stop Table.Sort output materialization at cancellation boundaries

Added a cancellation check at the start of every sorted output-row materialization iteration. A lazy non-key field that cancels while returning a value can no longer allow subsequent rows' lazy fields to run. Added a two-lazy-row regression asserting the later payload thunk is never invoked and all temporary sort working-set bytes are released. CI continues to fail before workflow steps start (runner_id 0, empty steps, no artifacts); local Go tests/race checks are not verified.

## P10-1031 — Table.Sort output materialization accounting and retry

Removed an unnecessary copied-field snapshot used only to distinguish materialized rows from lazy rows. Added same-context retry coverage for transient budget failure while materializing a non-key lazy field, asserting complete temporary working-set rollback and memoized sort-key reuse. Investigated GitHub Actions: all five jobs fail in 2–3 seconds with runner_id 0, empty steps, and no artifacts, indicating failure before workflow execution; exact platform-side cause remains unavailable. Local Go tests and race checks are not verified.

## P10-1030 — Table.Sort materializes unselected lazy row fields

Fixed a correctness gap where Table.Sort evaluated only selected key fields but passed partially lazy records to the materialized output-table constructor. Already materialized rows are retained as-is; lazy rows now reserve temporary working-set capacity, force all declared fields, check cancellation, and become materialized records before publication. Added success coverage for preserving an unselected lazy payload exactly once and cancellation coverage for releasing temporary reservations. Local Go tests and race checks remain unverified; GitHub Actions failures persist and job-log artifacts are unavailable.

## P10-1029 — Table.Sort cancellation between lazy key evaluations

Fixed a cancellation gap during Table.Sort key precomputation: after a lazy row field successfully evaluates, the host context is checked immediately before another key on the same row can execute. Added a regression that cancels from the first lazy key, proves the second key thunk is not called, and checks temporary sort working-set reservations are rolled back. Local Go tests and race checks remain unverified; recent GitHub Actions failures still lack retrievable job logs.

## P10-1028 — GroupLazy close before initialization

Added lifecycle coverage for abandoning a GroupLazy iterator before its first Next call. The regression verifies that explicit Close clears the retained source table, key and aggregation plans, comparer, execution statistics, node identifier, and inner iterator; post-close reads remain terminal and repeated Close is idempotent. Existing Close behavior already satisfies the contract, so no runtime change was needed. Local tests and race checks remain unverified; recent GitHub Actions runs fail but their job logs are unavailable through the repository integration.

## P10-1027 — ExpandListColumn cancellation followed by explicit close

Added a lifecycle regression for the branch where ExpandListColumn retains an upstream row after the source read cancels the consumer, but the caller then abandons retry and explicitly closes the iterator. The test checks idempotent close, release of the pending row/list/item state, exactly-once upstream close, and stable post-close reads. Existing runtime cleanup already satisfies the contract; no production change was needed. Local tests and race checks remain unverified. GitHub Actions job logs are currently unavailable through the repository integration.

## P10-1026 — Table equality cancellation boundary

Added a context-aware paired-iterator regression for cancellation after the left table row has been delivered but before the right iterator can read. The test requires the left row to remain buffered, the right iterator to retry under a fresh context, and both iterators to close after completion. No production change was justified because the existing independent readiness flags already implement the required checkpoint. Local Go tests and race checks remain unverified; the latest prior GitHub Actions run failed immediately and its logs were unavailable.

## P10-902 — mixed waiter cancellation during nested budget handoff

Added a three-level nested List regression combining pending-value publication, byte-budget exhaustion, and concurrent consumers. Three waiters cancel while five remain active; the owner completes the outer callback but cannot allocate its cache, so live waiters race to publish the pending value. The test verifies cancellation isolation, a single successful cache publication, exactly-once inner/middle producers and the expected outer retry, independent budget accounting, and clean idle final states. Synchronization uses the generator waiter count and channel barriers. No Runtime change was justified. Local tests/race detector remain unverified.

## P10-901 — nested generator cancellation after downstream commit

Added a three-level cancellation/budget regression. The first evaluation commits the inner cache and leaves the middle value pending; the second admits the middle cache, then its outer callback is canceled after reading that committed value. The test verifies that cancellation prevents outer publication without rolling back inner/middle caches, and a fresh context completes the outer cache without repeating lower-level producers. Channel barriers control the cancellation boundary; no sleeps are used. No Runtime change was justified. Local tests/race detector remain unverified.

## P10-900 — three-level generator budget handoff

Added a three-level outer/middle/inner Generator regression with one cache-allocation worth of budget per evaluation. The first traversal commits the inner cache and leaves the middle result pending; the second admits the middle result and leaves the outer result pending; the third admits the outer result. The test checks all lifecycle states, pending-value consistency, callback counts, and per-context byte charges. No Runtime change was justified. Local tests/race detector were not run.

## P10-899 — nested generator pending-value budget handoff

Added a nested-generator budget regression: an inner generator successfully publishes its item, while the outer generator cannot admit its own cache allocation and retains the returned value as pending. A fresh context then admits only the outer cache. The test verifies each producer executes exactly once, the retry context pays only for the outer allocation, and both generator lifecycle states are consistent. No runtime change was justified. Tests/race detector remain unverified.

## P10-898 — concurrent EvaluationContext handoff for pending List cache values

Added a concurrent handoff regression test for a generator value retained after cache-growth budget rejection. Two independent contexts race: one is one byte short of the capacity-2 allocation, the other has the exact budget. The test accepts either lock order while requiring a single cache publication, no producer rerun, exact charging to the admitting context, zero charge to the undersized context, and cleared pending state. No production-code change was justified. Tests/race detector remain unverified.

## P10-897 — validate generator lifecycle before pending publication

Fixed an execution-path gap in P10-896: ListItem previously attempted pending-value publication before invoking the lifecycle validator, allowing malformed pending+running/EOF/failure states to bypass the new invariant. Lifecycle validation now precedes pending cache admission. Added regression coverage proving those invalid states are rejected without publishing or clearing the pending payload. Internal runtime correction only; no API/M semantics/dependency changes. Tests and race detector remain unverified.

## P10-896 — validate pending-value generator lifecycle

Hardened the internal List generator lifecycle validator around the deferred cache-admission state: a retained pending value must have a valid payload and a live producer, and cannot coexist with active production or terminal state. The validator now rejects orphaned payloads, missing payloads, and pending values combined with running/EOF/failure states. Added lifecycle matrix regression cases. Internal runtime validation only; no public API, M semantics, standard-library behavior, or dependencies changed. Tests and race detector remain unverified.

## P10-895 — mixed cancellation across three nested generators

Added a three-level nested memoized List regression with twelve concurrent waiters, five independently canceled and seven remaining live. It verifies cancellation isolation across the outer/middle/inner producer chain, exactly-once production at each layer, successful publication for the owner and live waiters, and stable lifecycle state across all three generators. Test-only; runtime/API/M semantics/dependencies unchanged. Go tests and race detector remain unverified.

## P10-894 — canceled nested-list waiter isolation

Added regression coverage for cancellation of a waiter requesting an in-flight nested memoized List item. The canceled waiter must return independently while the active producer completes and publishes the value; a fresh-context reader must reuse the memoized result without replay. Test/documentation only; runtime/API/M semantics/dependencies unchanged. Test and race-detector execution remain unverified.

## P10-893 — exact nested outer memoized-prefix length

Strengthened the concurrent nested List generator regression to assert the exact outer memoized prefix length implied by the maximum requested index. This catches both missing prefix entries and unexpected over-production, complementing per-index exactly-once producer assertions and final lifecycle-state checks. Test/documentation only; runtime/API/M semantics/dependencies unchanged. GitHub Actions push-run lookup returned no associated run; local Go test/race/vet results remain unverified.

## P10-892 — concurrent nested generator readers

Added concurrent mixed-index coverage for nested memoized list generators. Direct inner readers and outer-generator readers race to extend the same inner prefix; the test verifies values, exactly-once production, and stable non-terminal lifecycle state. Test-only; no runtime/API/dependency changes.

## P10-891 — nested transform cancellation and committed-cell retry

Added M-source regression coverage for cancellation after an inner TransformColumns callback commits a cell but before outer TransformRows publishes its list item. A fresh-context retry must publish the committed value without replaying the callback, and subsequent rows must continue. Regression-only; no runtime/API/dependency changes.

## P10-890 — nested TransformColumns / TransformRows context handoff

Added an M-source integration regression for `Table.FromRows -> Table.TransformColumns -> Table.TransformRows`. Successive generated list items are requested using distinct EvaluationContexts, then validated for transformed values and EOF behavior. Covers parser/stdlib integration, nested lazy iterator ownership, memoization, and context handoff. Runtime behavior and public APIs unchanged.

## P10-889 — TransformRows cancellation at row-budget admission

Fixed a cancellation race in Table.TransformRows row-budget admission: after a failed row charge, the generator now checks host cancellation before classifying the budget error. Cancellation preserves the pending row/source for fresh-context retry instead of making the generator terminal. Added deterministic threshold-context regression for no premature close, no source reread, and successful retry. No public API/dependency/StandardLibraryVersion change. Local Go execution unavailable; CI checked separately.

## P10-888 — TransformColumns cancellation at budget-failure boundary

Closed a cancellation race after a failed temporary working-set reservation: TransformColumns now rechecks the host context before classifying the budget error and keeps its pending row/source alive when cancellation wins. Applied the same precedence check to final record construction. Added deterministic threshold-context regression proving no leaked reservation, no premature close, fresh-context retry without rereading, and exactly-once EOF close. No public API/dependency/StandardLibraryVersion change. Local Go execution unavailable; CI result checked separately.

## P10-887 — TransformColumns source cancellation retry

Fixed two remaining cancellation/error classification gaps in TransformColumns: wrapped source iterator Next errors and lazy record field materialization errors now check the active host context before deciding an error is terminal. When cancellation wins, the pending row and source iterator remain available for fresh-context retry. Added source iterator cancellation/error precedence regression with retry and exactly-once EOF close assertions. No public API/dependency/StandardLibraryVersion change. Local Go execution unavailable; CI result is checked separately.

## P10-886 — TransformRows cancellation precedence and retry

Fixed a cancellation/error precedence gap in the lazy Table.TransformRows generator. Source iterator opening, source advancement, and transform callback errors now check the active host context before classifying an error as transient or terminal. If cancellation occurred concurrently, the context error wins and the pending row remains available for a fresh-context retry. Added a regression test proving no source reopen/reread, callback retry, and exactly-once close at EOF. No public API/dependency/StandardLibraryVersion change. Local Go execution was unavailable; CI must be checked separately.

## P10-885 — M-source TransformColumns relational pipeline

Added an M-source end-to-end integration regression for Table.TransformColumns -> Table.SelectRows -> Table.SelectColumns -> Table.Distinct. The test validates parser/evaluator/standard-library execution, lazy plan shape, transformed values, duplicate elimination, projected column order, and the annotated numeric output schema. No runtime/API/dependency/StandardLibraryVersion change. Local Go execution was not available in this session; GitHub Actions result must be checked independently and no test pass is claimed.

## P10-766 — Cancellation precedence over permanent Table.View callback errors

Centralized post-callback context inspection so consumer cancellation takes precedence over a simultaneous ordinary callback error. This prevents cancellation from being misclassified as permanent handler failure and hidden by local fallback. Added GetRows cancellation/error/retry coverage and a two-sided OnJoin test proving a canceled left callback prevents right callback dispatch and result publication. No API/dependency/StandardLibraryVersion change. Actions jobs still fail before steps/logs; local Go validation remains unexecuted.

## P10-765 — Table.View exact callback-budget boundary and context normalization

Normalized nil EvaluationContext at callback invocation and operation dispatch so contextual handlers always receive a usable context and cancellation checks remain effective. Added an exact-budget OnJoin regression for one key-list slot plus five callback tuple slots; the callback must receive five arguments and a non-nil context, and its result is accepted at the exact limit. Together with P10-764 this covers zero-budget rejection and exact-boundary success. No API/dependency/StandardLibraryVersion change. Actions retry still fails all jobs immediately with no logs/steps; local Go validation remains unexecuted.

## P10-764 — Table.View callback argument budget admission

Table.View handler argument tuples now use the shared callback-budget reservation before callback execution. OnJoin key-list Value slots are reserved before allocating the list, separately from the five callback arguments. Added a zero-budget regression proving rejection occurs before callback invocation and without partial reservation leakage. No public API/dependency/StandardLibraryVersion change. Prior Actions runs failed before step records/logs; failed jobs were re-run to diagnose runner instability. Local Go validation remains unexecuted.

## P10-763 — Table.View OnJoin permanent and transient error classification

Added runtime regression coverage distinguishing permanent OnJoin handler failures from transient resource exhaustion. Permanent failure falls back to the local Join result; `ErrEvaluationByteLimit` propagates instead of being swallowed. Both branches assert one callback and one fallback/schema preparation. Regression-only; no runtime/API/dependency/StandardLibraryVersion change. Recent Actions runs failed across all jobs within ~2 seconds and exposed no steps; local Go validation remains unexecuted.

## P10-762 — Table.View OnJoin cancellation guards around fallback preparation

Added cancellation guards before local Join fallback/schema preparation and immediately after it returns. An already-canceled consumer no longer starts fallback work; cancellation triggered during fallback prevents OnJoin dispatch and result publication. Added invocation-count regressions for both boundaries. Runtime behavior change is limited to cancellation responsiveness; no API/dependency/StandardLibraryVersion change. Previous Actions run failed across all jobs without step details; local Go validation remains unexecuted.

## P10-761 — Table.View OnJoin cancellation and fresh-context retry

Added a runtime lifecycle regression for cancellation during OnJoin, then retry with a fresh EvaluationContext. The matrix covers both left- and right-side views and verifies the callback side indicator and five-argument payload. A callback that returns a valid table while canceling the first consumer must not publish that result; a fresh-context retry can complete. The test explicitly records that local fallback/schema preparation currently runs per attempt. Regression-only; no runtime/API/dependency/StandardLibraryVersion change. Formatting, tests, race, vet, fuzz, benchmarks, and exact-HEAD CI were not run; no pass is claimed.

## P10-760 — Table.View OnJoin incompatible-schema fallback

Added an M-source regression proving that a successful OnJoin callback returning a table with an incompatible schema is rejected and the ordinary local LeftOuter Join is used. This covers invalid handler output separately from callback-error fallback. Regression-only; no runtime/API/dependency/StandardLibraryVersion change. Formatting, Go tests, race, vet, fuzz, benchmarks, and exact-HEAD CI were not run; no pass is claimed.

## P10-759 — Table.View right-side OnJoin key and join-kind contract

Added an M-source integration regression for right-side join folding. The callback must receive side `1`, both original input tables, the right view's own key list, and `JoinKind.LeftOuter = 1`; it returns a deliberately reduced result only when the full payload matches. This complements P10-758's left-side / inner-join contract. Regression-only change; no runtime/API/dependency/StandardLibraryVersion change. gofmt, Go tests, race, vet, fuzz, benchmarks, and exact-HEAD CI were not run; no passing result is claimed.

## P10-734 — Typed callback results at Table.View cancellation boundaries

Fixed the typed-return validation gap in the Table.View callback completion boundary. Native and Closure callback results now use a dedicated structural type-check path that ignores host cancellation only during successful result validation, while retaining the original EvaluationContext and all resource accounting. Added a typed Closure OnAccess regression. Commits: 87d2fa4, eed87d1, 1229737, 876a983, 713bc1d; test: b94b7ca. CI is still failing immediately without usable diagnostics; local Go tests/gofmt were not run.

## P10-733 — Table.View closure-handler cancellation regression coverage

Added closure-backed OnAccess and GetRows cancellation/retry regressions to complement the native-handler tests. They exercise the dedicated Closure invocation path and assert exactly-once callback behavior with successful retry. Commit: 15cb7cc. Local Go tests were not run; exact-HEAD CI validation remains outstanding.

## P10-732 — Preserve successful Table.View callbacks across invocation cancellation checks

Fixed the invocation-layer cancellation check that previously masked a successful callback result after the callback canceled its consumer context. Added internal completion-boundary invocation paths for native functions and closures; ordinary invocation semantics remain unchanged. Table.View now receives the successful callback result, commits it, then reports cancellation at its own checkpoint. Commits: ac6fda7, 4b765fc, 48b9cc2. CI jobs still fail immediately without diagnostics; local tests were not run.

## P10-731 — Table.View callback cancellation regression coverage

Added deterministic OnAccess and GetRows cancellation-from-callback regressions. Both verify cancellation is returned to the first consumer, the completed callback is not replayed on a fresh-context retry, and the row is delivered exactly once. Test commit: 9820453. GitHub Actions run 47934091937 failed across all jobs immediately without usable step diagnostics; local Go execution was unavailable, so validation remains unresolved.

## P10-730 — Table.View callback cancellation commit boundaries

Table.View now commits successful OnAccess completion and a validated GetRows result before observing cancellation, with cancellation checkpoints between callbacks and before opening the source iterator. This prevents replay of callbacks that completed their side effects while canceling the consumer. Callback-returned errors remain retryable. No public API or StandardLibraryVersion change. Explicit callback-cancellation regression tests and exact-HEAD validation remain outstanding; no pass is claimed.

## P10-719 — RightOuter unmatched-tail cancellation

Added RightOuter-specific coverage for cancellation while constructing an unmatched right-side tail row. It checks cursor stability, pending-output retention, cross-context reservation transfer, null synthesis, continuation after a previously emitted tail row, exactly-once emission, cross-context reservation transfer, and escaped-output accounting after Close. No runtime code changed; tests have not been executed in this session.

## P10-718 — Join build-key cancellation rollback

Added an end-to-end regression for cancellation after a lazy build-side key thunk returns a value. The local hash-index attempt must roll back, while the already materialized right snapshot remains owned by the original context. A fresh-context retry reuses the memoized key, publishes the index under its own owner, and Close releases both owners. No production code changed; Go validation remains unexecuted.

## P10-717 — Automatic Join probe-cache cleanup

Added two resource-lifecycle regressions: advancing to a new probe row must refund the prior composite-key cache reservation, and a permanent candidate comparison error must close the iterator and refund the same reservation. The tests assert byte-accounting balance and source Close count. No production code changed; formatting and Go validation remain unexecuted.

## P10-716 — Join Close releases composite probe cache

Added a resource-lifecycle regression for explicit early Close while a Join iterator owns a reserved composite probe-key cache. The test checks exact byte-budget refund, clearing of both cache slices and the reservation token, one underlying source Close, and idempotency across repeated Close calls. This extends P10-715's partial-evaluation retry coverage into the explicit iterator shutdown path.

No production code changed. gofmt, focused/full tests, race, vet, fuzz, and benchmarks were not executed in this session.

## P10-715 — Partial composite probe-key cache retry

Added a focused regression for a transient failure after part of the composite probe key has already been evaluated. The successful prefix remains cached and charged across the failed call; a fresh-context retry resumes at the interrupted field, reuses the prefix without forcing it again, completes the candidate comparison, and releases the retained cache budget on cleanup. This strengthens the Join fallback retry contract without changing runtime behavior.

No Go formatting, unit tests, race tests, vet, fuzzing, or benchmarks were executed in this session.

## P10-714 — Composite probe-cache reservation retry

Added a regression for the retry boundary in streamJoinIterator.prepareLeftKey. A one-byte-short byte budget must reject the composite cache reservation without consuming the pending probe key, publishing either cache slice, retaining a reservation token, charging bytes, or forcing later lazy key fields beyond the first composite value used to select the fallback path. A second attempt with an exact-size budget must publish the complete cache-slot shape and release the full reservation during cleanup. This covers the resource-admission boundary between the existing lazy composite-key cache and its retryable execution lifecycle.

No production code or public API changed. No Go formatting, unit tests, race tests, vet, fuzzing, or benchmarks were executed in this session.

## P10-713 — Verify composite-key cache reuse and budget lifecycle

Extended the composite fallback cache coverage from short-circuit behavior to reuse across multiple build-side candidates. The regression test uses a lazy first key and two candidates: the first mismatches on the second key, while the second matches. It verifies that the first key is evaluated and cached once, the cache is populated only for keys actually reached by the comparison, and the second candidate reuses the first key value.

The test also asserts the two-key cache reservation computed from the actual `Value` layout, ready flags, and conservative allocation overhead and verifies that clearing the per-probe cache refunds the full reservation. This provides direct coverage of cache reuse, lazy evaluation order, and memory-budget cleanup together.

No Go formatting, unit tests, race tests, or benchmarks have been executed in this session.

## P10-712 — Reuse probe-side composite key fields across fallback candidates

Composite fallback previously re-read every left-side join field for every candidate row. Lazy thunks memoize successful values, so this did not necessarily rerun the underlying expression, but it still repeated field lookup and key dispatch for high-candidate fallback buckets.

The probe preparation path now allocates cache slots only after scalar key encoding identifies a composite fallback. It does not force later key fields during preparation: values are populated lazily as candidate comparison reaches each key, preserving left-to-right short-circuit evaluation. The scalar Hash Join path remains allocation-free because it never creates the fallback cache. The cache slots are charged through a retained-byte reservation before allocation, and that reservation is released when the probe row advances or the iterator closes. The existing resumable equality cursor continues to own nested comparison progress.

Added focused tests for lazy composite-key short-circuiting and exact reservation release. No Go formatting, tests, or benchmarks have been executed in this session.

## P10-711 — Resume composite Join equality across transient failures

Composite-key fallback now retains its structural value-equality state for the active candidate. If nested List/Record equality is interrupted by cancellation or a retryable evaluation budget error, the next call resumes the existing equality cursor rather than constructing a new comparison and replaying the already-visited prefix. The state is retained until the candidate is committed, and is cleared when the candidate or probe row advances and when the iterator closes.

This uses the runtime's existing resumable `valueEqualityState`; it does not memoize arbitrary comparison outcomes across different rows or change equality semantics. Exact scalar Hash Bucket matching remains unchanged.

Extended the fallback retry regression to assert that the in-flight equality state survives cancellation. Added a benchmark for repeated probes against wide nested composite keys. No Go formatting, tests, or benchmarks have been executed in this session.

## P10-710 — Trust exact scalar-key buckets and avoid repeated semantic comparisons

The streaming Join iterator now records whether its current candidates came from an exact scalar-key hash bucket. Since the type-tagged scalar key encoding is the bucket key itself, every row in that bucket has the same encoded join key as the probe. The iterator can therefore accept those candidates without re-reading join fields and running a second semantic equality pass. Composite keys continue to use the existing semantic fallback comparison.

This preserves candidate ordering, multiplicity, outer/semi/anti join state transitions, and stats accounting. The optimization relies only on exact Go string map-key equality; it does not use a lossy hash-only match.

Added a focused streaming regression test for duplicate scalar-key candidates and output ordering. Existing hash-versus-composite equivalence and cancellation/retry fallback tests remain the semantic safety net. Go formatting and tests have not been run in this session.

## P10-709 — Remove per-row temporary slices from Join key extraction

Refactored scalar key encoding into a shared writeTableValueKey helper. tableRowKey now reads each join-key field and appends its type-tagged representation directly to a strings.Builder, instead of first allocating a temporary []Value for every build and probe row. tableValuesKey uses the same encoder, preserving the exact key format and composite-value fallback behavior.

Added parity tests for null, logical, numeric, and text components, plus explicit composite fallback and missing-column cases. Added BenchmarkTableRowKeyExtraction for one-key and four-key rows with allocation reporting.

No public API or key encoding changes. Go formatting and test execution have not yet been run in this session.

## P10-708 — Reduce build-index map lookups and verify capacity accounting

The streaming Join build loop now retrieves a hash bucket and its existence flag with one map lookup instead of two. This removes one redundant directory lookup per hashable build row for both unique-key and duplicate-key distributions, without changing bucket allocation, insertion order, reservations, or fallback semantics.

Added a capacity-boundary parity matrix for hashable and composite-fallback indexes at 1, 2, 3, 4, 8, 9, 16, 17, 32, 33, 64, 65, and 129 build rows. Each case compares the runtime's retained byte charge with EstimateJoinBuildMemory and verifies Close returns the charge to zero. Expanded streaming Join benchmarks with all-duplicate and two-key scalar distributions to complement the existing unique and moderate-duplicate cases.

Compatibility: no public API, output semantics, reservation ownership, or dependency changes.

Validation: implementation, boundary tests, benchmark scenarios, and progress entry committed. Go formatting and test execution remain unverified in this session; the previously observed Actions runner startup failures are not treated as code test results.

## P10-707 — Skip redundant Right Semi hash-bucket probes

Added a Right Semi Join fast path for repeated hashable probe keys. Once every build-row index in a hash bucket is already marked as matched, later probes with that same bucket cannot add any row to the Right Semi output. The uninstrumented iterator now skips those redundant candidate comparisons. The stats-enabled path deliberately retains full comparisons so CandidatePairs continues to represent actual candidate work.

Added focused tests for fully matched and partially matched buckets, plus BenchmarkStreamingRightSemiRepeatedProbeKeys for a duplicate-heavy workload.

The fast path is restricted to non-empty hash buckets and validates every candidate index against the match bitmap. Composite-key semantic fallback remains unchanged because its fallback list can contain non-matching rows.

Compatibility: emitted build rows, their source order, and Right Semi multiplicity are unchanged. No public API or dependencies changed.

Validation: source, tests, benchmark, and progress record committed. Go formatting and test execution were not available in this editing session; CI runner startup status is tracked separately.

## P10-706 — Short-circuit Left Semi Join after first match

Optimized the streaming Join probe loop for `JoinKindLeftSemi`. This join kind is an existence test: once a left row has one matching build row, additional candidates in the same hash bucket cannot change the emitted result. The iterator now advances its candidate cursor to the end of that bucket after the first match. `RightSemi` deliberately continues scanning because it must mark every matching right/build row for the right-side output pass.

Added `TestStreamLeftSemiJoinStopsAtFirstMatchingCandidate` with one probe row and three duplicate build keys. It asserts one output row and exactly one candidate comparison/match. This locks in the intended short-circuit behavior and protects duplicate-heavy workloads from unnecessary comparisons.

Compatibility: output rows, ordering, multiplicity, and Right Semi semantics are unchanged. No public API, persistence format, or dependency changes.

Validation: source and regression test committed; formatting and Go test execution are not available in this editing session. CI startup status must be checked separately and is not treated as code validation.

## P10-705 — Keep Join diagnostics consistent with immutable key plan

Fixed a deferred-plan metadata inconsistency in `Table.JoinLazy`. The operator already copied caller-owned key slices for execution, but its diagnostic `planDetails` string was built from the original slices. Mutating those slices after plan construction could therefore leave execution using the original keys while the explain/diagnostic metadata reported different keys. Build `planDetails` from the same owned snapshots used by the iterator. Extended `TestStreamJoinPlanOwnsKeyColumnSlices` to assert both execution and plan details remain stable after caller mutation.

Compatibility: no public API, evaluation semantics, persistence format, or dependency changes.

Validation: committed source and regression only; Go formatting and test execution remain unverified in this session. CI history still shows runner startup failures with zero job steps, so do not treat those failures as test results.

## P10-704 — Observe NestedJoin comparer cancellation at callback boundary

Hardened `tableRowsMatchWithComparers` to check the host context immediately after each user-supplied key comparer returns. A comparer may cancel the host context while returning a valid equality result; without the callback-boundary check, a single-candidate NestedJoin could accept and publish that match before another loop checkpoint observes cancellation. Added a regression with exactly one candidate, asserting `context.Canceled`, one comparer invocation, and complete release of invocation-owned byte reservations. This also prevents later key comparers from running after an earlier comparer cancels.

Validation: source and regression were committed without local Go execution. GitHub Actions for the previous HEAD failed all five jobs within about two seconds with empty step lists, so CI remains an infrastructure/startup failure signal rather than a test result. Re-run formatting, focused tests, full tests, vet, and race on this exact commit when a runner produces actionable step output.

## P10-703 — NestedJoin comparer cancellation and retry

Added `runtime/table_nested_join_comparer_cancel_retry_test.go`. The regression makes a user-supplied key comparer cancel the host context during the first candidate comparison, then verifies that NestedJoin stops before processing the next candidate, releases all invocation-owned byte reservations, and succeeds with a fresh EvaluationContext. The retry must compare both right-side candidates and produce both nested rows. This specifically covers cancellation originating inside user comparer code, complementing the pre-cancelled-context test from P10-702. Runtime implementation was not changed because the existing candidate-loop cancellation check and deferred working-set/snapshot cleanup already express the intended behavior.

CI follow-up: retried failed jobs for workflow run 47913191552 (attempt 2); all five jobs again completed as failures immediately, with no step summaries. This points to a runner/workflow startup or infrastructure issue rather than providing evidence of a source-level test failure. The new P10-703 commit has not yet been tested by a successful workflow. Keep CI status unresolved.

## P10-702 CI observation

The GitHub Actions run triggered by the progress-document correction (`f285c4006d80ac0505414b50bd3183845a1e9b56`, run 15729) completed with `failure`; all five jobs were marked failed within roughly two seconds and exposed no step output in the job listing. This does not establish whether the new Go test itself failed to compile or whether the runner/workflow failed before executing steps. Treat CI as failed/unresolved, not passed; inspect the run logs or rerun once actionable diagnostics are available.

## P10-702 follow-up — cancellation test import correction

Corrected the test file's standard-library import so the cancellation regression references `context.WithCancel` and `context.Canceled` explicitly. This is a source-level correction to the P10-702 test commit; execution remains unverified because no Go test runner or Actions run is available in this workflow.

## P10-702 — NestedJoin cancellation cleanup and fresh-context retry

Added a cancellation regression for the eager `NestedJoin` path. A pre-cancelled host context must abort the operation and release all invocation-owned input snapshot and index reservations; retrying with a fresh EvaluationContext must succeed and reuse the successfully evaluated lazy right key without re-running its thunk. This extends existing transient index-build rollback coverage to host cancellation and explicit fresh-context recovery. No runtime code change was needed based on the inspected cleanup structure (`defer` releases both snapshots and the invocation-local working set). Formatting, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-701 — Semi-join build-memory estimate parity

Cross-checked `EstimateJoinBuildMemory` against the streaming join's actual retained reservations. This exposed two estimator defects: its supported-kind upper bound rejected both semi joins, and its match-tracking estimate omitted `RightSemi` even though the runtime allocates the right-side match bitmap for that kind. The estimator now accepts `LeftSemi` and `RightSemi`, and includes the right match-tracking charge for `RightSemi`. Added a regression that compares estimated and runtime-charged bytes for both semi kinds and verifies `Close` refunds all iterator-owned reservations. Formatting, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-700 — Join match statistics across all join kinds

Added an eight-kind `IterateWithStats` regression matrix. Each case uses one matching and one unmatched row on each side and checks build/probe rows, candidate pairs, matches, emitted row counts, and unmatched-side counters. The matrix exposed a missing diagnostic increment in the `RightSemi` right-tail path: unmatched build-side rows were correctly skipped but were not included in `UnmatchedRight`. The runtime now records that count while preserving the existing right-tail cursor behavior. Formatting, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-699 — Hash and semantic-fallback join equivalence

Added a cross-strategy regression matrix for all eight join kinds: inner, left/right/full outer, left/right anti, and left/right semi. The same duplicate/missing-key input shape is executed twice, once with scalar keys that use the hash index and once with single-element list keys that require semantic fallback. The test compares normalized output rows in order, including side selection, multiplicity, and null-extended fields. This is test-only coverage; runtime implementation and `StandardLibraryVersion` are unchanged. Formatting, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-698 — RightSemi semantic-fallback order and deduplication

Added a runtime regression using non-hashable list-valued join keys on both sides. Multiple probe rows match the same build rows, including duplicate build keys; the test verifies `JoinKind.RightSemi` emits each matched build row exactly once, omits an unmatched build row, and preserves original build-side order rather than probe encounter order. This is test-only coverage; runtime implementation and `StandardLibraryVersion` are unchanged. Formatting, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-697 — RightSemi right-tail cancellation recovery

Added a runtime regression for cancellation at the exact boundary between completing the left/probe scan and emitting the right-side tail for `JoinKind.RightSemi`. A probe source returns EOF while canceling its host context; the test verifies that EOF and the right-match bitmap remain durable, then retries with a healthy context and confirms that the matching right row is emitted once, the unmatched right row is omitted, and the tail cursor advances only on emission. This is test-only coverage; runtime behavior and `StandardLibraryVersion` are unchanged. The test commit is present; formatting, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-696 — RightSemi probe cancellation and retry

Added a runtime regression for cancellation while a lazy left-side join key is being evaluated in `JoinKind.RightSemi`. The test verifies that the canceled turn does not publish a partial match, that a healthy retry resumes the retained probe row without re-evaluating its key thunk, and that the matching right-side row is emitted exactly once from the right-semi result path. This is test-only coverage; no runtime behavior or `StandardLibraryVersion` changed. The test has been committed, but gofmt, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-695 — RightSemi empty-input and schema invariants

Added direct runtime regression coverage for `Table.Join` with `JoinKind.RightSemi` when the left input is empty, the right input is empty, or the inputs have no matching keys. The tests assert that the output schema remains anchored to the right input (including overlapping source column names) and that unmatched right rows are not emitted. This closes an edge-case gap in the semi-join matrix without changing runtime behavior or `StandardLibraryVersion`. The new test has been committed; gofmt, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-694 — LeftSemi semantics for NestedJoin

Table.NestedJoin now supports JoinKind.LeftSemi: unmatched left rows are filtered out, while each retained left row keeps all matching right rows inside the named nested table column. This matches the left-anchored shape of NestedJoin. RightSemi remains intentionally unsupported by NestedJoin because its result would require right rows to become the outer rows; use flat Table.Join for RightSemi. The M intrinsic now accepts JoinKind.LeftSemi, and StandardLibraryVersion is 94. Regression coverage exercises expansion, unmatched rows, duplicate matches, and rejection of RightSemi. Validation is pending.

## P10-693 — Flat semi-join support

Implemented the two semi-join variants for flat Table.Join. LeftSemi returns each matching left row once; RightSemi returns each matching right row once, retaining right-input order. The non-retained side is omitted from the output schema, so overlapping column names do not create false duplicate-column errors. The standard library now exports JoinKind.LeftSemi = 6 and JoinKind.RightSemi = 7, Table.Join accepts both values, and StandardLibraryVersion is 93. NestedJoin remains restricted to its existing six kinds. Added runtime and M-level regression tests. Test, race, vet, fuzz, formatting, and CI results remain unverified.

## P10-692 — Snapshot ownership for lazy Join key plans

JoinLazy now snapshots both key-column argument slices when the lazy plan is created. Previously the iterator factory copied them only when iteration began, leaving a window where caller mutation could alter the retained plan. Added a regression test that mutates both source slices before materialization and verifies the original key columns still drive the join. No public API or compatibility version changed. Exact-HEAD gofmt, tests, race, vet, fuzz, and Actions are unverified.

## P10-691 — Snapshot ownership for lazy Group plans

Unified lazy Group aggregation descriptor snapshotting across blocking GroupLazy and bounded-state GroupLocalStreaming. Both now own nested InputColumns dependency slices instead of retaining caller-owned backing arrays. Added regression coverage that mutates the original slice after plan construction and verifies the deferred iterator retains the original dependencies. No public intrinsic or compatibility version changed. Exact-HEAD gofmt, tests, race, vet, fuzz, and Actions are not yet verified.

## P10-690 — Per-cell cancellation and culture parser regression coverage

Added a cancellation check between each field conversion in the lazy Table.TransformColumnTypes row callback, so wide records yield promptly after host cancellation. Added parser tests for invariant, German, and French numeric formatting, malformed grouping, NBSP normalization, unknown culture rejection, and culture-name normalization. No public intrinsic or compatibility version changed. Exact-HEAD gofmt, focused/full tests, race, vet, fuzz, and Actions remain unverified; earlier CI jobs failed before recording executed steps.

## P10-689 — Early cancellation for Table transform argument parsing

Added preflight cancellation checks to Table.TransformColumns and Table.TransformColumnTypes before operation-list inspection, plus a second check after workspace reservation and before snapshot materialization. Added direct regressions for pre-cancelled contexts and zero budget consumption. This closes a gap where a cancelled evaluation could still inspect and materialize a large argument list. No public intrinsic or compatibility version changed. The exact-HEAD Actions run created five jobs, all of which failed before exposing any executed steps (steps=null); no source-level diagnostic was produced. Local execution was unavailable because the environment could not resolve github.com. gofmt, focused/full tests, race, vet, and fuzz remain unverified.

## P10-688 — Table.TransformColumnTypes nested argument budget regressions

Added direct runtime coverage for the two allocation boundaries in `Table.TransformColumnTypes`: outer operation/schema workspace rejection before list snapshot, and nested pair workspace rejection after the outer snapshot is admitted. The tests call the extracted parser directly and do not alter public behavior or `StandardLibraryVersion`. This is a narrow runtime-safety increment, not a broad M compatibility milestone; retain the conservative overall estimate at approximately 38% (33–43%, low confidence). Exact-HEAD gofmt, focused/full tests, race, vet, fuzz, and Actions remain unverified.

## P10-687 — Budgeted Table column transformation arguments

Hardened the argument parsing boundary for Table.TransformColumns and Table.TransformColumnTypes. Both operators now measure operation-list lengths, validate slice-size bounds, reserve outer operation/schema workspace before snapshotting, reserve nested pair storage before materialization, and check cancellation between entries. Extracted Table.TransformColumnTypes parsing into a dedicated helper and added outer operation-list budget regression tests for both operators. Nested-pair workspace is reserved before each pair is materialized. Existing lazy execution, culture conversion, nullability, MissingField and lineage behavior remain unchanged. This is targeted runtime-safety work rather than a broad compatibility milestone; retain the conservative overall estimate at approximately 38% (33–43%, low confidence). The exact-HEAD GitHub Actions run concluded failure across all five jobs, but job records show no executed steps and runner_id=0, so no source-level failure is identified. Local gofmt, focused/full tests, race, vet, and fuzz remain unverified; validation is blocked/unconfirmed.

## P10-686 — Budgeted Table reorder and column-name transforms

Hardened Table.ReorderColumns and Table.TransformColumnNames. ReorderColumns now uses the shared budgeted scalar/list column-name parser and MissingField validator, checks output-capacity overflow, reserves workspace before map/slice allocation, and checks cancellation while constructing the output schema. TransformColumnNames reserves schema snapshot and rename workspaces before invoking user callbacks, checks cancellation between generator/comparer calls, and reserves lineage workspace before construction. Added tests for pre-allocation budget rejection and callback suppression; updated exact-budget expectations. This is targeted runtime safety work rather than a broad language-coverage milestone; retain the conservative overall estimate at approximately 38% (33–43%, low confidence). Exact-HEAD gofmt, focused/full tests, race, vet, fuzz, and CI remain unverified.

## P10-685 — Budgeted Table column-shape arguments

Hardened the existing Table.SelectColumns, Table.RemoveColumns, and Table.RenameColumns implementations without duplicating their behavior. Added a shared scalar/list column-name parser that resolves list length and reserves snapshot memory before materialization. RenameColumns now bounds and reserves outer/nested pair storage and parses each pair once while preserving deterministic diagnostics. Combined workspace reservations use checked multiplication and accumulation so integer overflow cannot bypass byte-budget admission. Added budget, argument-validation, and exact/overflow-boundary regression tests. This is runtime safety and correctness work, not a broad language-coverage milestone; keep the conservative overall estimate at approximately 38% (33–43%, low confidence). Exact-HEAD gofmt, focused/full tests, race, vet, fuzz, and CI remain unverified.

## P10-684 — MissingField compatibility for Record shape APIs

Implemented optional MissingField arguments for Record.RemoveFields, Record.SelectFields, and Record.RenameFields, including Error/Ignore/UseNull behavior. Corrected SelectFields to preserve source record order, added single-pair RenameFields syntax, and budgeted nested rename pair materialization. Added end-to-end regression cases. Also corrected the Record.AddField callback to pass its active EvaluationContext. This adds meaningful standard-library behavior coverage but does not justify changing the conservative whole-project estimate; retain approximately 38% (33–43%, low confidence) until broad language compatibility suites and CI results are available. Exact-HEAD gofmt, focused/full tests, race, vet, fuzz, and CI remain unverified.

## P10-683 — Budgeted Record shape operations

Extracted Record.RemoveFields, Record.SelectFields, and Record.RenameFields into dedicated runtime helpers and routed standard-library registration through them. Added EvaluationContext-aware field/pair snapshots and workspace reservations before building maps and output slices. Record.AddField now passes its active context into thunk snapshotting. Regression coverage checks requested selection order, removal, lazy values, duplicate/collision validation, cyclic renames, and exact/one-byte-short budget admission. This is runtime correctness and maintainability work within existing APIs, not new M-language feature coverage; retain the conservative project estimate at approximately 38% (33–43%, low confidence). Exact-HEAD gofmt, focused/full tests, race, vet, and CI remain unverified.

## P10-682 — Record field inspection conformance

Expanded the Record.HasFields and Record.FieldNames regression matrix: scalar/list membership, all-present and missing-name cases, empty requests/records, declaration order, invalid field-name types, and non-forcing inspection of lazy fields. No production behavior or standard-library inventory changed. Keep the conservative overall estimate at approximately 38% (33–43%, low confidence); conformance tests for two existing functions do not justify a whole-project percentage increase. Exact-HEAD gofmt, focused/full tests, race, vet, and CI remain unverified.

## P10-681 — Record.FieldOrDefault

Added the missing Record.FieldOrDefault intrinsic with optional defaultValue, null-record handling, and correct distinction between absent fields and present fields whose value is null. Added lazy-field and invalid-argument regression coverage plus signature metadata assertions. StandardLibraryVersion is 92. Project-wide progress estimate remains approximately 38% (33–43%, low confidence); a single intrinsic addition is not enough evidence to revise the overall estimate.

## P10-680 — Record.Combine semantics

Corrected Record.Combine so later records win on duplicate field names while the first occurrence determines field order. The result preserves lazy field thunks, and superseded values are not evaluated. Added regression tests for precedence, order, laziness, and invalid inputs. StandardLibraryVersion remains 91 because this is a semantic correction to an existing function. Overall progress estimate remains approximately 38% (33–43%, low confidence); one intrinsic correction does not justify changing the project-wide estimate.

## P10-679 — List slicing conformance

Expanded the List slicing regression matrix across List.FirstN, List.Take, List.LastN, List.Skip, List.RemoveFirstN, and List.RemoveLastN. Coverage includes zero/ordinary/oversized counts, omitted and null defaults, lazy construction, bounded source demand, zero-count no-demand, and invalid argument validation before source evaluation. This is conformance coverage only; StandardLibraryVersion remains 91. Project completion estimate remains approximately 38% (33–43%, low confidence); no progress percentage adjustment is justified by tests alone.

## P10-678 — List.Range lifecycle coverage

Added tests for cancellation during source production, successful retry with a fresh context, bounded-range source/adapter cleanup at EOF, and permanent-error memoization/cleanup. No production code or standard-library version change was required. Overall project completion estimate remains approximately 38% (33–43%, low confidence); this test increment does not justify revising it. Exact-HEAD Go validation is still pending.

## P10-677 — List.Range conformance coverage

Expanded validation and boundary tests without changing runtime semantics: invalid scalar arguments must not demand the source; positive offsets beyond the end return empty; negative offsets clamp at the beginning or select a suffix; null count is equivalent to omitted count; negative-offset output budget rejection must not publish or charge a partial result. StandardLibraryVersion remains 91. Validation commands and exact-HEAD Actions are still unverified.

## P10-676 — Demand-driven List.Range

Added the List.Range intrinsic with a lazy positive-offset path, an end-relative negative-offset path, optional count handling, and retry-safe publication under byte-budget failure. Regression coverage exercises bounded demand and source cursor preservation. This is a standard-library capability increment; it does not materially change the whole-project estimate. Retain approximately 38% overall completion (33–43%, low confidence) until the capability inventory and conformance suite are refreshed. Exact-HEAD validation remains unverified.

## P10-639 — ExpandTableColumn working-set accounting

Fixed a production undercount in lazy `ExpandTableColumn`: the detached outer field vector, selected nested field vector, and replacement output field vector coexist while building a row, but the prior estimate counted only one selected-field vector. The iterator now charges both selected and output vectors before allocation and uses checked item reservations for static and dynamic widths. A budget-boundary regression distinguishes the previous 120-byte admission from the corrected 144-byte requirement. This is Runtime resource correctness, not M-language feature coverage. Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.

## P10-638 — NestedJoin index capacity accounting

Corrected a production accounting gap in eager NestedJoin: logical row-index entries were charged, but geometric slice capacity slack for hash buckets and composite fallback rows was not. The operator now reserves each append's entry plus growth slack before allocation, uses checked match-tracking and key-entry estimates, and reserves comparer ordinal storage with overflow-safe multiplication. Added helper tests. This is resource-accounting correctness, not a claim of increased M-language compatibility. Overall estimate remains approximately 38% (33–43%, low confidence); validation pending.

## P10-637 — Blocking table-operator composition budget regression

Added an end-to-end GroupIncremental → Distinct → SortBy regression. The test checks output semantics and accounts for prior retained outputs, each new output allocation, and source row-validation charges, making temporary working-set leaks observable across operator boundaries. This improves runtime reliability rather than M grammar compatibility. Keep the overall estimate conservative at approximately 38% (33–43%, low confidence); no compatibility percentage increase is claimed. Exact-HEAD validation is pending.

## P10-636 — Multi-destination reservation transfer interleavings

Added 128-round regressions for concurrent transfers to three destination contexts and for partial refund racing a context transfer. Assertions validate final token ownership and every involved context's byte balance, including exact refund on Release. This is resource-accounting reliability work, not additional M grammar or standard-library compatibility. Retain the conservative overall estimate at approximately 38% (33–43%, low confidence). Exact-HEAD validation remains pending; recent Actions failures have no retrievable step summaries or logs, so their cause is unknown.

## P10-635 — Concurrent retained-reservation ownership verification

Added two repeated concurrency regressions for the shared retained-byte reservation token: Transfer racing Release, and Reserve racing Transfer. The assertions cover both valid serialization orders and verify that context balances and token ownership converge correctly. This is reliability evidence for existing FillUp/Join/Distinct budget infrastructure, not additional M language compatibility. Retain the conservative whole-project estimate at approximately 38% (plausible range 33–43%, low confidence). Exact-HEAD gofmt, focused/full tests, race, vet, and CI remain unverified.

## P10-625 — FillUp → Join cancellation and close lifecycle

Added cross-operator lifecycle regressions for a canceled FillUp source read followed by explicit close of the Filter → Join → FillUp chain, asserting both build/probe sources close exactly once even after repeated Close. Added a terminal-path regression proving a FillUp source Close failure survives propagation through Join and is not retried during cleanup. Existing Join lifecycle tests already cover simultaneous build-read/build-close/probe-close aggregation, so this stage adds the missing FillUp composition rather than duplicating that matrix. Exact-HEAD Go tests, race detector, and vet remain pending.

## P10-624 — FillUp → Join → Filter pipeline retry

Added a lazy composition regression that reverse-fills nullable join keys before an inner join and a downstream row predicate. The predicate returns a transient cancellation on the first joined row; retry must emit all four joined rows in order without rebuilding or skipping the FillUp input. The test asserts the logical plan shape, four source rows consumed, and five predicate calls (one retry plus four joined rows). Exact-HEAD Go tests, race detector, and vet remain pending.

## P10-623 — FillUp → Filter → Distinct pipeline retry

Added a composed lazy-operator regression for reverse-fill buffering followed by row filtering and distinct elimination. The first downstream predicate call returns a transient cancellation after FillUp has buffered and processed its source; retry must continue from the preserved output checkpoint. The test checks the reverse-fill result sequence (`2, 3, null` after duplicate suppression), exact source consumption (five rows), and predicate calls (six, including one retry). Exact-HEAD Go tests, race detector, and vet remain pending.

## P10-622 — FillDown → Filter → Distinct pipeline retry

Added a cross-operator regression for `Table.FillDown` followed by lazy row filtering and distinct elimination. The first predicate invocation returns a transient cancellation; retry must preserve the original row, keep FillDown's carry-forward value intact, avoid replaying source consumption, and still produce the expected distinct output. The test also asserts exact source-row and predicate invocation counts, making duplicate reads and callback replay observable. Exact-HEAD Go tests, race detector, and vet remain pending.

## P10-621 — Table.FillDown cancellation and resume coverage

Added a cancellation regression for the lazy FillDown pipeline. The source iterator cancels the active host context while yielding its first row; the first consumer call must report cancellation, and a fresh context must resume with that row intact. The following null row must still inherit the prior value, and the source cursor must have advanced exactly twice for the two requested rows. This complements P10-620's FillUp retry coverage and checks state continuity across the shared transform/validation wrappers. Exact-HEAD Go test, race, and vet execution remains pending.

## P10-620 — Table.FillUp retry and budget checkpoint coverage

Extended FillUp lifecycle validation to cover the resumable paths that must remain distinct from permanent termination. A transient source cancellation now has a regression proving that the iterator can resume without skipping its row. A retained-byte budget rejection has a regression proving that the already-acquired source row remains pending and is not fetched twice when retried with a larger budget. These tests complement P10-619's terminal cleanup coverage and verify the operator's forward-buffering checkpoint. Exact-HEAD unit/race/vet/CI validation remains pending.

## P10-619 — Table.FillUp iterator terminal lifecycle

Hardened the lazy FillUp iterator's ownership and terminal behavior. Explicit Close before demand now prevents opening the source; Next after Close returns a stable closed-iterator error; permanent source failures are cached and replayed; source cleanup is invoked exactly once, including when Close itself fails at EOF. Transient evaluation failures still preserve resumable buffering/reverse-fill checkpoints. Added regressions for early close, permanent source failure, and EOF cleanup failure. Exact-HEAD unit/race/vet/CI validation remains pending.

## P10-618 — Unify Table transform callback error semantics

Extended the M callback boundary correction to Table.TransformColumns and Table.TransformColumnNames. Per-cell transforms, default transforms, column-name generators, and optional name comparers now enter through the budgeted M-function helpers rather than the host-only invocation path. Added integration regressions proving that an M closure returning an M error value is promoted to *MError both during lazy cell transformation and eager column-name generation. Native standard-library callbacks remain supported through the shared M invocation dispatcher. Exact-HEAD Go tests, race, vet, and CI validation remain pending.

## P10-617 — Route Table.ReplaceValue through the M callback boundary

Changed the lazy Table.ReplaceValue row transform to invoke its three-argument replacer through the budgeted M-function boundary, so interpreted closures and native standard-library functions share the same tuple admission and M-error promotion behavior. Added an integration regression where an interpreted closure returns an M error value; materializing the transformed row must surface *MError instead of treating the error value as ordinary cell data. Existing Replacer.ReplaceValue, Replacer.ReplaceText, and inline three-argument lambda cases remain covered by the standard Table.ReplaceValue suite. Exact-HEAD unit/race/vet and CI validation are still pending.

## P10-616 — Complete three-argument callback budget symmetry

Added the interpreted-M counterpart to the existing three-argument host callback helper. The new helper reserves the complete three-Value tuple before entering M code, then invokes through the established M-function boundary. Added an integration regression using a three-parameter M lambda: a one-byte-short budget rejects the call without consuming bytes, while an exact-size budget admits it and returns the expected result. This closes the helper-arity gap exposed by Table.ReplaceValue's three-argument callback path. Exact-HEAD Go tests, race, vet, and CI validation remain pending.

## P10-615 — Harden callback budget boundaries and regression fixtures

Added direct regression coverage for three-argument callback admission and overflow-safe argument-size accounting. The tests assert that a rejected three-slot tuple does not invoke user code or consume partial budget, while an admitted tuple is charged exactly once. The expanded Record/Matching Rows regressions from P10-613 also exposed incorrect pointer-style increments in three local callback counters; corrected those fixtures so the new tests are compilable and actually measure callback execution. Existing one-/two-argument and List.Sort tests remain the regression baseline. Exact-HEAD test and CI results are pending.

## P10-614 — Unify List.Sort callback admission

Completed another pass over the remaining List/Table/Record callback call sites. List.Sort's interpreted unary key selector and binary comparer were still manually reserving callback tuple bytes before invoking M functions; replaced both paths with the shared budgeted M invocation helpers, preserving the existing error context and cancellation checks. This removes another pair of hand-maintained reserve/invoke sequences and keeps argument admission behavior consistent across List.Sort, List.Generate, Table and Record callbacks. Existing List.Sort budget-boundary regressions cover both callback arities. Exact-HEAD tests and CI diagnostics remain pending.

## P10-613 — Consolidate remaining callback budget paths

Extended the budgeted invocation layer with a three-argument host callback helper and routed Record.TransformFields, Table matching-row equationCriteria (unary key selector and binary comparer), Table.Pivot aggregation, Table.ReplaceValue replacer, Table.TransformRows, and Table.TransformColumns through the common helpers. Added focused pre-invocation budget regressions for Record.TransformFields and both matching-row callback arities. Tightened the Table callback tests so their budget limit is placed immediately below the callback tuple reservation, rather than merely below the total cost observed during a successful run. Exact-HEAD tests remain pending.

## P10-612 — Close Table and M callback budget gaps

Added reusable one- and two-argument budgeted invocation helpers for interpreted M functions, matching the existing host-function helpers. Routed List.Generate condition, next-state, and selector callbacks through the M helper; its zero-argument initial callback remains uncharged. Closed previously unbudgeted Table callback paths: Group comparer and aggregation, Sort comparer, NestedJoin key comparers, and AggregateTableColumn aggregation. Added regressions for Group and NestedJoin comparer admission, Sort comparer admission, Group aggregation admission, and AggregateTableColumn aggregation admission. Budget rejection is checked before user callback execution. Exact-HEAD tests and CI validation remain pending.

## P10-611 — Verify List.Generate callback budget boundaries

Audited the list callback paths touched by the current budget pass: List.Accumulate, List.Transform/Select pipeline stages, List.TransformMany, List.Matches predicates, equation key selectors/comparers, and List.Generate already route argument-bearing calls through the budgeted invocation helpers. List.Generate's zero-argument initial callback correctly has no argument tuple to reserve. Added focused regressions proving that its condition, next-state, and selector callbacks are denied before user code runs when their one-slot reservations cannot be admitted; the selector case also verifies that a preceding successful condition remains committed. Exact-HEAD tests and CI validation remain pending.

## P10-610 — Budget List.Sort callbacks

Added pre-invocation argument-slot reservations to both List.Sort callback forms: the unary key selector reserves one Value slot per source item, and the binary comparer reserves two slots per comparison. A denied reservation is propagated as the sort error before user code executes. Added regressions for both callback arities. This is a blocking operation, so a failed sort returns no partial sorted value; its callback side effects before a later failure are not rolled back. Exact-HEAD tests and CI validation remain pending.

## P10-609 — Budget ReplaceValue and Pivot callbacks

Extended callback argument accounting to the three-argument Table.ReplaceValue replacer and the one-argument Table.Pivot aggregation function. Both paths now reserve callback tuple slots before invoking user code; Pivot continues to account separately for the aggregation input list container. Added a ReplaceValue regression asserting that insufficient callback-argument budget prevents user-code execution. Exact-HEAD tests and CI validation remain pending.

## P10-608 — Budget Table.TransformColumnNames callbacks

Applied the shared callback-argument reservation helpers to both the name-generator (one argument) and optional comparer (two arguments) paths. Reservations happen before constructing callback tuples or entering user functions. Added tests asserting that a denied name-generator/comparer call does not invoke user code. Exact-HEAD tests and CI remain pending.

## P10-607 — Budget Table.TransformColumns callback arguments

The lazy Table.TransformColumns iterator now reserves one Value slot before constructing and invoking each cell callback argument tuple. If admission fails, the field cursor is unchanged and the iterator retains the pending row/field state, allowing a later context to retry without replaying already completed cells. Added a regression for rejection-before-callback and successful retry. Exact-HEAD Go tests and CI validation remain pending.

## P10-606 — Budget Table.TransformRows callback arguments

Reserved the temporary one-Value callback argument tuple before invoking the user transformation in the lazy `Table.TransformRows` generator. A byte-budget rejection now occurs before user code runs and remains retryable with the same pending source row; successful attempts charge the callback tuple independently from the generator's retained output cache. Added a regression covering rejection-before-callback and retry with a fresh evaluation context. Exact-HEAD Go tests and CI validation remain pending.

## P10-586 — Release partial membership state on terminal failure

Centralized the membership builder's retained-state teardown and applied it to the defensive EOF iterator-close failure path as well as ordinary close. A permanent source failure after a successfully indexed prefix now has explicit regression coverage: the iterator, pending value, and partial membership containers must all be released, while subsequent advances return the original sticky terminal error. The concrete ListIterator.Close implementation currently always returns nil, so the EOF-close-error branch is defensive and is not directly inducible with the current iterator type. Exact-HEAD Go validation remains unverified.

## P10-585 — Partial membership-builder initialization rollback

Extracted later-input builder creation into `newListSetMembershipBuilders`. If initialization fails at input N, the helper closes every earlier builder before returning the input-indexed error; no partially initialized builder slice escapes. The lazy Intersect/Difference path now uses this single rollback boundary and then releases the rest of its operation state. Added a regression with a valid generated first input and malformed second list to exercise the partial-initialization failure path. Exact-HEAD Go validation and CI remain unverified.

## P10-584 — Reject advancing a closed membership builder

Added an explicit closed lifecycle state to membership builders. Previously, closing an incomplete builder cleared its iterator; a later `advance` could then call the nil-safe iterator method, observe a false EOF, and incorrectly mark the empty/partial builder as successfully completed. `advance` now returns a stable wrapped closed-builder error before checking completion, and repeated close remains idempotent. Added regression coverage proving a closed builder cannot be advanced or mistaken for a completed index. Exact-HEAD Go tests and CI remain unverified.

## P10-583 — Closing a membership builder releases partial state

Changed the membership builder's explicit close path to release its iterator, pending item, and every membership-index container it still owns. A completed index must be transferred with `takeListSetMembershipIndex` before the builder is closed; after transfer, close remains harmless because the builder no longer owns that map. Added a budget-boundary regression that first indexes one scalar, retains the next item as pending after a byte-limit error, closes the builder, and verifies that both the partial index and pending value are cleared. Exact-HEAD test and race-test results remain unverified.

## P10-582 — Independent membership indexes survive multiple builder teardowns

Added a multi-builder regression that constructs two distinct membership indexes, completes and transfers them independently, closes both original builders, and then runs the combined Intersect filter. The expected result is `[4]`, proving that each transferred index remains independent and usable after both source builders are torn down. This is committed regression coverage; exact-HEAD Go test and race-test results remain unverified.

## P10-581 — Transferred membership index survives builder teardown

Extended the ownership-transfer regression to close the completed builder after the index has been transferred, then execute Intersect with the transferred index and verify the expected ordered values. This checks that builder teardown does not invalidate the new owner. The regression is committed; exact-HEAD Go formatting, unit, race, and vet runs remain unverified.

## P10-580 — Explicit lazy membership-index ownership transfer

Extracted the completed-index handoff into `takeListSetMembershipIndex` and added a regression that drives a membership builder through EOF, verifies its map field is cleared, and proves the transferred index still produces the expected Intersect output. This makes the memory-lifetime optimization directly testable. Exact-HEAD gofmt, unit, race, and vet validation remain unconfirmed.

## P10-579 — Transfer completed lazy membership index ownership

After a lazy set-membership builder reaches EOF, its map is transferred into the membership slice and the builder's set field is immediately zeroed. This avoids retaining a second map reference in the completed builder array for the lifetime of the streamed result. Public behavior is unchanged; exact-HEAD formatting, unit, race, and vet validation remain unconfirmed because the latest Actions jobs fail without retrievable logs.

## P10-578 — Lazy set cursor isolation across both failure phases

Expanded failed-cursor isolation to both List.Intersect and List.Difference. Added a second regression for permanent errors raised while building a membership index: closing the first failed cursor must not alter the terminal cause observed by an independent cursor. Exact-HEAD formatting, unit tests, race, vet, and fuzz remain pending CI evidence.

## P10-577 — Failed lazy set cursor isolation

Added a regression for shared List.Intersect results where one independent cursor consumes a published prefix, observes a permanent source failure, and closes. A second cursor must still replay the complete prefix and observe the same terminal cause. Exact-HEAD formatting, tests, race, and vet remain unverified; recent Actions runs fail before exposing runner steps.

## P10-576 — Lazy set cursor close isolation

Added lifecycle coverage for shared List.Intersect and List.Difference results. Closing an independent cursor before demand or after reading a cached item must not close the shared generator or interrupt another cursor. Repeated Close and Next-after-Close are also checked. Exact-HEAD gofmt, tests, race, and vet remain unverified because current Actions jobs fail before runner steps execute.

## P10-575 — Cancellation isolation between lazy set consumers

Added independent-cursor cancellation isolation coverage for List.Intersect and List.Difference. A pre-canceled cursor must not advance or poison the shared lazy result; a separate live cursor drains the result, after which the canceled cursor resumes from its original position and observes the complete ordered output. Exact-HEAD gofmt, tests, race, and vet remain unverified because recent Actions jobs fail before runner steps execute.

## P10-574 — Concurrent lazy set consumers

Added a 24-consumer concurrency regression for one shared List.Intersect result. Independent iterators must observe identical ordered output while the first-input and membership source generators are each consumed exactly once through EOF. Exact-HEAD gofmt, tests, race, and vet remain unverified because recent Actions jobs fail before runner steps execute.

## P10-573 — Retryable lazy set builder allocation

Separated outer-input collection from membership-builder initialization. A byte-budget failure while reserving the parallel builder/index slices now preserves collected inputs and retries the allocation phase with a fresh EvaluationContext, rather than skipping initialization after the collection flag was set. Added a generator-backed regression test verifying correct output, one-time membership-source reads, and stable EOF. Exact-HEAD gofmt, tests, race, and vet remain unverified because Actions jobs fail before runner steps execute.

## P10-572 — Lazy set-filter cancellation retry windows

Added deterministic cancellation-window coverage for List.Intersect and List.Difference. Each operation is exercised across 64 cancellation checkpoints; canceled first demands are retried on the same iterator with a fresh EvaluationContext, and the complete output sequence is checked for loss, duplication, and ordering changes. Exact-HEAD gofmt, tests, race, and vet remain unverified until Actions runner steps execute.

## P10-571 follow-up — Cleanup on outer-input failures

Extended the same terminal cleanup path to permanent outer-iterator errors, invalid outer elements, and outer cursor-close failures. This prevents retained first/remaining inputs and pending values from surviving those terminal paths.

## P10-571 — Lazy set-filter lifecycle cleanup

The lazy List.Intersect / List.Difference pipeline now releases outer/delegate iterators, builder cursors, pending values, membership indexes, and retained source references on successful EOF and permanent failure. Successful completion is sticky EOF. Transient failures during final filter preparation preserve state for retry. Added regression coverage for stable EOF and no post-completion source reads. Exact-HEAD gofmt, tests, race, and vet remain unverified because Actions jobs still fail before runner steps execute.

## P10-570 — Retained outer-input memory budget

The lazy List.Intersect / List.Difference collector now grows its retained outer-input slice explicitly, reserving the exact additional Value backing-array capacity before allocation. A consumed input is held in a pending checkpoint when reservation fails, so a later demand can retry without rereading it. Added a generator-backed regression test for this checkpoint. Exact-HEAD gofmt, tests, race, and vet remain unverified because Actions jobs still fail before runner steps execute.

## P10-569 — Lazy membership state allocation budget

The lazy List.Intersect / List.Difference path now computes and reserves the combined backing storage for its parallel membership-builder and membership-index slices before allocating either. Checked arithmetic prevents size overflow, and a failed reservation preserves the already-collected outer inputs so a later demand can retry with a larger context. Added a retry regression test. Exact-HEAD formatting, tests, race, and vet remain unverified because Actions jobs still fail before runner steps execute.

## P10-568 — Rational fingerprint destination preflight

Rational fingerprinting now reserves its encoded destination Builder growth, including the length prefix, before materializing RatString output. Formatter intermediate memory is charged separately after destination reservation succeeds. Added regression coverage for both preflight ordering and formatter-budget exhaustion. Exact-HEAD gofmt, tests, race, and vet remain unverified because Actions jobs still fail without runner steps.

## P10-567 — Fingerprint encoder growth budget

The eager composite fingerprint encoder now reserves a conservative backing-buffer growth allowance before expanding its strings.Builder storage. Writes are preflighted through a shared capacity check, while the initial 128-byte reservation remains unchanged. Added a regression test proving a large Text fingerprint fails before buffer growth. Exact-HEAD formatting, tests, race detection, and vet remain unverified because GitHub Actions jobs still fail before runner allocation.

## P10-566 — Rational fingerprint formatting budget

Numeric fingerprinting now estimates decimal formatting memory from
`big.Int` bit lengths before invoking `big.Rat.RatString()`. Non-integer
rationals reserve for numerator/denominator intermediates and the combined
string. Regression tests cover estimate bounds and pre-format budget failure.
Runtime execution validation remains outstanding because CI runners are not
being allocated.

## P10-565 — Fingerprint scratch allocation budgeting

The eager composite fingerprint encoder now reserves its initial scratch
buffer before allocation and reserves a conservative per-field allowance
before copying/sorting eager Record fields. Persistent index-key storage
continues to be charged separately. Exact-budget tests were updated and a
Record scratch-preflight regression was added. Runtime validation remains
outstanding because CI runners are not being allocated.

## P10-564 — Cleanup of permanently aborted snapshots

Added explicit recursive cleanup for `distinctSnapshotState`. Permanent
snapshot failures in the List.Intersect / List.Difference streaming path now
release nested iterators, pending children, source values, and partial output
buffers. Transient cancellation and budget failures retain resumable state.
Added nested-source cleanup regression coverage. Runtime validation remains
outstanding pending a functioning CI runner.

## P10-563 — Sticky terminal errors across set filters

The lazy outer collector and first-input stream used by `List.Intersect` and
`List.Difference` now retain permanent failures after closing their
iterators. Repeated demands return the original terminal error instead of
mistaking a closed iterator for EOF or continuing from partial state.
Transient evaluation failures remain resumable. Added repeated-demand
regression tests for permanent outer-input and first-input failures. Runtime
execution validation remains outstanding because CI jobs have no runner steps.

## P10-562 — List membership builder terminal state

The incremental `List.Intersect` / `List.Difference` membership builder now
retains permanent read, insertion, and iterator-close failures. Repeated
advances return the same terminal error instead of attempting to use a closed
iterator. Transient budget/cancellation failures remain resumable. Added a
regression test for repeated advancement after a permanent source failure.
Go formatting, tests, race detection, and vet remain unverified because the
available GitHub Actions jobs have not started runner steps.

## P10-561 — List.Sort comparer diagnostics

Invalid results from a binary `List.Sort` comparer now report the original
source indexes of the compared elements. This uses the indexes retained in
`listRankedValue`, so diagnostics remain tied to input positions rather than
the sort algorithm's transient positions. Added a focused regression test.
Formatting, Go tests, race detection, and vet remain unverified in this session.

## P10-560 — Cancellation parity for scalar set lookups

Fixed a cancellation-check gap in `listValueSet.containsWithFingerprint`.
Scalar map probes now observe the active EvaluationContext cancellation state
at the same shared entry boundary as composite fingerprint probes. Added a
focused canceled-scalar-hit regression test; the cursor remains unchanged on
cancellation. Formatting, focused/full Go tests, race, and vet were not run in
this editing session; CI must provide execution evidence.

## P10-559 — Scalar index for ContainsAll and ContainsAny

Added a lazily initialized scalar index for `List.ContainsAll` and
`List.ContainsAny` when the source is a plain eager list containing only
scalar values and default equality is in use. The index is built only after
the first requested value, preflights all source values before charging
memory, and uses the existing context-aware set insertion path. Composite,
lazy, generated, view, zip, concat, and custom-comparer inputs retain the
structural scan path. Added direct tests for results, byte-budget failure,
empty-request identities, and composite fallback. Exact-HEAD Go tests,
formatting, race, vet, and CI remain unverified.

## P10-558 — Scalar index for List.PositionOfAny

Added a budget-aware scalar-key index for `List.PositionOfAny`. When target
keys are scalar and no custom comparer is supplied, the function builds the
existing `listValueSet` once and uses indexed membership during the source
scan. Composite keys and custom comparers retain the prior comparison path.
The index charges byte budget before insertion. Added direct tests for scalar
equality, budget exhaustion, no-match, and All occurrence behavior. Exact-HEAD
Go tests, race, vet, and CI remain unverified.

## P10-557 — Position API occurrence acceptance

Added M-source regression coverage for `List.PositionOf` and `List.PositionOfAny` across First, Last, and All, including overlapping targets, empty targets, no-match behavior, and record-key selection through equation criteria. This is acceptance coverage for the shared scanner introduced in P10-556; it does not establish new runtime semantics or justify increasing the whole-project estimate. Keep the conservative baseline at approximately 38% (33–43%, low confidence) until broader conformance evidence and exact-HEAD validation are available. The new tests have not been executed in this editing session.

## P10-556 — Shared List position scanner

Extracted the common occurrence validation, First/Last/All position collection, iterator lifecycle, context-aware reads, and close-error propagation used by `List.PositionOf` and `List.PositionOfAny`. A follow-up correction tracks match existence independently of the Last-mode index so All mode returns its collected positions correctly. Exact-HEAD Go tests, formatting, race, vet, and CI remain unverified.

## P10-548 — List membership quantifiers

Implemented the structural-equality forms of `List.ContainsAll` and `List.ContainsAny`, including lazy traversal, early termination, generated source lists, and iterator cleanup. Optional equation criteria remain future work. This bounded standard-library increment does not justify changing the conservative whole-project estimate (approximately 38%, range 33–43%, low confidence). Exact-HEAD Go validation and CI remain unverified.

## P10-547 — List predicate quantifiers

Added streaming `List.MatchesAll` and `List.MatchesAny`, including M-source coverage for short-circuiting, empty-list identities, generated input, and error boundaries. This is a bounded standard-library increment; retain the conservative whole-project estimate at approximately 38% (33–43%, low confidence). It does not justify a percentage increase before broader specification and differential-conformance audits. Exact-HEAD formatting, tests, race, vet, and CI remain unverified.

# Project Progress

Last assessed: 2026-12-05  
Current baseline: **approximately 38% complete** (working estimate; plausible range 33–43%; low confidence).

This is an engineering-coverage estimate against the full project goal: a broadly compatible, dependency-free Power Query M frontend and runtime in Go. It is **not** a Microsoft compatibility percentage, a test-pass rate, or a count of implemented functions. A substantial amount of specification conformance, compatibility testing, and release hardening remains.

## Capability-weighted estimate

The weights below are a provisional planning model. Scores reflect the presence and maturity of documented foundations, not merely whether an API exists.

| Capability area | Weight | Estimated area completion | Weighted contribution | Main remaining work |
|---|---:|---:|---:|---|
| Lexer and lexical conformance | 15% | 45% | 6.75% | Finish production-by-production audit, long fuzz acceptance, exact spec fixtures |
| AST and parser grammar | 15% | 45% | 6.75% | Complete grammar coverage, recovery, edge cases, grammar-derived conformance fixtures |
| Semantic analysis and type system | 10% | 40% | 4.00% | Broader M type inference, diagnostics, scoping and conformance validation |
| Evaluator, values and lazy runtime | 15% | 55% | 8.25% | Complete evaluation semantics, recursion/error/cycle edge cases, conformance suite |
| Standard library | 10% | 35% | 3.50% | Expand coverage and verify M-compatible argument, null, error, ordering and culture semantics |
| Table and query execution engine | 15% | 55% | 8.25% | Complete source/transform streaming chains, operators, schema semantics, resource lifecycle and M behavior |
| Compatibility and differential conformance | 10% | 5% | 0.50% | Build systematic specification-derived fixtures and differential test corpus |
| Host integration | 5% | 45% | 2.25% | Harden protocol, cancellation, capabilities, value codec, lifecycle and API contracts |
| Release hardening and performance | 5% | 10% | 0.50% | Fuzzing, race testing, benchmarks, profiling, documentation and release gates |
| **Total** | **100%** |  | **40.75%** | |

The table's weighted arithmetic is approximately 41%; the headline 38% applies a conservative uncertainty discount because several area scores are based on implementation records rather than complete conformance audits. Report future estimates as a range until the acceptance inventory is audited end-to-end.

## Current workstream

**P7-18 — List-to-Table streaming integration: approximately 55% complete (low confidence)**

- Initial lazy source adapter supports generator-backed and indexed M lists without whole-list materialization.
- Schema inference reads the first record's field names without forcing field values; explicit column-name lists avoid probing the source at construction.
- Row production projects only selected schema fields, preserves deferred errors, and supports MissingField.Error and MissingField.UseNull. MissingField.Ignore is correctly rejected for this intrinsic.
- The records-table iterator has terminal, idempotent Close semantics and independent repeat traversals.
- Direct runtime and M source-level tests cover dynamic list input, schema options, lazy selected-field projection, missing-field handling, and lifecycle behavior.
- Workstream estimate: approximately 55% (low confidence). The source adapter, explicit name lists, typed table schemas, missing-field behavior, iterator lifecycle, and one nested-type validation budget path are implemented; broader resource propagation, Table operator composition, and conformance remain open.
- Remaining: a full row/byte budget audit across all List/Record/Table paths, all Table operator combinations, cancellation/close/error paths, and specification-derived compatibility tests.
- Exact-HEAD Go tests, race, vet, formatting, fuzz, and CI are not yet confirmed for the current source snapshot.

## Estimate interpretation

- The project is not close to full M compatibility merely because the evaluator, standard library, and table engine have broad initial implementations.
- The largest uncertainty is compatibility coverage: the implementation needs systematic grammar/runtime fixtures and differential validation, not only more functions.
- Reassess this baseline after a capability inventory and exact-HEAD validation campaign. Do not increase the overall percentage solely because a large code batch was committed.

- Follow-up hardening: transient cancellation/deadline errors no longer poison the shared dynamic-list cache; a retry with a live context can resume. Full table iterator budget and lifecycle audit remains open.


- P7-21 follow-up: lazy table row validation now shares the caller's EvaluationContext with nested type checks; generated-list type validation uses ListLengthWithContext; byte-budget failures no longer poison dynamic-list caches. Regression coverage verifies a failed low-budget attempt can be retried with a larger budget. Exact-HEAD CI is pending for the current batch.


- P7-21 List follow-up: dynamic length inspection is now explicit/context-aware; List.Combine, List.Zip, List.LastN and runtime type inference forward the caller's context; lazy list adapters use the consumer context when forced. Added regression coverage for budgets, retry, dynamic sources and demand-free zero-count operations. This closes several List-specific context leaks but does not complete the Record/Table budget audit. Overall estimate remains 38%; P7-18 remains 55%.


- P7-21 Record/thunk follow-up: transient evaluation-context failures (cancellation, deadline, row budget, byte budget) now reset a failed thunk to pending and preserve its evaluator for a later retry. Successful results and permanent source errors remain memoized. Regression tests cover all four transient classes and successful post-retry memoization. Overall estimate remains 38%; P7-18 remains 55%.


- P7-21 Record conversion follow-up: Record.ToTable now exposes a repeatable lazy iterator and forces each record field only when its corresponding row is consumed. Regression tests verify no field is forced at construction and that field demand follows row order. Overall estimate remains 38%; P7-18 remains 55%.


- P7-21 Record transformation follow-up: Record.ReorderFields now rearranges lazy field descriptors without forcing values; Record.TransformFields defers selected input evaluation and transformation until the output field is read. Tests cover lazy construction and targeted access. Overall estimate remains 38%; P7-18 remains 55%.


- P7-21 Record/List conversion follow-up: Record.FieldValues and Record.ToList now expose lazy lists backed by field thunks; Record transforms and Record.ToTable retain demand-driven evaluation. Lazy finite Record/List diagnostic formatting preserves existing readable output. Overall estimate remains 38%; P7-18 remains 55%.


- P7-22 Record/List/Table conversion: Record.FromList now creates lazy fields from known-length lists; Record.FromTable now streams through its validated iterator and closes on all paths. Regression coverage includes laziness, duplicate names, and early iterator termination. Overall estimate remains 38%; P7-18 remains 55%.


- P7-23: `Table.ToRecords` now exposes a lazy, cached, repeatable list; transient cancellation/resource-byte failures can reopen the source and resume from the cached prefix. Regression tests cover incremental access and cancellation recovery. Overall estimate remains 38%; P7-18 remains 55%.


- P7-23 compatibility follow-up: all ToRecords consumers now materialize through `ListWithContext` and use the consuming context for row-budget accounting. Earlier CI exposed and drove this adjustment; latest exact-HEAD validation is pending.


- P7-24 lazy column budget recovery: `Table.Column` now treats cancellation/deadline/row-budget/byte-budget failures as transient, closes the interrupted iterator, and reopens/replays the cached prefix under a later consumer context. The generic dynamic-list cache now uses the same transient-error classifier as thunks, including row-budget failures. Regression tests cover a shared-context row-budget interruption and successful continuation with a larger budget. Overall estimate remains 38% until exact-HEAD CI confirms the batch; P7-18 remains approximately 55% pending broader composition and conformance work.


- P7-25 composition acceptance: added end-to-end `JoinLazy → GroupLocalStreaming → aggregation` tests covering ordered group results, repeatable plan shape, full-consumption cleanup, and early-consumer-close propagation to both join inputs. Unit tests and pinned Unicode table verification passed on commit `f3624dd`; lexer fuzz, static analysis, and race detector are still running. Overall estimate remains approximately 38% (33–43%, low confidence); this is integration coverage, not a broad compatibility milestone.


- P7-26 pipeline composition acceptance: added an additional `Window → Filter → Project → Distinct` integration chain, asserting logical plan ancestry, demand-free construction, stable distinct output, and exactly-once source cleanup. Added cancellation propagation coverage through `Window → Filter`, including source closure. CI validation is queued for the implementation commit; overall estimate remains approximately 38% (33–43%, low confidence), with no compatibility-percentage increase claimed.


- P7-27 composition acceptance: added `Join → Filter → Project → GroupLocalStreaming → aggregation` integration coverage. The fixture checks logical-plan ancestry, filtered/grouped output, and exactly-once closure of both join inputs. This extends end-to-end Table pipeline validation; it does not establish broader M compatibility. Exact-HEAD CI is pending. Overall estimate remains approximately 38% (33–43%, low confidence).


- P7-27 CI correction: exact-HEAD workflow 46654213731 failed during runtime package compilation because the Join/Filter/Project/Group acceptance test retained an unused math/big import. Formatting passed; unit tests did not complete, and downstream Unicode/fuzz/vet/race steps were skipped. The import is removed in the follow-up commit; P7-27 is not considered CI-accepted until the new exact-HEAD workflow passes.
- P7-28 cancellation lifecycle: extended the Join → Filter → Project → GroupLocalStreaming chain with a cancellation injected by the first row predicate. The regression asserts that cancellation is returned and both Join input iterators close exactly once. This tests cancellation after Join build/probe initialization rather than only cancellation before the first read. Overall estimate remains approximately 38% (33–43%, low confidence) pending full compatibility and exact-HEAD validation.


- P7-29 Join build-budget failure lifecycle: added a regression where the build side materializes within the row budget but the initial 64-byte Join hash-index reservation exceeds the 63-byte evaluation budget. The test verifies the error remains observable on subsequent Next calls and explicit Close, both source iterators close exactly once, and the rejected reservation does not consume bytes. This validates cross-stage cleanup after build materialization, not just cancellation.


- P7-30 GroupIncremental accumulator budget: added deterministic tests for both factory-time retained state and post-Add accumulator growth. The growth case allows the 152-byte group descriptor and first 16-byte accumulator increment (168 bytes total), then rejects the second increment; it verifies the budget/stat counters remain at 168/16, the accumulator mutation is discarded with the failed operation, and the source iterator closes once. The factory-time case rejects a 40-byte initial accumulator footprint after the 152-byte descriptor and verifies the failed charge is not recorded and the source closes once.


- P7-31 Table.ToRecords lifecycle correction: aligned the lazy list adapter with Table.Column's close-error contract. Source/EOF errors now preserve cleanup failures; transient retry is allowed only after successful cleanup, and close failure makes the adapter terminal. Added regressions for primary-plus-close error, EOF close error, exactly-once close, and no reopen. This is reliability hardening within the Table/conversion workstream, not a new M compatibility milestone. Overall project estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD validation is pending.


- P7-32 Table.Column lifecycle acceptance: added tests for retry after successful cancellation cleanup, terminal behavior when cleanup itself fails, and EOF close-error propagation. Audited nearby adapters and confirmed `Record.FromTable` already joins close errors, while lazy Record/List value adapters do not own external Table iterators. This strengthens Table conversion lifecycle evidence without increasing the broad M compatibility estimate; overall remains approximately 38% (33–43%, low confidence). Exact-HEAD CI pending.


- P7-33 dynamic list slicing retry fix: dynamic `List.Skip` and `List.Range` now checkpoint each successfully skipped source item. A transient cancellation/byte-budget failure no longer causes retry to repeat the full offset and silently drop additional elements. Regression tests cover failure after one skipped item and fresh-context continuation through items 4 and 5. This is runtime correctness hardening; overall estimate remains approximately 38% (33–43%, low confidence) until broader compatibility inventory is re-assessed. Exact-HEAD CI pending.


- P7-34 nested cancellation recovery: added M-source integration coverage through Transform → Skip/Range → dynamic generator pipelines. Cancellation occurs after the source yields one item but before the requested offset is complete; retry under a fresh context must return the exact expected suffix. This strengthens retry correctness evidence but does not change the broad compatibility estimate (approximately 38%, 33–43%, low confidence). Exact-HEAD CI pending.


- P7-35 concurrent lazy-list contract: the generator cache serializes concurrent indexed reads, while each `ListIterator` cursor is single-consumer. Added a race-oriented test with reverse-order concurrent indexed access and exact-once generator production, plus separate-iterator coverage. The prior exact-HEAD workflow failed at Unit tests after formatting passed; this batch fixes the test imports and adds coverage, but the new workflow must complete before any validation pass is claimed. Overall estimate remains approximately 38% (33–43%, low confidence); concurrency hardening is not a broad M-compatibility milestone.


- P7-36 consumer cancellation isolation: fixed a test expectation after CI showed that 64 indexed reads require 64 generator calls, not an additional EOF probe. Added a regression where one iterator is canceled after a successful item while a second independent iterator over the same dynamic list continues from the shared cache through EOF. This exercises context-scoped error handling and independent cursor ownership. Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation is pending.


- P7-37 dynamic-list budget isolation: added a two-consumer regression in which a one-row-budget iterator fails after consuming the first item, while an independent iterator with a larger budget reuses that cached item and produces the remaining suffix. The test asserts the row-budget error and exactly-once source production. This is consumer-context reliability hardening; overall estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD CI and full validation remain pending.


- P7-38 `List.TransformMany` retry correctness: fixed a state-loss bug where the outer or inner iterator advanced before its corresponding transform callback succeeded. The adapter now checkpoints consumed values, retries the pending callback at the same output index, and passes the active consumer context to both iterator levels. Added a M-source regression: the second result callback exhausts a one-row budget, then a fresh context retries and receives the expected second inner value instead of silently reaching EOF. This is a runtime correctness improvement but not a broad M compatibility milestone; overall progress remains approximately 38% (33–43%, low confidence). Exact-HEAD CI is pending.

- P7-38 validation correction: the first workflow on 4fd7566 failed before tests because a generated Go test import contained literal escaped newline/tab characters. Fixed in 0354395; added collectionTransform budget-failure recovery coverage in d02b88c. This adds retry evidence for both TransformMany callbacks, but no overall compatibility progress is claimed. Exact-HEAD CI remains pending.

- P7-39 higher-order composition: fixed a second source-consumption bug in dynamic List.Transform by checkpointing the input until its callback succeeds. Added M-source tests for TransformMany → Transform recovery and List.Generate selector retry without duplicate state advancement. This improves lazy-runtime correctness evidence only; the overall project estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD CI is pending.


- **P7-40 — Nested higher-order retry acceptance:** added M-source coverage for `TransformMany → TransformMany`, including a transient result-callback budget failure in the outer adapter and exact output-order verification after retry. Added a phase-by-phase `List.Generate` retry matrix for initial, condition, next, and selector callbacks. The fixtures assert callback invocation counts as well as values, proving that successful state transitions are not repeated and pending callbacks resume without skipping output. This is runtime reliability/conformance evidence, not a broad language-compatibility milestone; overall estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD CI is pending.


- P7-40 validation correction: exact-HEAD workflow 46664196154 passed formatting but failed one new List.Generate retry test. The test incorrectly used a one-row budget for a callback chain that necessarily invokes multiple callbacks before producing one output. Reworked the fixture to inject one transient failure into each callback phase independently, then resume with a fresh context. This corrects the test design; it does not indicate a production runtime defect. The corrected exact-HEAD CI must pass before P7-40 is accepted. Overall estimate remains approximately 38% (33–43%, low confidence).


- P7-41 — Streaming List search: List.Contains and List.PositionOf now traverse through ListIterator and stop at the first match instead of materializing the entire input list. This allows short-circuiting over generated/infinite lists and avoids forcing deferred tail values after a match. Added tests proving first-match short-circuiting and propagation of deferred tail errors when no match exists. This is a standard-library/runtime correctness and efficiency improvement; the overall project estimate remains approximately 38% (33–43%, low confidence). The corrected P7-40 and P7-41 exact-HEAD CI is not yet confirmed.


- P7-42 — Streaming numeric List folds: List.Sum and List.Average now consume values through ListIterator and fold exact rational values incrementally instead of materializing the input list. Existing null handling is preserved (ignored by both operations; Average returns null when no numeric values exist). Added generated-list tests for exact fractional results and complete EOF consumption. This improves memory behavior for large finite/generated inputs but does not increase the overall M compatibility estimate, which remains approximately 38% (33–43%, low confidence). Exact-HEAD validation is pending.


- P7-43 — Demand-driven List.Combine and List.Zip: Combine now advances an outer list iterator and one current inner iterator, emitting a single flattened value per requested output. It no longer asks every inner list for its full length during construction, so generated/infinite inner lists can be consumed incrementally. Zip now captures the finite outer list of source lists but reads each source by output index only when requested; it terminates at the first shortest-source boundary and does not force later sources at that index. Added tests for no eager inner reads, transient Combine retry without item loss, Zip shortest-input termination without over-reading longer inputs, and empty outer input. Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD CI pending.

## P7-44 — Streaming List filtering and stable distinct

- Dynamic List.RemoveNulls now skips null values on demand rather than materializing the full source.
- Dynamic List.Select now evaluates predicates only as output values are requested and retains the current input until its predicate succeeds.
- Dynamic List.Distinct now emits a stable unique prefix incrementally, retaining its pending item and comparison cursor across transient evaluation failures. Retained composite values are snapshotted to preserve the established value-lifetime behavior.
- Existing finite-list execution remains eager for compatibility with the current finite list representation and diagnostic formatting; this batch does not claim every finite filter is now lazily indexable.
- Added generated-source tests for no-work construction, prefix demand, stable duplicate elimination, and retry after transient source failures.
- Overall estimate remains approximately 38% (33–43%, low confidence). This is a focused improvement in dynamic List execution, not a compatibility milestone.
- Exact-HEAD formatting, unit tests, race, vet, fuzz, Unicode verification and CI remain pending until executed/reported for the final commit.

## P7-45 — Generated-input List.Union

- Added a generator-backed List.Union path whenever the outer list or any inner list is dynamically generated; ordinary finite inputs retain the established eager result representation.
- Union now consumes outer lists and inner items only as output is requested, preserves first-occurrence order, and compares values using the runtime structural equality rules.
- Pending input lists, current inner cursors, pending values, and equality-comparison positions are retained across transient read/comparison failures so retries do not silently skip source values.
- Retained composite values are snapshotted before being added to the stable seen set.
- Added tests for no eager reads at construction, stable union across finite and generated inner inputs, and recovery after a transient inner-source read failure.
- Intersect and Difference remain eager in this batch; they need a separate semantics/performance pass because membership in later inputs affects whether an earlier candidate may be emitted.
- Overall estimate remains approximately 38% (33–43%, low confidence). This is a targeted List runtime improvement, not a general compatibility milestone.
- Exact-HEAD formatting, unit tests, Unicode verification, fuzz, vet, race, and CI are not yet confirmed.


## P7-46 — Streaming List.Intersect and List.Difference over generated first inputs

- Added a generator-backed execution path when the first input list is generated. The outer list-of-lists is validated/materialized as before; subsequent membership lists are materialized once because every candidate must be checked against them before it can be emitted.
- The first input is now consumed incrementally. Results retain first-input order, suppress duplicates, use context-aware structural equality, and snapshot retained composite values.
- Pending first-input values and equality cursors survive transient source/comparison failures; retries do not advance past an unprocessed candidate.
- All-finite inputs retain the previous eager implementation. This is not full streaming for an unbounded outer list or for generated later membership lists.
- Added tests for stable Intersect/Difference results, construction without consuming the generated first input, and retry after a transient first-input read failure.
- Overall estimate remains approximately 38% (33–43%, low confidence); this focused list-runtime improvement does not materially change broad language compatibility.
- Validation: repository edits are committed, but no local Go toolchain execution was performed. Exact-HEAD CI must complete before formatting/tests/static-analysis can be reported as passing.


## P7-47 — Retry acceptance for set-operation equality scans

- Added regression coverage for transient failures while Intersect/Difference compare a candidate against a nested generated membership list.
- Added coverage for transient failures during duplicate detection against the previously emitted set. The retry must resume the same candidate and comparison position; it must neither skip the candidate nor emit a duplicate.
- These tests exercise the resumable comparison cursors already implemented in P7-46; no new compatibility percentage is claimed.
- Overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD CI is required to confirm the fixtures and implementation; no local Go toolchain execution was performed.

## P7-48 — Scalar indexes for List set operations

- Added a reusable per-operation value set: Null, invalid, logical, text and exact-rational number values use typed scalar keys for average O(1) membership lookup.
- Lists and records deliberately remain on the context-aware structural comparison path. This avoids unsafe hashes over lazy/generated composites and preserves retryable nested evaluation failures.
- Applied the index to finite and generated List.Distinct, List.Union, List.Intersect and List.Difference paths. Stable order, first-occurrence semantics and composite snapshots remain unchanged.
- Added tests for exact numeric normalization (for example, 1.00 and 1), cross-kind separation, null/invalid handling, structural fallback, and cursor retention after a transient nested-list failure. Added a 10K scalar lookup benchmark; it has not yet been executed.
- Complexity improvement is intentionally scoped: scalar membership no longer scans the accumulated set or membership list linearly; list/record structural comparisons can still be linear and may force nested values.
- Overall estimate remains approximately 38% (33–43%, low confidence). This is a runtime performance improvement, not a broad M compatibility milestone.
- Validation: no local Go toolchain execution was performed. Exact-HEAD CI, formatting, unit tests, race, vet, fuzz and Unicode verification remain unconfirmed.

### P7-48 validation follow-up

- Fixed a retry-state defect found while running the complete suite: List.Generate now checkpoints a successful condition callback across selector retries and commits a next-state transition only after the Next callback succeeds.
- Updated legacy Combine/Zip tests to materialize lazy results when asserting complete output, and corrected set-operation fixtures to match stable set semantics and nested composite values.
- Kept the Combine count fixture bounded because List.Count over the current generator-backed Combine path enumerates its output. Demand-driven skipping without forcing discarded items in a generated Combine pipeline remains an explicit compatibility/performance follow-up.
- The exact latest HEAD has a GitHub Actions run queued; earlier runs exposed issues that were fixed in subsequent commits. No full-suite pass is claimed until the final run completes.

## P7-49 — Known-length List.Combine segments

- Added an indexed concatenation representation when the outer Combine argument is a strict host-provided list and every segment is a finite list with known length.
- The fast path stores cumulative segment boundaries and delegates indexed access to the relevant segment. It does not force segment elements at construction.
- `List.Count(List.Combine(...))` can now use known length metadata, and `List.Skip` over the concatenation returns a view that jumps directly to the requested segment/index rather than evaluating discarded values.
- Generated segments with unknown lengths and lazy/dynamic outer lists retain the prior generator-backed streaming path; no speculative length scan is performed.
- Added tests for non-forcing skip across a deferred error, count without element evaluation, and fallback behavior for unknown-length generated segments.
- Overall estimate remains approximately 38% (33–43%, low confidence). This is a targeted lazy-list execution improvement, not a language-wide compatibility milestone.

## P7-50 — Table iterator retry safety across shared row budgets

- Fixed a row-loss edge case in the schema-validating table iterator: the inner source could advance successfully, then the shared evaluation row budget could reject the row. Previously the retry would continue from the next source row and silently skip the pending one.
- The validating iterator now retains that source row across transient budget/validation failures and releases it only after normalization succeeds. It tracks which EvaluationContext has already been charged so retrying with the same context does not double-charge a successfully accepted row, while a fresh context receives its own budget charge.
- Added a regression test: consume row 1 under a one-row budget, hit the budget on row 2, retry with a fresh one-row context, and verify row 2 is returned rather than lost.
- This closes the table iterator's post-read row-budget gap. It does not yet make every fused operator retryable when its own predicate/transform callback fails transiently; that remains a separate follow-up.


## P7-51 — Retry-safe fused table filters

- The consecutive-filter fusion path now checkpoints each successful predicate and retains the in-flight row when a later predicate returns a transient error. Retrying resumes at the failed predicate, without re-reading the row or invoking earlier successful predicates again.
- The Project → Filter fused path also retains its projected row and predicate cursor. It does not re-open the source or skip the row after a transient predicate failure.
- Added two regression tests covering predicate call counts, projected-column semantics, source-open count, and exact first output row after retry.
- This closes only two fused iterator paths; the broader table retry audit remains open. Overall project estimate remains approximately 38% (33–43%, low confidence): the work improves execution reliability but does not materially increase grammar or standard-library coverage.
- Exact-HEAD validation is pending; no test, fuzz, vet, race or CI pass is claimed until the workflow completes for the final commit.


### P7-51 follow-up — M-source and close-path coverage

- Added an integration regression that evaluates an M expression using Table.SelectColumns followed by Table.SelectRows with a host predicate that fails transiently once. Retrying the same iterator returns the original first row and invokes the predicate exactly twice.
- Fused Filter and Project → Filter Close methods now clear retained row/projection state before closing upstream, preventing an explicitly closed iterator from retaining pending records.
- The M-source test extends the evidence beyond direct Go adapter tests. Exact-HEAD CI remains the acceptance gate; no local test execution is claimed.

## P7-52 — Join build retry and transactional initialization

- Join initialization now uses temporary local state and publishes the right-side snapshot/index only after the entire build succeeds. Transient resource-budget or cancellation errors no longer leave a half-built index or permanently close the iterator.
- Added a same-iterator retry regression using a small first byte budget and a larger retry context. Build statistics are committed once on successful initialization, not on failed attempts.
- This is a reliability and recovery improvement, not a broad compatibility milestone. Keep the overall estimate at approximately 38% (33–43%, low confidence); do not count iterator hardening as new M grammar/library coverage.
- The previous exact HEAD passed format, unit tests and Unicode-table verification; its lexer fuzz campaign was still running. The new exact HEAD requires a fresh full CI run before any validation pass is claimed.

## P7-53 — Join probe recovery and retry-safe build snapshot

- Preserved the materialized right-side snapshot after a transient index reservation failure so the right source is not consumed twice or reopened during retry.
- Added resumable left-key extraction and candidate comparison. The current left row stays pending after a row/byte budget failure; the candidate index advances only after a comparison succeeds.
- Added tests for retrying Join initialization using lazy sources and for retrying a candidate comparison after a lazy right-key thunk reports a transient byte-budget failure.
- This closes additional retry-safety gaps in one table operator; it does not increase M grammar or standard-library coverage. Overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD CI is still pending; do not treat earlier cancelled/failed runs on superseded commits as validation of this batch.

P7-54 — Lazy Group budget recovery

- Added same-iterator retry for `GroupLazy` after byte/row budget exhaustion. A failed attempt is not cached permanently; the repeatable source is traversed again with the fresh evaluation context.
- Added a regression that first hits the row limit, retries with a larger budget, and verifies both groups and EOF.
- This is execution reliability, not additional language/library coverage. Overall estimate remains approximately 38% (33–43%, low confidence) pending broader compatibility work.
- Exact-HEAD CI is the acceptance gate.


P7-55 — Local Streaming Group checkpointing

- `GroupLocalStreaming` now checkpoints the active group, one lookahead row, key extraction, equality comparison, aggregation cursor and completed output.
- Transient byte/row budget failures can be retried with a fresh context without dropping the lookahead row or repeating completed aggregation callbacks.
- Added regression tests for retained lookahead and callback progress. This improves execution reliability rather than broadening M syntax/library coverage; overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD CI remains the acceptance gate.


P7-56 — Local Streaming Group source retry and cleanup

- Added coverage for a source iterator returning a transient budget error before producing its first row; the same Group iterator can retry and return the group without losing data.
- Extended Close cleanup to release retained source/schema/key/aggregation and checkpoint references.
- This remains execution reliability work; overall implementation estimate stays around 38% (33–43%, low confidence). Exact-HEAD CI is required.


## P7-57 — Local Streaming Group retry-context accounting

- Fixed a budget-boundary gap: active group rows and a retained lookahead row are re-accounted when the same iterator resumes under a fresh EvaluationContext.
- The re-charge is atomic and does not duplicate cumulative statistics. Added a regression for a too-small retry context followed by a successful retry.
- This is a resource-governance/reliability improvement, not additional M syntax or standard-library coverage. Overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD CI is pending; the preceding run was interrupted by a runner shutdown signal during runtime tests.


## P7-58 — Scalar index for CountDistinctColumnAccumulator

- Scalar distinct values now use the shared equality-safe encoded-key index, changing the common high-cardinality scalar path from repeated linear scans to expected O(1) lookup.
- Composite List/Record values continue to use context-aware semantic equality; null and M type distinctions are preserved.
- Added correctness tests and a 10K scalar benchmark. This is a Table runtime performance/reliability improvement, not a broad expansion of M grammar or standard-library coverage.
- Overall implementation estimate remains approximately 38% (33–43%, low confidence); a full specification-weighted conformance inventory is still needed before materially revising it.
- Exact-HEAD tests and CI are pending.


## P7-59 — List.Count and List.NonNullCount

- Expanded actual M standard-library surface with two useful list cardinality functions.
- `List.Count` uses known length without forcing lazy elements; unknown-length generated lists are traversed through the context-aware iterator.
- `List.NonNullCount` counts non-null elements and propagates evaluation errors.
- Added eager, empty, all-null, mixed, generated-list and lazy non-forcing tests.
- StandardLibraryVersion advanced to 16. This is a small but genuine standard-library compatibility expansion; overall project estimate remains approximately 38% (33–43%, low confidence) pending a spec-weighted inventory.
- Exact-HEAD CI pending.


## P7-60 — List.IsEmpty and List.IsDistinct

- Added two public M List predicates.
- Empty checks use known length metadata without forcing list values; dynamic lists require only the first item.
- Distinctness uses the shared indexed set and structural equality fallback, returning immediately at the first duplicate.
- Regression tests include generated-list short-circuit behavior and nested composite equality.
- StandardLibraryVersion advanced to 17. Exact-HEAD CI pending; overall completion estimate remains 38% (33–43%, low confidence).


## P7-61 — List.Buffer shallow snapshot

- Added a public List.Buffer intrinsic that consumes the outer list once under the active evaluation context and returns a repeatable eager snapshot.
- The operation is shallow: nested lists and records are not recursively materialized.
- Added regression coverage for lazy thunk memoization, dynamic generator end detection, repeatable buffered reads, indexed source errors and invalid inputs.
- StandardLibraryVersion advanced to 18. The overall project estimate remains approximately 38% (33–43%, low confidence); expanding one standard-library feature does not justify a material revision.
- Exact-HEAD CI pending.


## P7-62 — List.FirstN / List.LastN condition overloads

- Extended FirstN and LastN to accept predicate functions as well as numeric counts.
- FirstN streams and short-circuits at the first rejected item; LastN scans backward to identify the trailing matching run.
- Added regression tests for prefix/suffix semantics, early termination, transient budget retry and invalid/erroring predicates.
- Project-wide estimate remains approximately 38% (33–43%, low confidence); this focused stdlib addition does not justify changing the estimate.
- Exact-HEAD CI pending.


## P7-63 — List.MaxN / List.MinN top-N selection

- StandardLibraryVersion advanced from 19 to 20 for the two new public List intrinsics.
- Added stable greatest-N / least-N selection with O(N) selection storage, preserving source order for ties.
- Supports numeric, text, logical and null default comparisons, and optional M three-way comparison functions.
- Added zero-count no-force behavior for generated inputs and regression tests for comparator/type/count failures.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this library increment does not materially change parser/runtime/Table completion.
- Exact-HEAD CI pending.


## P7-64 — List extrema and MaxN/MinN overload conformance

- Added List.Max / List.Min with optional defaults, unary key selectors and includeNulls.
- Corrected MaxN/MinN to use one-argument key selectors, and implemented count, predicate and null countOrCondition forms.
- Predicate mode sorts candidates and returns the initial matching run; count mode retains bounded O(N) selection state.
- Added regression tests for empty/default/null behavior, selectors, predicate overloads and invalid inputs.
- StandardLibraryVersion advanced from 20 to 21.
- Overall estimate remains approximately 38% (33–43%, low confidence); this focused standard-library increment does not materially change parser/runtime completion.
- Exact-HEAD CI pending.


## P7-65 — Stable List.Sort
- Added public List.Sort with stable ascending/descending ordering.
- Supports default comparison, one-argument key selectors, {keySelector, Order.Ascending|Order.Descending}, and two-argument comparers returning -1/0/1.
- Key selectors are evaluated once and cached; comparator errors, invalid return values and cancellation are propagated.
- StandardLibraryVersion advanced from 21 to 22.
- Overall project estimate remains approximately 38% (33–43%, low confidence). This adds a List API but does not materially change parser/runtime/Table completion.
- Exact-HEAD CI pending.


## P7-66 — Shared scalar ordering
- Extracted one shared default ordering for List and Table sort/extrema operations (null, number, text, logical).
- Aligned Table.Sort with List ordering, added cancellation and duplicate-key validation, and improved row/column error context.
- Added cross-API regression cases. StandardLibraryVersion remains 22 because no public function was added.
- Overall estimate remains approximately 38% (33–43%, low confidence); compatibility semantics improved, but the broad language/runtime/stdlib scope remains incomplete.
- Exact-HEAD CI pending.


## P7-67 — Value.Compare shared comparison API

- Added public `Value.Compare(value1, value2)` returning -1/0/1 using the same scalar ordering as List and Table sorting.
- Null ordering is explicit (null first); number comparison remains exact; text is ordinal lexicographic; logical is false-before-true.
- Unsupported structured values and heterogeneous non-null kinds return a typed comparison error instead of silently coercing.
- Added M-source regression tests for null, number, text, logical, and invalid comparison domains.
- StandardLibraryVersion advanced from 22 to 23.
- Overall completion remains approximately 38% (33–43%, low confidence): this closes an API interoperability gap but does not complete temporal/culture-aware comparisons or broad standard-library coverage.
- Exact-HEAD CI pending.


- P7-68 List logical aggregation: added incremental `List.AllTrue` / `List.AnyTrue` with short-circuit semantics, active-context propagation, empty-list identities, and source-level regression coverage. Overall project estimate remains approximately 38% (historical baseline, low confidence); this small standard-library increment does not justify increasing the whole-project estimate. Exact-HEAD validation remains pending.


## P7-69 — Table.FromList baseline conversion
- Added the no-splitter M Table.FromList conversion path with default/explicit single-column schema, null preservation and empty-list handling.
- The finite list is consumed through the active EvaluationContext and normalized by the shared table constructor; unsupported splitter and multi-column forms fail explicitly.
- StandardLibraryVersion advanced from 24 to 25.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this focused table conversion does not materially change parser, evaluator, or broader standard-library completeness.
- Exact-HEAD CI pending.


## P7-70 — Splitter callback and multi-column Table.FromList
- Added Splitter.SplitByNothing and connected standard-library splitter functions / M lambdas to Table.FromList.
- Added multi-column row construction, ColumnN inference, explicit column lists and strict width validation.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this is a focused standard-library compatibility increment.
- Exact-HEAD CI pending.


## P7-71 — Delimiter splitter feature chain
- Added CSV-aware and literal delimiter splitter factories, including QuoteStyle constants, multi-character delimiters, quote escaping and preservation of empty fields.
- Repaired the two ListValue call-site compile errors detected by the prior CI run.
- Added M-source regression coverage and Table.FromList integration coverage.
- Overall estimate remains approximately 38% (33–43%, low confidence); this is a narrow standard-library addition and does not materially change whole-project compatibility.
- Exact-HEAD CI is required; the previous exact-HEAD workflow failed during Runtime compilation, and no local Go execution is claimed.


## P7-72 — Table/list conversion and row-shape compatibility
- Added Table.ToList with custom combiner callbacks and schema-ordered row values.
- Added Combiner.CombineTextByDelimiter with CSV and literal joining.
- Expanded Table.FromList with default comma splitting, integer column counts, default padding, and ExtraValues policies.
- Overall estimate remains approximately 38% (33–43%, low confidence); this is a bounded table-library slice rather than a broad language-completeness milestone.
- Exact-HEAD CI pending; previous CI run ended during unit tests after a runner shutdown signal (143).


## P7-73 — Table row/column conversion chain
- Added Table.ToRows / Table.ToColumns and Table.FromRows / Table.FromColumns, including schema-order preservation and round-trip conversion.
- FromRows supports inferred ColumnN names and optional name-list/table-type schemas; inconsistent row widths and schema mismatches are explicit errors.
- FromColumns pads shorter input columns with null and validates typed schemas.
- Added tests for row/column round trips, empty tables, empty columns, ragged columns and invalid shapes.
- StandardLibraryVersion advanced from 28 to 29.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this focused conversion chain does not materially change whole-project completeness.
- Exact-HEAD validation pending. The previous workflow's Unit tests step ended after AST/Lexer/Parser passed, with exit 143 and an explicit Runner shutdown signal; Runtime completion and later CI stages remain unverified.


## P7-74 — Typed table constructor validation and CI repair
- Fixed the Table.ToColumns compile failure reported by the preceding exact-HEAD CI.
- Added typed-schema tests for FromRows / FromColumns, including optional fields, null padding, empty typed tables and rejected type mismatches.
- No new public intrinsic was added; StandardLibraryVersion remains 29.
- Overall project estimate remains approximately 38% (33–43%, low confidence).
- Previous CI failure was a deterministic Runtime compile error; the new exact-HEAD run is pending.


## P7-75 update — schema metadata APIs

Added `Table.HasColumns`, `Table.ColumnsOfType`, and `Table.Schema` as schema-only operations. This is a bounded standard-library/table metadata increment; it does not materially change the overall completion estimate. The current estimate remains approximately 38% (plausible range 33–43%, low confidence). Culture-aware temporal conversion and broader type-conversion compatibility remain open.


## P7-76 — Culture-aware numeric conversion

Added culture-aware text-to-number conversion to Table.TransformColumnTypes for a documented subset of common locales. Decimal and grouping separators are normalized into exact rational numbers; malformed grouping and unknown cultures fail explicitly. The culture is validated before lazy source traversal, and row conversion remains deferred until materialization. Date/time/datetime conversions remain deferred until the runtime value model can represent them correctly. StandardLibraryVersion remains 30. Overall completion estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD CI pending.


## P7-85 — Retry-safe table row transformation boundary

- Updated the shared lazy transformation iterator to retain the current input row across transient callback failures. A fresh consumer context can retry the same row without source advancement, duplication, or loss.
- Successful transformation is the commit point for clearing the checkpoint and incrementing the row index; iterator close releases retained state.
- This is a reliability/conformance correction, not a new public M intrinsic. Whole-project progress remains approximately 38% (33–43%, low confidence); no increase is justified by this isolated correctness improvement.
- Exact-HEAD tests, race detection and CI are pending. No local Go toolchain execution is claimed.


## P7-86 — Text standard-library expansion

Implemented `Text.Clean` and `Text.Select` with Unicode code-point iteration, control-character filtering, list/text character-set inputs, source-order preservation and M-source regression cases. StandardLibraryVersion is now 42. This is a bounded compatibility increment; the project-wide estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD unit tests, race checks and CI are not yet verified.


## P7-87 — Text range editing

Implemented Unicode-code-point-aware `Text.RemoveRange` and `Text.ReplaceRange`, including optional removal length, range clipping, boundary validation and M-source regression cases. StandardLibraryVersion is now 43. Overall compatibility estimate remains approximately 38% (33–43%, low confidence); the increment is not sufficient evidence to revise the whole-project estimate. Exact-HEAD tests and CI remain unverified.


### P7-88 — Text.SplitAny

- Implemented any-character splitting with Unicode code-point separator matching and stable empty-segment preservation.
- Added M-source tests for multiple separators, adjacent/leading/trailing separators, Unicode, empty separator sets, empty input, and type errors.
- StandardLibraryVersion: 44.
- Acceptance remains pending exact-HEAD CI and compatibility fixtures.


### P7-89 — Text.PositionOf and Text.PositionOfAny

- Added first, last and all-match search modes (numeric Occurrence values 0/1/2) and Unicode code-point result positions.
- No-match returns -1 for scalar modes and an empty list for All mode.
- Added M-source tests for Unicode, all occurrence modes, missing matches and invalid inputs.
- StandardLibraryVersion: 45.
- Comparer-aware matching is not yet implemented; acceptance remains pending exact-HEAD CI and compatibility fixtures.

- Exposed `Occurrence.First`, `Occurrence.Last`, and `Occurrence.All` constants for named invocation modes.


- Added initial `Number.ToText` support for exact terminating decimals and bounded general formatting of recurring rationals.
- Explicitly limits format token to `G` and cultures to invariant/English identifiers; localized formatting and other format strings remain unimplemented.
- StandardLibraryVersion advanced to 46. Acceptance awaits exact-HEAD CI and compatibility fixtures.

- Added scalar `Text.From` conversions for text, logical, number, and null; number formatting reuses the shared `Number.ToText` formatter.
- Culture support remains limited to invariant/English identifiers. Date/time types and collection serialization are explicitly not claimed.
- StandardLibraryVersion advanced to 48 after the Number.FromText extension; acceptance awaits exact-HEAD CI.

- Extended `Number.FromText` with an optional culture argument, shared supported-culture validation, and explicit invariant parsing behavior.
- Localized decimal/group separators remain unsupported; culture names are not claimed as full locale formatting/parsing support.
- StandardLibraryVersion advanced to 48; exact-HEAD CI remains pending.

- Added scalar `Number.From` conversions for number, logical, text, and null. Logical values map to 1/0; text uses the exact invariant parser.
- Does not claim collection/record/table or date/time conversions; localized numeric separators remain unsupported.
- StandardLibraryVersion advanced to 49; exact-HEAD CI remains pending.

- Added `Value.FromText(text, optional culture)` to parse and evaluate a single M expression using the existing parser, evaluator and standard library.
- Shares the calling evaluation context so nested parsing/evaluation does not reset cancellation or resource budgets.
- Section documents and culture-specific lexical behavior remain unsupported. Tests cover success and rejection cases.
- Added a 64 KiB source-size ceiling and charge each accepted source against the shared byte budget before parsing; nested calls accumulate against the same budget.
- Added budget exhaustion, oversized input and cancellation tests.
- StandardLibraryVersion remains 50; this is a runtime safety correction, not a new intrinsic.

## 2026-12-02 follow-up

- The capability-weighted baseline remains approximately 38% (33–43%, low confidence); recent resource-hardening commits do not justify a compatibility-percentage increase.
- Added pre-allocation byte-budget checks for List range replacement/insertion/removal and List.Split.
- Recovered the development status document from the last intact revision after a documentation update accidentally replaced its content with runtime source. This was a documentation integrity issue, not a runtime feature.
- Exact-HEAD CI remains unverified until a runner executes the workflow steps.


## P7-106 — Table transpose and table shape inspection

- Implemented `Table.Transpose` with default generated names, numeric output-width validation, explicit output-name lists, and closed table-type schemas that retain type and optional-field metadata.
- Added `Table.ColumnCount` (schema-only) and `Table.IsEmpty` (one-row short-circuit, prompt iterator close).
- Added parser-to-runtime regression coverage for transpose output, schema variants, invalid schemas, empty input, and table shape inspection.
- StandardLibraryVersion: 60.
- This is a focused table-library compatibility increment; the overall completion estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD tests and CI are pending.


## P7-107 — Lazy table row range operators

- Added `Table.Range` and `Table.AlternateRows` to the standard library.
- Range reuses the composable lazy offset/limit pipeline; AlternateRows streams repeating take/skip blocks without materializing input.
- Added M-source regression tests for normal, boundary and invalid-argument cases.
- StandardLibraryVersion: 61. Overall completion estimate remains approximately 38% (33–43%, low confidence); this feature increment does not establish broad M compatibility.
- Exact-HEAD test and CI results remain pending.



## P7-108 — Streaming table unpivot

- Added `Table.Unpivot` and `Table.UnpivotOtherColumns` to the standard library.
- Both use a shared streaming iterator, preserve key-column type metadata and omit null unpivot values.
- Added runtime regression coverage for output ordering, null omission, no retained columns, invalid arguments and repeatability.
- StandardLibraryVersion: 62. Overall completion estimate remains approximately 38% (33–43%, low confidence); this increment does not establish broad M compatibility.
- Exact-HEAD test and CI results remain pending.


## P7-109 — Table.ReverseRows

- Added `Table.ReverseRows` to the standard library. It preserves schema and reverses row order without mutating the source.
- This operator is intentionally blocking because reverse order cannot be emitted before source exhaustion; source consumption uses the caller's evaluation context and its resource limits.
- StandardLibraryVersion: 63. Overall completion estimate remains approximately 38% (33–43%, low confidence); this incremental operator does not establish broad M compatibility.
- Exact-HEAD tests and CI remain pending. The latest hosted job is marked failed, but the job-step and log endpoints currently return no usable diagnostics.


## P7-110 — Table row insertion and replacement

- Added `Table.InsertRows` and `Table.ReplaceRows`, including validation of inserted record rows against the original table schema and preservation of optional/type metadata.
- Both operators materialize through the caller's evaluation context; the source is immutable and the result includes an execution-plan node.
- StandardLibraryVersion: 64. Overall completion estimate remains approximately 38% (33–43%, low confidence); these row operators do not establish broad M compatibility.
- Exact-HEAD tests and CI remain pending; the latest hosted Actions job has not exposed usable step logs.


## P7-111 — Table.RemoveRows

- Added `Table.RemoveRows` with optional count (default one), validated zero-based offset/count and boundary-safe removal.
- Preserves schema metadata and source immutability; blocking materialization remains governed by the caller's evaluation context. Added runtime regression coverage for normal, boundary, and invalid inputs.
- StandardLibraryVersion: 65. Overall completion estimate remains approximately 38% (33–43%, low confidence); this operator does not establish broad M compatibility.
- Exact-HEAD tests and CI remain pending.


## P7-112 — Table.SplitAt

- Added `Table.SplitAt`, producing `[Before, After]` tables using lazy row windows over one source.
- Added regression coverage for ordinary and boundary splits plus invalid counts. StandardLibraryVersion: 66.
- Overall completion estimate remains approximately 38% (33–43%, low confidence); this incremental table operator does not establish broad M compatibility. Exact-HEAD tests and CI remain pending.


## P7-113 — Matching row operations

- Added `Table.RemoveMatchingRows` and `Table.ReplaceMatchingRows` with partial-record matching, explicit text/list column criteria, repeated matches, and first-rule-wins replacement behavior.
- Schema metadata and source immutability are preserved. Function-based key selectors and custom comparer functions remain compatibility gaps.
- StandardLibraryVersion: 67. Overall completion estimate remains approximately 38% (33–43%, low confidence); these additions do not establish broad M compatibility. Exact-HEAD tests and CI remain pending.


## P7-114 — Pivot and table membership

- Added `Table.Pivot` with dynamic text output columns, stable first-seen key grouping, null-filled missing cells and optional aggregation function invocation for duplicate cells.
- Added `Table.Contains`, `Table.ContainsAny` and `Table.ContainsAll` with record-key matching and text/list column criteria.
- StandardLibraryVersion: 68. Overall completion estimate remains approximately 38% (33–43%, low confidence); these operators add useful table coverage but do not establish broad M compatibility. Exact-HEAD tests and CI remain pending.

## P7-115 — Table equation-criteria function semantics (2026-12-03)

- Extended function-valued `equationCriteria` to distinguish unary key selectors from binary logical comparers by inspecting the declared M/native function signature.
- Unary selectors are applied to both the source row and lookup row; their resulting M values are compared with the runtime's structural equality semantics and the active evaluation context. Binary functions retain the logical-comparer behavior.
- Unsupported zero-argument and three-or-more-argument functions now fail with an explicit arity diagnostic instead of being invoked as a binary comparer.
- Added M-source regression cases for Contains, ContainsAny, ContainsAll, RemoveMatchingRows and ReplaceMatchingRows using unary selectors, plus binary comparer and invalid-arity cases.
- Expanded coverage to nested-record, null and exact-rational keys; binary comparers for both matching-row operators; callback-error propagation; missing columns and duplicate criteria.
- No intrinsic was added or removed; StandardLibraryVersion remains 68.
- Overall completion remains approximately 38% (33–43%, low confidence). This closes a narrow Table API compatibility gap and does not justify raising the project-wide estimate.
- Exact-HEAD Go tests, race tests, vet and CI remain pending; no local Go execution is claimed.


## P7-116 — Table.Pivot resource and cancellation hardening

- Pivot output metadata now reserves evaluation bytes before allocating output-name/index structures.
- Cancellation is checked during pivot metadata validation and output assembly, not only while scanning source rows.
- Duplicate-cell aggregation arguments are charged before their temporary list container is allocated and before user code runs.
- Added focused budget/cancellation regression tests. StandardLibraryVersion remains 68.
- Overall estimate remains approximately 38% (33–43%, low confidence). This strengthens execution safety but does not establish broad M/Power Query compatibility.
- Exact-HEAD tests and CI are pending; no test pass is claimed.


## P7-117 — Lazy Table operator lifecycle matrix

- Added cross-operator lifecycle tests for SelectRows, AddColumn, TransformColumns and Distinct: lazy construction, early close, exactly-once cleanup, independent repeat traversal and source immutability.
- Added coverage that upstream Close errors are propagated through the SelectRows wrapper.
- StandardLibraryVersion remains 68; project completion estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD validation is pending. The prior Actions retry failed and its logs were unavailable, so no passing test status is claimed.

 
- P7-118 Table lifecycle expansion: extended repeatability and early-close coverage to window, row removal, reverse, local streaming group, and deferred global group adapters. Added blocking-operator source-close error propagation checks. The overall estimate remains approximately 38% (33–43% plausible range, low confidence); exact-HEAD test/race/vet/CI validation remains pending.


- P7-119 Join lifecycle follow-up: added public-pipeline tests for lazy probe opening, early close, repeat traversal, exactly-once cleanup, and explicit probe-close error propagation. Existing join budget/candidate retry tests remain the baseline for retry behavior. Overall project estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


- P7-120: corrected terminal error caching in the shared validating table iterator. Cleanup failures are now joined into the cached terminal result, so repeated Next calls do not lose the upstream Close cause. Added exactly-once cleanup and repeated-error assertions. Overall completion remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


- P7-121: expanded terminal-error replay coverage to malformed source rows, verifying that validation failure plus upstream Close failure remains stable across repeated Next calls and closes the source exactly once. Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


## P7-122 — Validating iterator protocol matrix

- Normalized non-transient upstream read errors to `ok=false`, preventing a non-conforming source from returning a row alongside an error.
- Added protocol coverage for close-before-read, repeated EOF, EOF close-error replay, explicit close-error replay, and value-plus-error defense.
- Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD CI validation pending.


## P7-123 — Join-to-relational pipeline composition

- Added an end-to-end public pipeline test for JoinLazy → Filter → Project → Distinct, including lazy construction, early-close cleanup, repeat traversal, output ordering and deduplication.
- Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


## P7-124 — Join/group/filter/project composition

- Added a public end-to-end JoinLazy → GroupLocalStreaming → Filter → Project test. The aggregation result drives the filter, and the projected output preserves first-seen group order.
- The test covers early close, exactly-once cleanup of both join inputs, and a complete second traversal with fresh source iterators.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this strengthens relational pipeline evidence but does not justify raising the whole-project estimate.
- Exact-HEAD test/race/vet/CI validation remains pending. Latest Actions failure has no retrievable steps/logs, so the cause is unknown.

## P7-125 — Unpivot lifecycle acceptance follow-up

- Added a public runtime regression test for `Table.Unpivot` covering early close, exactly-once upstream cleanup, repeat traversal with a fresh source iterator, complete output cardinality, and source immutability.
- No new intrinsic was added and no whole-project completion increase is justified. The capability-weighted estimate remains approximately 38% (33–43%, low confidence).
- Validation is pending on the exact resulting commit; no local Go execution is claimed.

## P7-126 — Unpivot terminal error correctness

- Corrected error composition in the Unpivot iterator: source-read errors and upstream cleanup errors are now joined, not formatted as text, so both remain discoverable through `errors.Is`.
- The complete joined error is cached and replayed on subsequent `Next` calls; cleanup is still performed exactly once.
- Added regression coverage for both causes, stable replay, and exactly-once close.
- Overall completion remains approximately 38% (33–43%, low confidence). Exact-HEAD CI validation is pending; prior Actions logs were unavailable through the integration, so the failure cause is not inferred.

## P7-127 — Filter retry correctness

- Fixed the non-fused `filterTableIterator` path to preserve the in-flight source row across transient predicate errors. This prevents a retry under a fresh evaluation budget from silently skipping input.
- Predicate indexes now advance only after a successful logical result; successful keep/reject decisions clear the pending row exactly once.
- Added regression coverage for transient retry, no source re-advance, and pending-row cleanup on Close.
- Overall completion remains approximately 38% (33–43%, low confidence); this is a correctness fix in an existing capability, not a new M language feature. Exact-HEAD CI validation is pending.


## 2026-12-03 — Nested table expansion lifecycle follow-up

- `Table.ExpandTableColumn` now preserves both a nested iterator read error and a nested iterator close error through `errors.Join`; callers can inspect both causes with `errors.Is`.
- Added a regression fixture for simultaneous read/close failure and exactly-once nested iterator cleanup.
- This is reliability hardening within the existing table engine. It does not change the conservative overall estimate (approximately 38%, plausible range 33–43%, low confidence).
- The workflow for code-test commit `05ebb3c67ea2b3e79f5e44d4a54426765de8f257` initially failed almost immediately; job logs were unavailable, so no source-level failure cause is inferred. A failed-job rerun was queued (attempt 2). No Go test, race, vet, or CI pass is claimed until that exact commit's rerun completes successfully.

- CI rerun update: workflow run `47064509830` attempt 2 also failed before exposing any job steps; the job log endpoint returned 404. The failure cause remains unknown and must not be attributed to the code without evidence.

## P7-148 — Table.Combine lazy-row retry regression

- Added a focused end-to-end iterator test for a transient lazy field failure after the source has yielded a row. A retry with a fresh evaluation context must return that same row, not skip it.
- The test also checks exact lazy-field invocation count and exactly-once upstream cleanup at exhaustion.
- This is a reliability/conformance guard, not a broad M feature expansion. Overall project estimate remains approximately 38% (33–43%, low confidence).
- Initial exact-HEAD Actions attempt failed; failed job was re-run. Acceptance remains pending until the rerun and the documentation commits' current HEAD validation complete.

## P7-159 — Table.Combine terminal-error cleanup

- Unified permanent failure cleanup for Table.Combine source reads and row conversion. Active upstream iterators are closed; primary and cleanup errors remain independently inspectable; repeated Next calls retain the terminal error.
- Transient cancellation/deadline/evaluation-budget failures remain retryable without advancing or discarding the active row.
- Regression coverage checks joined error causes, exactly-once Close, and no repeated evaluation of permanently failing lazy fields.
- Overall project estimate remains approximately 38% (33–43%, low confidence); no percentage increase is warranted from this focused lifecycle correction.
- Exact-HEAD CI remains unverified because GitHub Actions jobs have no executed steps and no retrievable logs.

## P7-160 — Table.FromRecords iterator error contract

- Added terminal error retention for permanent Table.FromRecords row/field failures and retry preservation for transient evaluation-context failures.
- Added regression tests verifying no repeated permanent field evaluation and no row loss after transient failure.
- Scope remains a focused reliability improvement; overall project completion estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD validation is pending; do not count this work as fully accepted until CI executes the full workflow.

## P7-161 — Table.Column and Table.FromRecords reliability

- Fixed terminal error retention in Table.Column's lazy list adapter, preserving both source and cleanup errors across repeated access.
- Corrected MissingField.UseNull so missing optional Table.FromRecords fields are explicitly represented as null.
- Added regression coverage; exact-commit test execution remains unverified due unavailable Actions job logs/steps and inability to resolve github.com from the local runner.
- Project completion estimate remains approximately 38% (33–43%, low confidence); this reliability work does not justify a material percentage increase.

## P7-162 — Eager table conversion reliability

- Standardized primary-error plus cleanup-error preservation for Table.ToRows, Table.ToColumns, and Table.ToList using joined error chains.
- Added regression coverage across all three conversion paths and strengthened Table.Column terminal error assertions.
- Exact-commit validation remains pending because the Actions job exposes no steps or logs. Overall progress estimate remains approximately 38% (33–43%, low confidence).

## P7-163 — Constructor allocation budgeting

- Table.FromRows now validates and constructs records row-by-row, reserving output bytes before each row's record allocations instead of allocating a complete staging matrix first.
- Added a partial-budget regression that verifies precise incremental accounting.
- Validation remains unconfirmed: the Actions job has no exposed steps/logs. Overall progress estimate remains approximately 38% (33–43%, low confidence).

## P7-164 — Table.FromColumns budgeting

- Table.FromColumns now reserves output storage one row at a time before allocating each record.
- Added incremental-budget regression coverage; retained ragged-column and Optional schema semantics.
- The current list API still materializes source columns into slices, so input-side temporary allocations remain a follow-up optimization.
- Workflow run `47112807894` was queued at the last check; no test result is claimed. Overall progress remains approximately 38% (33–43%, low confidence).

## P7-165 — FromColumns input-side allocation reduction

- Removed the `[][]Value` source matrix from Table.FromColumns; indexed access now reads each known-length source cell as its output row is built.
- Generated list inputs retain correct row-budget accounting and are covered by generated outer/inner list round-trip tests.
- Dynamic list length discovery remains eager where required to determine rectangular row count and Optional schema metadata.
- Commits: `b66da39`, `9edb4a3`. Overall progress remains approximately 38% (33–43%, low confidence).

## P7-166 — Constructor input staging reduction

- FromRows and FromList now use indexed list access rather than eagerly materializing complete source/splitter slices; row output allocation remains incrementally byte-budgeted.
- Added generated-list and ExtraValues regression coverage, plus incremental FromList byte-budget coverage.
- Commits: `bc2e554`, `f886130`, `c79f793`, `8ecccac`, `3578fbe`. Overall progress remains approximately 38% (33–43%, low confidence); test status is unverified pending a usable CI run.

## P7-167 — Table.FromList nested-list budget

- `ExtraValues.List` overflow values now have an explicit pre-allocation byte reservation; nested list creation no longer incurs an avoidable second slice copy.
- Added budget-limit regression coverage. Commits: `0597ff0`, `523830c`.
- Overall progress remains approximately 38% (33–43%, low confidence); latest test execution is unverified.

- Follow-up: default Table.FromList splitter avoids a duplicate slice copy (`66c536d`). Latest Actions run failed before runner allocation (no steps, runner ID 0); this is infrastructure evidence, not a test result. Overall progress remains approximately 38% (33–43%, low confidence).


## 2026-12-04 — P7-191 source-integrity repair

- Repaired duplicated/malformed source fragments in the fused Table iterator implementation. This restores a coherent source structure but does not add a new M language capability or demonstrate broader compatibility.
- Whole-project estimate remains approximately 38% (plausible range 33–43%, low confidence). The estimate is intentionally unchanged until exact-HEAD validation and the broader conformance inventory provide stronger evidence.
- Current Table pipeline work remains implementation hardening: retry checkpoints, semantic equivalence, terminal errors, and resource cleanup. Full M grammar/runtime conformance and differential compatibility remain the dominant unfinished work.
- Validation: local `gofmt`, `go test ./...`, `go test -race ./...`, and `go vet ./...` were not run. Exact-HEAD GitHub Actions failed before runner allocation (`runner_id=0`, no steps); no Go test result is available.


## 2026-12-04 — P7-192 EOF lifecycle

- Both fused Table iterator variants now close upstream resources on normal EOF and preserve close-error identity across repeated calls.
- Added regression tests for exactly-once cleanup and terminal close-error replay.
- This is a correctness/resource-lifecycle improvement, not a new M language feature. Overall compatibility estimate remains approximately 38% (33–43%, low confidence).
- Validation remains pending: Actions failed before runner allocation and was re-queued; local gofmt, tests, race, and vet were not run.


## 2026-12-04 — P7-193 source-error regression coverage

- Added permanent-source-error and transient-source-error lifecycle tests for both fused operator orders.
- No production runtime code changed in this batch; the work verifies existing terminal cleanup and retry contracts.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence); regression coverage is not counted as new language compatibility.
- Validation is pending: no local Go toolchain execution, and previous GitHub Actions jobs failed before runner allocation.


## 2026-12-04 — P7-194 stage-boundary cancellation

- Added a cancellation-after-filter-commit test for Filter → Project → Distinct. It checks row retention, no predicate replay, no source reread, and successful retry under a fresh context.
- No production runtime behavior was changed; this strengthens the execution-stage retry contract.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence).
- Validation remains pending; local Go tooling was not run and Actions infrastructure has previously failed before runner allocation.


## 2026-12-04 — P7-195 Project-first cancellation

- Added the symmetric Project → Filter → Distinct retry case. It checks projected-row retention, no predicate replay, no source reread, and successful continuation with a fresh context after cancellation reaches Distinct.
- No production code changed; this is regression coverage, not a new compatibility feature.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence).
- Validation is pending: no local Go tooling execution; GitHub Actions jobs continue to fail before runner allocation.

## 2026-12-04 — P7-196 Fused Distinct fallback budget retry

- Extended composite Distinct fallback budget retry coverage to both fused iterator orders. Retry uses a fresh, larger EvaluationContext while preserving the pending row and committed predicate state.
- No production code changed; this is regression coverage for existing transient resource-error semantics.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence).
- Local tests and formatting were not run; CI runner allocation failure means execution remains unverified.

## 2026-12-04 — P7-197 Fused/composed lifecycle differential matrix

- Added a two-order differential matrix comparing fused and composed Project/Filter/Distinct pipelines for output rows, first-occurrence order, predicate calls, upstream reads, and exactly-once cleanup.
- The test deliberately separates EOF auto-close semantics from composed explicit-close semantics, then verifies both release the source exactly once.
- No production code changed. This does not yet establish transient-failure parity for all unfused wrapper combinations.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence). Local tests and formatting remain unverified because no local Go execution was available and Actions runner allocation failed before job steps.


## 2026-12-04 — P7-198 Fused Distinct operator-statistics semantics

- Added assertions for Filter, Project, and Distinct row counters in both fused operator orders.
- Confirmed the intended accounting distinction in the test contract: Project-before-Filter sees all source rows; Filter-before-Project sees only predicate-accepted rows.
- Added expected counts for 9 source rows, 7 predicate-accepted rows, 4 unique rows, and 3 duplicate rejections.
- No production code changed. Local tests and formatting were not executed; CI runner allocation remains unavailable.


## 2026-12-04 — P7-199 Distinct fallback retry accounting

- Extended the fused composite-key retry regression to assert resource statistics before and after retry.
- Failed fallback retention must not increase DistinctFallbackBytes; successful retry must account exactly 72 bytes once while preserving the original 64-byte hash-index initialization charge.
- Both fused operator orders retain their one-read/one-predicate/no-premature-close lifecycle assertions.
- Regression coverage only; no production code changed. Local Go tests and formatting remain unverified due to unavailable local execution and Actions runner allocation failures.


## 2026-12-04 — P7-200 Distinct hashable-key accounting

- Added a two-unique/one-duplicate scalar-key fixture.
- Pins hash-index bytes to the 64-byte initialization plus one encoded-key/entry charge for each unique key; duplicate suppression must not charge again.
- Confirms zero fallback bytes and matching Distinct row counters, along with source exhaustion and exactly-once cleanup.
- Test-only coverage; no production code changed. Runtime execution and formatting remain unverified.

## 2026-12-04 — P7-201 Distinct hashable-key budget retry

- Added a retry regression for a scalar Distinct key whose encoded-key/entry reservation exceeds a 128-byte budget after the 64-byte index initialization.
- A fresh 4096-byte context must resume the retained row without rereading the source; the key is charged once, a duplicate is not charged again, and final row counters/cleanup are checked.
- No production code changed. Runtime execution and formatting remain unverified; no compatibility percentage increase is claimed.

## 2026-12-04 — P7-202 Distinct fallback unique-value accounting

- Added resource-accounting coverage for non-hashable list keys: two unique values and two duplicates must retain only two fallback entries (144 estimated bytes), while the fixed hash-index initialization remains 64 bytes.
- Verifies first-occurrence output order, 4/2/2 row counters, EOF observation, and exactly-once cleanup. Test-only change; no compatibility percentage increase is claimed.
- Runtime execution, gofmt, race, and vet remain unverified pending a usable local/Actions run.

## 2026-12-04 — P7-203 Distinct fallback reservation retry

- Added retry coverage where one fallback value is committed before the next entry exceeds the current byte budget.
- The pending second row resumes under a fresh larger-budget context without another source read; fallback bytes rise from 72 to 144 once, and a later duplicate adds no charge.
- Test-only change. No production capability or overall compatibility percentage increase is claimed; runtime execution remains unverified.

## 2026-12-04 — P7-204 Distinct fallback comparison observability

- Extended `TableOperatorStats` with `DistinctFallbackComparisons`, merged across operator/node snapshots.
- Distinct increments the counter for each actual context-aware equality attempt, including attempts repeated after retry; hash lookups are not counted.
- Added assertions to the existing composite-key and budget-retry fixtures. This is a production observability improvement, not a claim of increased M language semantic coverage. Runtime validation remains pending.

## 2026-12-04 — P7-205 Fused Project/Distinct metrics

- Added a regression using the actual `projectDistinctTableIterator`; projected output omits payload columns and retains two unique composite keys.
- Confirmed the expected logical comparison count is four, with four inputs, two outputs, and two duplicates rejected. This extends P7-204 observability coverage to a fused execution path. Runtime test execution remains pending.

## 2026-12-04 — P7-206 Distinct fallback cancellation

- Added a cancellation checkpoint between retained composite-key comparisons in Distinct. It prevents launching another expensive deep equality operation after the host context has been cancelled.
- Added a regression for unchanged pending/index state and zero comparison count on pre-comparison cancellation. This does not yet prove interruption inside one deep equality traversal; that remains the next target.

## 2026-12-04 — P7-207 Project/Distinct lifecycle parity

- Closed the lifecycle gap in `projectDistinctTableIterator`: deterministic upstream cleanup at EOF/permanent failure, cached terminal errors, and preserved transient retry state.
- Extended shared lifecycle regression coverage to the Project → Distinct fused iterator. Further tests should assert no source reread/reprojection after transient cancellation.

## 2026-12-04 — P7-208 Project/Distinct terminal paths

- Follow-up inspection exposed that the documented lifecycle behavior was not present in the current iterator body. Wired EOF cleanup and permanent-error caching into the actual Next path; transient source errors still preserve retryability.
- Expanded EOF cleanup-error coverage for Project → Distinct. Next: targeted failures during projection/Distinct acceptance and fused/unfused parity.

## 2026-12-04 — P7-209 projection retry cursor

- Covered transient lazy-field failure in Project → Distinct. The regression checks source-read count, field thunk evaluation counts, cursor/buffer retention, successful retry, and exactly-once cleanup.
- Next: transient resource-budget failure in Distinct acceptance after projection, plus committed-state/statistics parity.

## 2026-12-04 — P7-210 fallback budget retry

- Added Project → Distinct regression for fallback-byte reservation failure after an earlier unique key is retained. It verifies pending projected-row retention, no duplicate source/thunk work, correct retry commit, comparison/resource stats, duplicate rejection, and EOF cleanup.
- Next: audit Filter/Project/Distinct fused variants for the same transient budget behavior and parity gaps.

## 2026-12-04 — P7-211 hash-index retry parity

- Added the hashable-key counterpart to P7-210. Project → Distinct now has explicit retry regressions for both fallback-row retention and hash-index reservation failures.
- Next: add equivalent coverage to fused filter/project/distinct variants and validate stats/semantics against unfused pipelines.


## 2026-12-04 — P7-265 thunk cancellation handoff

- Added a concurrency regression for an owner whose host context is canceled during evaluation while a healthy independent caller waits on the same thunk.
- The test pins ownership transfer, owner error identity, successful waiter result, exactly-once retry evaluation, and subsequent memoization.
- This improves evidence for transient thunk failure isolation but does not increase the whole-project compatibility estimate: approximately 38% (33–43%, low confidence).
- Validation remains pending until the exact resulting main commit completes formatting, full tests, race, vet, and configured fuzz checks.


## 2026-12-04 — P7-266 deterministic concurrency fixtures

- Thunk waiter tests now synchronize on cancellation-wakeup registration instead of fixed sleeps, ensuring owner cancellation and transient-failure handoff exercise the condition-variable wait path.
- This improves regression determinism, not M language coverage. Whole-project estimate remains approximately 38% (33–43%, low confidence).


## 2026-12-04 — P7-267 multi-waiter takeover

- Added a deterministic 12-waiter regression for transient Thunk owner failure. The test checks a single takeover evaluation, broadcast delivery to every waiter, and memoized result stability.
- This extends concurrency evidence but does not change the whole-project estimate: approximately 38% (33–43%, low confidence). Execution remains unverified pending a usable Go/Actions runner.


## 2026-12-04 — P7-268 panic propagation

- Added a deterministic 12-waiter panic regression. It asserts exact recovered-error identity for the owner, all waiters, and later Force calls, with one evaluator invocation and no blocked waiters.
- This adds concurrency/lifecycle evidence rather than a new M language feature. Overall project estimate remains approximately 38% (33–43%, low confidence); runtime execution remains unverified.


## 2026-12-04 — P7-269 waiter cancellation isolation

- Added a 12-waiter cancellation matrix: six waiters cancel while the owner is active, then six healthy waiters share the takeover after a transient depth-budget failure.
- The regression pins caller-local cancellation, one retry evaluation, shared success and memoization. Overall project estimate remains approximately 38% (33–43%, low confidence); execution remains unverified.


## 2026-12-04 — P7-270 Thunk state transitions

- Added a table-driven regression for success, permanent error, recovered panic, and transient byte-budget failure followed by retry.
- It checks intermediate/final states and evaluator call counts, strengthening the documented Thunk state machine. Overall project estimate remains approximately 38% (33–43%, low confidence); execution is unverified.


## 2026-12-04 — P7-271 Lazy Record concurrency

- Added 16-caller concurrent access coverage for one lazy Record field, asserting exactly one evaluation and consistent results.
- Added explicit non-demand assertions for unrelated and missing fields. Overall project estimate remains approximately 38% (33–43%, low confidence); runtime execution remains unverified.


## 2026-12-04 — P7-272 Lazy List concurrency

- Added concurrent same-index access coverage with sixteen callers, asserting one element evaluation and consistent results.
- Added an independent-index laziness assertion. Overall project estimate remains approximately 38% (33–43%, low confidence); execution remains unverified.


## 2026-12-04 — P7-273 Cross-Section dependencies

- Added regression coverage for two-Section cycles, three-Section forward-reference chains, and duplicate Section names.
- No production semantics changed. Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD test execution is pending.


## 2026-12-04 — P7-274 Section error propagation

- Added permanent nested dependency failure propagation and memoization coverage across three Sections.
- Added cancellation/retry coverage through a parent Environment thunk and two exported Section members.
- Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD execution is pending.


## 2026-12-04 — P7-275 Nested container dependencies

- Added successful cross-Section evaluation through nested lazy Record and List values.
- Added demand-boundary coverage showing a missing dependency is not observed until the exact list element is forced.
- Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD execution is pending.


## 2026-12-04 — P7-276 / P7-277

- Added deterministic 12-caller nested Record/List contention coverage and verified the expected single-evaluator contract in the test assertions.
- Added a mixed Thunk/Record/List recursive dependency test for shared-context cycle detection.
- Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD test execution is pending.


## 2026-12-04 — P7-278

- Added nested Record/List owner and waiter cancellation isolation coverage, including healthy takeover after transient owner cancellation.
- Assertions cover five canceled waiters, five healthy waiters, and exactly one retry evaluation.
- Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD execution is pending.


### CI diagnostic status — P7-276 to P7-278

- Workflow run #3386 ended in failure on the then-current HEAD, but GitHub returned no job steps and the log artifact was unavailable. Root cause remains unknown; do not treat this as a confirmed test failure or success.


## 2026-12-04 — P7-279 ListIterator context lifecycle

- Added tests for active context switching, cancellation-safe cursor retention, and retrying a cached dynamic item under a fresh budget.
- No production behavior changed; exact-HEAD test execution is pending.


## 2026-12-04 — P7-280

- Added dynamic ListIterator source cancellation/retry coverage, including stable cursor and row-budget behavior.
- Exact-HEAD CI run #3396 was still in progress at the previous check; this new commit will trigger a separate run.


## 2026-12-04 — P7-281 / P7-282

- Added nested List.Select pipeline budget accounting and retry regressions, covering cached output after outer-stage row-budget rejection.
- Added assertions for source and predicate call counts to detect repeated work across retries.
- Exact-HEAD test execution is pending; no CI pass is claimed.

## 2026-12-04 — P7-283 wrapped dynamic-list exhaustion

- Corrected dynamic ListIterator EOF detection to use `errors.Is`, so contextual wrapping of the exhaustion sentinel is not surfaced as a terminal runtime error.
- Added repeated-EOF and source-probe regression coverage.
- Whole-project estimate unchanged: approximately 38% (33–43%, low confidence). This work improves iterator correctness, not language-feature coverage.
- Validation remains unverified: no local Go toolchain run and no exact-HEAD CI result has been confirmed.


## 2026-12-04 — P7-284 sticky dynamic-list iterator EOF

- Added iterator-local terminal state after dynamic-list exhaustion so repeated `Next` calls do not re-enter the list item/cache lookup path.
- Extended the wrapped-EOF regression to assert terminal state; fixed-length lists are unaffected.
- Compatibility estimate unchanged at approximately 38% (33–43%, low confidence); this is runtime hardening, not feature coverage.
- Exact-HEAD validation remains unverified: formatting, tests, race detector, vet, and CI have not been confirmed.

- Follow-up clarified iterator cardinality: `Remaining()` is unknown (`-1`) before dynamic EOF and zero after terminal EOF; regression coverage added.


## 2026-12-04 — P7-285 terminal dynamic-list producer cleanup

- Release `listGeneratorData.next` after EOF and permanent errors to avoid retaining producer closures and captured iterator/environment/pipeline state.
- Preserve cached prefix values, memoized permanent errors, and retry behavior after transient failures.
- Added `runtime/list_generator_lifecycle_test.go` for the terminal and retry lifecycle matrix.
- This is memory-lifecycle hardening, not new language-feature coverage; overall compatibility estimate unchanged.
- Exact-HEAD formatting, unit, race, vet, and CI validation remain unverified.


## 2026-12-04 — P7-286 dynamic List.Transform regressions

- Added runtime/stdlib_list_transform_retry_test.go covering demand-driven callback invocation, transient budget retry, stable source order, EOF, and empty dynamic input.
- Existing implementation retained; no compatibility percentage increase is claimed.
- Tests and CI remain unverified in this session.

## P7-286 CI follow-up

GitHub Actions test workflow for commit 0ef9d7d was retried, but the rerun also concluded failure. The job-log endpoint returned BlobNotFound, so the failing step and diagnostic output could not be retrieved. Treat this increment as unverified until the failure is diagnosed and the full suite passes.

## CI diagnosis — runner initialization

Additional CI diagnosis: the failed GitHub Actions job starts and ends within about two seconds, reports runner_id=0 and an empty steps array. The same pre-runner failure pattern is present on the preceding P7-284/P7-285 runs. This points to a workflow scheduling/runner initialization failure rather than evidence that a Go test failed; no source-level test result can be inferred. Logs are unavailable (BlobNotFound).


## 2026-12-04 — P7-287 TransformMany state cleanup

- Clear exhausted inner iterator and completed outer/pending values before reading the next outer item.
- Preserve pending callback inputs until successful completion.
- This is memory-lifecycle work, not a language-surface expansion. CI jobs continue to fail before runner allocation; no tests are claimed as passed.


## 2026-12-04 — P7-288 List/Table interop

- Added source-level coverage for `List.TransformMany` and empty `List.Generate` flowing into `Table.FromList`.
- Verified expectations encoded for row count, row ordering, values, inferred schema, and empty input; execution remains pending because Actions jobs fail before a runner starts.


## 2026-12-04 — P7-289 conversion failure boundaries

- Added dynamic List.Generate row-budget exhaustion coverage for Table.FromList.
- Added pre-cancelled host context coverage; expected no output allocation.
- No test pass claimed; GitHub Actions runner initialization remains unavailable.


## 2026-12-04 — P7-290 dynamic List/table interoperability

- Added six M-source cases for lazy outer/inner lists across FromRows/FromColumns.
- Covered rows/columns round trips with value and ordering assertions.
- No test pass claimed; local execution unavailable and Actions runner initialization remains broken.


## 2026-12-04 — P7-291 empty table cancellation fix

- Fixed cancellation checks bypassed by empty inputs in FromList/FromRows/FromColumns.
- Added a shared M-source regression test for all three constructors.
- No test pass claimed; local execution unavailable and Actions runner initialization remains broken.


## 2026-12-04 — P7-292 optional-cell conversion fix

- Fixed null synthesis for absent optional cells in Table.ToRows/ToColumns/ToList.
- Added ragged-column, typed-optional, and zero-row schema regression tests.
- Test execution remains blocked by Actions runner initialization; no passing result claimed.


## 2026-12-04 — P7-293 optional cells across lazy pipelines

- Added composition regressions for optional cells crossing Table.SelectRows and Table.Buffer.
- Asserted ToRows/ToColumns null projection, row order, and optional schema metadata after buffering.
- No production behavior changed; this is a schema/lazy-boundary acceptance increment.
- Tests remain unexecuted locally; the latest observed Actions jobs fail before runner allocation, so no pass is claimed.


## 2026-12-04 — P7-294 demand-driven lazy projection

- Added lazy-record tests proving SelectColumnsLazy evaluates only selected fields, never forces omitted payload fields, and keeps source opening deferred until iteration.
- Added chained-projection coverage proving only the final requested field is evaluated.
- Audit found the current implementation already uses field-level demand; no production change was necessary. Tests are intended to protect this optimizer/runtime contract.
- Tests are committed but unexecuted; GitHub Actions runner initialization remains unavailable, so no pass is claimed.


## 2026-12-04 — P7-295 fused predicate stage ordering

- Added multi-predicate regression coverage for Project → Filter → Distinct fusion.
- Verified sequential short-circuit semantics: later predicates see only rows accepted by earlier predicates, and their diagnostic indexes are stage-local.
- Verified later-stage predicate errors do not advance the successful-row counter.
- No production code changed; this pins down semantic constraints before any future predicate reordering optimization.
- Tests are committed but not executed; current Actions runner initialization failures prevent claiming a result.


## 2026-12-04 — P7-296 chained projection optimization

- Replaced repeated nested name scans during adjacent lazy projection collapse with one prior-schema lookup set.
- Name resolution changes from O(requested × prior) to expected O(prior + requested), preserving requested output order and immediate-prior-schema validation.
- Added regression coverage for reordered/narrowed chains, laziness, one source open, and rejection of columns removed by an earlier projection.
- Committed to main; tests have not been run locally.


## 2026-12-04 — P7-297 wide projection lookup

- `SelectColumnsLazy` now builds one schema name index and resolves all requested columns through it, replacing repeated linear scans with expected O(schema width + selected width) planning work.
- Output ordering, duplicate detection, metadata selection, missing-column errors, and lazy row evaluation are preserved.
- Added a wide/sparse projection allocation benchmark (2,048 source columns; 256 selected columns).
- Committed to main. Benchmark/test execution is pending; no measured speedup is claimed.


## 2026-12-04 — P7-298 projection through rename

- `RenameColumnsLazy` now retains source-column mapping metadata for downstream projection planning.
- `SelectColumnsLazy` can bypass the intermediate rename transform and read only selected original fields, while emitting renamed output names and preserving order/schema metadata.
- The Filter → Project fused iterator supports output aliases for this composition.
- Added a regression test proving unselected lazy fields remain unevaluated and source traversal remains lazy.
- Committed to main; Go tests have not yet been executed.


## 2026-12-04 — P7-299 chained rename collapse

- Consecutive `RenameColumnsLazy` mappings now compose to the earliest source table; a later projection bypasses all adjacent rename transforms.
- Rename lineage is preserved by `Table.clone()` and exposed in `Table.Plan()`.
- Added a regression case for two renames, clone, then projection; it checks output aliases/order and that unselected lazy fields are not evaluated.
- Projection → Rename → Projection across a pre-existing projection remains future work. Tests have not yet been executed.


## 2026-12-04 — P7-300 projection/rename lineage composition

- `RenameColumnsLazy` now composes field lineage from an upstream lazy projection and points at the projection's original source.
- A following `SelectColumnsLazy` can bypass the intermediate Project and Rename stages while retaining output aliases and order.
- Added a regression test asserting source laziness, original-source pushdown, and evaluation of only the selected field.
- Optimization is limited to the covered lazy Project/Rename paths; arbitrary reordering across other operators is not implied. Tests have not been executed.


## 2026-12-04 — P7-301 centralized lazy field lineage

- Added a shared field-lineage resolver for lazy Project/Rename nodes; both projection and rename composition use it.
- The resolver follows arbitrarily long explicit Project/Rename chains and stops at semantic barriers, including Filter, Window, and Distinct.
- Added mixed-chain and Filter-barrier regression tests. Go tests have not been executed.


## 2026-12-04 — P7-302 structured column lineage

- Added exported `ColumnLineage` metadata (output field, physical source field, source operation) to table plan nodes.
- Lazy Project and Rename operators populate ordered lineage entries; `Explain` and `ExplainAnalyze` render them, and clones preserve the metadata.
- Added tests for projected/renamed mappings, source labels, Explain output, and clone preservation. Go tests have not been executed.


## 2026-12-04 — P7-354 Thunk publication cancellation boundary

- Rechecked the owner host context after reacquiring the Thunk publication mutex, closing the race between the previous post-evaluator check and the state transition.
- Added regression coverage proving a caller with a canceled context cannot observe a memoized permanent Thunk error; a healthy caller still receives the original cached error without reevaluation.
- This is correctness hardening within the evaluator/lazy-runtime capability area. It does not justify increasing the whole-project completion estimate: the existing baseline is stale relative to the P7-300+ implementation log and needs a fresh capability inventory before revision.
- Validation is pending. Recent Actions failures occurred before runner allocation; no Go test, race, vet, or formatting pass is claimed for this HEAD.


## 2026-12-04 — P7-355 dynamic list cache cancellation boundary

- Dynamic list generator reads now check the active caller context under the generator mutex before returning cached items, memoized permanent errors, or EOF.
- Added tests for canceled cache-hit reads of both successful values and memoized failures; healthy callers retain access to the original cached state and do not rerun the producer.
- This aligns the dynamic-list cache boundary with the Thunk cancellation contract without changing producer ownership or allowing a canceled waiter to cancel another consumer's work.
- Tests are committed but not executed locally; exact-HEAD CI validation is pending.


## 2026-12-04 — P7-356 iterator terminal cancellation contract

- ListIterator.NextWithContext now checks the active consumer context before returning remembered dynamic EOF or known-length EOF.
- Added regression tests for canceled reads after dynamic and finite-list exhaustion. Healthy post-EOF reads retain their normal EOF result.
- The iterator cursor and exhausted state are unchanged by a canceled terminal read.
- Validation is pending: no local Go test, gofmt, race, or vet run is claimed. Exact-HEAD Actions status must be checked.


## 2026-12-04 — P7-357 unified collection-read cancellation

- `Value.ListItem` now checks the active consumer context before reading any list representation, including materialized, range, concat, zip, view, lazy, and generator-backed lists.
- `FieldsWithContext` and `FieldWithContext` now observe cancellation before returning eager snapshots, resolving missing fields, or forcing lazy fields.
- Added cross-representation list cancellation tests and eager/lazy record snapshot/lookup tests. Healthy retries remain usable.
- Context-aware reads now consistently prioritize an already-canceled context over immediate values and terminal lookup results; non-context accessors are unchanged.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow. Exact-HEAD CI validation is pending.


## 2026-12-04 — P7-358 table iterator cancellation boundary

- Stateful table iterator wrappers now check the active consumer context before reading pending rows, invoking callbacks, or returning cached terminal state.
- Covered validating, filter, fused filter, project/filter, filter/project, transform, distinct, and project/distinct wrappers. Slice-backed iteration already checked cancellation before reads and EOF.
- Cancellation does not close the iterator or discard retained rows; healthy callers can retry the same pending row.
- Added transform/filter pending-row regression tests proving canceled callers do not invoke callbacks and healthy retries still commit the row.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow. Exact-HEAD CI validation is pending.


## 2026-12-04 — P7-359 callback result retention across cancellation

- `filterTableIterator` caches a successful predicate decision before the post-callback cancellation check. A healthy retry commits the same decision without rerunning the predicate.
- `transformTableIterator` caches a successful transformed Value before the publication cancellation check. A healthy retry publishes that result without rerunning the transform.
- `validatingTableIterator` no longer closes itself when cancellation is observed before source advancement; the cancellation remains caller-local and retryable.
- Added regression tests that cancel the host context from inside successful predicate/transform callbacks and assert exactly one callback invocation across retry.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow. Exact-HEAD CI validation is pending.


## 2026-12-04 — P7-360 fused predicate decision retention

- `fusedFilterTableIterator`, `projectFilterTableIterator`, and `filterProjectTableIterator` now retain completed predicate decisions across cancellation.
- Each successful predicate advances its stage cursor before the cancellation check. The final keep/reject decision is cached separately so a healthy retry does not rerun a completed callback or lose a rejected row.
- Existing projection field cursors and projected-row caches remain intact; source/projected row visibility and predicate order are unchanged.
- Added regression tests for all three fused iterator variants, canceling from inside a successful predicate and retrying with a healthy context.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow. Exact-HEAD Actions validation is pending.


## 2026-12-04 — P7-361 Distinct acceptance transaction

- Distinct now retains a successfully computed key and hashability across transient retries.
- Fallback equality scans retain their comparison cursor, avoiding repeated completed comparisons after cancellation.
- The accept/reject decision is explicit pending state. A canceled decision commit can be retried without inserting the same hash key/fallback row twice or advancing row accounting twice.
- Hash/fallback index mutation remains after successful resource charging; Close/releaseState clears all pending transaction fields.
- Added regression tests for cached hash acceptance, cached duplicate rejection, and pending-state cleanup.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow. Exact-HEAD Actions validation is pending.


## 2026-12-04 — P7-362 Distinct key retention across budget retries

- Added an end-to-end regression proving a successfully evaluated lazy hash key is retained when the subsequent hash-index byte reservation fails.
- The retry with a larger budget reuses the key, leaves no partial index mutation on the failed attempt, and commits one index entry and one row advance.
- Reviewed `chargeTableResource`: budget consumption precedes resource-stat publication; Distinct index mutation remains after successful reservation.
- Explicitly recorded remaining gaps: cancellation inside an unfinished fallback equality comparison and cancellation integration across fused Project → Distinct.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow.


## 2026-12-04 — P7-363 Project → Distinct projection checkpoint

- Added an execution-path test for the fused Project → Distinct iterator where the second lazy projected field cancels the first caller's context.
- Verified the iterator retains the pending source row, first projected field, and projection cursor; a healthy retry does not re-evaluate the first field and commits the projected row to Distinct once.
- No production change was needed: the existing projection cursor and pending-field state already provide this recovery behavior.
- Fallback comparison cursor remains limited to completed row comparisons; interruption inside a recursive equality operation is explicitly not claimed as resumable.
- Local Go tests, gofmt, race, and vet have not been executed in this workflow.


## 2026-12-04 — P7-364 resumable structural equality for Distinct fallback

- Replaced recursive structural equality traversal with an explicit work stack. The stack records unfinished List/Record child comparisons and removes each completed child as it is committed.
- Added a resumable equality state used by Distinct's composite-value fallback. Cancellation or a transient lazy-value failure retains the current comparison and resumes it with the next healthy evaluation context.
- Distinct cleanup now releases the pending equality work stack along with the fallback index and pending row state.
- Added a nested lazy-list regression that cancels during the second composite child, then verifies retry does not re-evaluate the already completed first child.
- This change preserves the existing equality contract: kind-sensitive comparison, ordered List elements, and ordered Record field names/values.
- Formatting, unit tests, race tests, vet, and exact-HEAD CI remain unverified; no passing validation is claimed.


## 2026-12-04 — P7-365 Distinct integration checkpoint for resumable equality

- Added an end-to-end Distinct fallback regression using nested lazy List values. Cancellation occurs after one sibling comparison has completed and while the next nested value is being forced.
- Verified the Distinct iterator retains the same pending equality state and fallback cursor; a healthy retry resumes the comparison, rejects the duplicate exactly once, and does not re-evaluate the completed sibling.
- The Distinct acceptance commit path now clears any pending equality state after committing a row decision.
- GitHub Actions for P7-364 failed before exposing any job steps or logs (the job reports an empty step list and the log blob is unavailable). A local clone/test attempt could not reach GitHub because network DNS is unavailable in the execution environment.
- Formatting, Go tests, race tests, vet, and exact-HEAD CI remain unverified; no passing validation is claimed.


## 2026-12-04 — P7-366 bounded structural equality traversal

- Added a deterministic maximum nesting depth for the explicit structural equality work stack.
- Deeply nested and cyclic lazy List values now terminate with ErrValueEqualityDepthLimit instead of growing the pending stack indefinitely.
- The depth limit is checked before processing each pending pair and the terminal limit error is stable across subsequent calls.
- Added regressions for deeply nested eager Lists and a self-referential lazy List.
- Validation remains pending; no local Go test, formatting, race, vet, or successful Actions result is claimed.


## 2026-12-04 — P7-367 bounded structural equality work

- Extended the resumable equality work stack to consume the shared evaluation row/traversal budget once per pending value pair.
- Budget exhaustion occurs before the pending pair is removed, so retry with a fresh context continues from the unfinished comparison and preserves completed work.
- Added nested and multi-field Record tests covering retry and exact traversal accounting.
- This complements the nesting-depth cap: depth bounds pathological recursive shape, while the shared traversal budget bounds broad composite values.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-368 structural equality work-stack memory budget

- Added a conservative per-pair retained-memory estimate to structural equality's shared byte budget.
- Container expansion reserves all child work items atomically; failed reservation leaves the original container pair on the stack for retry.
- Added Record expansion regressions for atomic budget failure, checkpoint preservation, and healthy-context recovery.
- This complements P7-367's traversal-unit bound and P7-366's nesting-depth bound.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-369 incremental structural equality cursors

- Replaced eager child expansion for known-length Lists and Records with cursor-based depth-first comparison.
- Added indexed record field access so lazy fields are forced one at a time rather than materializing the complete record.
- Added retry tests demonstrating that a row-budget interruption does not force later List items or Record fields and does not repeat completed thunk evaluations.
- Dynamic generator Lists retain a materialization fallback pending a two-sided buffered iterator design.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-370 streaming dynamic List equality

- Removed the last whole-list materialization fallback from structural equality.
- Dynamic generators are compared by independent index cursors and one-item side buffers; a transient error on one side preserves the value already fetched from the other.
- Added coverage for dynamic equal lists, length mismatch, one-sided transient failure, row-budget interruption between side reads, and `Table.Distinct` fallback resumption.
- Dynamic and known-length List values can now be compared through the same resumable cursor path when either side has unknown length. Both known and unknown List paths retain independent side buffers so budget failures cannot lose a completed read.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-371 equality frame lifecycle

- Equality stack pops now zero the removed frame before reducing the slice length.
- Terminal completion clears all remaining frames before dropping the pending slice, releasing references to nested Lists, Records, and buffered generator values.
- Resumable cancellation and budget failures keep their pending state intact.
- Added tests that inspect retained stack backing storage after successful comparison and early inequality.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-372 mixed List equality

- Added tests for finite and generator-backed Lists in both operand orders.
- Covered equality and unequal lengths regardless of which side is shorter.
- Verified terminal results release the equality work stack.
- Kept stack capacity policy unchanged: the 1024-level depth guard already bounds it, while shrinking would require explicit allocation-budget accounting.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-373 Distinct lifecycle cleanup

- Distinct release now drops pending equality state, key names, retained hash/fallback data, pending rows, and the source iterator reference after closing it.
- Fused Project/Filter/Distinct wrappers clear callback closures and projection/predicate metadata on Close, then release embedded Distinct state.
- Added tests for direct Distinct and fused wrapper close paths, including pending equality state and source-close error preservation.
- Transient cancellation and budget failures still preserve checkpoints for retry.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-374 Distinct fallback accounting

- Fallback retention now charges a `Value` slot sized from `unsafe.Sizeof(Value{})`, plus conservative capacity-growth/allocator allowance, instead of a fixed 72 bytes.
- The accounting is intentionally shallow: it charges the extra retained slice entry, not the transitive row payload shared with the upstream value graph.
- Updated retry-budget regression and added cumulative accounting coverage for multiple retained composite keys.
- Go formatting, unit tests, race, vet, and exact-HEAD CI have not been executed in this workflow.


## 2026-12-04 — P7-375 Shared hash-index accounting

- Centralized hash-index base/slot/key-entry budget constants and helpers.
- Group, Join, and Join build-memory estimation now share the same key-entry formula (`len(encoded)+88`), 64-byte base, and 8-byte index slot. Distinct uses a separate `len(encoded)+96` formula for its different map shape.
- Added helper tests. Estimates are explicitly logical accounting values, not exact heap measurements; Go map bucket growth and allocator overhead remain excluded.
- No Go test, race, vet, or exact-HEAD CI pass is claimed.


## 2026-12-04 — P7-376 Explicit index-slice capacity budgets

- Added deterministic geometric slice capacity growth accounting to Join, Group incremental indexes, and Distinct fallback retention.
- Logical row slots remain charged per entry; extra capacity slots are charged only when a growth step leaves spare capacity. Budget is charged before allocating/copying the expanded slice.
- Join preflight estimates now include per-key bucket and composite fallback capacity slack. Added growth-boundary and estimate/runtime parity tests.
- Go map bucket growth is still excluded from the deterministic estimate. No Go test, race, vet, or exact-HEAD CI pass is claimed.


P7-376 follow-up: Distinct now reserves its logical Value entry and any capacity slack atomically; a failed third-entry growth leaves both retained fallback length and byte consumption unchanged. Group reserves each slot plus its growth slack together, and Join rolls back its temporary build-index reservations on initialization failure. Added a regression test for the Distinct failed-growth path.


## 2026-12-04 — P7-450 fused Distinct ordering and rejected duplicates

- Extended the fused-versus-composed differential matrix for Project → Filter → Distinct and Filter → Project → Distinct.
- Covered rejected-first/accepted-later duplicate keys and stable output order across multiple accepted keys.
- Added a dedicated development note and indexed it in README.
- Validation is pending: no workflow run is associated with the latest push; earlier CI runner-allocation failures did not execute tests. No Go test-pass claim is made.


## 2026-12-04 — P7-451 Distinct null and composite-key equality

- Added regression coverage for null-key deduplication and structural equality of independently allocated List keys.
- Verified the expected first-occurrence order and that a different composite value remains distinct.
- README and development records are indexed. Exact-HEAD Go validation remains pending.


## 2026-12-04 — P7-452 nested Record/List Distinct keys

- Added an end-to-end Table.Distinct regression for nested Record + List keys.
- Covered structural equality across independent allocations, nested inequality, first-seen retention, and stable ordering.
- Indexed the milestone in README. Exact-HEAD Go validation remains pending.


## 2026-12-04 — P7-453 Table.Distinct equation criteria

- Added optional M-level `equationCriteria` as a list of key column names.
- Threaded selected keys into lazy and fused Distinct iterators, including nested structural fallback equality.
- Corrected fallback comparisons to compare selected key values only; non-key columns no longer prevent duplicate elimination.
- Added source-level tests for scalar and nested composite keys, stable first-row retention, and invalid criteria.
- StandardLibraryVersion: 70. Project-wide completion estimate is unchanged; this is one standard-library compatibility increment, not evidence of broad M compatibility.
- Validation remains pending because hosted Actions has failed before runner assignment; no test pass is claimed.


## 2026-12-04 — P7-454 Table.Distinct comparer functions

- Added M comparer-function support to `Table.Distinct` in addition to selected key-column lists.
- The comparer receives two row records, returns a logical value, and can propagate evaluation errors.
- Added a linear retained-row comparison path for arbitrary comparers and threaded it through fused projection/filter plans.
- Added source-level tests for comparer semantics and result-type validation.
- StandardLibraryVersion: 71. Test execution remains unverified; no pass is claimed.


## 2026-12-04 — P7-455 Table.Group comparer support

- Implemented the fifth optional `Table.Group` comparer argument.
- Supports scalar and composite grouping keys, comparer error propagation and numeric comparator results (zero means equal).
- Uses linear matching for custom comparers; default grouping retains its existing hash path.
- Added source-level tests for case-insensitive and composite key grouping plus invalid comparer values.
- StandardLibraryVersion: 72. Runtime tests are not yet verified.


## 2026-12-04 — P7-456 NestedJoin key equality comparers

- Added the optional `Table.NestedJoin` seventh parameter for per-key comparer functions.
- Numeric comparer results follow three-way ordering: -1 / 0 / 1; zero matches keys.
- Added comparer-based pairwise matching and retained default hash-accelerated joins when comparers are omitted.
- Added source-level coverage for case-insensitive join and invalid comparer forms/results.
- StandardLibraryVersion: 73. Runtime tests are not yet verified.


## 2026-12-04 — P7-457 ExpandTableColumn optional nested source

- Added runtime handling for outer rows that omit an optional nested-table column: skip the row, matching null/empty nested table expansion behavior.
- Required nested-table column omissions still fail explicitly.
- Added positive and negative M-runtime coverage. Validation pending.

- Added end-to-end M-source pipeline coverage for `NestedJoin → ExpandTableColumn → SelectColumns → TransformColumns` using `Comparer.OrdinalIgnoreCase`.


## 2026-12-04 — P7-458 NestedJoin comparer × JoinKind matrix

- Added regression coverage for all six supported join kinds with a custom per-key comparer.
- Checks matched and unmatched nested result cardinalities and right-only rows.
- Validation pending CI and exact-HEAD Go execution.


## 2026-12-04 — P7-459 enum-module audit

- Confirmed five enum modules are already built and exposed by the runtime; corrected the previous milestone's inaccurate implication that `JoinKind` members were absent.
- Added M-source tests for all members of JoinKind, GroupKind, RoundingMode, RelativePosition and Occurrence, plus structural coverage of the declared module inventory.
- Bumped StandardLibraryVersion to 74.
- Build/test status pending CI.

## 2026-12-04 — P7-503 bounded reverse lineage expansion

- Added an options-based reverse lineage query with per-output limits for unique traversal states and terminal source paths; the existing API delegates to conservative defaults.
- Preserved P7-502 path accumulation and deterministic graph-node result ordering.
- Added boundary and limit-failure regression tests.
- Overall estimate remains approximately 41% weighted / 38% conservative (low confidence). This is a targeted lineage-query reliability milestone, not evidence of broader M grammar or runtime compatibility.
- Exact-HEAD gofmt, full tests, race, vet, and benchmark execution remain unverified.

## 2026-12-04 — P7-504 interned reverse lineage path prefixes

- Replaced repeated path-slice copies with query-local interned immutable prefixes keyed by parent ID and segment.
- Traversal states carry compact path IDs; terminal paths are materialized only for result descriptors.
- Preserved explicit resource budgets, deterministic ordering, fallback behavior, and empty path segments.
- Added empty-segment regression coverage and an independent interned-prefix budget (default 1,000,000 segments).
- Runtime validation remains pending; no test or performance improvement is claimed without execution.

## 2026-12-04 — P7-505 reusable reverse-lineage query workspace

- Reused query-local traversal and path-interning scratch maps/slices across selected output roots.
- Kept scratch state isolated per method invocation and result snapshots independently allocated.
- Added shared-prefix interning and multi-output isolation regression tests.
- Runtime tests and allocation benchmarks remain unexecuted; no performance gain is claimed without measurement.

## 2026-12-04 — P7-506 cancellable reverse-lineage queries

- Added cancellable reverse output-to-source query APIs, with both default and explicit resource budgets.
- Preserved existing method signatures and default behavior.
- Added cancellation checks throughout the traversal and terminal materialization loops.
- Added pre-cancel, mid-BFS cancel, nil-context, and success tests.
- No test or performance result is claimed; hosted CI currently fails before runner steps start.

### P7-506 follow-up — cancellable batch impact

- Added `OutputsDependingOnSourcesWithContext` for the bitset propagation and per-root fallback paths.
- Legacy batch impact API delegates with a background context.
- Added regression tests for cancellation and normal completion.

## 2026-12-04 — P7-507 shared lineage graph BFS engine

- Added a reusable deterministic BFS primitive to the immutable graph index.
- Migrated indexed Upstream, Downstream, and FindPath.
- Added diamond-graph, direction, order, shortest-path, and boundary-case tests.
- No benchmark or test result claimed pending an executable CI runner.

## 2026-12-04 — P7-508 context-aware budgeted traversal

- Shared BFS supports Context cancellation, maximum depth, and maximum visited states.
- Indexed Upstream, Downstream, and FindPath expose context-aware variants.
- Path predecessor storage is now opt-in.
- Added regression tests for cancellation, budgets, and bounded success.
- Validation remains pending an executable Go test runner.

## 2026-12-04 — P7-509 batch lineage fallback migration

- Batch source-impact fallback now uses the shared BFS engine instead of maintaining a second queue/visited implementation.
- Traversal limit validation is consistent for unknown-node and same-node cases.
- Reverse source traversal remains specialized to preserve distinct path prefixes.
- Added boundary regression tests; execution awaits a working Go runner.

## 2026-12-04 — P7-510 payload-aware shared traversal

- Introduced generic BFS with caller-defined state keys.
- Reverse source traversal now uses (node position, path ID) identity rather than a separate queue/visited loop.
- Generic queue and visited storage are reused across output roots.
- Added payload identity and state-budget regression tests.
- Full gofmt/test execution is pending: GitHub checkout failed due unavailable outbound network; no passing test claim is made.

## 2026-12-04 — P7-511 path-heavy lineage benchmark coverage

- Added a 32-output, six-diamond path-heavy reverse-lineage allocation benchmark.
- Added a workspace reuse test that runs the generic walker twice and checks visited-state reset.
- Kept the existing 256-output many-root benchmark.
- Benchmarks and tests remain unexecuted because the available hosted runner failed before allocating a runner; no performance result is claimed.

## 2026-12-04 — P7-512 BFS enqueue hot-path optimization

- Replaced per-state enqueue closures with a reusable typed enqueuer.
- Removed local queue/visited copy-back and defer overhead by mutating the query-local workspace directly.
- Updated reverse traversal and focused tests without changing public APIs or state-key semantics.
- Static source checks completed; gofmt, tests, and benchmarks remain unexecuted due unavailable Go runner. No performance improvement is claimed.


## 2026-12-04 — P7-554 fail-closed AST cloning

- Closure AST snapshot cloning now rejects unknown expression/type nodes instead of silently aliasing mutable AST memory; package tests cover both fail-closed paths.
- Overall estimate remains **approximately 41% weighted / 38% conservative** (plausible range 33–43%; low confidence). This is a correctness hardening step within the evaluator/AST foundations, not a broad compatibility milestone.
- Exact-HEAD formatting, tests, fuzz, vet, and race validation remain pending hosted runner execution.


## 2026-12-04 — P7-555 complete Program/Section AST snapshots

- Added deep clone APIs for Program, Section, and SectionMember, including nested attributes and member values.
- Added isolation tests for ordinary document expressions and complete section trees, plus nil optional-node preservation.
- Overall estimate remains approximately **41% weighted / 38% conservative** (low confidence). This improves AST ownership correctness; it does not materially increase grammar, standard-library, or Power Query compatibility coverage.
- Exact-HEAD formatting, full Go tests, fuzz, vet, and race validation remain pending an available runner.


## 2026-12-04 — P7-556 runtime AST ownership

- Fixed deferred section evaluation retaining parser-owned AST pointers: Program and direct Section evaluation now snapshot AST before publishing lazy values.
- Added mutation-after-return tests for both entry points.
- Project estimate remains approximately **41% weighted / 38% conservative** (low confidence). This is a runtime correctness fix, not an increase in language specification coverage.
- Exact-HEAD formatting, tests, fuzz, vet, and race checks remain unverified.


## 2026-12-04 — P7-557 typed-nil-safe cloning

- Fixed Go typed-nil interface handling in expression/type AST cloning.
- Added typed-nil regression tests and parser-driven clone fuzz target.
- This improves AST safety and test coverage, not M language feature compatibility; overall estimate remains approximately **41% weighted / 38% conservative** (low confidence).
- Fuzzing and unit tests are committed but not executed here; CI evidence is pending.


## 2026-12-04 — P7-558 evaluator boundary hardening

- Added typed-nil expression rejection and nil evaluator receiver handling with regression tests.
- This is runtime robustness work, not additional M language compatibility; overall estimate remains approximately **41% weighted / 38% conservative** (low confidence).
- Tests and CI have not yet been verified for this HEAD.


## 2026-12-04 — P7-559 AST clone audit

- Added exhaustive Expr and TypeExpr clone node inventories.
- Preserved nil-versus-empty slice shape throughout AST cloning.
- This is correctness and maintainability work, not new M language support. Progress estimate remains approximately **41% weighted / 38% conservative**, low confidence.


## 2026-12-04 — P7-560 reusable expression plans

- Added a reusable immutable expression snapshot plan with environment-independent execution.
- Preserved lazy let and list behavior through the existing interpreter.
- This is runtime API/architecture groundwork, not additional M language conformance. Progress estimate remains approximately **41% weighted / 38% conservative**, low confidence.


- P7-561: ExecutionPlan now compiles common scalar/control-flow expression nodes into immutable closures, with interpreter fallback for let, functions, collections, and sections. Differential and fallback tests were added. This is execution architecture groundwork, not additional language conformance; overall estimate remains approximately 41% weighted / 38% conservative (low confidence), pending exact-HEAD validation.


- P7-562: Let expressions now have compiled plan nodes. Binding expressions are precompiled but remain thunked in a fresh per-evaluation scope, preserving forward references, laziness, and cycle detection. Function invocation remains interpreter-backed. This is runtime architecture progress, not an increase in M language conformance; estimate remains approximately 41% weighted / 38% conservative (low confidence).


- P7-563: Function expressions now create closures with precompiled function bodies. Existing closure invocation remains authoritative for delayed argument thunks, argument validation, optional parameters, type annotations, and recursive lexical capture. Invocation syntax itself still uses interpreter dispatch. This is runtime architecture progress; language compatibility estimate remains approximately 41% weighted / 38% conservative (low confidence).


## 2026-12-04 — P7-564 compiled Each/Error/Try expressions

- ExecutionPlan now compiles `each` closures, structured `error` expressions, and `try` expressions with success, otherwise, and catch paths.
- Catch handlers reuse compiled closure execution and receive the same error record as the interpreter; invocation binding remains shared with the interpreter.
- Added interpreter/plan differential tests, lexical capture coverage, catch-record coverage, and lazy otherwise-branch coverage.
- This is execution architecture progress, not additional language-feature compatibility. Estimate remains approximately **41% weighted / 38% conservative** (low confidence).
- Exact-HEAD tests and CI remain unverified; the commit-status endpoint returned no checks.


## 2026-12-04 — P7-565 compiled invocation

- ExecutionPlan now compiles InvokeExpr function and argument expressions. Argument expressions are retained as source-ordered thunks and dispatched through the shared evaluator call boundary.
- Closure calls reuse the existing named/optional argument binder, lazy thunk invocation, parameter/return type validation, and recursive closure behavior. Native callable dispatch remains centralized.
- Added differential tests for positional/named calls, lazy unused named arguments, optional typed parameters, recursion, and invalid call shapes.
- This improves execution-plan coverage, not the M language feature set. Compatibility estimate remains approximately **41% weighted / 38% conservative** (low confidence).
- Exact-HEAD CI is pending. The preceding P7-564 test commit's workflow failed, but its log endpoint was unavailable; no passing test claim is made.


## 2026-12-04 — P7-566 compiled field and item access

- ExecutionPlan now compiles FieldAccessExpr and ItemAccessExpr, including implicit field targets, optional selectors, integer index validation, and lazy list element access.
- Existing Value field/list APIs remain the semantic boundary, preserving lazy records/lists, cancellation, and memoization behavior.
- Added interpreter-versus-plan tests for record fields, list indices, nested field selection, and lazy unselected list items.
- This advances execution-plan coverage only; compatibility estimate remains approximately **41% weighted / 38% conservative** (low confidence), unchanged pending conformance evidence.
- Exact-HEAD CI has not yet produced a visible run; no passing test claim is made.


## 2026-12-04 — P7-567 compiled projections, sections, and type values

- ExecutionPlan now compiles ProjectionExpr, SectionAccessExpr, and TypeValueExpr.
- Extracted a shared projection-target implementation so interpreter and compiled paths reuse the same lazy field thunks, optional-field behavior, and validation.
- Added regression coverage for lazy projections, optional missing fields, section member lookup, and type values.
- This extends compiled expression coverage; overall compatibility estimate remains approximately **41% weighted / 38% conservative** (low confidence), unchanged pending specification-derived conformance evidence.
- Exact-HEAD CI validation remains pending; no passing test claim is made.


## 2026-12-04 — P7-568 compiled lazy constructors

- ExecutionPlan now compiles ListExpr, ListRangeExpr, and RecordExpr, constructing lazy values with compiled-expression thunks.
- List range validation and numeric range construction are shared between interpreter and compiled execution.
- Interpreter list literals now propagate their active EvaluationContext through the single-range special case.
- Added differential tests for lazy lists/records, nested records, range indexing, and unused failing elements/fields.
- This extends backend coverage; overall compatibility estimate remains approximately **41% weighted / 38% conservative** (low confidence), unchanged pending specification-based conformance evidence.
- CI/test execution remains unverified; no passing test claim is made.


## 2026-12-04 — P7-569 M metadata expressions

- Added metadata storage and retrieval APIs on runtime Value, plus record validation when attaching metadata.
- Implemented MetadataExpr in both interpreter and compiled execution. Both paths preserve the wrapped value and evaluate value before metadata.
- Added tests for metadata content, invalid metadata types, error propagation, and interpreter/compiled parity.
- Metadata standard-library accessors, replacement/merge semantics, serialization, and broad propagation through transforming functions remain follow-up work.
- Compatibility estimate remains approximately **41% weighted / 38% conservative** (low confidence); this increment is runtime feature coverage, not evidence of broad specification conformance.
- CI has not yet executed test steps for this HEAD.


## 2026-12-04 — P7-570 metadata standard-library functions

- Added Value.Metadata and Value.ReplaceMetadata to the Value module.
- Value.Metadata returns an empty record when no metadata is attached; Value.ReplaceMetadata replaces the prior metadata record and rejects non-record metadata.
- Added type signatures and incremented StandardLibraryVersion to 75.
- Added standard-library tests for retrieval, absent metadata, replacement, and invalid metadata types.
- Full metadata propagation through all library transformations and host serialization remains future work.
- Compatibility estimate remains approximately **41% weighted / 38% conservative** (low confidence); this feature addition is not a broad conformance measurement.
- Exact-HEAD CI test execution is unverified.


## P7-571 — metadata and declared-type coexistence

- Verified that `WithMetadata` and `WithDeclaredType` update independent annotations on immutable-by-convention Value snapshots.
- Added regression tests for both replacement orders, preserving the wrapped scalar value, and interpreter/compiled execution parity.
- No `StandardLibraryVersion` change: no public intrinsic was added or changed.
- Broad metadata propagation through transforms, serialization, and host interop remains incomplete.
- Exact-HEAD Go test execution remains unverified because the Actions job has no executed steps.


## P7-572 — metadata propagation baseline

- Added a regression test confirming Value.As preserves both metadata and declared-type annotations when the value conforms.
- Began an explicit propagation matrix distinguishing confirmed identity/replacement behavior from list, record, table, and host-conversion behavior that still requires specification-backed decisions.
- No runtime semantics changed and StandardLibraryVersion remains 75.
- Exact-HEAD Go test success remains unverified because the GitHub Actions runner did not execute steps.


## P7-573 — metadata removal and construction boundaries

- Added Value.RemoveMetadata and the Value.WithoutMetadata runtime primitive; StandardLibraryVersion is now 76.
- Added tests for metadata removal, preservation of the underlying value and declared type, and metadata loss when List.Buffer / Record.ToList construct new values.
- Aligned the propagation policy with Microsoft's M documentation: constructed values generally receive empty metadata; identity-preserving operations retain annotations.
- Exact-HEAD Go test status remains pending CI runner execution.


## P7-615 — Batched structural lineage updates

- Extended the P7-614 edge-only copy-on-write path to batch changes by adjacency endpoint, avoiding repeated bucket scans/allocations for high-degree nodes.
- Added selective dependency-row recomputation for output roots affected by changed edge sources; unaffected rows retain detached snapshots.
- This improves lineage-index maintenance cost, not M language grammar or runtime compatibility. Whole-project estimate remains approximately 41% weighted / 38% conservative (low confidence); no evidence supports revising the overall estimate from this optimization alone.
- Exact-HEAD tests, race, vet, and benchmark remain pending CI execution.


## P7-616 — Randomized incremental-index differential tests

- Added deterministic multi-revision randomized DAG edge patches (80 successive revisions) and compared each incremental snapshot with a full index rebuild.
- Checks include graph content, both adjacency indexes, topological order, and dependency matrix. The test is reproducible from a fixed random seed.
- Overall project estimate is unchanged; a test addition does not increase implementation coverage by itself.


## P7-617 — Topological order reuse for safe edge patches

- Avoided full O(V+E) Kahn sorting for edge-only patches whose additions respect the previous topological order; removals are always safe for the existing order.
- Insertions that violate the current order still trigger a full rebuild. This is a safe fast path, not yet a local interval reorder algorithm.
- Added topological validity checks and explicit reuse/fallback tests. Overall language/runtime completion estimate unchanged.

- P7-617 refinement: cached topological ranks make the safe-patch eligibility check proportional to added-edge count rather than graph size; both cached slices are shared immutably on safe patches.


## P7-618 — Bounded topological interval repair

- Added an incremental interval-repair attempt for backward edge insertions. Reachability searches are bounded to the affected topological rank interval; the unaffected prefix/suffix retain their order.
- Repairs process a batch of added edges sequentially and update the rank cache between insertions. Conservative fallback to full Kahn sorting remains available.
- Added explicit repair and cycle-atomicity regression tests. This is not yet a benchmark-validated performance claim.


### P7-618 implementation review

- Bounded reachability resolves node IDs directly from stable node positions, avoiding repeated scans of the position map.
- Interval extraction and rank updates now touch only the affected rank window. Immutable order/rank slices are still copied on publication, so their allocation cost remains O(V).
- The focused fixture now exercises an acyclic cross-branch insertion; cycle-producing patches remain covered by atomic rejection tests.


## P7-619 — Append-only node additions

- Node-only additions now extend the immutable index without rebuilding existing positions or adjacency. New nodes are appended to the stable position and topological spaces.
- Root and dependency indexes are refreshed from the validated candidate. Additions involving edges or removals continue through the safe full rebuild path.
- Added parity and snapshot-isolation tests; no performance claim is made until CI and benchmarks complete.


### P7-619 composition extension

- Extended the append-only node path to compose with edge-only copy-on-write adjacency updates and the bounded topological repairer. A batch may now add disconnected or connected nodes, provided it does not also update/remove nodes or remove edges.
- The composed path validates the final graph first, constructs a node-only intermediate snapshot, then applies added edges against the extended stable-position space. Unsupported mixed patches retain the full rebuild fallback.
- Added a connected two-node insertion parity test covering adjacency, topology validity, dependency rows, stable positions, and base-snapshot isolation.


## P7-620 — Safe tail-node deletion

- Added an incremental deletion path for a contiguous suffix of isolated nodes created in append-only position order. It trims only the suffix, preserving every surviving node position.
- Root lookup, node lookup, topology ranks, terminal positions, and dependency summaries are rebuilt or trimmed consistently for the new immutable snapshot.
- Deletion of nodes with incident edges, or non-suffix deletion, still uses the full validated rebuild. This is deliberate: current topology and traversal arrays use dense graph positions, so compacting an interior slot would renumber surviving nodes.
- Added parity and snapshot-isolation tests for isolated-tail deletion, plus a regression test confirming incident edges and affected roots are handled by the safe rebuild path.
- Tombstone slots for arbitrary interior deletion remain a separate architectural change; no stable-slot behavior is claimed yet.


## P7-621 — Append-only stable identity slots

- Added a lineage-local stable slot registry independent from dense graph positions. Slots are assigned in append order and never reused.
- Conservative full rebuilds now inherit the prior slot registry, tombstone removed identities, and append newly introduced identities. This lets arbitrary deletion preserve identity slots even while dense traversal positions are rebuilt for correctness.
- Exposed read-only accessors for a node's slot, slot-table length, and a detached slot-ID snapshot. Empty slot entries represent tombstones.
- Added tests for interior deletion, surviving slot stability, tombstone persistence, non-reuse after append, and detached slot-table access.
- Important boundary: traversal, topology, and adjacency still use dense positions. Stable slots are an identity layer, not yet a replacement for dense positions; the next phase will add explicit slot-to-dense translation and use it in incremental deletion.


## P7-622 — Stable-slot / dense-position translation

- Added slotToDense and denseToSlot maps to each index snapshot. Tombstones map to -1; live nodes resolve in both directions.
- Added DensePositionForSlot, StableSlotForDensePosition, detached map accessors, and ValidateStableSlotMappings for invariant checking.
- Rebuilds regenerate mappings after stable-slot inheritance; append-only patches extend the maps; edge and metadata patches preserve immutable mappings.
- Added tests for interior deletion, surviving-node position compaction, append after tombstone, bidirectional lookup, invariant validation, and detached snapshots.
- Adjacency buckets and topological order still use dense positions/IDs internally. This phase establishes a checked translation layer; it does not yet claim all graph algorithms operate directly on stable slots.


## P7-623 — Stable-slot adjacency views

- Added forwardBySlot and reverseBySlot adjacency indexes keyed by durable stable slot IDs.
- Added ForwardEdgesBySlot and ReverseEdgesBySlot detached accessors.
- Added ValidateStableSlotAdjacency to cross-check slot-keyed buckets against the canonical node-ID adjacency indexes.
- New snapshots rebuild slot adjacency after identity changes; edge-only patches publish slot adjacency matching the updated copy-on-write buckets; metadata-only patches share immutable adjacency views.
- Added tests for edge replacement, incoming/outgoing slot lookups, mapping parity, and snapshot/caller isolation.
- Existing traversal algorithms still use canonical node-ID adjacency. This phase introduces a stable-slot adjacency view without yet changing all traversal internals.


## P7-624 — Stable-slot BFS traversal

- Migrated the shared breadth-first traversal kernel to use stable slot IDs as its visited-state identity and adjacency key.
- Queue state, de-duplication, dense visited generations, and state budgets now operate on stable slots; public result order and predecessor arrays continue to expose compact graph positions.
- Traversal resolves slots back to dense positions only at API/result boundaries and reports an invariant error if an adjacency points at a tombstone.
- Added forward/reverse traversal tests after interior deletion, plus append-and-edge-patch traversal tests.
- DFS/path-specific walkers and multi-source traversal still require separate migration; arbitrary interior deletion remains rebuild-based.

- `FindPath` and batched upstream/downstream queries inherit stable-slot BFS through the shared walker; tests now verify shortest-path results and disconnected paths after a tombstone.


## P7-625 — Stable-slot multi-source traversal

- Migrated simultaneous multi-source upstream/downstream traversal to stable slot IDs for seed de-duplication, visited-state tracking, queue state, and adjacency expansion.
- Dense graph positions remain the public result/indexing representation for depth, source attribution, predecessor witnesses, and output ordering; each visited stable slot is translated at the boundary.
- Batch traversal workspace sizing now uses total stable slot count (including tombstones), avoiding a mismatch between stable slot IDs and the dense visited-generation array.
- Added forward and reverse multi-source tests after an interior deletion followed by node append and edge insertion; assertions cover reached nodes, depth, and nearest-seed attribution.
- BFS-backed FindPath, UpstreamMany, and DownstreamMany also now traverse via stable-slot adjacency. The specialized multi-source walker is migrated in this phase.
- Arbitrary interior deletion still uses safe full index rebuilding; incremental deletion-local topology and dependency-matrix maintenance remain future work.


## P7-626 — Copy-on-write interior node deletion

- Generalized the pure node-removal path beyond isolated suffixes. After validating the candidate graph, deletion now removes only adjacency buckets owned by deleted nodes and copy-filters only surviving buckets that contain incident edges to/from deleted nodes; unaffected immutable buckets are shared with the previous snapshot.
- Dense positions are rebuilt for the compact public graph. The prior topological order is filtered and remapped: deleting vertices and their incident edges cannot invalidate the relative order of surviving vertices. A defensive full topological-order fallback remains if the filtered order is unexpectedly incomplete.
- Stable slots are tombstoned without reuse, and dense maps / stable-slot adjacency are rebuilt for the new snapshot.
- Terminal positions and root lookup are refreshed; the dependency matrix is recomputed from the validated candidate because deletion can change every ancestor output's source set.
- Added parity tests for single and multiple interior deletions, including topology, ranks, terminal positions, dependency rows, slot invariants, and immutable adjacency bucket sharing.
- Explicit edge changes combined with node deletion and node metadata updates combined with deletion continue to use the general full-rebuild fallback.

- Topological order is recomputed from the surviving copy-on-write adjacency after deletion to preserve the constructor's deterministic Kahn ordering exactly; stable slots and adjacency are incremental, while this derived ordering remains O(V+E).

- Added an 80-case deterministic randomized deletion differential test covering varied DAG shapes and multi-node removal sets; each result is compared with a fresh full index rebuild, including topology, ranks, terminal positions, dependency rows, stable-slot maps, and stable-slot adjacency.


## P7-627 — Selective dependency-row maintenance

- Pure node deletion now walks the previous reverse adjacency from deleted nodes to find only output roots whose dependency paths could have changed.
- Dependency rows for affected roots are rebuilt against the new adjacency; unaffected rows are carried forward as detached copies in original root order.
- A defensive fallback computes any unexpectedly missing old row rather than publishing an incomplete matrix.
- Replacing the root set in the same patch continues to use the validated full-rebuild path, keeping the incremental contract narrow and explicit.
- Added parity coverage confirming selective row recomputation matches a fresh full index and preserves unaffected output rows.


## P7-628 — Interior deletion benchmark

- Added a benchmark comparing pure interior-node deletion through ApplyChanges against construction of the equivalent candidate graph from scratch.
- The workload uses independent output roots and deletes one terminal source, isolating the benefit of copy-on-write adjacency buckets and selective dependency-row recomputation.
- Benchmark sizes cover 100, 1,000, and 10,000 roots. Runtime measurements must be collected on a machine with a working Go toolchain; CI runner allocation has not been available in the current environment.


## P7-629 — Mixed node deletion and edge patch parity

- Added differential coverage for one atomic patch that deletes an interior node, removes a separate surviving edge, and inserts a replacement edge.
- Verified parity against a fresh index rebuild for graph data, both adjacency directions, deterministic topology/ranks, terminal positions, dependency rows, and stable-slot invariants.
- Added base-snapshot isolation and invalid-patch atomicity regressions.
- This closes a correctness-test gap only. Mixed updates still use the general rebuild path; no runtime performance or overall M-compatibility increase is claimed.
- Exact-HEAD CI remains unverified because the preceding push workflow failed and its job logs were unavailable.


## P7-630 — Incremental mixed deletion and edge patches

- Implemented a composed incremental path for node deletion plus edge addition/removal without node addition, metadata update, or root replacement.
- Reuses the deletion-local and edge-local copy-on-write algorithms instead of rebuilding the full index; topology repair and dependency-row updates are composed across the intermediate immutable snapshot.
- Added an assertion that unaffected adjacency buckets remain structurally shared, while the existing differential test checks full-rebuild parity and snapshot isolation.
- CI and local Go validation have not yet been observed for this exact head; no measured performance gain is claimed.


## P7-631 — Randomized multi-version mixed patch parity

- Added a seeded randomized differential test across 60 generated DAGs and up to five sequential index revisions per graph.
- Each revision exercises node deletion and, where possible, an unrelated edge removal plus a new order-preserving edge insertion.
- Checks full-rebuild parity for graph, forward/reverse adjacency, topology/ranks, terminal positions, dependency rows, and stable-slot invariants after every revision.
- This increases correctness coverage; it does not claim a measured runtime speedup. Exact-HEAD CI execution remains pending.


## P7-632 — Backward-edge repair differential coverage

- Added a deterministic randomized regression for 100 DAGs and sequential backward-edge insertions.
- The test forces the incremental topological interval repair path while excluding cycle-producing candidates.
- Each revision checks topological validity, adjacency/dependency parity with a full rebuild, and immutable prior snapshots.
- This adds correctness coverage; no performance improvement is claimed without benchmark execution.


## P7-633 — Batched edge patch validation

- Added randomized differential coverage for multi-edge backward insertion batches over 80 generated DAGs.
- Added transaction-atomicity coverage for a batch containing both a valid insertion and a cycle-producing insertion.
- Checks topology, adjacency, dependency rows, and immutable snapshot preservation against full rebuild behavior.
- No performance claim is made; merged interval optimization awaits measured evidence.


## P7-634 — Batch topology working-copy optimization

- Removed repeated full topological-order/rank slice copies from the per-edge repair loop; working copies are now made once per batch.
- Added a focused regression for multiple backward edges, valid returned ranks, and immutable input slices.
- This is a reduction in explicit copying work, not a measured speedup; runtime benchmarks remain pending.


## P7-635 — Topology repair scratch reuse

- Removed per-backward-edge hash-set allocation in favor of batch-scoped epoch marks.
- Reused traversal and reorder buffers; cycle intersection is detected during traversal.
- This is an allocation-oriented code change, not a measured performance claim. Exact-HEAD CI and benchmarks are pending.


### P7-635 benchmark added

Added allocation-reporting topology repair benchmarks for 128, 512, and 2048 nodes with batches of 2, 4, and 8 backward edges. Benchmark execution and before/after comparison remain pending; no measured performance claim is made.


## P7-636 — Topology repair regression expansion

- Added direct tests for traversal-time cycle rejection and epoch reuse across independent backward edges.
- Added 120 deterministic randomized helper-level batches with rank/order validation and full Kahn reference validation.
- CI still fails almost immediately without readable logs; benchmark execution and performance measurements remain pending.


## P7-637 — Topology bounds validation

- Hardened the incremental topology repair helper against negative node positions and invalid rank bounds.
- Added four malformed-metadata regression cases.
- CI remains unverified because the latest failed Actions job has no runner ID or executed steps; no code failure has been established.


## P7-638 — Table lineage root validation

- Corrected the root-validation loop to inspect `g.Roots`; previously the code iterated the empty output-name map before inserting any roots, silently skipping all root-specific checks.
- Added tests for empty root fields and unknown root-node IDs. Existing duplicate-output and root-column-mismatch tests now exercise the repaired checks.
- This is a graph-integrity correctness fix, not a new language feature or a compatibility-percentage increase.
- Exact-HEAD Go tests, formatting, race checks, and vet remain unverified.


## P7-639 — Table lineage node-state and edge consistency

- Hardened `TableLineageGraph.Validate` against contradictory terminal/unresolved state, outgoing edges from either stopping state, and empty edge source-path segments.
- Added focused regressions. Kept `Operation` optional to avoid changing the compatibility contract for manually constructed/older graph snapshots.
- This is data-integrity hardening, not a new M-language feature or a compatibility percentage increase. Exact-HEAD CI and local Go validation remain pending.


## P7-640 — Structural diff impact classification

- Extended graph diff results with deterministic `AffectedOutputs`, derived from structural changes and root reachability in both snapshots.
- This distinguishes semantic dependency-row changes from structural route changes and exposes the output impact of either.
- Shared DAG and disconnected-output regressions added. No language compatibility percentage increase is claimed; exact-HEAD CI and Go tests remain pending.


### P7-640 optimization

- Affected-output classification now uses reverse adjacency and multi-source traversal, avoiding repeated whole-graph walks for each output root. Complexity is linear in vertices and edges per snapshot.


## P7-641 — Minimal lineage subgraph extraction

- Implemented output-root-scoped dependency subgraph extraction on graph snapshots and reusable indexes. The result preserves stable source ordering, deduplicates shared vertices, excludes unrelated branches, and is detached from the source graph.
- Added coverage for selection errors, shared dependencies, deterministic output, and nested-slice ownership. No language-compatibility percentage change is claimed.


## P7-642 — Before/after impact subgraph assembly

- Combined graph diff and affected-output analysis with minimal dependency closures from both snapshots. Added/removed output roots are handled asymmetrically; unrelated outputs are omitted.
- The result retains the detailed diff alongside detached before/after graph fragments, suitable for downstream incremental planning and impact visualization.


## P7-643 — Indexed snapshot reconciliation

- Added a target-snapshot reconciliation API for immutable lineage indexes. It derives a structured diff and change set rather than requiring callers to manually construct patches.
- Structural changes flow through existing patch machinery; same-identity edge metadata replacements use a conservative validated rebuild while preserving stable identity slots. Output graph equality is checked before publishing the new index.


## P7-644 — Stable-slot compaction

- Added an explicit tombstone compaction operation for long-lived immutable lineage indexes. It returns an old-to-new slot remap and a new index, leaving the original index and graph snapshot untouched.
- Live slots are compacted in graph order, deleted slots map to `-1`, and stable-slot adjacency is validated after rebuilding.


## P7-645 — Incremental dependency-matrix refresh for root changes

- Added a root-only patch path that validates the candidate graph, preserves immutable adjacency/topology/stable-slot structures, reuses unchanged output rows, computes only added or redirected root rows, and drops removed rows.
- Added regression tests for root addition, removal, redirection, full-matrix equivalence, snapshot immutability, and stable-slot adjacency.


## P7-646 — Shared-node reverse output-reference index

- Added an immutable node-to-output reference index and `AffectedOutputsForNode` lookup. Shared DAG nodes resolve to every dependent output in root order; lookup results are detached.
- Metadata-only patches now use the precomputed reference index to identify affected output rows rather than repeating reverse-adjacency traversal. Root-only and edge-only paths refresh the references for their new topology; conservative paths retain a correctness fallback.
- Added shared intermediate/terminal node, unknown node, detached result, metadata update, root update, and full dependency-matrix equivalence tests.


## P7-647 — Batched dependency-row traversal workspace

- Dependency-row batches now reuse a call-local BFS queue and visited/deduplication maps across output roots; queue processing uses a head index rather than repeatedly dropping the first element.
- The traversal remains path-aware so alternate nested source paths are not collapsed. The workspace is local to each call and is not shared by immutable indexes.
- Added old-algorithm parity tests covering diamond paths, unresolved nodes, and repeated workspace use, plus a 16/64/256-root allocation benchmark.

## P7-648 — Batched output-reference index workspace

- Reverse output-reference index construction now reuses one call-local BFS queue and visited-node map across output roots.
- Root order and per-node output de-duplication are preserved; the workspace is discarded after construction and is not shared by immutable indexes.
- Added parity coverage for diamond/shared-node reachability and allocation benchmarks for 16, 64, and 256 roots.
- Exact-HEAD formatting, unit tests, race tests, vet, and benchmark execution remain pending. The preceding pre-change CI run failed without exposing job steps or downloadable logs; no source-level failure has been established.


## P7-649 — Generation-stamped output reachability workspace

- Replaced per-root visited-map clearing with generation stamps in the local output-reference indexing workspace.
- Each root advances a generation; stale map entries are ignored without clearing. A uint64 rollover path clears once and restarts at generation 1.
- Added rollover regression coverage and benchmark comparison against both a reused-and-cleared map and fresh per-root state.
- Semantic parity is covered by the P7-648 shared/diamond reference tests. No performance claim or whole-project completion increase is made before benchmark and exact-HEAD validation.
- Formatting, full tests, race, vet, pinned Unicode verification, lexer fuzz, and exact-HEAD CI remain unverified.


## P7-650 — Generation-stamped dependency matrix workspace

- Replaced per-root clearing of visited, source-name, and qualified-reference maps with generation stamps.
- Added safe uint64 rollover handling that clears stale entries once and restarts at generation 1.
- Preserved path-aware traversal and distinct nested source paths across shared DAG nodes.
- Added rollover regression coverage and benchmarks comparing generation stamps, reused maps with clear, and fresh per-root workspaces at 16/64/256 roots.
- Exact-commit gofmt, full tests, race, vet, and benchmark execution remain pending; no measured speedup is claimed.


## P7-651 — Structured dependency path interning

- Replaced formatted path strings in dependency-matrix visited keys with compact uint32 path IDs.
- Added a parent-linked path-node pool that interns (parent, segment) pairs and materializes string paths only for emitted terminal references.
- Added explicit empty-path ID handling and batch-scoped pool reset to bound retained path state.
- Added path identity/reconstruction tests, reference parity coverage, and nested-path benchmarks at 16/64/256 roots.
- Exact-commit gofmt, full tests, race, vet, and benchmark execution remain pending; no measured speedup is claimed.


## P7-652 — Structured lineage path differential stress coverage

- Added deterministic randomized DAG parity tests (40 fixed seeds) comparing the optimized path-ID traversal with the formatted-path reference implementation.
- Generated cases cover converging/shared routes, repeated path segments, terminal and unresolved nodes, and empty edge-path segments.
- Added workspace reuse coverage across different graph batches to detect stale interned path state.
- Added depth-sensitive benchmarks (2/8/32 path segments, 64 roots) against the formatted-path reference.
- Exact-commit gofmt, full tests, race, vet, and benchmark execution remain pending; no performance claim is made.

## P7-653 — Dense node-slot dependency traversal

- Added a batch-local dense node index and integer forward adjacency for dependency traversal.
- BFS queue states and generation-stamped visited keys now use uint32 node slots plus interned path IDs instead of string node IDs.
- Preserved map-key lookup semantics, emitted node-record IDs, missing-target behavior, and edge order with targeted regression coverage.
- CI now emits a JSON unit-test report and uploads it immediately after the test step; existing formatter behavior is retained.
- Exact-HEAD test/race/vet/benchmark results remain pending; no speedup is claimed.

## P7-654 — Dense traversal stress coverage

- Added high-fan-out/shared-DAG parity coverage: 32 roots, 48 branches per root, and two shared terminal nodes; verifies all path-distinct references.
- Added a 512-edge deep-chain parity test and reconstructed-path length assertion.
- Added fan-out benchmarks at 8/32/128 branches across 16 roots, compared with the formatted-path reference.
- Test and benchmark execution remains pending; no performance claim is made.

## P7-655 — Reusable immutable graph index

- Separated dense graph-index construction from dependency traversal.
- Added an indexed traversal helper for reusing one immutable graph snapshot across multiple root batches; retained the existing map-based wrapper.
- Added multi-batch index/workspace reuse parity coverage and benchmarks separating index construction from traversal.
- Validation and benchmark execution remain pending.

## P7-656 — Dense source identities

- Graph indexes now assign batch-local dense IDs to source column names; per-root name-only deduplication uses integer stamps.
- Source-reference deduplication now uses `(PlanNodeID, ColumnName, PathID)` instead of formatted identity strings, matching the existing identity contract.
- Added parity tests for duplicate identity, distinct plan IDs, and terminal fallback paths, plus a 24-root/96-source benchmark.
- Execution and benchmark evidence remain pending.

## P7-657 — Appendable dependency result batches

- Added an append-oriented traversal entry point that writes dependency rows into a caller-owned result slice.
- Retained the existing allocating helper as a compatibility wrapper.
- Added multi-batch append parity, prefix-preservation, backing-array reuse, and workspace-isolation coverage.
- Added a benchmark for fresh result allocation versus reusable result storage; execution remains pending.


## P7-669 — Exact output presence timelines

- Extended TableLineageOutputRevisionSpan with PresentRevisions, a detached, zero-based list of every snapshot revision in which the output exists.
- This supplements FirstRevision/LastRevision: those fields remain the bounding interval, while PresentRevisions preserves gaps when an output is removed and later reintroduced inside one revision window.
- Added a remove-then-add regression proving a transient output can be present in revisions 0 and 2 but absent in revision 1; retained endpoint lifecycle and touched-transition semantics.
- Added result-ownership coverage to ensure callers cannot mutate internal timeline state through returned slices.
- Commits: 953e92e (runtime API), 10a8a66 (regression tests).
- Validation: commits are on main; exact-HEAD Go tests, race, vet, formatting, and benchmark execution remain unverified. Do not infer a pass from a queued or unrelated workflow run.


## P7-670 — Separate structural touches from output changes

- Extended each output revision span with OutputChangeTransitions, the zero-based transition indexes that contain an explicit OutputChanges entry for that output.
- TouchedTransitions continues to include both structural impact and explicit output changes; OutputChangeTransitions is the narrower event set. This lets downstream schedulers distinguish a dependency-route touch from an output-level change without rescanning every transition diff.
- Added coverage for a structurally affected output with no OutputChanges entry alongside a semantically changed output.
- Commits: c4947c4 (runtime API), e6226b4 (tests), e79fba3 (documentation clarification).
- Exact-HEAD tests, race, vet, formatting, and benchmark results remain unverified because the current Actions job exposes no steps or downloadable logs.


## P7-671 — Ordered output revision event stream

- Added TableLineageGraphRevisionEvents and TableLineageOutputRevisionEvent to expand a multi-snapshot impact into a deterministic transition-major event stream.
- Events expose before/after revision indexes, output presence on both sides, and a concise kind: added, removed, changed, or structural (dependency-graph impact without an explicit OutputChange).
- Output names appearing only in transition diffs are retained; duplicate references across AffectedOutputs and OutputChanges produce one event per output per transition.
- Added lifecycle ordering coverage for remove/re-add behavior and a separate structural-versus-semantic event test.
- Commits: 28d4b5c (runtime API), 11900ae (tests).
- Exact-HEAD tests, race, vet, gofmt, and benchmark execution remain unverified. Prior Actions jobs reported failure without downloadable logs or step details; no passing status is claimed.


## P7-672 — Direct and indirect revision dependency classification

- Added TableLineageGraphRevisionDependencyChanges with explicit added, removed, direct, indirect, and unchanged classifications for first-to-last output dependency changes.
- Direct classification compares the output root identity and its immediate dependency edges. Indirect classification compares the downstream closure, including node metadata and edge identity, so deeper edge changes are not missed when node IDs remain stable.
- Intermediate-only changes remain represented by the ordered transition event stream; this API intentionally classifies net endpoint changes using FinalStateAffectedOutputs.
- Added coverage for direct versus indirect edits, output add/remove, unchanged outputs, detached results, and deeper edge mutation with stable node IDs.
- Commits: a5e66c7 (API), 79623de (tests), 9c621c6 (deeper edge/node detection), 8fc8684 (regression).
- Exact-HEAD go test, race, vet, gofmt, and benchmark execution remain unverified; no passing CI result is claimed.


## P7-673 — Cross-revision lineage path mapping

- Added TableLineageGraphRevisionPathMappings to enumerate root-to-terminal routes for outputs present in both endpoint snapshots and pair semantically equivalent routes across revisions.
- Matching excludes concrete node IDs and uses plan-node identity, operation, column, edge input selectors, nested source paths, and dependency references. Concrete before/after node IDs remain in the result for diagnostics.
- Added explicit matched/added/removed route records; newly added or retired output roots are skipped because they have no paired endpoint route.
- Enumeration validates each graph, detects cycles defensively, and enforces a 100,000-path-per-output safety ceiling.
- Added tests for regenerated node IDs, route replacement, and output lifecycle boundaries.
- Commits: 53c1b0d (API), 09079e9 (tests), 7526e33 (enumeration safety bound).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified. Recent Actions jobs still fail without exposing step details or downloadable logs; no passing CI result is claimed.


## P7-674 — Incremental revision impact planning

- Added TableLineageGraphRevisionIncrementalImpact to translate endpoint path mappings into per-output and aggregate recompute, reusable, and removed node sets, plus matched/added/removed route counts.
- Newly added dependency routes conservatively invalidate every final-snapshot node on those routes; removed routes report old identities; matched routes contribute reusable final-snapshot identities.
- Shared nodes are deduplicated across outputs. If a node is shared by matched and newly added routes, recomputation wins and the node is removed from reusable sets, both per-output and globally.
- Added tests for route replacement, stable semantic route reuse despite regenerated node IDs, shared-node deduplication, and mixed matched/added routes sharing an output root.
- This is a lineage-level candidate plan, not a complete execution scheduler: operator purity, actual source data changes, side effects, and external dependencies must be checked by the execution engine.
- Commits: e552601 (initial API), 80a65bb (deterministic aggregate sets), 3f147e0 (tests), 65efd77 (shared-route invalidation), 74f234e (regression tests).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; current GitHub Actions failures expose no usable step logs, so no passing status is claimed.


## P7-675 — Semantic lineage reuse index

- Added BuildTableLineageGraphReuseIndex, which validates a graph and computes SHA-256 semantic fingerprints for every node.
- Fingerprints exclude concrete graph node IDs and recursively include node plan identity, operation, column, source path, terminal/unresolved flags, edge input selectors, nested paths, dependency references, and downstream fingerprints. A dependency change therefore invalidates every upstream fingerprint.
- Added TableLineageGraphRevisionReuseCandidates to pair matching before/after nodes deterministically, including duplicate semantic fingerprints, while preserving concrete IDs for cache lookup and diagnostics.
- Added tests for regenerated IDs, downstream-change propagation, deterministic pairing, and invalid graph rejection.
- Reuse candidates are identity evidence only: cache consumers must still gate reuse on operator purity, external state, source versioning, and side-effect semantics. No cached execution values are stored by this index.
- Commits: 363f888 (fingerprint/index API), fffefa9 (tests).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.


## P7-676 — Lineage result cache foundation

- Added the TableLineageResultCache interface and concurrency-safe MemoryTableLineageResultCache implementation with Get/Set/Delete/Clear and hit/miss/write/delete/entry statistics.
- Added versioned SHA-256 cache keys derived from semantic node fingerprints plus a mandatory execution context. Callers must include source snapshot versions and all non-lineage inputs that affect evaluation to prevent stale or cross-tenant reuse.
- Added TableLineageGraphNodeResultCacheKey for storing results against a concrete graph node and TableLineageGraphRevisionCacheLookups to resolve cross-revision semantic candidates into actual cache hits/misses and values.
- Added tests for cache operations, nil values, clear semantics, execution-context isolation, concurrent access, cross-revision lookup and validation errors.
- Cache values remain opaque and are not cloned; callers must treat cached values as immutable or provide their own safe copy/serialization policy. The memory cache is process-local and not a persistence layer.
- Commits: 276c6b1 (cache interface and memory store), d2c1348 (cache/concurrency tests), 35abe0f (revision lookup integration), 237d40a (integration tests).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.


## P7-677 — Bounded cache lifecycle and cascading invalidation

- Upgraded MemoryTableLineageResultCache to an optional-capacity LRU implementation while preserving the existing no-argument constructor as unbounded. Hits promote entries; writes update recency; capacity overflow evicts least-recently-used entries.
- Expanded cache statistics with capacity, evictions, and invalidation batches. Added DeleteMany with deduplicated key removal and reason metadata.
- Added TableLineageGraphAffectedCacheNodes to walk reverse dependency edges from changed inputs to all dependent outputs, and InvalidateTableLineageGraphNodes to remove corresponding cached values for a specific execution context.
- Added TableLineageGraphNodeResultCacheKeys to deterministically derive deduplicated keys for selected graph nodes.
- Added tests for LRU ordering/capacity, batch invalidation, dependency cascade, shared-dependent deduplication, unknown IDs, and cache-key selection.
- Invalidation is scoped to the exact execution context. The caller remains responsible for supplying correct changed node IDs and a context that captures all external inputs; persistent/distributed storage and per-output cache namespaces remain future work.
- Commits: dc2380b (LRU and batch invalidation), 2bbe094 (LRU tests), afea303 (dependent invalidation), 2e713e7 (cascade tests).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.


## P7-678 — Cache-aware revision execution planning

- Added `BuildTableLineageGraphRevisionExecutionPlan` to combine semantic cross-revision node matching with real cache lookup in one conservative plan.
- The plan partitions final-snapshot nodes into cache-hit reusable nodes and recompute decisions, with explicit reasons (`cache_miss` or `new_or_changed_node`), cache keys where applicable, and removed prior-snapshot node IDs.
- Decisions are deterministic and sorted by final node ID. A node is marked reusable only when a semantic predecessor exists and the exact execution-context cache lookup hits; structural similarity alone never authorizes reuse.
- Added tests for hit-driven reuse with regenerated concrete IDs, changed/new and removed nodes, and invalid input handling.
- The API returns decisions and opaque cached values; it does not execute M expressions, enforce operator purity, or manage external source transactions. Execution context must remain a complete identity for every non-lineage input.
- Commits: d66ec6b (execution planner), 0aa89e8 (planner tests).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.


## P7-679 — Output-aware topological execution scheduling

- Added `BuildTableLineageGraphRevisionExecutionSchedule`, which turns a cache-aware revision execution plan into deterministic dependency-safe stages.
- Graph edges point from consumer to dependency; scheduling reverses that relation so leaf/source dependencies run before their consumers. Nodes in the same stage have no remaining recompute dependency and may be evaluated concurrently.
- Cache-hit reusable nodes are treated as already-satisfied dependencies and omitted from recompute stages. Each scheduled node carries the output names that reach it; per-output schedules preserve shared-node deduplication in the global stages.
- The scheduler validates that the plan covers every graph node exactly once across reusable/recompute sets, rejects unknown or duplicate IDs and conflicting decisions, and detects unresolved recompute cycles.
- Added tests for branching dependencies, shared upstream nodes across outputs, reusable dependency satisfaction, incomplete plans, and cycle rejection.
- The schedule is an execution contract only: this change does not invoke M evaluators, run goroutines, persist partial results, or define cancellation/retry semantics. Those belong to the execution engine integration phase.
- Commits: a8ab60e (topological scheduler), 9c5cb51 (scheduler tests).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.

## P7-680 — Harden and index execution schedule construction

- Replaced repeated full-edge scans during per-output reachability walks with a single consumer-to-dependency adjacency index. Traversal now visits only the outgoing dependencies of each reached node rather than rescanning every graph edge for every visited node.
- Tightened the schedule contract: a node listed as reusable must explicitly carry a cache hit. A cache miss cannot silently bypass recomputation by being placed in the reusable set.
- Added a regression test for rejecting a reusable decision without a cache hit.
- The change preserves deterministic output ordering and the existing topological stage contract; it does not add evaluator execution or concurrency orchestration.
- Commits: 1132006 (dependency adjacency index), 660c588 (reusable cache-miss validation test).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.

## P7-681 — Bounded-concurrency lineage execution engine

- Added `ExecuteTableLineageGraphRevision` to connect the validated revision execution plan and topological schedule to a caller-supplied node evaluator.
- Reusable cache values are injected into the execution value set before recomputation. Evaluators receive detached maps containing the completed values of their direct dependencies.
- Execution proceeds in stage barriers: stages are sequential, while nodes in one stage run with a configurable concurrency limit. Non-positive limits select serial execution.
- Added cancellation checks, per-stage cancellation on evaluator/dependency failure, deterministic error selection, and partial completed-value reporting on failure.
- Added tests for dependency ordering, shared-node reuse, bounded concurrency, evaluator failure, and pre-cancelled contexts.
- The engine deliberately does not interpret M expressions or mutate the result cache. The evaluator adapter owns expression semantics; callers decide whether and when to persist successful values.
- Commits: 98ca8ea (execution engine), 2efa9e5 (engine tests), 8af5632 (preserve originating errors).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.

### P7-681 follow-up — Worker-pool and failure semantics

- Replaced one-goroutine-per-node semaphore gating with a fixed worker pool per stage. Both active evaluator count and worker goroutine count are now bounded by `maxConcurrency`.
- Workers stop starting new evaluations after stage cancellation; completed stage values are published only after the whole stage succeeds, preserving the stage barrier.
- Concurrent failures are inspected in deterministic schedule order, preferring the originating evaluator/dependency error over sibling cancellation errors.
- Commits: 6a85914 (fixed worker pool), 3355a8c (error classification import).
- CI workflow runs and commit status checks were queried but returned no runs/statuses. Local Go test, race, vet, formatting, and benchmark execution remain unverified.

## P7-682 — Successful-result cache publication

- Added `ExecuteTableLineageGraphRevisionWithCache` as a cache-aware execution entry point. It validates the cache and execution context, builds the semantic graph index once, and resolves every recompute-node cache key before invoking evaluators.
- Recomputed values are written to the supplied result cache only after the entire scheduled execution succeeds. Evaluator failures and cancellation therefore do not publish partial values from a failed run.
- Reusable values continue to enter through the revision plan's confirmed cache hits; this wrapper writes only nodes explicitly listed for recomputation.
- Added tests for successful result publication, no cache writes after evaluator failure, and pre-execution validation.
- Cache publication uses the existing `Set` interface, which has no transactional/batch-write contract. The guarantee is no publication on execution failure, not crash-atomic multi-key persistence.
- Commits: cff4c81 (cache-aware execution entry point), 5d22f7b (single semantic index for key generation), 856b729 (publication tests), 90ff662 (test naming clarification).
- Exact-HEAD Go tests, race, vet, formatting, and benchmarks remain unverified; no passing CI status is claimed.

### P7-682 follow-up — Batch cache publication

- Added the optional `TableLineageResultCacheBatchWriter` extension and a `SetMany` implementation on the in-memory LRU cache.
- `SetMany` validates every key before taking effect, then holds one cache lock across the whole batch so concurrent readers cannot observe intermediate publication states.
- Updated the cache-aware execution entry point to validate and assemble all recompute results before writing. Batch-capable caches use `SetMany`; existing third-party caches remain compatible through the original `Set` interface.
- Added tests for invalid-batch no-write behavior, batch publication, and capacity-driven LRU eviction. The execution wrapper's success/failure tests now exercise the batch-capable path.
- This is atomic visibility for the in-memory batch operation, not durable transactionality or crash consistency. Generic caches that do not implement the optional interface retain sequential publication semantics.
- Commits: 55e7fe6 (batch writer and in-memory implementation), c058f82 (execution integration), 674ef47 (batch cache tests).
- GitHub Actions run 6082 for the preceding P7-682 documentation commit concluded failure; job steps/logs and artifacts were unavailable, so the cause could not be isolated. The current follow-up commits' test status is pending; exact-HEAD tests, race, vet, formatting, and benchmarks are not claimed as passing.

## P7-683 — Table-plan / column-lineage execution adapter

- Added `TablePlanLineageExecutionIndex`, which validates and joins each column-level lineage vertex to its owning `TablePlanNode`. It rejects duplicate/empty plan IDs, unknown plan-node references, operation mismatches, and columns absent from the owning operator's output schema.
- The index keeps detached snapshots of plan nodes and lineage-node metadata and exposes deterministic lineage-node lists grouped by plan-node ID.
- Added `ExecuteTablePlanLineageRevision` and `ExecuteTablePlanLineageRevisionWithCache`. Both route the existing bounded revision engine through an operator-aware callback that receives the owning plan node, the exact output-column lineage node, and already-computed direct dependency values.
- This is an execution adapter, not yet a built-in evaluator for every table operation or M AST expression. Operator semantics remain explicit in the callback; opaque predicates and host/source behavior are not guessed from plan descriptions.
- Added tests for mapping, detached snapshots, mismatched metadata rejection, dependency value handoff, cache publication, and nil evaluator rejection.
- Commits: fdb042e (adapter/index), 5e46a07 (adapter tests).
- Exact-HEAD GitHub Actions, Go tests, race, vet, formatting, and benchmarks have not yet been verified.

### P7-683 follow-up — Snapshot cost and cache-context safety

- Changed plan indexing to deep-clone the plan tree once and traverse that detached snapshot. The index no longer deep-clones every descendant subtree for every plan node, avoiding quadratic copying on deep plans.
- The cache-aware revision executor now rejects a caller-supplied execution context that differs from the context embedded in the revision plan. This prevents a valid cache lookup plan from being published under a different external-input identity.
- Added a regression test ensuring a context mismatch fails before any evaluator is invoked.
- Commits: 99b7c1b (single plan snapshot), 22eb6a3 (test cleanup), d64a3d7 (context consistency), be62792 (context mismatch test).

## P7-684 — Table-plan execution boundary

- Added `ExecuteTablePlan`, a common entry point that captures the original plan snapshot and consumes the table through its existing iterator/operator pipeline into an independent materialized result.
- The API accepts the caller's `EvaluationContext` and delegates row production to the established operators. Cancellation, row/byte budgets, nested evaluation, and iterator retry/cleanup semantics therefore remain governed by the same context and operator implementations rather than being reimplemented in a parallel executor.
- The optional local row cap is forwarded to the existing materialization boundary. The original lazy table is not mutated or replaced; the result carries both the pre-consumption plan and the materialized output.
- Added tests for a real LazySource → Filter → Project pipeline, plan snapshot preservation, row-limit enforcement, and nil-table validation.
- This is the first end-to-end table-plan consumption boundary, not yet a general operator interpreter driven from serialized `TablePlanNode` values. It deliberately executes the live table pipeline because plan descriptions do not contain executable predicate closures or source handles.
- Commits: 3e136a7 (execution boundary), 2723d38 (execution tests).
- Exact-HEAD CI and local Go test/race/vet/format/benchmark results remain unverified.

## P7-685 — Execution result carries validated column lineage

- Extended `TablePlanExecutionResult` with the detached `TableLineageGraph` captured from the live table plan before materialization.
- `ExecuteTablePlan` now traces lineage and validates the plan-node/column-lineage mapping through `BuildTablePlanLineageExecutionIndex` before consuming rows. A malformed or inconsistent provenance graph fails closed instead of returning a result whose execution plan and lineage disagree.
- The execution result therefore keeps three related artifacts together: the pre-consumption plan snapshot, the validated column-lineage graph, and the independently materialized table.
- Expanded the end-to-end test to assert that the output root lineage resolves to the Project plan node, in addition to checking lazy Filter → Project output and plan preservation.
- This still executes the live Table operator pipeline; it does not reconstruct executable predicates or source handles from descriptive plan JSON. A serialized-plan operator registry remains a separate future step.
- Commits: 3d8ffce (lineage attached and validated), 9288375 (mapping assertion).
- Exact-HEAD CI and local Go test/race/vet/format/benchmark results remain unverified.

## P7-686 — Execution statistics from the materializing traversal

- Extended `TablePlanExecutionResult` with `TableExecutionStatsSnapshot`.
- Refactored the materialization internals so the normal path remains unchanged while an opt-in path instruments the very same iterator traversal. This avoids running the lazy source and predicates a second time merely to collect diagnostics.
- `ExecuteTablePlan` now materializes through `IterateWithStats`, preserving the existing schema/row retained-byte reservation and cleanup behavior while returning operator totals, physical iterator descriptions, logical-node attribution status, and traversal lifecycle details.
- Partial statistics are retained on materialization errors, including row-limit failures. Iterator close errors continue to be joined with the originating execution error, and the statistics snapshot is taken after close.
- Tests assert returned-row counts, closed lifecycle state, physical iterator mapping, and partial statistics after a local row-cap failure.
- Commits: 7f6d3f9 (single-pass stats-capable materialization), 7c3191a (execution result stats), bc6dfd3 (stats and partial-error tests).
- Exact-HEAD CI and local Go test/race/vet/format/benchmark results remain unverified.

## P7-687 — Join execution statistics to column lineage

- Extended `TablePlanExecutionResult` with `LineageNodeIDsByPlanNodeID`, a detached index from each logical plan node ID to the column-lineage vertex IDs produced by that node.
- The index is built from the same validated `TablePlanLineageExecutionIndex` used by the execution boundary; it is not reconstructed from operation names, so repeated operators remain distinguishable by stable plan-node identity.
- Consumers can now join `Stats.Nodes[planNodeID]`, `Stats.NodeOperations[planNodeID]`, and `LineageNodeIDsByPlanNodeID[planNodeID]` to inspect operator-level execution measurements alongside affected output-column lineage.
- Added regression assertions for the root Project node's stats/lineage join and verified that mutating the returned index does not mutate the lineage graph snapshot.
- Commits: de7e107 (expose the plan-to-lineage index), 24eb8aa (verify the execution/lineage join).
- Exact-HEAD CI and local Go test/race/vet/format/benchmark results remain unverified.

## P7-688 — Preserve per-operation candidates in physical iterator mappings

- Extended `TablePhysicalNode` with `LogicalNodeIDsByOperation`, retaining the candidate plan-node IDs separately for each logical operation represented by a physical iterator.
- Kept the flattened `LogicalNodeIDs` field for compatibility and compact display. The per-operation map is the authoritative detail when a physical iterator fuses multiple operations or when one operation occurs more than once in the logical plan.
- Physical mapping snapshots now deep-copy the nested candidate slices, preserving the existing detached-snapshot contract.
- Extended ambiguity tests to verify that a fused physical iterator explicitly reports both candidate Filter node IDs, and extended snapshot tests to verify nested-map isolation.
- This does not claim exact attribution for fused iterators: mapping status remains candidate/ambiguous, and operator counters continue to be attributed only where the runtime can uniquely identify a logical node.
- Commits: 9f1e404 (per-operation candidate mapping), 8486b2d (mapping and snapshot tests).
- Exact-HEAD CI and local Go test/race/vet/format/benchmark results remain unverified.

## P7-689 — Physical mapping confidence summary

- Added `TablePhysicalMappingSummary` and `SummarizeTablePhysicalMappings` to report exact, candidate, ambiguous, and unmapped physical iterator counts for a traversal snapshot.
- The summary also reports sorted operation names with ambiguous logical candidates and operations that currently have no logical candidate. This makes uncertainty visible to explain/diagnostic consumers without inventing a node attribution.
- The helper is a pure derivation from an existing snapshot; it does not mutate execution statistics or reinterpret candidate mappings as exact.
- Added coverage for all four mapping statuses, deterministic operation ordering, and detached summary slices.
- Inclusive operator elapsed time remains explicitly inclusive. Exclusive timing is deferred until nested iterator timing can be measured at actual call boundaries; subtracting aggregated child durations would be incorrect for fused operators and repeated `Next` calls.
- Commits: f59eed2 (mapping confidence summary), 2abe201 (summary tests).
- Exact-HEAD CI and local Go test/race/vet/format/benchmark results remain unverified.

## P8-13 — Program evaluation boundary consolidation (2026-12-05)

- Consolidated the expression and section document paths behind one `Evaluator.EvaluateProgram` method, eliminating a duplicate-method compile blocker while preserving section runtime behavior.
- Syntax diagnostics are checked before any AST snapshot or lazy section thunk is created. Regression coverage now targets both malformed expression and malformed section documents.
- This is a correctness/compilation repair, not evidence of broader M compatibility; the whole-project estimate remains approximately 38% (plausible range 33–43%, low confidence) until conformance and exact-HEAD validation improve.
- Local Go checks were not available; exact-HEAD CI is pending.

## P8-14 — Section visibility and host-scope conformance (2026-12-05)

- Added regression coverage for private cross-section member denial, host binding fallback, and local section shadowing.
- This strengthens the section execution contract without claiming broader M language conformance. Overall project estimate remains approximately 38% (33–43%, low confidence) pending executed compatibility tests.
- Exact-HEAD Go checks and CI are not yet verified.

## P8-15 — Section graph preflight and failure isolation (2026-12-05)

- Added whole-document validation before section scope construction and explicit errors for invalid mixed program shapes and malformed declarations.
- Added regression coverage for malformed later sections, nil sections, typed-nil member expressions, and host-environment isolation.
- Overall project estimate remains approximately 38% (33–43%, low confidence); executed compatibility and CI evidence is still insufficient to revise the estimate.
- A prior Actions run failed and its logs could not be retrieved; rerun was requested. Current HEAD validation is pending.


## Validation risk update (2026-12-05)

- P8-14 and P8-15 GitHub Actions runs both reported failure, but the job log artifacts and step summaries were unavailable through the connected GitHub interface. Root cause is unknown; no passing test evidence is available.
- A retry was requested for P8-15 before the final typed-nil regression was added. Latest HEAD still needs a fresh validation run.

## P8-16 — Section document conformance and CI repair (2026-12-05)

- Removed a statically confirmed unused import that made `runtime/section.go` fail Go compilation; historical CI logs were unavailable, so this is a likely contributor rather than a verified complete root cause.
- Added empty-section and deterministic diagnostic-order regressions; aligned direct section initialization with typed-nil preflight.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence). Current evidence is not sufficient to increase the estimate.
- Latest exact-HEAD Actions and local test/vet/race status remain pending.

## P8-17 — M section visibility and global introspection (2026-12-05)

- Corrected section semantics against Microsoft's M specification: qualified section access can read non-shared members; `shared` governs unqualified cross-section visibility.
- Implemented full-member section records, lazy shared-name resolution, duplicate shared-name errors on demand, and `#sections` / `#shared` intrinsic records.
- Added source regressions for qualified private access, global shared lookup, local shadowing, ambiguity, and introspection. These remain unexecuted because Actions jobs have no steps/logs/artifacts and local Go execution is unavailable.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence); no increase based on unexecuted code.

## P8-18 — Host globals in #shared (2026-12-05)

- Extended `#shared` to include caller-visible host bindings, retaining nearest-scope lexical shadowing and lazy evaluation.
- Added an explicit lazy collision error when a host global conflicts with a section-shared name; duplicate section-shared names keep their distinct ambiguity sentinel.
- Added regression coverage for host thunk laziness and collision timing. The changes remain unverified by executed Go tests due to Actions jobs with no steps and unavailable local execution.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence).

## P8-19 — Isolated section qualifier namespace (2026-12-05)

- Decoupled section qualification from ordinary global identifiers using an internal section binding key.
- Section names can now coexist with host globals and shared members; qualified access remains unambiguous while unqualified lookup follows global/shared rules.
- Added regression coverage for both collision classes. Execution evidence remains pending due to Actions jobs with no steps and unavailable local Go execution.

## P8-20 — Linked document runtime (2026-12-05)

- Implemented opaque linked-document host wrapper, section-document evaluation against a lexical environment snapshot, and lazy multi-document export composition.
- Linked records contain only section-shared members; host globals remain available inside the captured document but are not exported. Duplicate names fail with `ErrAmbiguousSharedMember`.
- Added tests for laziness during evaluation and linking, private export exclusion, composition, duplicate detection, snapshot isolation, and embedded-document reuse. These tests have not been executed.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence); no estimate increase is justified before test execution.

## P8-21 — Linked document lifecycle and evaluation graph (2026-12-05)

- Added tests for cross-document lazy cycles, repeated-link memoization, host cancellation, and nested lexical shadowing.
- The tests exercise the intended cross-document evaluation graph but are not yet executed; the Actions runner still fails before emitting steps/logs and the container cannot clone the repository.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence).

## P8-22 — Embedded linked-document values (2026-12-05)

- Added a host-side embedding handle, validation, Environment installation, and regression tests for lazy access, private export exclusion, error propagation, and cancellation.
- The M-level Embedded.Value intrinsic remains unimplemented pending a first-class embedded-document Value kind and a complete Value-operation audit.
- Overall M compatibility estimate remains approximately 38% (33–43%, low confidence); no estimate increase is justified before tests execute.

## P8-23 — First-class embedded-document Value (2026-12-05)

- Added KindEmbeddedDocument, its constructor/accessor, and context-aware shared-export field access.
- Added lazy, privacy, invalid-value, field-enumeration, and cancellation regression tests.
- M-level Embedded.Value remains pending host payload/path semantics and a broader Value integration audit.
- Overall compatibility estimate remains approximately 38% (33–43%, low confidence); tests have not yet been executed.


## P8 resource-accounting continuation (2026-12-05)

P8-109 and P8-110 extend the runtime allocation audit across both directions of Record/Table conversion. `Record.ToTable` and `Table.FromRecords` now reserve their per-row record structures before allocation and transfer exclusively owned field buffers without redundant copies. This is runtime hardening rather than a new language-surface milestone, so the overall conservative completion estimate remains **approximately 38%** (weighted capability arithmetic approximately 41%; low confidence). The estimate is not raised until broader conformance and exact-HEAD validation are available.

Validation remains a material limitation: local Go commands have not been run in this environment, and prior Actions failures occurred before runner startup. No passing test or race result is claimed for this batch.


## P8-111 resource-accounting continuation (2026-12-05)

`Table.ToList` no longer builds an unbudgeted per-row field map. It performs direct schema-based field lookup and accounts for the default text combiner's scratch slice before allocation. This is an internal allocation-accounting improvement; the conservative overall completion estimate remains approximately **38%** (weighted capability arithmetic approximately 41%, low confidence). No language-compatibility percentage increase is warranted from this isolated hardening change.

Local Go validation remains unavailable in this work session. The exact final HEAD's GitHub Actions result must be inspected before claiming tests pass.


## P8-112 resource-accounting continuation (2026-12-05)

`Table.ToColumns` now uses exact-capacity per-column slices for plain materialized tables and reserves the complete retained output atomically before allocation. Lazy/operator-backed sources retain incremental accounting. This remains runtime resource hardening; the conservative overall language-compatibility estimate remains approximately **38%** (weighted capability arithmetic approximately 41%, low confidence). No compatibility progress increase is claimed.

Local Go validation remains unexecuted in this work session. GitHub Actions must be checked against the final commit, and runner-startup failures must not be mistaken for passing tests or source-level test failures.


## P8-113/P8-114 resource-accounting continuation (2026-12-05)

`Record.FromTable` now uses exact known capacity for plain materialized sources, with field storage reserved before allocation and field-name bytes charged as data is resolved. Lazy sources remain streaming. `Table.FromList` now accounts for default splitter scratch before creating temporary split buffers. These are runtime allocation-accounting improvements, not new M language compatibility features; the conservative overall compatibility estimate remains approximately **38%** (weighted capability arithmetic approximately 41%, low confidence).

Local Go validation has not been run in this session. CI runner startup must be restored before treating Actions as a test result.


## P8-115 resource-accounting continuation (2026-12-05)

`Table.FromRows` and `Table.FromColumns` now allocate exact-capacity retained row slices after atomically reserving their known outer row slots. Per-row record/value storage remains incremental. These changes harden memory-budget behavior; they do not add new language features, so the conservative compatibility estimate remains approximately **38%** (weighted capability arithmetic approximately 41%, low confidence).

Local Go validation has not been run in this session. GitHub Actions runner startup needs repair before its results can validate source changes.


## P8-116 Record/Table conversion boundary (2026-12-05)

`Record.FromTable` now reserves the retained field/name storage before forcing a potentially lazy `Value` cell. This ensures a memory-budget rejection does not execute a user expression whose result cannot be retained. Regression coverage checks both atomic rejection and exact-budget success. This is a semantic/resource-safety correction, not a broad compatibility feature; the conservative overall estimate remains approximately **38%** (weighted capability arithmetic approximately 41%, low confidence).

Local Go validation remains unexecuted; CI runner startup must be restored before Actions can validate source changes.


## P8-117 Record/Table lazy iterator retry boundary (2026-12-05)

`Record.ToTable` now reserves its retained row before evaluating the source field thunk. If the budget is insufficient, the field expression is not run and the iterator position remains unchanged; a retry with a sufficient budget succeeds. This is a lazy evaluation/resource-safety correction rather than a new M feature, so the conservative compatibility estimate remains approximately **38%**.

Local Go validation remains unexecuted. Recent Actions jobs fail before runner assignment (`runner_id=0`, no steps), so they provide no source-test result.


## P8-118 Table.FromRecords reservation rollback (2026-12-05)

The lazy records-to-table adapter now rolls back the complete row-storage reservation when a selected field fails before row publication. This prevents transient failures from consuming budget for a row that was never retained. Successful field thunks stay memoized across retries. The compatibility estimate remains approximately **38%**; this is a resource-lifecycle correction, not a new language feature.

Local formatting/tests/race/vet remain unexecuted, and current Actions jobs have no assigned runner.


## P8-119 Record.FromTable reservation transaction (2026-12-05)

`Record.FromTable` now releases accumulated output-storage reservations whenever conversion exits before publishing a record. The change covers malformed later rows, duplicate field names, lazy Value failures, and cancellation, while preserving exact preallocation for materialized tables and incremental reservation for lazy tables. This is a resource-lifecycle fix; the conservative compatibility estimate remains approximately **38%**.

Local formatting/tests/race/vet remain unexecuted. Recent Actions jobs have no assigned runner and no steps.


## P8-120 Record/Table round-trip semantics (2026-12-05)

Round-trip regression coverage now checks stable field order, null preservation, case-sensitive duplicate identity, and empty-record schema behavior. A cleanup-order defect in the previous reservation transaction was also corrected: iterator Close errors now roll back the not-returned record reservation. This is a semantic/resource correctness increment; the conservative project completion estimate remains approximately **38%**.

Local formatting/tests/race/vet remain unexecuted. Recent Actions jobs have no runner assignment and no executed steps.


## P8-121 deterministic Record/Table round-trip corpus (2026-12-05)

Added a fixed-seed generated regression corpus of 128 records, including empty records and mixed null/logical/integer/text values, to test Record.ToTable / Record.FromTable round-trip preservation without adding dependencies. This improves regression depth rather than expanding the language feature inventory; the conservative completion estimate remains approximately **38%**.

Validation is pending. The container could not resolve github.com for a local checkout, and recent Actions jobs have no runner assignment or executed steps.


- P8-142 follow-up: `Table.ExpandListColumn` now follows the owned-iterator cleanup contract for explicit Close, EOF, and permanent read failure; transient context errors remain retryable. This is lifecycle hardening within the existing Table/query-engine workstream and does not justify increasing the whole-project estimate. Whole-project baseline remains approximately 38% (plausible range 33–43%, low confidence); exact-HEAD validation is still outstanding.


P8-142 follow-up: permanent failures from list-field evaluation, list iteration, row expansion, and working-set admission now pass through the same failure boundary: transient context errors remain retryable, while permanent failures close the owned source and retain cleanup causes. This closes the non-outer-Next failure paths in the adapter.

- P8-143: extended iterator ownership and terminal cleanup to `Table.ExpandTableColumn`, covering outer/nested sources, EOF, permanent failures, cleanup error aggregation, transient retry, and reference release. This is targeted Table Runtime hardening; do not inflate the overall project estimate until full tests and compatibility suites pass.


- P8-144: hardened `Table.Combine` and `Table.TransformColumns` terminal lifecycle, preserving retryable budget/cancellation behavior while ensuring permanent failures and EOF release owned resources. This is targeted Table Runtime work; overall project completion remains unchanged pending full validation.


- P8-145: hardened lazy `Table.TransformRows` terminal state, failure replay, source close ownership, and no-reopen-after-EOF behavior while preserving transient retry. Project-wide completion percentage is unchanged pending full-suite validation.


- P8-146: unified the generic row-transform iterator's permanent-failure cleanup and retry boundary, covering the shared path used by ExpandRecordColumn. Targeted tests added; full validation pending.


- P8-147: expanded lifecycle regression coverage to nested/outer and active-input iterator ownership in ExpandTableColumn and Combine. Full validation pending.


- P8-148: hardened Join permanent-error replay and EOF cleanup; fixed GroupLazy explicit-close error replay. Targeted regression tests added; full validation pending.


- P8-149: added GroupIncremental combined cleanup-error and continue-cleanup regression coverage; validation pending.


- P8-150: hardened GroupIncremental accumulator ownership; factory panics now enter cleanup path, typed-nil and reused pointer instances are rejected. Regression coverage added; validation pending.


- P8-151: isolated GroupIncremental accumulator Close panics, continued reverse-order cleanup, and added budget-release regressions for Close error/panic and factory panic. Validation pending.


- P8-152: isolated GroupIncremental accumulator Add, Result, and RetainedBytes callback panics; added regressions verifying owned accumulators close exactly once and temporary working-set reservations return to zero. Exact-HEAD validation pending.


- P8-153: added panic boundaries for upstream TableRowIterator.Next and Close callbacks, routed iterator wrappers through the boundaries, and added lazy-source regressions for panic conversion and exactly-once close. Exact-HEAD validation pending.


- P8-154: protected lazy TableIteratorFactory initialization against panics; partial iterators returned alongside factory errors are closed through the panic-safe cleanup boundary, with initialization and cleanup errors preserved. Added factory panic and partial cleanup regression tests. Exact-HEAD validation pending.


- P8-155: audited direct Table iterator consumers; Materialize, CountRows, and Table.ToRecords now use shared panic-safe Next/Close boundaries. The records adapter detaches its iterator even when Close panics. Added an exactly-once cleanup regression. Concurrent Next/Close remains outside the documented iterator contract.


- P8-156: documented the single-consumer iterator contract and concurrent factory-invocation requirement. Added a two-traversal regression proving each Lazy Table traversal has an independent cursor and Close lifecycle; closing one does not affect the other.


- P8-157: added concurrent factory-open coverage for nested SelectRowsLazy -> TransformColumnsLazy traversals. Fixed a remaining direct iterator Close call in Table.CountRows by routing it through the panic-safe boundary; added Close-panic regression coverage. Shared user callbacks must remain concurrency-safe when used across concurrent traversals.


- P8-158: added regression coverage for caller-context cancellation before source access and row-budget exhaustion after a row is fetched. Both cases verify retry with a fresh EvaluationContext preserves the row and does not advance the upstream iterator twice. See `docs/P8-158.md`.


- P8-159: added cancellation-after-success regressions for fused consecutive filters and TransformColumnsLazy. Completed predicate decisions and transform results are retained across a caller-context cancellation, so retry with a fresh EvaluationContext does not repeat already-completed callbacks. See `docs/P8-159.md`.


- P8-160: added cancellation/retry regressions for Project -> Filter fused execution and custom-comparer Distinct. Both preserve a completed predicate/comparer decision across caller cancellation, avoid repeating callbacks, and avoid advancing the source twice. See `docs/P8-160.md`.


- P8-161: added the complementary Filter → Project cancellation regression for a completed rejected predicate decision. Retry skips the rejected row without repeating the callback or advancing the source twice; full validation remains pending.


- P8-162: added Distinct retained-byte reservation transfer coverage across EvaluationContexts, including zero-byte rebind, old reservation release, same-context idempotence, and repeated state release. Validation pending.


- P8-163: added Distinct reservation migration failure coverage: insufficient destination budget preserves the old owner and balance, retry transfers successfully, and Close releases the correct reservation after either failed or successful migration. Validation pending.


- P8-164: added a concrete Distinct-iterator regression for failed live hash-index reservation transfer, successful retry, continued row processing, and exact cleanup of the transferred balance.


- P8-165: covered comparer-backed Distinct fallback-index retention across a failed context transfer, successful retry, duplicate detection after migration, and EOF cleanup.


- P8-166: covered comparer cancellation after a duplicate decision, context migration on retry, no repeated comparer callback, continued distinct output, and exact cleanup.


- P8-167: exercised comparer cancellation and cross-context recovery through the fused Project → Distinct iterator, verifying projected output shape, no duplicate comparer callback, and exact resource cleanup.


- P8-168: added an end-to-end Filter → Project → Distinct iterator composition test covering rejected input, duplicate detection, cancellation, context migration, callback counts, projection shape, EOF, and cleanup.


- P8-169: covered atomic failure of Distinct reservation migration within Filter → Project → Distinct, including unchanged pending state/callback counts/operator counters and successful retry under a sufficient context.


- P8-170: added Project → Distinct partial-field projection recovery across EvaluationContext changes, asserting cursor preservation, no duplicate field evaluation, reservation migration, and exactly-once source cleanup.


- P8-171: added a multi-stage Filter → Project → Distinct recovery regression covering two independent cancellations, failed then successful context transfer, no repeated callbacks, EOF resource release, and exactly-once source cleanup.


- P7-712: added multi-output scheduler regressions for shared recompute dependencies, shared cached dependencies, exact per-output schedules, and deterministic results under reversed graph storage order. This improves evidence for the incremental lineage execution subsystem, not the language-compatibility score. Overall project estimate remains approximately 38% (33–43%, low confidence) pending broader specification conformance and exact-HEAD validation.


- P7-713: added seeded multi-output DAG property coverage (24 shared nodes, four roots, five seeds), independently checked per-output reachability and topological constraints, and added sparse/dense scheduler benchmarks. Overall estimate remains approximately 38% (33–43%, low confidence); scheduler test breadth is not a substitute for full M specification conformance or exact-HEAD validation.


- P7-714: optimized multi-output schedule materialization to append each topological node directly to its reachable outputs, avoiding a full stages × outputs membership scan. The reachability algorithm and execution semantics are unchanged. Project estimate remains approximately 38% (33–43%, low confidence); no test/benchmark pass or compatibility increase is claimed.


- P7-715: fixed whole-output lifecycle handling in cross-revision path mapping. Added outputs now produce added route mappings and recompute candidates; retired outputs produce removed route mappings and cleanup candidates. Added path-mapping and incremental-impact regression tests. Overall M compatibility estimate remains approximately 38% (33–43%, low confidence); tests are not yet verified on exact HEAD.


- P7-716: strengthened incremental path semantics for partial branch replacement and normalized duplicate affected-output names. Regression tests assert sibling-route reuse, shared-ancestor invalidation, removed-node filtering, and one-time path accounting. Overall M compatibility estimate remains approximately 38% (33–43%, low confidence); no test pass or compatibility increase is claimed.


- P7-717: introduced an explicit invalidation overlay in revision execution planning. Invalidated final nodes can no longer be accepted as reusable based solely on a cache hit; stale invalidation IDs are rejected, and unaffected cached dependencies remain reusable. Compatibility estimate remains approximately 38% (33–43%, low confidence); tests are not yet verified.


- P7-718: added a direct adapter from revision impact analysis to cache-aware execution planning. It automatically applies global invalidation IDs against the impact's own endpoint subgraphs; integration coverage checks that a changed route invalidates a shared ancestor while an unchanged sibling route remains reusable and scheduling remains valid. Overall compatibility estimate remains ~38% (33–43%, low confidence); test status is unverified.


- P7-719: added semantic-reachability-based cache cleanup across graph revisions. Old fingerprints are removed only when absent from the entire final graph; regenerated node IDs and still-shared dependencies retain cache entries. Cleanup is separated from execution planning so rollback/retry state is not prematurely destroyed. Compatibility estimate remains ~38% (33–43%, low confidence); tests are unverified.


- P7-720: added a revision lifecycle helper that publishes recomputed final-snapshot values before removing obsolete old-snapshot cache entries. Failed/cancelled evaluation preserves old cache state; successful publication gates cleanup. Compatibility estimate remains ~38% (33–43%, low confidence); test execution unverified.


- P7-721: hardened revision lifecycle failure handling with tests for batch publication rejection and cancellation. Documented all-or-nothing `SetMany` requirements and clarified the current external-serialization requirement for competing same-context revisions. Overall M compatibility estimate unchanged (~38%, 33–43%, low confidence); tests unverified.


- P7-723: hardened lineage-cache API boundaries against typed-nil implementations. A nil pointer stored in a non-nil cache interface previously passed ordinary nil checks; lifecycle cleanup could then panic or report a misleading successful no-op depending on the implementation. Added a shared nil-interface/typed-nil guard to revision publication cleanup and graph-node invalidation, with regression tests proving rejection occurs before evaluator execution. The change does not alter cache key semantics or project compatibility estimates. Exact-HEAD CI remains unverified because recent workflow runs terminate as failed without exposing job steps or downloadable logs.


- P7-724: completed the typed-nil cache boundary audit across revision lookup, revision execution with publication, explicit execution-result publication, graph-node invalidation, and post-revision cleanup. Added missing guards to the lookup and publication paths and regression tests proving rejection before cache access/evaluation. This closes the known public revision-cache entry-point gaps found in the audit; exact-HEAD CI remains unverified.


- P7-725: added an opt-in, per-execution-context revision run coordinator. It serializes the full plan/evaluate/publish lifecycle for concurrent callers sharing a coordinator, while allowing different execution contexts to proceed independently. Lock entries are reference-counted and removed when idle. Added same-context de-duplication, cross-context concurrency, and invalid-input tests. CI/runtime race validation remains pending.


- P7-726: made revision coordinator lock acquisition cancellation-aware. Queued same-context runs now return promptly when their context is cancelled; acquisition checks cancellation both before waiting and immediately after taking the lock token. Added waiter-cancellation and pre-cancelled-context tests. CI/race-detector validation pending.


- P7-727: removed non-transactional per-entry cache publication fallbacks. Both revision publication APIs now require the all-or-nothing batch-writer capability and share one publication helper. Legacy Get/Set/Delete-only caches remain source-compatible but receive an explicit capability error when asked to publish a revision. Added regression tests proving no partial writes occur on unsupported cache implementations. CI/race validation pending.

- P7-728: added an end-to-end multi-output revision-runner regression proving that convergent outputs share one evaluation of each common dependency, both output roots consume the same shared value, and each unique node is published once. Hardened the plan builder and runner against typed-nil cache interfaces. CI/race validation pending.

- P7-729: tightened cancellation observation at the execution-stage commit boundary and after cache-batch assembly immediately before publication. Added regressions for evaluators that cancel the caller context but still return success; cancelled work must not commit its stage, publish a new revision, or clean up the previous snapshot. CI/race validation pending.

- P7-730: added 32-caller same-context coordinator contention coverage and a recovery test proving that a cancelled waiter cannot poison the key or prevent later cached reuse. CI/race-detector validation pending.

- P7-731: introduced per-execution-context cache generations and atomic generation-checked batch publication. The high-level revision runner now rejects caches without fencing support; older runs finishing after newer runs are rejected without partial writes. Added independent-context, invalid-batch, stale-publication, and runner race regressions. CI/race validation pending.

- P7-732: extended revision-generation fencing to obsolete-cache cleanup. Publication and deletion now validate the same generation atomically; a newer revision starting between publication and cleanup prevents the older lifecycle from deleting snapshot entries. Added stale-cleanup, current-cleanup, and publish/cleanup interleaving regressions. Generation state remains process-local and non-durable; distributed/durable fencing is future backend work. CI/race validation pending.


- P7-733: added a regression for per-context lineage revision generation exhaustion. A generation at `math.MaxUint64` cannot wrap, failed allocation preserves the current token, and already-current work can still publish. This hardens an extreme concurrency boundary; it does not change the overall M compatibility estimate. Formatting, Go tests, race detection, vet, and exact-HEAD CI remain unverified.


- P7-734: added a regression for generation-fenced cache cleanup. Stale revisions must not delete entries published by newer runs; current-generation cleanup remains deduplicated and accurately counted. This strengthens incremental execution safety without changing M compatibility coverage. Tests and CI have not been executed/verified in this session.


- P7-735: added a 128-iteration concurrency regression for the `BeginRevision` / stale cleanup race. It verifies only legal serialized outcomes are possible and that publication under the newer generation remains visible. Exact-HEAD tests and CI remain unverified.


- P7-736: implemented the cancellation-aware lineage revision coordinator and tests for supersession, parent/explicit cancellation, independent execution contexts, and typed-nil cache rejection. Exact-HEAD CI validation pending.


- P7-737: added explicit idempotent revision completion, closed-revision error handling, derived-context release, and safe active-slot removal. Tests cover slot reuse and stale Finish isolation. Validation pending.


- P7-738: cancellation now releases active coordinator slots; added context-key cancellation and identity fencing against stale revisions. Added tests for slot reuse, stale cancellation, and idempotence. CI validation pending.


- P7-739: introduced atomic revision commit barrier for result publication plus obsolete-key cleanup. Added rollback-on-validation-failure and shared-cache generation-fence tests. Validation pending.

- P7-739 hardening: reject publish/invalidate key overlap before mutation; regression test verifies cache unchanged and revision remains usable.


- P7-740: added revision-bound checkpoint snapshots, store interface/in-memory store, defensive metadata copies, deterministic listing, and terminal-state validation. Added checkpoint lifecycle tests; CI validation pending.

- P7-740 hardening: monotonic checkpoint lifecycle transitions and terminal-state protection added with regression tests.


- P7-741: added generation-validated checkpoint resume and store-backed recovery entry point, with stale/terminal rejection and recovery regression tests. Full evaluator continuation remains a host integration responsibility.


- P7-742: added concurrent Begin, shared-cache multi-coordinator fencing, checkpoint save/cancel, and resume/begin stress tests (96/64 workers and 128 race iterations).


- P7-743: integrated incremental DAG runs with lineage Revision identity, cancellation, generation-fenced commit, combined checkpoints, exact-generation recovery, failed-run revision abort, and a guard against uncoordinated restore.


## P7-754 — Run-wide committed task recovery (2026-12-05)

- Added optional journal enumeration by RunID for memory and file stores; existing result-store adapters remain source-compatible.
- File scans fail closed on malformed, oversized, checksum-invalid, identity-invalid, or incorrectly named journal records.
- Added run-wide committed-output recovery with dependency-aware scheduling, sink receipt validation, scheduler repair, and a single checkpoint after successful reconciliation.
- Recovery skips non-committed journal states and relies on sink idempotency for replay after partial progress. Enumeration is not a distributed snapshot; writers must be fenced/quiesced for exhaustive recovery.
- Added store and end-to-end recovery regressions, including dependent tasks and duplicate sink replay.
- Validation is pending on the exact main HEAD; no test pass is claimed.


- P7-754 validation follow-up: workflow run #7854 exposed no executed steps or logs, so the failure cause is unknown and no test pass is claimed. The integration fixture now orders journal keys so dependency-aware deferral is exercised rather than accidentally relying on lexical topological order.


- P7-754 latest validation: workflow run #7865 failed before exposing any job steps or logs; the cause is unknown. No test pass is claimed.


## P7-755 — Cursor pagination for task result journals (2026-12-05)

- Added optional cursor paging for memory and file result stores, ordered by idempotency key.
- Added bounded page sizes, versioned URL-safe cursors bound to run ID and a content-derived scan generation, detached page results, and explicit stale-scan detection.
- Added pagination, cross-run cursor, malformed cursor, bounds, and between-page mutation tests.
- Current file paging rescans/sorts all records for every page; a persistent index is a follow-up optimization. The snapshot token detects changes but is not distributed snapshot isolation.
- Exact-HEAD validation remains pending; no test pass is claimed.


- P7-755 CI runs #7870–#7872 reported failure without exposed job steps or retrievable logs (BlobNotFound); the cause is unknown and no passing validation is claimed.


## P7-756 — Bounded, cancellable task-result scans (2026-12-05)

- Added a streaming callback scanner over paged result stores, validating stable snapshot ID, run identity, strict ordering, and cursor progress.
- Added context cancellation and visitor-error early termination. The API avoids accumulating all journal records in consumer memory.
- Added tests for multi-page ordering, scan summary, cancellation, visitor errors, and invalid arguments.
- This is not a distributed snapshot; storage-side rescans remain a known performance limitation. Exact-HEAD validation remains pending.


- P7-756 validation: Go workflow run #7880 reported failure but provided no job steps or retrievable logs (BlobNotFound); cause unknown, no passing validation claimed.


## P7-757 — Resumable task-result scans (2026-12-05)

- Added `ResumeScanTableIncrementalTaskResults` and kept the original scan API as a compatible start-from-zero wrapper.
- Scan summaries expose `NextCursor`; callers persist it with `SnapshotID` at fully consumed page boundaries and resume without rescanning earlier pages.
- Resume validates the snapshot/cursor pair and relies on the pager to reject stale or cross-run cursors.
- Cancellation/visitor errors return the last completed page boundary. Delivery is at-least-once: a partially consumed page may be replayed, so visitors must be idempotent.
- Added resume-boundary, continuation, partial-page error, and invalid-identity tests. Exact-HEAD test/race/vet/gofmt/CI status remains unverified.


## P7-758 — Concurrent DAG recovery (2026-12-05)

- Added `ReconcileCommittedRunConcurrent(ctx, now, maxConcurrency)` to recover committed task outputs in bounded DAG waves.
- Independent nodes in one ready wave apply sink writes through a fixed-size worker pool, bounding goroutines and active writes; a later wave starts only after all receipts in the current wave validate and scheduler state advances.
- Added context cancellation, worker-limit validation, receipt validation, and one final checkpoint after reconciliation.
- Custom sinks must be concurrency-safe for this opt-in API; built-in memory/file sinks serialize their internal state. Serial recovery remains available.
- Added a multi-stage DAG concurrency test and invalid-worker-limit test. Exact-HEAD test/race/vet/gofmt/CI remains unverified.


- P7-758 CI observation: Go workflow run #7898 failed without exposed job steps or a retrievable job log URL. Root cause unknown. A follow-up fix changed per-task goroutine fan-out to a fixed-size worker pool; exact-HEAD tests/race/vet/gofmt remain unverified.


## P7-759 — Durable progress checkpoints (2026-12-05)

- Added opt-in `ReconcileCommittedRunConcurrentWithOptions` with `CheckpointEachWave` while preserving the existing concurrent recovery API and its single-final-checkpoint default.
- Each fully validated DAG wave now transitions scheduler state and persists a checkpoint before dependent waves start. A partial wave is never checkpointed.
- Crash window remains explicitly at-least-once: sink writes before a wave checkpoint may replay, so idempotent sink deduplication is required.
- Added checkpoint-count/final-state tests and zero-worker validation. Exact-HEAD Go tests/race/vet/gofmt/CI remain unverified.


## CI observation

- Go workflow run #7908 for the P7-759 regression-test commit concluded as failed. The job endpoint exposed no steps and no job-log URL, so the failure cause is unknown. No passing test result is claimed.


## P7-760 — Concurrent recovery fault injection (2026-12-05)

- Added a deterministic sink wrapper that applies a committed payload, then loses the acknowledgement once.
- Verified that the failed wave does not advance scheduler state, while retry deduplicates the already-applied sink write and completes the task.
- This covers ambiguous sink acknowledgement and idempotent replay, not OS process termination or power-loss durability.
- Exact-HEAD Go tests/race/vet/gofmt/CI remain to be verified.


## CI observation

- Go workflow run #7916 for the P7-760 regression-test commit concluded as failed. The job endpoint exposed no steps and no job-log URL; the failure cause remains unknown. No passing test result is claimed.


## P7-761 — Persistent per-run task-result index (2026-12-05)

- Added a versioned, checksummed sidecar index per RunID and index-first publication for new task-result keys.
- File-store run enumeration now reads only indexed records; missing/corrupt indexes rebuild from the authoritative journal. Corrupt journal entries still fail closed. Added explicit `RebuildRunIndex(runID)`; a valid dangling index fails closed until an operator-directed rebuild.
- Index is derived metadata. Rebuild is O(total journal files); steady-state enumeration scales with records for the requested run. A crash between index and record publication leaves a detectable dangling key, not a silent omission.
- Exact-HEAD Go tests/race/vet/gofmt/CI remain to be verified.


## CI observation

- Go workflow run #7934 for the result-index regression tests concluded as failed. The job endpoint returned no steps and no job-log URL, so the failure cause cannot be diagnosed from the available CI metadata. No passing test result is claimed.


## P7-762 — Task-result index consistency audit (2026-12-05)

- Added `AuditRunIndex(runID)` for a locked, read-only comparison of persisted index keys against authoritative journal records, reporting missing and stale keys.
- Added concurrent-writer regression coverage and discrepancy tests. Explicit `RebuildRunIndex(runID)` remains the separate repair operation.
- Audit is intentionally O(total journal records); steady-state listing remains index-based.
- CI run #7943 failed; job steps were empty and log retrieval returned a missing-blob response. Cause remains unknown; no passing result is claimed.


## P7-763 — Operation-level recovery (2026-12-05)

- Added immutable task completion manifests to seal the exact committed operation-key set for multi-operation tasks.
- Sequential and concurrent recovery now apply every operation and validate every sink receipt before scheduler success. Multi-operation tasks without an exact manifest fail closed; single-operation legacy behavior remains compatible.
- Added regression tests for sequential, concurrent, and unsealed operation groups.
- Durable file-backed manifests and producer-side publication protocol remain follow-up work. Exact-HEAD CI/test validation is pending.


CI observation: Go workflow #7953 for the multi-operation regression tests concluded as failed. The job metadata exposed no steps and no job log URL; a log retrieval attempt returned BlobNotFound. The failure cause is therefore unknown, and no passing test result is claimed.


## P7-764 — Durable task completion manifest store (2026-12-05)

- Added a durable file-backed manifest store with checksummed versioning, atomic replacement, process coordination, immutable publication, and fail-closed decoding.
- Added persistence, concurrency, corruption, and validation regression tests.
- This closes the in-memory-only manifest persistence gap but does not provide a cross-file transaction between operation journals and the manifest.
- Whole-project compatibility estimate remains approximately 38% (33–43%, low confidence). This infrastructure improvement does not materially change M language specification coverage.
- Exact-HEAD Go validation and CI remain pending.




## P7-765 — Producer-side multi-operation commit protocol (2026-12-05)

- Added an ordered producer API that commits operation journal records before publishing the immutable completion manifest.
- Retry reuses committed records without replacing original payload bytes; a failed publication does not mark the task successful.
- Added tests for publication failure/retry, duplicate identities, empty inputs, and manifest key equality.
- Crash consistency remains explicit: journal and manifest are separate files, so recovery fails closed on unsealed multi-operation tasks.
- Whole-project M compatibility estimate remains approximately 38% (33–43%, low confidence); this infrastructure work does not materially increase language-specification coverage.
- Exact-HEAD Go validation and CI remain pending.

- Added file-store reopen coverage and an end-to-end crash-window test: unsealed committed operations are rejected; after retry seals the manifest, recovery completes both outputs.


## P7-766 — Strict committed-run recovery consistency audit (2026-12-05)

- Added a read-only audit API that verifies every committed operation is named exactly once by its task completion manifest.
- Audit checks record identity/state, fencing token, unique idempotency keys, manifest identity/count, and exact key-set equality.
- Added tests for valid deterministic reports, no side effects, missing single-operation manifests, and missing/extra keys.
- Audit intentionally requires manifests for single-operation tasks too; normal recovery retains legacy compatibility.
- Whole-project M compatibility estimate remains approximately 38% (33–43%, low confidence); this recovery infrastructure work does not materially change M language-specification coverage.
- Exact-HEAD Go validation and CI remain pending.



## P7-767 — Run-scoped producer/audit barrier (2026-12-05)

- Added an in-memory per-run RW gate: producer batches hold a shared lock across all operation commits and manifest publication; strict audits hold the exclusive lock.
- Audits now wait for active producer batches and prevent new producer batches from starting during the audit.
- Added a synchronization test for the audit/producer gate interaction.
- This does not provide cross-process consistency and does not cover direct result-store writes or multiple independent run objects.
- Overall M language compatibility estimate remains approximately 38% (33–43%, low confidence); this phase improves execution/recovery infrastructure rather than language-specification coverage.
- Exact-HEAD Go validation and CI remain pending.



## P7-768 — Cross-process file-backed run barrier (2026-12-05)

- Added a run-scoped file lock shared by producer batches and strict audits for file-backed task-result and manifest stores.
- Separate store instances/processes using the same directory serialize on the same run barrier.
- Different durable roots are rejected; memory/custom stores retain only the in-process gate.
- Added contention/release and root-mismatch regression tests.
- Stale locks are deliberately not stolen automatically; operator inspection is required after abnormal process exit.
- Overall M language compatibility estimate remains approximately 38% (33–43%, low confidence); this phase strengthens runtime persistence coordination rather than M language feature coverage.
- Exact-HEAD Go validation and CI remain pending.



## P7-769 — Lock ownership metadata and versioned audit snapshots (2026-12-05)

- Added lock metadata version 1 with unique 128-bit LockID, PID, hostname, and creation timestamp, plus read-only inspection.
- Lock release checks that its LockID still owns the lock file before unlinking it.
- Strict audit reports now include SnapshotVersion=1 and a deterministic SHA-256 digest over the normalized report and complete sorted task-result journal.
- Added tests for replacement-lock preservation and stable digest generation.
- Automatic stale-lock recovery remains intentionally disabled: PID/age are diagnostic only and cannot prove liveness across namespaces or hosts.
- Overall M language compatibility estimate remains approximately 38% (33–43%, low confidence); this phase strengthens execution/recovery infrastructure rather than M language feature coverage.
- Exact-HEAD Go validation and CI remain pending.



## P7-770 — Durable immutable audit snapshot history (2026-12-05)

- Added persistent immutable audit report APIs: SaveAuditSnapshot, LoadAuditSnapshot, and ListAuditSnapshots.
- Reports use versioned checksummed envelopes, hashed RunID-based paths, run locks, bounded data size, synced temporary files, atomic rename, and directory sync.
- Enforced idempotent identical writes, conflict rejection, report structure validation, sorted unique task/operation entries, and detached loads.
- Added persistence, history listing, corruption, malformed input, and detached-copy tests.
- The envelope checksum validates stored report bytes; semantic SnapshotDigest continues to represent the original audit input and requires journal records for independent recomputation.
- Overall M language compatibility estimate remains approximately 38% (33–43%, low confidence); this phase improves auditability/persistence rather than M language feature coverage.
- Exact-HEAD Go validation and CI remain pending.



## P7-771 — Journal identity and historical audit comparison (2026-12-05)

- Audit reports now retain complete journal record count and deterministic SHA-256 digest.
- Added historical snapshot comparison API that distinguishes a matching audit from a valid but changed journal.
- Added validation of journal identity/count invariants and tests for metadata drift detection.
- This strengthens execution recovery observability and does not materially change M language feature compatibility; estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD formatting, unit, race, vet, and CI checks remain pending.



## P7-772 — Read-only cross-store recovery preflight (2026-12-05)

- Added a cross-store recovery preflight covering scheduler state, durable checkpoint, task journal, and completion manifests.
- Added checkpoint identity validation, journal-state classification, unresolved-operation diagnostics, and committed-task recovery classification.
- Added journal digest comparison around strict audit to identify changes during preflight.
- The API is observational and does not call the sink or mutate scheduler/checkpoint state.
- This advances execution/recovery infrastructure, not M language feature coverage; compatibility estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD formatting, unit, race, vet, and CI checks remain pending.



## P7-773 — Deterministic recovery plan and durable publication (2026-12-05)

- Added deterministic recovery plan generation from a successful preflight and a repeated strict audit.
- Each committed operation becomes an explicit sorted action; already reconciled tasks are omitted.
- Added immutable checksummed plan persistence with content-derived identity and strict load-time validation.
- Plan generation/publication is read-only with respect to scheduler and sink; it does not execute recovery actions.
- This advances execution/recovery infrastructure, not M language feature coverage; compatibility estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD formatting, unit, race, vet, and CI checks remain pending.



## P7-774 — Revalidate recovery plans before side effects (2026-12-05)

- Added a read-only validation gate that verifies plan content identity, run identity, and a freshly rebuilt plan from current preflight/audit/journal state.
- Repeats preflight after rebuilding and rejects stale plans before callers can begin sink writes.
- Added regressions for current-plan acceptance, stale-plan rejection after scheduler/checkpoint reconciliation, and foreign-run rejection.
- Added `docs/P7-774.md` with the contract and P7-775 continuation.
- Validation status: implementation and tests committed; exact-HEAD gofmt, unit, race, vet, and CI remain unverified.


## P7-775 — Durable recovery action receipts (2026-12-05)

- Added `TableIncrementalExecutionActionReceipt`, binding run, immutable recovery plan, task, idempotency key, payload hash, sink receipt, and recording time.
- Added memory and file-backed receipt stores with idempotent immutable writes.
- File store uses hashed identities, cooperating-process locks, bounded checksummed envelopes, restrictive file permissions, atomic rename, and directory fsync.
- Added tests for round trips, immutable conflicts, detached reads, invalid sink evidence, and corruption rejection.
- Scope deliberately stops before scheduler success: a sink receipt is evidence of output application, not proof that a whole task's operation set is complete.
- Exact-HEAD gofmt, unit, race, vet, and CI verification remain pending.


## P7-775 — Recovery executor (2026-12-05)

- Added `TableIncrementalExecutionRecoveryExecutor.Execute`: validates the immutable plan before the first side effect, processes task actions deterministically, and respects scheduler dependency readiness.
- For each action, verifies the committed journal identity and payload; applies to the idempotent sink; persists a plan-scoped immutable receipt; and re-reads sink evidence before task completion.
- If a prior process committed to the sink but failed before saving the receipt, retry repeats the same idempotency key and then persists the missing receipt.
- Existing receipts are not trusted alone: the executor re-loads the sink record and compares payload hash, idempotency key, and fencing token.
- A task transitions to succeeded only after every operation in its immutable completion manifest has a matching durable action receipt and sink record. The run checkpoint is written after all planned tasks complete.
- Added regressions for successful execution, sink-commit/receipt-write crash recovery, missing sink evidence, and plan tampering before side effects.
- Follow-up: exact-HEAD formatting, package tests, race, vet, and CI remain unverified; GitHub Actions log download currently returns BlobNotFound.


## P7-776 — Recovery execution fencing (2026-12-05)

- Added a per-run recovery execution mutex so two executor instances sharing one in-memory run cannot concurrently reconcile the same plan.
- Executor now validates the plan before side effects, then takes the run's producer commit gate and the cooperating file-store barrier.
- Under the barriers it re-enumerates the journal and compares both record count and canonical journal digest with the immutable plan. A journal change in the validation-to-execution gap fails closed before the first sink write.
- Added a concurrent-executor regression: exactly one invocation may complete the plan; the second must reject the now-stale plan.
- Cross-process fencing is available only when file-backed journal and manifest stores share the same directory and use the repository's cooperating lock protocol. Arbitrary external adapters still need their own distributed coordination.
- Verification remains pending: Actions job metadata currently has no step details/log URL, and the log endpoint returns BlobNotFound. No claim of passing tests is made.


## P7-777 — Cross-store recovery receipt audit (2026-12-05)

- Added `TableIncrementalExecutionRecoveryExecutor.AuditActionReceipts`, a read-only audit that checks the immutable plan against the complete committed journal/manifest audit, then validates each journal record, plan-scoped receipt, and current sink payload.
- Receipt audit takes the producer commit gate and cooperating file barrier for its complete cross-store verification window, and rechecks the canonical journal digest before reading receipts and sink evidence.
- Tightened sink receipt validation: exactly one of `Applied` or `Duplicate` must be true; ambiguous or empty outcomes are rejected.
- Added tests for successful end-to-end audit, missing receipts, ambiguous receipt outcome, and missing sink evidence.
- CI remains unresolved: Actions reports a failed job but omits step metadata and logs; the log endpoint returns BlobNotFound and no test-report artifact is published. No test pass is claimed.


## P7-778 — Structural record selector inference (2026-12-05)

- Field access now preserves known field types, accounts for optional fields/selectors, diagnoses absent fields on closed records, and remains conservative for open or unknown records.
- Record projections now preserve the requested field order and structural types, diagnose absent fields and duplicate projected names, and produce closed projected shapes.
- Field matching remains case-sensitive, consistent with M identifier semantics.
- Added regression tests for known/missing/optional field access, projection shape and order, optional projections, and case sensitivity.
- Verification is pending: GitHub Actions continues to fail without step details or downloadable logs; no test pass is claimed.


## P7-779 — List/table item selection inference (2026-12-05)

- Item selection now validates numeric indices, infers list element types, and infers table row types from the table schema.
- Optional item selection and selection from nullable containers produce nullable element types when the element type is known.
- Statically known non-list/non-table targets now produce a targeted type diagnostic instead of silently returning unknown.
- Record literal inference now diagnoses duplicate field names and preserves optional field declarations in the inferred record shape.
- Added regression tests for ordinary and optional list item access, invalid index types, scalar selection rejection, and duplicate record fields.
- Verification remains pending: GitHub Actions has not yet provided a usable test log; no passing test claim is made.


### P7-779 extension — Each expression function semantics (2026-12-05)

- Corrected `each expression` inference: it is represented as a unary function over the implicit `_` parameter, not as the body expression's value type.
- The inferred function return type comes from the body; `_` remains contextually unknown until a caller or higher-order builtin supplies an element type.
- Added tests for standalone `each _ + 1` and immediate invocation `(each _ + 1)(2)`.

- Added a direct semantic regression confirming table item access yields the table row record type.


## P7-780 — Host-typed higher-order call inference (2026-12-05)

- Extended `BuiltinDescriptor` with an optional explicit function signature. This keeps the standard-library inventory host/version supplied instead of guessing M builtins in the core package.
- Builtin signatures are validated as function types and defensively deep-copied on registry construction and lookup.
- Invocation inference now checks arguments against their parameter types before finalizing callback inference; `each` expressions receive the expected callback parameter type, allowing `_` and the callback result to be inferred from the host signature.
- Unmatched invocation arguments are still inferred conservatively, preserving diagnostics and nested expression coverage.
- Added tests for a typed higher-order transform builtin, contextual `each` parameter/body inference, invalid signatures, and registry signature immutability.
- Verification is pending; GitHub Actions failures still do not expose usable logs, and no test pass is claimed.

- Extended contextual callback inference to ordinary unannotated function expressions as well as `each`: expected parameter types are applied only where the source omits an annotation, and the callback body is inferred within that context. Added a regression for `(value) => value + 1` passed to a typed transform signature.
- Fixed builtin signature lookup to bypass declaration-node memoization for builtins (which have no AST declaration), preventing distinct builtins from sharing a nil cache key.

- Added a regression with two independently typed builtins to guard against accidental signature cache collisions.


## P7-781 — Generic type variable inference (2026-12-05)

- Added `TypeVariable` to the semantic type model for host-defined generic signatures.
- Added structural generic constraint unification for list, nullable, table, record, and function types, plus recursive substitution.
- Invocation inference now runs in two passes: ordinary data arguments establish variables first; callback arguments are then inferred using substituted expected callback types; callback input/output types can contribute further constraints.
- The invocation result type is produced by substituting all resolved variables. Unresolved variables become `unknown`, avoiding unsound widening to `any`.
- Added regression tests for generic `Transform` signatures with `each` and ordinary lambda callbacks, generic return-variable inference, conflicting callback parameter constraints, nested structural unification, and unresolved variables.
- Verification remains pending. GitHub Actions failures have no usable step logs; no test pass is claimed.


## P7-782 — Generic constraint safety and atomicity (2026-12-05)

- Made structural generic unification transactional: failed matches discard every tentative variable binding and preserve the caller's existing substitution map.
- Repeated constraints now require compatible concrete types; an `any` observation widens the variable to `any`, while distinct concrete primitive constraints conflict.
- Uninstantiated type variables are no longer assignment wildcards. They are assignable only to the same variable; callers must instantiate generic signatures before ordinary assignment checks.
- Generic callback unification ignores lambda-local parameter names while retaining positional type and optionality constraints. This allows `(value) => ...` to satisfy a host callback contract whose descriptive parameter is named `item`.
- Added tests for rollback after a late structural mismatch, variable assignability boundaries, and callback-local parameter naming.
- Verification remains pending: Actions continues to fail without exposing step logs; local Go formatting/tests are unavailable in this workflow.


## P7-783 — Generic invocation isolation and callback contracts (2026-12-05)

- Added regression coverage proving generic substitutions are local to each invocation: two calls to the same generic Transform builtin can independently infer list<number> and list<text> in one let expression.
- Added a generic Select-style signature test in which the callback's logical return contract is checked while the result preserves the original list element type.
- Added callback-specific compatibility checking: callback parameter names are local to the lambda and do not have to match the host signature's descriptive names; positional parameter type, optionality, and return compatibility remain checked.
- Verification remains pending because GitHub Actions reports failure without usable job steps/logs; no local Go test run is available.


- Generic constraint solver follow-up (P7-815): added amortized consumed-prefix compaction to its worklist and a 2,048-variable propagation regression. This is a memory-retention improvement within semantic inference; it does not change the conservative overall project estimate or imply additional M compatibility coverage. Exact-HEAD validation remains pending.






- P7-815 follow-up: reviewed the queue cursor boundary after compaction, corrected the copied suffix to begin after the current arc, and made the 2,048-variable stress test self-contained. The exact-HEAD CI and local Go verification remain pending.


- P7-816: exposed detached cloning for generic constraint sets, enabling safe speculative branches without sharing bounds, relations, or diagnostic provenance. Added isolation and nil-receiver regression coverage. Verification remains pending.


- P7-817: added atomic merging for generic constraint sets, preserving provenance and subtype relations while preventing partial receiver mutation on invalid input. Regression coverage added; exact-HEAD verification remains pending.


- P7-818: added deterministic SHA-256 fingerprints for complete generic constraint state, including provenance, as stable memoization keys. Added ordering, invalidation, and nil/read-only regression coverage. Verification remains pending.


- P7-819: added a concurrency-safe generic inference cache keyed by full constraint fingerprints, with defensive substitution copies and lifecycle operations. Regression coverage added; verification remains pending.


- P7-820: bounded the generic inference cache with FIFO eviction (default capacity 256) and hit/miss/eviction snapshots. Added queue lifecycle and eviction regressions; exact-HEAD verification remains pending.


- P7-821: integrated the inference cache through GenericConstraintSet.SolveCached. Successful substitutions are reused with copy isolation; failed solves remain uncached. Added hit/miss/failure/fallback regressions; verification remains pending.


- P7-822: added recursive generic type substitution and signature instantiation across all currently represented semantic type shapes, with simultaneous replacement and deep-copy isolation. Regression coverage added; verification remains pending.


- P7-823: added a bounded generic instantiation cache keyed by a complete structural signature plus sorted substitutions, with copy isolation, FIFO eviction, statistics, and cached instantiation API. Regression coverage added; verification pending.

- P7-824: added semantic type graph cycle validation and checked generic substitution/instantiation APIs and a cycle-safe cached instantiation entry point; shared acyclic subtrees remain supported. Regression coverage added; verification pending.

## P7-825 — Nullability-preserving conditional type joins (2026-12-05)

- Corrected the conditional-expression common-type join for `null`, nullable values, and `any`.
- Added six parser-to-semantic regression cases covering branch order and top-type behavior.
- This improves a specific inference rule; it does not imply general union-type or complete control-flow analysis.
- Validation remains pending on the exact current HEAD.

## P7-826 — Structural conditional branch joins (2026-12-05)

- Added recursive structural joins for compatible record, list, and table branches.
- Added regression cases for nullable nested fields and table/list element types.
- Kept record shape widening out of scope to avoid silently changing field contracts.
- Exact-HEAD validation is pending.

## P7-827 — Nullable structural branch joins (2026-12-05)

- Fixed nullable wrappers around structural types during conditional branch joins.
- Added recursive nullable record/list regression tests, including nullable-unknown payload refinement.
- Incompatible payload contracts continue to reject a join.
- Exact-HEAD validation remains pending.

## P7-828 — Record shape and optional-field joins (2026-12-05)

- Added conservative record shape widening for conditional branches.
- One-sided fields become optional; different field sets produce an open result; shared field types are recursively joined.
- Added regression tests for record shape differences and source assignability.
- Exact-HEAD test execution remains unverified because Actions exposed no runner steps or logs.

## P7-830 — Function branch joins with variance (2026-12-05)

- Added function-type conditional joins with contravariant parameter handling and covariant return handling.
- Preserved named argument identifiers and safe optional-parameter semantics.
- Added variance and incompatibility regression tests.
- Exact-HEAD tests and CI remain unverified.

## P7-831 — Type-join invariant matrix (2026-12-05)

- Added a table-driven regression matrix for structural and function type joins.
- Added symmetry and assignability invariants, including rejection checks.
- CI currently exposes a failed test job without runner steps/logs; local test execution is not available in this session.

## P7-829 — Optional field access after record joins (2026-12-05)

- Added regressions for direct access and projection of optional fields created by conditional Record joins.
- Verified expected inferred types in test assertions; execution has not yet been confirmed.

## P7-832 — Generic variable identity in branch joins (2026-12-05)

- Added explicit generic type-variable identity rules to recursive branch joining.
- Added same-variable, distinct-variable, concrete-type, and nullable-variable regression tests.
- Exact-HEAD test execution remains unconfirmed.

## P7-833 — Function parameter-domain intersection with Any (2026-12-05)

- Fixed an inconsistency that rejected concrete/Any function parameter domains despite tests requiring their common domain.
- Added symmetric tests for concrete, generic-variable, and Any parameter domains.
- Exact-HEAD Go validation remains unconfirmed.

## P7-834 — Nullable joins for generic type variables (2026-12-05)

- Fixed `T + null = T?` in both operand orders.
- Added nested List, Record, Table, and Function-return regression coverage and assignability assertions.
- Exact-HEAD test execution remains unconfirmed.

## P7-835 — Nested structural paths in generic constraint conflicts (2026-12-05)

- Generic constraint conflicts now expose a structured nested mismatch path separately from evidence-origin paths.
- Added nested Record-in-List diagnostics tests and primitive conflict coverage.
- Exact-HEAD validation remains unconfirmed.

## P7-836 — Nested upper-bound mismatch diagnostics (2026-12-05)

- Generic solver now reports nested structural mismatch paths for upper-bound validation failures as well as lower-bound conflicts.
- Added regression coverage for nested List/Record mismatches and provenance.
- Exact-HEAD validation remains unconfirmed.

## P7-837 — Nested generic variable identity (2026-12-05)

- Nested generic evidence no longer treats distinct type variables as interchangeable.
- List/Table mismatch paths now retain their structural segments.
- Added regression tests for variable identity and nested paths.
- Exact-HEAD validation remains unconfirmed.

## P7-838 — Preserve unresolved variables during nested substitution (2026-12-05)

- Generic aliases inside composite types now retain unbound variable identity until later evidence resolves them.
- Added transitive substitution and unresolved-variable regression coverage across composite type nodes.
- Exact-HEAD validation remains unconfirmed.


## P7-840 — Checked substitution graph validation boundaries (2026-12-05)

- Added regressions proving checked substitution validates unused replacement entries, rejects nested cyclic pointer graphs with a structural path, and accepts shared acyclic replacement subtrees.
- Verified through test assertions that repeated substitution sites receive detached copies rather than shared mutable replacement storage.
- Clarified the boundary between pointer-graph validation and simultaneous generic substitution in `docs/P7-840.md`.
- Exact-HEAD gofmt, unit tests, vet, race, and fuzz validation remain unconfirmed. Recent GitHub Actions failures expose no runner steps or logs, so no test failure cause is established.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this batch strengthens checked generic-instantiation safety rather than broad M compatibility.


## P7-841 — Deterministic generic constraint solving (2026-12-05)

- Normalized detached lower/upper bound ordering in `Fingerprint`, so equivalent bound sets no longer produce different cache keys solely because evidence arrived in a different order.
- Normalized detached working evidence in `Solve`, stabilizing merge order and conflict diagnostics without mutating the caller's constraint set.
- Added regression tests for insertion-order-independent fingerprints and byte-for-byte stable conflict diagnostics, including provenance.
- Exact-HEAD gofmt and Go tests remain unconfirmed; no test pass is claimed until a runner executes the workflow.


## P7-842 — Recursive type-graph-safe instantiation cache keys (2026-12-05)

- Hardened the generic instantiation cache's structural key encoder against pointer-recursive `Type` graphs. A cycle on the active traversal path now emits a stable marker rather than recursing indefinitely.
- Kept path-scoped cycle detection so shared acyclic subtrees remain structurally equivalent to duplicated subtrees.
- Added tests for equivalent recursive graphs, distinct cycle shapes, and shared acyclic subtrees.
- This is cache-key robustness only; it does not authorize recursive types for semantic instantiation.
- Exact-HEAD formatting and Go test execution remain unverified in this session.


## P7-843 — Cycle-safe detached cache values (2026-12-05)

- Added graph-aware cloning for generic instantiation cache values, preserving pointer cycles and shared subgraphs while detaching caller-owned memory.
- Switched cache Store/Get and cached-instantiation return copies to the graph-aware clone.
- Added a regression test that stores and retrieves a recursive value, checks cycle preservation, and verifies mutation isolation.
- The checked instantiation entry point still rejects cyclic signature/replacement graphs; unchecked substitution remains intended for valid acyclic types.
- Exact-HEAD formatting and Go tests have not been run in this session.


## P7-844 — Inference cache graph safety (2026-12-05)

- Generic inference cache substitutions now use graph-aware detached copies, preserving cycles/shared subgraphs and isolating cache state from caller mutation.
- Lower and upper bounds are checked for acyclic type graphs before insertion, preventing unsafe recursive values from reaching fingerprint/solve traversals.
- Added regression coverage for recursive substitution cache copies and cyclic bound rejection.
- Formatting and Go tests have not been run in this session.


## P7-845 — Indexed FIFO cache queues (2026-12-05)

- Added shared FIFO queue helpers using a head cursor, key-to-position index, tombstones, and amortized compaction.
- Generic instantiation and inference cache deletion now marks a queue slot directly instead of scanning and shifting the queue.
- Eviction skips deleted slots and preserves FIFO order; replacing an existing entry still does not refresh its position.
- Added tests for queue ordering, tombstone handling, and repeated store/delete churn in both caches.
- Formatting and Go tests have not been run in this session.

- Follow-up hardening: both cache types now lazily initialize FIFO indexes where needed; regression coverage includes zero-value cache instances.


## P7-846 — Coalesced generic inference cache misses (2026-12-05)

- Added per-fingerprint in-flight coordination so concurrent generic inference cache misses share one solver execution.
- Successful results are stored once using the precomputed fingerprint; failed results are shared with current waiters but are not cached.
- Rechecked the cache under the flight mutex to close the miss-to-registration race.
- Added cleanup for solver panics so waiters are released and later calls can retry; the leader's panic still propagates.
- Added tests for concurrent coalescing, failure retry, panic cleanup, and cache recheck.
- Formatting, full tests, and race tests have not been run in this session.


## P7-847 — Inference cache observability and lifecycle semantics (2026-12-05)

- Added coalesced-waiter, leader-solve, and solve-error counters to inference cache statistics.
- Defined `Delete`, `Clear`, and explicit `Store` behavior while a solve is in flight. Invalidated work may finish for existing waiters but cannot repopulate the cache; new callers can start a fresh solve.
- Added regression tests for Clear/Delete invalidation, explicit Store precedence, and statistics including panic accounting.
- Added parallel hot-key and distinct-key inference cache benchmarks.
- Formatting, full tests, race tests, and benchmark execution have not been run in this session.


## P7-848 — Structural hashing for generic constraint fingerprints (2026-12-05)

- Added direct structural type hashing to avoid recursively formatting complete `Type.String()` trees for constraint fingerprint identity.
- Fingerprint canonicalization sorts bound types by structural digest, encodes complete type metadata, and retains diagnostic provenance and deterministic relation ordering.
- Added tests for structural metadata distinctions and defensive recursive graph encoding.
- Added benchmarks for structural hashing versus diagnostic formatting and for constraint sets with 8, 64, and 256 variables.
- Fingerprint bytes changed; fingerprints are documented as opaque in-memory cache keys, not persistent IDs.
- Formatting, full tests, race tests, and benchmarks have not been run in this session.


## P7-849 — Single-pass canonical type encoding (2026-12-05)

- Reworked structural type encoding to write through `io.Writer` and produce canonical detached byte encodings.
- Added explicit section counts for variables, bounds, and relations to make the overall fingerprint stream unambiguously delimited.
- Constraint fingerprints now encode each bound once, sort by canonical bytes, and feed those same bytes into the final SHA-256 hash. This removes per-bound digest/hex allocations and the second recursive type traversal.
- Added deterministic shared-subtree encoding coverage and clarified benchmark labels.
- Formatting, full tests, race tests, and benchmarks have not been run in this session.


## P9-22 — Canonical provenance-list merge (2026-12-05)

- Added a linear two-way merge for canonical, sorted provenance lists, deduplicating overlaps without a temporary map or split/sort pass.
- Retained the existing normalization fallback for non-canonical diagnostic inputs.
- Added regression cases for overlap, disjoint lists, single/list merging, unspecified values, malformed ordering, duplicate entries, whitespace, and separators.
- Implementation and tests are committed; performance and test results remain pending a usable CI runner.


## P9-23 — Provenance merge differential fuzzing and scale benchmarks (2026-12-05)

- Added fuzz-based equivalence checks against an independent normalization reference for arbitrary provenance input strings.
- Added allocation-reporting benchmark cases for canonical sorted provenance lists with 16, 64, and 256 entries per input.
- Source and tests committed. Exact-HEAD test execution and performance measurements remain unverified because Actions jobs fail before runner allocation.


## P9-24 — Evidence-seeded constraint propagation (2026-12-05)

- Solve now starts propagation only from arcs whose source has lower/upper evidence for that direction. Newly populated variables still schedule their outgoing arcs, preserving fixed-point propagation while avoiding initial scans of disconnected evidence-free edges.
- Added a sparse-graph benchmark (64 active chain nodes plus 4,096 disconnected edges) and fixed the benchmark's reference-normalizer symbol after fuzz helper isolation.
- Source and benchmark changes committed. CI cannot validate because runners are not allocated; performance measurements remain pending.


## P9-25 — Inference cache lookup path

- `SolveCached` now combines cache-hit detection, miss accounting, and in-flight solve coalescing in one locked path after a single fingerprint calculation. This removes the separate initial cache lookup and avoids an extra lock round trip on misses.
- Added regression coverage for concurrent miss accounting: 24 concurrent callers should coalesce into one solve while all are counted as misses.
- Validation and benchmark measurements remain pending because the Actions runner is not being allocated.


## P9-26 — Reduce cache-hit lock hold time

- Cache-hit paths now release the cache mutex before deep-cloning the stored substitution. Published cache maps are immutable and replaced atomically under lock, so cloning remains safe while unrelated cache operations proceed.
- Added a parallel hot-key benchmark using a 256-field record result to measure the large-type cloning workload. Existing mutation-isolation and concurrency tests remain the correctness guardrails.
- Validation and benchmark results are pending runner availability.


## P9-27 — Fingerprint identity regression coverage

- Added tests for insertion-order-independent canonical fingerprints and for sensitivity to every major identity dimension: lower bounds, upper bounds, variable names, subtype relations, and provenance paths.
- Retained provenance in cache identity to preserve complete constraint-state separation.
- Validation remains pending runner availability.


## P9-28 — Fingerprint relation-order fast path

- Fingerprinting now skips relation-slice copying and sorting when relations are already in canonical order; unsorted inputs retain the previous detached-copy sorting behavior.
- Added a no-mutation regression and sorted/reverse benchmarks for 64, 256, and 1024 relations. Measurements are pending runner availability.


## P9-29 — Skip unnecessary provenance formatting

- Fingerprint canonicalization now avoids constructing diagnostic type strings when there are no provenance entries, and returns immediately for empty bound lists.
- Added paired provenance/no-provenance benchmarks for nested record bounds at 8, 64, and 256 variables. Runtime and allocation measurements are pending.


## P9-30 — Fixed-size digest indexing for canonical bounds

- Canonical bound indexing now uses fixed-size SHA-256 keys instead of allocating a second large string for each structural encoding. Full encodings are retained and byte-compared within digest buckets, preserving collision-safe structural equality.
- Added coverage that equivalent function types with distinct diagnostic parameter names merge their provenance paths correctly.
- Performance measurements and test execution remain pending runner availability.


## P9-31 — StringWriter encoding path

- Structural type encoding now uses io.StringWriter.WriteString where available, avoiding temporary byte-slice conversion for string fields; generic io.Writer compatibility is retained.
- Added byte-for-byte equivalence coverage for both writer paths. Existing nested-type encoding benchmarks cover depths 4, 16, and 64.


## P39 follow-up (2026-12-05)

Recursive type fingerprints now encode deterministic back-reference target IDs, with regression coverage for distinct recursive cycle closures. This improves semantic identity and generic cache-key correctness but does not add a new end-user language capability or broaden recursive generic-bound solving. The whole-project estimate therefore remains approximately 38% (33–43%, low confidence); exact-HEAD validation is still blocked by GitHub Actions jobs failing before runner allocation.


## P40 follow-up (2026-12-05)

Added regression coverage for lower/upper bound propagation and deterministic diagnostics inside cyclic subtype-relation components. This validates an existing solver capability and does not add coinductive recursive concrete-bound solving. The overall completion estimate remains approximately 38% (33–43%, low confidence); no progress percentage increase is justified by this test-hardening milestone.


## P41 follow-up (2026-12-05)

Added an independent graph-theory oracle for SCC decomposition and condensation-DAG correctness. This is verification groundwork, not yet a solver scheduling optimization or new M-language capability. Overall completion remains approximately 38% (33–43%, low confidence); no percentage increase is justified.


## P42 follow-up (2026-12-05)

The solver now uses SCC condensation topological order to prioritize lower-bound propagation and reverse topological order for upper-bound propagation, while retaining local worklist fixed-point processing inside cyclic components. This is an architectural scheduling improvement, not a new language feature. Overall completion remains approximately 38% (33–43%, low confidence) pending executable test evidence and broader runtime implementation.


## P43 follow-up (2026-12-05)

Optimized SCC adjacency deduplication from repeated list scans to set membership and added graph-shape benchmarks for chains, stars, and cycles. This is an internal performance improvement; overall project completion remains approximately 38% (33–43%, low confidence) until executable validation and broader language/runtime work progress.


## P44 follow-up (2026-12-05)

Implemented lazy versioned caching for SCC condensation graphs, integrated it into Solve, and added invalidation/isolation tests plus cached-versus-rebuild benchmarks. Overall completion remains approximately 38% (33–43%, low confidence); this optimization improves repeated semantic solving but does not replace the still-large parser, evaluator, standard-library, and conformance implementation scope.


## P45 follow-up (2026-12-05)

Replaced FIFO propagation scheduling with a topology-prioritized heap and added long-chain cyclic-component regression coverage. This improves scheduling discipline but has not yet been benchmark-validated. Overall project completion remains approximately 38% (33–43%, low confidence).


## P46 follow-up (2026-12-05)

Added independent differential coverage for a multi-component cyclic diamond and a dedicated SCC-diamond benchmark. The global priority worklist remains in place; per-SCC local scheduling is not yet implemented. Overall completion remains approximately 38% (33–43%, low confidence).


## P47 follow-up (2026-12-05)

Replaced the global propagation heap with SCC-local fixed-point processing, component-indexed edge lists, and one-time incoming cross-component edge consumption. Correctness is covered by the existing generated reference-graph tests and the P46 multi-component diamond case, but execution and performance measurements are still pending. Overall completion remains approximately 38% (33–43%, low confidence).


## P48 follow-up (2026-12-05)

Added 60 generated condensation-DAG differential cases with stable SCC boundaries, reverse insertion-order checks, and independent diagnostics/path expectations. Overall project completion estimate remains approximately 38% (33–43%, low confidence); the new work improves confidence in semantic scheduling, not overall language coverage.

P48 follow-up optimization: local adjacency now excludes cross-component arcs, and singleton SCCs without internal edges bypass local queue allocation. This is an allocation/dispatch optimization only; benchmark evidence is pending.

## P8-205 follow-up (2026-12-07)

Added a composed table-pipeline regression for explicit early-close failure propagation through Group → Filter → Project → Distinct. This strengthens resource-lifecycle correctness but does not add a new M-language feature or broaden language conformance. The overall completion estimate therefore remains approximately 38% (33–43%, low confidence); runtime execution and exact-HEAD CI evidence are still required.

## P8-206 follow-up (2026-12-07)

Added a regression for preserving both an upstream row-read failure and a distinct cleanup failure through a composed Filter → Project → Distinct pipeline. This strengthens error observability and exactly-once cleanup guarantees; it does not add a new M-language feature. The overall completion estimate remains approximately 38% (33–43%, low confidence) until executable validation and broader language/runtime conformance progress.

## P8-207 follow-up (2026-12-07)

Added direct dual-failure regression coverage for GroupLocalStreaming, extending P8-206 beyond generic Filter → Project → Distinct wrappers. This improves operator-specific lifecycle coverage but adds no new language feature. Overall completion remains approximately 38% (33–43%, low confidence); executable validation is still required.

## P8-208 follow-up (2026-12-07)

Fixed a cleanup-error retention gap in ExpandTableColumn: EOF-triggered nested iterator Close failures are now retained and combined with outer iterator cleanup failures, including on later explicit Close calls. Added regression assertions for error identity and exactly-once cleanup. This is a runtime reliability fix, not a new language feature. Overall completion remains approximately 38% (33–43%, low confidence); executable validation remains pending.

## P8-209 follow-up (2026-12-07)

Added a cross-component regression test for streaming Join when the build-side read fails, build-side materialization cleanup fails, and probe-side cleanup also fails. All three error causes must remain discoverable and each source must close exactly once. This is contract hardening, not a new language feature. Overall completion remains approximately 38% (33–43%, low confidence); executable validation is pending.

## P8-210 follow-up (2026-12-07)

Added an end-to-end Join regression for cancellation during build-side materialization when iterator cleanup also fails. The test checks combined error identity, retryability, source reopening, and reservation release. This hardens resource-lifecycle behavior without adding a new language feature. Overall completion remains approximately 38% (33–43%, low confidence); executable validation is pending.

## P8-211 follow-up (2026-12-07)

Added a probe-side cancellation regression alongside P8-210's build-side cancellation case. It validates retention of a fetched row, no duplicate upstream fetch, retry with a fresh context, and exactly-once source cleanup. Overall completion remains approximately 38% (low confidence); executable validation is pending.

## P8-212 follow-up (2026-12-07)

Added a multi-phase Join retry regression that crosses lazy probe-key evaluation and pending output construction using separate canceled contexts. It asserts that the same row and unpublished output survive both cancellations without repeated source reads or thunk evaluation. Overall completion remains approximately 38% (low confidence); executable validation is pending.

## P8-213 follow-up (2026-12-07)

Added two outer-join cancellation regressions: left-only output construction and right-only tail output construction. Both test pending-row retention and exactly-once publication/evaluation. Estimated project completion remains approximately 38% (low confidence); test execution is not yet independently verified.

## P8-214 follow-up (2026-12-07)

Added a Full Outer Join regression for successive cancellation during lazy key preparation and output construction. It checks deferred right-match bitmap commit and prevents duplicate unmatched-tail output. Completion estimate remains approximately 38% (low confidence); execution validation is pending.

## P8-215 follow-up (2026-12-07)

Fixed resource cleanup at EOF for streaming join kinds that do not track unmatched right rows. The probe iterator is now closed before EOF is returned, and cleanup failures remain observable/replayable. This is a lifecycle correctness fix, not a new M-language capability; overall completion remains approximately 38% (low confidence). Formatting, tests, race, vet, and exact-HEAD CI are unverified.


## P8-216 follow-up (2026-12-07)

Expanded streaming Join EOF lifecycle coverage to all six join kinds, including both right-tail tracking and non-tracking branches. This improves regression confidence but does not materially expand language semantics; whole-project completion remains approximately 38% (low confidence). Test execution and exact-HEAD CI remain unverified.


## P8-217 follow-up (2026-12-07)

Added targeted retry coverage for semantic fallback comparison of composite List-valued join keys. The regression checks that cancellation does not commit the candidate cursor and that a healthy retry can publish the same match. This strengthens runtime reliability but does not add a new language feature; overall project estimate remains approximately 38% (low confidence).


## P8-218 / P8-219 follow-up (2026-12-07)

Expanded streaming Join retry coverage across (1) cancellation on a later candidate in semantic fallback and (2) cancellation during Full Outer unmatched-right tail output. These are reliability regressions, not new language surface features. Overall completion estimate remains approximately 38% (low confidence) pending broad parser/runtime compatibility measurement.


## P8-220 follow-up (2026-12-07)

Added a three-stage M-source NestedJoin integration regression with expansion, filtering, grouping, and final materialization. This improves confidence in feature composition but does not materially increase language-surface completion. Overall project estimate remains approximately 38% (low confidence).


## P8-221 follow-up (2026-12-07)

Added a mixed-join M-source composition test combining LeftOuter and Inner NestedJoin with expansion, filtering, and aggregation. This strengthens cross-feature integration coverage but is not a new language feature; overall completion estimate remains approximately 38% (low confidence).


## P8-222 follow-up (2026-12-07)

Added runtime-level Join → SortBy → Distinct composition coverage, including duplicate multiplicity and stable tie ordering. This is integration coverage, not a new language feature. M-level `Table.Sort` exposure remains unconfirmed and should be tracked separately. Overall completion estimate remains approximately 38% (low confidence).


## P8-223 follow-up (2026-12-07)

Added the M-facing `Table.Sort` standard-library function with multi-column ascending/descending criteria, backed by the existing stable, budget-aware runtime sorter. This is a concrete M surface capability, but it does not yet include custom M comparer support. Overall completion estimate remains approximately 38%-39% (low confidence); the estimate should be recalibrated against the full feature inventory rather than commit count.


## P8-224 follow-up (2026-12-07)

Added an M-source end-to-end regression for NestedJoin, expansion, multi-key Table.Sort, Distinct, and Group aggregation. This validates the newly added M-facing sort function in a realistic composition. Custom comparer remains available at the Go runtime API level but is not yet exposed by the M Table.Sort wrapper. Overall estimate remains approximately 38%-39% (low confidence).


## P8-225 follow-up (2026-12-07)

Expanded M-facing Table.Sort coverage to include text ordering and explicit rejection of mixed incomparable value kinds. This strengthens semantic coverage without changing the public standard-library inventory. Overall completion estimate remains approximately 38%-39% (low confidence).


## P8-226 follow-up (2026-12-07)

Adjusted M-facing `Table.Sort` so an empty comparison-criteria list is a no-op that preserves the input table and its lazy plan. Added a source-level regression. This is a small compatibility correction rather than a new major language feature; the previous rough 38%-39% estimate is unchanged and remains low-confidence. Validation is pending.

## P8-227 follow-up (2026-12-07)

Hardened the M-facing Table.Sort wrapper to require exactly two arguments and added a regression test for rejected extra arguments. This is an API-boundary correctness fix, not a new language feature; the rough 38%-39% overall estimate remains low-confidence. Executable validation remains pending.

## P8-228 follow-up (2026-12-07)

A repository audit identified and corrected a stale test expecting empty Table.Sort criteria to fail, contradicting the intentional P8-226 no-op behavior. Argument-arity coverage now checks both missing and extra arguments. Overall project completion estimate remains low-confidence; exact-HEAD validation is pending.

## P8-229 (2026-12-07)

Added M-level regression coverage for List.Sort default ordering, explicit ascending/descending order, unary key selectors, binary comparers, stable ties, and invalid comparer results. Tests are committed but remain unverified until GitHub Actions completes.

## P8-230 (2026-12-07)

Hardened List.Sort against callbacks that cancel the host context while returning normal values. Cancellation is checked after key selection, after binary comparison, and before output publication. Added regression tests for both callback forms. Validation remains pending CI.

## P8-231 (2026-12-07)

Introduced shared default scalar ordering for List.Sort and Table.Sort: null-first, logical, exact-number, and ordinal-text comparison, with mixed-kind rejection. Added M-level regression tests for list and table sorting. Additional M scalar domains remain out of scope until their runtime representations exist.

## P8-232 (2026-12-07)

Added the public `Value.Compare` API, reusing the same scalar ordering as List.Sort and Table.Sort. Added direct API tests for supported scalar kinds and type-mismatch cases. Validation remains pending CI.

## P8-233 (2026-12-07)

Added deterministic ordering-law tests for Value.Compare, covering antisymmetry, equality consistency, and transitivity on defined comparison domains. This improves confidence in the shared ordering primitive without expanding language coverage. Validation remains pending CI; prior workflow log retrieval failed with BlobNotFound.

## P8-234 (2026-12-07)

Added M-level cross-operation conformance tests for List.Sort and Table.Sort over Number+Null, Logical, and Text datasets. This validates shared ordering through both public standard-library entry points. CI validation is still pending.

## P8-235 (2026-12-07)

Unified custom three-way comparer result validation across List.Sort and Table.SortBy. Fixed the Table.SortBy behavior that previously accepted arbitrary numeric magnitudes/fractions and silently reduced them to a sign. Added boundary tests for invalid values. Validation remains pending usable CI logs.

## P8-236 (2026-12-07)

Extended Table.SortBy boundary coverage for comparer-triggered cancellation and stable tie behavior. Confirmed Date/Time/DateTime/Duration are not yet represented in the current runtime Kind enum, so their comparison support remains dependent on future value-model work. CI validation remains unresolved.


## P9-32 — Generic evidence propagation and constraint-set algebra (2026-12-07)

Added semantic conformance tests for generic evidence flowing through nullable table-row fields, nested callback parameter/return positions, and list-valued function returns. The suite also checks structural provenance, atomic rollback after nested record-shape failure, Merge associativity/commutativity/idempotence, failed-Merge atomicity, and deep Clone isolation. This batch strengthens verification of existing inference mechanisms; it does not claim complete expression-level type inference or justify increasing the whole-project estimate (approximately 38%, low confidence). Exact-HEAD formatting, tests, race, vet, and CI remain unverified.
# P9-33 — Public generic function signature inference API

Date: 2026-12-07

## Implementation

Added `semantic.CollectFunctionSignatureGenericConstraints` as a public, documented entry point for collecting generic evidence from an actual function type against a declared generic function signature. It validates both type graphs, preserves the existing atomic-collection guarantee, and reports incompatible shapes as errors.

Added `semantic.InferFunctionTypeArguments`, which performs collection followed by solving and optionally uses `GenericInferenceCache`. Successful cached substitutions are returned detached from the cache; failed collection or solving is not cached.

## Regression coverage

- Infers a shared generic parameter across a list input and nested callback parameter.
- Infers a callback result generic through both callback return and outer function return positions.
- Verifies cache reuse and mutation isolation of returned substitutions.
- Verifies incompatible nested record shape does not mutate caller-owned constraints.
- Rejects non-function inputs through the exported API.

## Scope and validation

This exposes the existing generic constraint solver as a usable semantic API; it does not yet wire generic constraint collection into every AST invocation path. Exact-HEAD formatting, package tests, full tests, race, vet, and GitHub Actions have not been confirmed. No overall completion percentage increase is claimed.

## P9-34 (2026-12-07)

Added source-level generic higher-order invocation conformance tests for reverse-order named arguments, callbacks stored in `let` bindings, and registry signature immutability across repeated inference. This extends coverage of the existing parser/resolver/type-inference pipeline, without claiming new runtime features. Validation remains pending.

## P9-35 (2026-12-07)

Added a versioned generic standard-library registry for selected higher-order List and row-oriented Table functions. Source-level tests cover List.Transform, List.Select, List.Accumulate and signature shape/defensive-copy behavior for Table operations. Column-level table schema evolution and complete M builtin coverage remain unimplemented. Validation is pending.

## P9-36 (2026-12-07)

Implemented immutable semantic schema primitives for Table column selection, removal, rename, and addition. Added tests for order, optionality, open-row behavior, collisions, missing fields, defensive copies, and atomic errors. Dynamic AST invocation specialization and runtime integration remain future work. Validation is pending.

## P9-37 (2026-12-07)

Integrated Table column schema transforms into M expression inference for statically known column lists. Covered SelectColumns, RemoveColumns, RenameColumns, and AddColumn including callback return type and declared column type. Dynamic column expressions remain conservative; MissingField policy semantics are not yet specialized. Tests added; validation pending.

## P9-38 (2026-12-07)

Expanded Table schema inference with column type transformations, reordering, index column addition, and static MissingField policy behavior. Standard library registry advanced to v3. Dynamic expressions and runtime execution remain outside this batch. Added regression coverage; CI result pending.

## P9-39 (2026-12-07)

Added nested record/list table-column expansion inference and explicit index-column type support. Registry version v4. Added regression tests for ordering, optionality, collisions, and dynamic/static schema boundaries. CI result pending.

P9-39 follow-up: common M type constants are mapped into the semantic type lattice for static table column transformations and index-column declarations.

## P9-40 (2026-12-07)

Added Table.NestedJoin and Table.Join static row-schema inference, key validation, collision diagnostics, registry v5 signatures, and regression tests. CI is not yet confirmed; an earlier associated workflow run failed and logs could not be retrieved.

## P9-41 (2026-12-07)

Added static schema inference for Table.Combine and Table.Group, registry v7 signatures, and regression coverage. Current-HEAD Actions failed across four jobs; logs could not be retrieved. Local tests were not run, so validation remains unresolved.

## P9-50 (2026-12-07)

Added contextual callback inference for `Table.AddColumn` and `Table.SelectRows`. AddColumn generator `_` now receives the source row record type, allowing field access and declared result-type checks to use concrete column types. SelectRows condition callbacks receive the same row context with a logical return contract; the table result retains its source schema. Added source-level regressions for successful field arithmetic, invalid logical-condition use of a numeric field, and missing row-field diagnostics.

Progress accounting: whole-project engineering completion remains approximately 38% (range 33–43%, low confidence); this semantic-inference increment does not justify changing the broad estimate because runtime/specification breadth and exact-HEAD validation remain substantial. Current P9 table-callback contextualization milestone is approximately 65% (provisional): TransformRows, TransformColumns, Group, AddColumn, and SelectRows have contextual paths; broader table callbacks, List higher-order functions, lexical scope interactions, and unified callback-context architecture remain open. Exact-HEAD formatting, unit tests, race, vet, fuzz, and CI are unverified.

## P9-51 (2026-12-07)

Added contextual inference for `List.Transform`, `List.Select`, and `List.Accumulate`. Mapper/predicate callbacks receive the list element type; Select requires a logical predicate; Accumulate receives state and current-element parameter types and validates that its result remains assignable to the seed type. Added source-level regressions for record-field access, unknown fields, predicate return mismatch, successful numeric accumulation, and incompatible accumulator results.

Progress accounting remains conservative: whole-project engineering completion approximately 38% (low confidence). The callback-context milestone is provisionally approximately 75%: core row/column Table callbacks and three common List higher-order functions now have dedicated contextual paths. TransformMany, other List/Record/Table callbacks, runtime coverage, and validation remain open. Exact-HEAD formatting, unit tests, race, vet, fuzz, and CI are not yet confirmed.

## P9-52 (2026-12-07)

Added `List.TransformMany` to the standard-library semantic registry and implemented contextual inference for both callbacks. The collection projection is checked as a list-producing callback over the outer element type; the result projection receives outer and inner element types and determines the final list item type. Regression tests cover successful numeric result inference and diagnostics for an unknown field on the outer record.

Whole-project engineering completion remains approximately 38% (low confidence). The callback-context milestone is provisionally approximately 80%: common Table callbacks, Transform/Select/Accumulate, and TransformMany now have contextual inference. Remaining work includes broader List APIs, nested callback edge cases, consistent diagnostics and shared abstraction, runtime implementations, and full validation. Exact-HEAD formatting, tests, race, vet, fuzz, and CI are unverified.

## P9-53 (2026-12-07)

Expanded List builtin semantic coverage with `List.Combine`, `List.Zip`, `List.FirstN`, `List.LastN`, `List.Skip`, and `List.RemoveItems`. Static Combine inputs infer a flattened common item type; Zip retains nested list shape; slicing/removal operations preserve the source list type. Added regression tests. Runtime behavior and exact-HEAD CI validation remain separate outstanding work.


## P9-54 (2026-12-07)

Added generic semantic signatures and source-level inference coverage for `List.Reverse`, `List.Buffer`, and `List.Distinct`. These operations preserve the input list's inferred element type. This is a semantic-analysis change only; runtime behavior and comparer/buffering semantics are unchanged. Exact-HEAD formatting, tests, race, vet, fuzz, and CI remain unverified. See [P9-54](P9-54.md).


## P9-55 (2026-12-07)

Registered semantic signatures for `List.Count`, `List.IsEmpty`, and `List.NonNullCount`, with numeric/logical result types and source-level inference regression cases. Registry version advanced to v12. This is declaration and static inference coverage only; runtime execution and exact-HEAD validation remain unverified.


## P9-56 (2026-12-07)

Added runtime M-source regression coverage for List.Count and List.IsEmpty on empty/populated inputs and generated lists. The tests distinguish null elements from empty lists, exercise full lazy cardinality demand, and check first-item short-circuiting on an unbounded generated list. Test-only change; no runtime behavior changed. Exact-HEAD validation remains pending.


## P9-57 (2026-12-07)

Implemented runtime registrations for `List.NonNullCount` and `List.Buffer`, matching the existing semantic signatures. NonNullCount traverses through the context-aware list iterator and excludes null values; Buffer materializes the input under the active evaluation context and returns a finite list value. Runtime standard-library version advanced from 79 to 80. Added execution tests for null handling, generated-list counting, and buffering. Go tests and exact-HEAD CI remain unverified.


## P9-57 validation blocker

- Retrieve actionable diagnostics for failed GitHub Actions run 10015 (unit tests, static analysis/race, pinned Unicode validation, and fuzz jobs).
- Fix failures before expanding the List API surface. Workflow log retrieval currently returns `BlobNotFound` through the available GitHub integration.


## P9-58 correction (2026-12-07)

A source audit found that `List.Buffer`, `List.IsEmpty`, `List.Count`, and `List.NonNullCount` already had implementations in `runtime/stdlib_list_extra.go`. The P9-57 edit mistakenly added duplicate registrations in `runtime/stdlib.go` and unnecessarily advanced the public inventory version. Removed those duplicate registrations and restored `StandardLibraryVersion` to 79; the existing resource-aware implementations remain authoritative. Added byte-budget and cancellation tests for `List.Buffer` and cancellation tests for `List.NonNullCount`.


## P9-59 — semantic/runtime builtin conformance

- Added `runtime/stdlib_registry_conformance_test.go`.
- The test builds the versioned semantic builtin registry and the runtime standard library, then verifies every semantic descriptor resolves to a runtime module member of `KindFunction`.
- This closes the gap between static semantic declarations and executable runtime exports for the registry's current List/Table surface.
- Validation remains subject to the GitHub Actions runner provisioning issue; no local Go execution is claimed.


## P9-60 — runtime signature contract checks

- Extended the semantic/runtime conformance test beyond symbol existence: each semantic descriptor must expose a signature, the runtime export must be a `*NativeFunction`, and its declared parameter count and optional-parameter flags must match the semantic signature.
- The test intentionally checks contract metadata rather than trying to infer runtime parameter types from executable validators; validators are behavioral and are not equivalent to static semantic types.
- GitHub Actions for this commit again terminated all four jobs before runner assignment (`runner_id=0`, no runner name, zero steps). Compilation and tests remain unverified.


## P9-61 — builtin parameter-name conformance

- Extended the semantic/runtime registry contract test to compare each positional parameter name as well as its arity and optional flag.
- Parameter names are part of the callable contract: they support readable diagnostics and named-argument binding, so a positional-only match is insufficient.
- Validation remains dependent on GitHub Actions runner availability; no local Go test result is claimed.


## P9-62 — concrete builtin type metadata checks

- Extended standard-library conformance coverage to compare concrete primitive/any/null/never parameter and return declarations when both semantic and runtime sides provide metadata.
- Unknown runtime types and semantic type variables are deliberately treated as unverified rather than inferred from executable validators. Composite/generic type unification remains a separate follow-up.
- GitHub Actions runner provisioning remains unavailable; no Go test result is claimed.


## P9-63 — recursive builtin type-shape comparison

- Extended runtime/semantic signature conformance to recurse through nullable, list, table, record, and nested function types.
- Record checks include field names, optionality, and open/closed shape; function checks include parameter names, optionality, nested parameter types, and return types.
- Unknown and generic-variable subtrees remain explicitly unverified; concrete sibling/descendant declarations are still compared.
- Added focused comparator tests for nested list, nullable, table-row, record-optional, nested-function, and generic-deferred cases.
- GitHub Actions runner provisioning remains blocked; no test pass is claimed.


## P9-74 — Collection signature graph validation and parameter-order correction

- Extended recursive type-graph integrity checks to all List and Table semantic builtin descriptors.
- Added malformed-graph regressions for missing child nodes, empty type/parameter/field names, duplicate record fields, and duplicate function parameters.
- Corrected the validator to allow required parameters after optional parameters: M's named-argument binding checks omission per parameter, not by requiring optional parameters to form a suffix.
- Code and documentation committed, but Actions runner provisioning remains unavailable; no Go test or formatting pass is claimed.


## P9-75 — Table.AddIndexColumn and Table.NestedJoin signature alignment

- Corrected two concrete semantic/runtime signature mismatches: removed unsupported `columnType` from Table.AddIndexColumn and declared runtime-supported optional `keyEqualityComparers` on Table.NestedJoin.
- Bumped semantic registry revision to generic-v13 and added targeted parameter-name/optionality conformance tests.
- Changes are committed; no local Go test execution is available, and the final commit's CI result is pending.


## CI follow-up

The final test commit triggered Actions run `47582804823`. All five jobs completed as failures with `runner_id=0`, empty runner names, and zero steps. This is a runner-allocation failure, not a Go compilation or test result. The root cause is not established. No Go test, gofmt, race, vet, or fuzz pass is claimed.


## P9-76 — Additional List and Table signature drift corrections

- Removed runtime-unsupported optional `equationCriteria` from semantic List.Distinct.
- Aligned Table.TransformColumnTypes semantic parameter name, arity, and optional culture with the actual runtime callable; removed unsupported `missingField`.
- Bumped semantic registry revision to generic-v14 and added targeted parameter contract assertions.
- Source-level only; no local Go test execution or formatting result is claimed.


## P9-79 — Preserve incremental evaluation in List.Distinct

- Removed the eager materialization branch for ordinary lists; all List.Distinct inputs now use the iterator-backed incremental result path.
- Added a regression proving source thunks are not forced during construction and are evaluated only as distinct outputs are demanded, with duplicate skipping and stable EOF behavior.
- Commits: 830c6f09a6f1cbd5148424fa2f7789fd3b36b5da and 066bce7cf80d71e032f9567076bccda3eeba7164. No local Go test run; CI runner allocation failed before steps.


## P9-84 — Defer List.Distinct resource charges until demand

- Removed List.Distinct from eager-operation budget tables after its iterator-backed lazy conversion.
- Added coverage that construction consumes no byte budget, first demand respects a zero-byte limit, and a fresh context can retry the same iterator without skipping the pending value.
- Commits: dbda270e779b317ac3aeecc0f5046c70c9dd744e and ad9b4b2c3ec6d440792d6a90ae1897e1308f4187. Actions run 47583995140 failed before runner allocation; no test pass claimed.


## P9-85 (2026-12-07)

Added an end-to-end source-level regression for `List.Distinct`. The test parses and evaluates the M expression through the standard-library dispatcher, proves construction is demand-free, checks first-occurrence order and duplicate skipping, and verifies clean EOF without re-evaluating memoized source bindings. Exact-HEAD validation remains pending; no test pass is claimed. Next: audit `List.Union` and `List.Intersect` for ordinary-list laziness and resource-retry behavior.


## P9-86 (2026-12-07)

List.Union now always uses its iterator-backed implementation. This closes a gap where ordinary lazy-list thunks were forced by an eager outer-list probe before any output was requested. Added a parser/evaluator/stdlib end-to-end regression covering demand order, duplicate suppression, and EOF. Exact-HEAD CI and local validation remain pending. Next: audit List.Intersect and List.Difference on ordinary lazy first inputs.


## P9-87 (2026-12-07)

List.Intersect and List.Difference now defer outer-list evaluation until the consumer requests output, then prepare later inputs as membership indexes and stream the first input. Added source-level tests for both expressions with thunk-backed ordinary lists. Exact-HEAD CI and local validation remain pending. Next: strengthen retry behavior and edge-case coverage for empty and one-input set operations.


## P9-88 (2026-12-07)

Implemented resumable membership-index preparation for List.Intersect and List.Difference. Successful index entries and the pending item survive transient budget failures; retry continues without rebuilding the prefix. Added builder-level and end-to-end retry tests. Exact-HEAD validation is still pending due to GitHub Actions jobs failing before visible execution steps. Next: cover empty/singleton inputs, duplicate/composite values, and structural comparison retries.


## P9-89 (2026-12-07)

Added end-to-end M source coverage for empty and singleton outer lists, duplicate values, empty first lists, and empty membership lists across List.Intersect and List.Difference. Next: structural List/Record comparison retry tests and equality-path audit. CI validation remains unavailable because GitHub Actions jobs fail without exposing execution steps.


## P9-90 (2026-12-07)

Structural duplicate checks during membership-index construction now retain their comparison cursor across transient failures. The builder preserves both the pending value and the completed comparison prefix. Added nested generated-list retry tests at index and builder levels, verifying duplicate suppression without double storage charge. Next: exercise nested List/Record comparisons through public M expressions and output-filter retries.


## P9-91 (2026-12-07)

Completed cursor preservation in the output filter's seen-set insertion path, closing the second structural duplicate scan that could restart after a transient failure. Added a nested Record containing a generated List to the membership-builder retry tests and a 100-entry composite lookup benchmark baseline. Next: add public M-expression coverage for nested composite membership and profile before considering structural indexing.


## P9-92 (2026-12-07)

Added end-to-end M expression tests through parser, evaluator, and standard library for nested List and Record values in Intersect/Difference, including Record field-order variation. The next work extends Record Difference and mixed scalar/composite cases, then profiles the index before optimization.


## P9-93 (2026-12-07)

Expanded public M expression coverage to Record Difference, mixed scalar/composite Intersect, three-input Intersect, and Difference across multiple later lists. Next: instrument structural comparison work and allocation costs before selecting an optimization; also investigate CI runs that fail without exposing step logs.


## P9-94 (2026-12-07)

Added local membership-index counters for scalar probes/hits and composite structural comparisons/hits, plus a deterministic test of the counter contract. Next: use the counters and benchmarks to quantify composite lookup scaling before changing the lazy structural equality path. CI diagnosis remains open because the prior run failed the runner-only smoke job as well as Go jobs, with no step logs exposed.


## P9-95 (2026-12-07)

Added composite lookup scaling benchmark at 100, 1,000, and 10,000 Record entries, with nested List payloads and `cmp/op` plus allocation reporting. Next: benchmark execution and candidate index design; lazy evaluation and retry semantics remain non-negotiable constraints.


## P9-173 (2026-12-07)

Added source-level regression coverage for explicit generic type variables through nested structural evidence. A variable introduced by `typevar T` is inferred from a list element type, reused across a second scalar parameter, and rejected when the two evidence sources conflict. This is a semantic inference test increment, not a new runtime feature. Whole-project engineering completion remains approximately 38% (low confidence); this test-only milestone does not justify increasing the estimate. Exact-HEAD validation remains pending because no workflow run or status check is currently reported for the resulting commit.


## P9-174 (2026-12-07)

Added parser-to-inference regression tests for generic substitution isolation: repeated calls to one generic identity function with number and text, and separate generic declarations reusing the name T. Each invocation is expected to infer its own concrete result without leaking substitutions. This remains a test-contract increment; no runtime feature or overall completion increase is claimed. Local Go validation has not been run.


## P9-175 (2026-12-07)

Introduced an explicit semantic generic-signature model: ordered binders, optional lower/upper bounds, validation of duplicate and free variables, and callable instantiation through the existing structural unifier. Instantiation enforces L <: T <: U and returns detached results. Tests cover success, bound failures, malformed binders, inconsistent bounds, and mutation isolation. This is not yet source-level generic declaration syntax; local Go validation remains unexecuted.


## P9-176 (2026-12-07)

Added dependent generic-bound validation. Bounds may reference other binders; compatibility is checked after the full substitution environment is inferred and applied. Regression tests cover valid cross-binder bounds, violations, and stable diagnostics under reversed binder declaration order. This removes declaration-order dependence from dependent bound checking, but does not add fixed-point solving for cyclic constraints or source-level generic quantifier syntax. Local Go validation remains unexecuted.

 
## P9-177 (2026-12-07)

Extended generic-bound regression coverage across nested Record, Table, List, and Nullable structures. A positive case verifies that an inner binder is substituted before the enclosing record/table bound is checked; a negative case verifies rejection of a nested list element mismatch. This increment exercises existing graph-aware substitution and assignability rather than introducing duplicate traversal code. Cyclic fixed-point solving, source-level binder syntax, and Runtime integration remain open. Local Go validation remains unexecuted.


## P9-178 (2026-12-07)

Added cyclic subtype-relation regression coverage around the existing SCC-based generic constraint solver. Lower bounds propagate along subtype edges; upper bounds propagate in reverse. Tests cover propagation in both polarities, unresolved cycles without concrete evidence, and stable conflict selection under reordered insertion. This is validation of the current fixed-point implementation, not a new recursive-type facility. Local Go validation remains unexecuted.


## P9-179 (2026-12-07)

Exposed a detached, deterministic view of the generic constraint graph. The snapshot includes variable evidence, directed subtype relations, SCCs, cyclic SCCs, and a stable topological order of the condensation graph. Relation-only and isolated variables are preserved; returned type graphs and slices do not alias solver state. Added graph-order, cycle, isolation, and mutation-isolation tests. Local Go validation remains unexecuted.


### P9-179 follow-up

Extended graph snapshots with sorted, detached lower/upper bound evidence and aligned provenance paths. Added insertion-order invariance checks and a 1,200-node chain regression; cyclic SCC extraction now reuses the computed SCC list.


## P9-180 (2026-12-07)

Unified generic function instantiation with the constraint collector/solver. Added a cache-aware entry point, retained structural unification as completion for upper-only variables, and preserved post-inference dependent-bound validation. Added nested callback variance-conflict and cache-reuse regressions. Local tests were not run; CI status is not yet confirmed.

- Follow-up regression: verify structural completion of variables with upper-only evidence, while keeping lower-bound solver results authoritative.


- P9-181 generic signature input safety: `GenericSignature.Validate` now rejects recursive pointer graphs in the declared function type and each lower/upper bound before free-variable analysis or bound checking. `InstantiateCached` independently rejects recursive actual function types before constraint collection. Regression tests cover recursive declared function types, recursive dependent bounds, and recursive actual callable types. This closes a stack-safety gap at the public generic-instantiation boundary; it does not change the overall project estimate or imply broader M conformance. Exact-HEAD CI and local Go validation remain to be checked.


- P9-182 (in progress): extended generic-signature regression coverage for optional function parameters. The tests assert that optionality metadata survives instantiation, optional parameter nullability does not contaminate the inferred type variable, and a required actual parameter is rejected when the generic contract permits omission. These are regression tests over existing variance/optionality behavior; they do not claim new language syntax support.


- P9-182 multi-binder inference regression coverage: added direct `GenericSignature.Instantiate` tests proving independent inference for T and U through nested List and Table/Record parameters, complete substitution through a nested Record return, and a stable binder-specific error when a declared but unused type variable cannot be inferred. Existing solver behavior is exercised; no new syntax or broader conformance claim is made. See [P9-182](P9-182.md). CI remains unresolved because recent jobs failed without step records or retrievable logs; local Go validation was not run.


- P9-183 declared generic-bound propagation: non-dependent declared lower/upper bounds now enter the generic constraint solver before inference; direct binder-to-binder bounds become subtype relations, allowing SCC/worklist propagation to infer a binder with no direct concrete argument evidence. Added lower- and upper-bound direction regressions. Dependent structural bounds remain post-inference checks pending a dedicated structural dependent-bound solver. See [P9-183](P9-183.md). Local Go validation not run; Actions diagnostics remain unavailable.


- P9-184 structural dependent generic-bound propagation: after ordinary argument inference, dependent bounds containing nested variables are matched against concrete inferred candidates using the existing polarity-aware structural collector. Extracted evidence is merged into the shared constraint graph and re-solved until stable, allowing structural dependency chains. Added lower-bound conflict and upper-bound nested-evidence regressions. Scope excludes arbitrary higher-kinded/recursive equation solving and candidate selection from upper bounds alone. See [P9-184](P9-184.md). Local Go validation not run; CI diagnostics remain unavailable.


- P9-185 multi-hop structural bound propagation: added a three-binder/two-round regression where a structural upper bound infers U and U's own structural upper bound infers V. Strengthened the nested lower-bound conflict test to assert binder identity, conflict direction, and both argument/declaration provenance paths. See [P9-185](P9-185.md). Local Go validation not run; Actions logs remain unavailable.


- P9-186 structural propagation cache isolation and cycle rejection: added a repeated-instantiation test proving initial and post-propagation constraint states occupy distinct inference-cache entries and are independently reused; added a mutually dependent structural upper-bound regression that rejects incompatible finite candidates. See [P9-186](P9-186.md). Tests committed but not executed locally; Actions diagnostics remain unavailable.


- P9-187 nested callback variance: reject incompatible nested callback arity/result shapes atomically; add end-to-end inference coverage through Table/Record/List nesting, checking callback input upper-bound and result lower-bound inference. See [P9-187](P9-187.md). Tests committed, not locally executed.


- P9-188 double callback variance: added coverage proving two nested callback-parameter reversals restore lower-bound inference, plus an atomic rejection test for nested optional-parameter incompatibility. See [P9-188](P9-188.md). Tests committed, not locally executed.


- P9-189: added nested callback mismatch path diagnostics for callback arity, return presence, and optionality, including dependent structural-bound propagation. See [P9-189](P9-189.md). Regression test asserts the exact nested optionality path; tests not locally executed.


## P9-209 (2026-12-07)

Extended generic subtype-relation provenance from endpoint-only edges to stable logical relation identities with optional source spans. The source-aware API remains backward compatible; relation identity/location now survive clone, merge, constraint fingerprinting, graph snapshots, solver arcs, and structured lower/upper propagation evidence. Diagnostic snapshots detach nested relation spans. Added regressions for forward lower-bound and reverse upper-bound propagation, identity stability, fingerprint invalidation, and snapshot isolation.

This is a semantic-analysis observability and diagnostic-integrity increment. It does not add M grammar productions, runtime behavior, or automatic AST location wiring. Whole-project engineering completion remains **approximately 38% (low confidence)**; this focused increment does not justify increasing the estimate.

Validation is pending: no local Go toolchain commands were run. The last observed pre-batch Actions run failed before a runner was assigned; the exact final commit's workflow result must be checked independently.


P9-209 validation update: GitHub Actions run #11401 on source/test commit `89ff46646598b1e65ddbd9bf30c917903e9e9ee0` failed before runner allocation. All five jobs had `runner_id: 0`, no runner name, and zero steps, so no formatting or Go command ran. This remains unvalidated; it is not a source-level failure diagnosis.


## P9-210 (2026-12-07)

Integrated declared generic-bound source locations into the real generic signature instantiation path. Variable-to-variable lower and upper bounds now create source-aware subtype relations using the corresponding bound declaration spans. Added a regression that follows a declared `A <: B` edge through propagation into a conflict diagnostic and verifies stable relation identity, original relation endpoints, direction, exact declaration span, and related diagnostic information.

This is a focused semantic provenance integration increment, not a broad increase in language feature coverage. Whole-project completion remains approximately 38% (low confidence); no percentage increase is justified by this change alone.

Validation is still pending. No local Go toolchain commands were run, and GitHub Actions continues to fail before runner allocation with zero steps and `runner_id: 0`. Do not treat this as a passing test result.


P9-210 test expansion: added the dual upper-bound case as well. It verifies that `A.UpperBoundLocation` follows the logical `A <: B` relation into reverse upper-bound propagation `B -> A`, retaining relation identity, original endpoints, `BoundKind=upper`, and the exact declaration span. Both lower- and upper-bound declaration paths are now covered at signature-instantiation level. CI remains runner-allocation blocked.


## P9-211 (2026-12-07)

Structural dependent-bound propagation now threads the originating lower/upper declaration span through nested type matching. Relations discovered inside Record → Table → Record → List and callback structures use the source-aware relation API; the existing location-free collector remains compatible. A regression checks nested relation endpoints, identity, and exact declaration span.

This improves semantic evidence traceability, not language surface coverage. Whole-project completion remains approximately 38% (low confidence); no overall percentage increase is justified. End-to-end nested conflict diagnostics and local/CI validation remain pending.


## P9-212 (2026-12-07)

Generic constraint diagnostics now connect a conflict back to the structural dependent-bound declaration that introduced its evidence, even when the conflicting variable is a different binder. Relation-edge source spans are also surfaced as related diagnostic locations. An AST-level regression checks the call-site argument and structural declaration in one conflict. This improves diagnostics and traceability; it does not materially change language feature coverage. Overall completion remains approximately 38% (low confidence). Validation awaits an executable CI runner.


## P9-213 (2026-12-07)

Generic constraint diagnostics now emit related source locations in a canonical order independent of evidence collection and binder traversal order. Identical message/span pairs are deduplicated while distinct explanations at the same span remain available. A permutation regression protects this behavior. This improves diagnostic reproducibility rather than expanding language feature coverage; overall completion remains approximately 38% (low confidence).


## P9-214 (2026-12-07)

Added regression coverage for multi-origin bound merging, clone provenance isolation, and detached nested types from inference-cache reads. No new language syntax or runtime feature is claimed; estimated overall completion remains approximately 38% (low confidence).


## P9-215 (2026-12-07)

Generic subtype edges now preserve multiple declaration locations across merging, cloning, fingerprints, propagation evidence, diagnostics, and graph snapshots. This strengthens source provenance and tooling fidelity without claiming additional M language syntax or runtime coverage. Overall completion remains approximately 38% (low confidence).


## P9-216 (2026-12-07)

Generic subtype declaration sources now have deterministic individual identities and can be removed independently without deleting the logical relation. The identity is preserved through fingerprints, propagation evidence, and graph snapshots. This improves semantic provenance lifecycle management rather than expanding syntax/runtime coverage; overall completion remains approximately 38% (low confidence).


## P9-217 (2026-12-07)

Generic subtype relations now support explicit logical-edge deletion, canonical source replacement, and atomic batch remove/add updates. This completes a clearer distinction between semantic graph mutations and provenance-only changes. It improves semantic infrastructure and incremental-analysis foundations, not M syntax/runtime coverage; overall completion remains approximately 38% (low confidence).


- **P10-157 — Versioned native binding reconciliation (2026-12-07):** added atomic owner-scoped reconciliation from one NativeRegistry snapshot into an Environment, including stale-name removal, collision protection, and per-owner revision fencing against out-of-order snapshots. Environment snapshots retain the ownership/revision metadata, so a copied scope can be reconciled independently while its source scope remains unchanged. This strengthens the host-integration foundation; it does not change the overall estimate (approximately 38%, plausible range 33–43%, low confidence) or the host-integration area estimate (45%). Exact-HEAD formatting, compilation, unit tests, race checks, and vet remain unverified.


- **P10-158 — Atomic Host Executor registration into NativeRegistry (2026-12-07):** added HostFunctionSpec and a batch bridge from HostRegistry into NativeRegistry. All executor/capability validation occurs before one atomic registry commit; capability errors and target-name collisions preserve the target registry revision and names. The HostRegistry read lock excludes Close during the registration transaction. Added end-to-end M-expression invocation and failure-atomicity tests. This improves host integration, not M language compatibility coverage; overall estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-159 — Ownership-aware host function lifecycle (2026-12-07):** added per-target HostRegistry ownership bookkeeping, atomic removal of only owned native function names, and atomic replacement of previously owned adapters. Foreign native names cannot be removed or overwritten through this bridge; identical names in different NativeRegistry targets are isolated. Added regression tests for ownership, atomic failure, replacement, and target isolation. Overall M language completion estimate remains approximately 38% (33–43%, low confidence); host integration progress should be assessed separately. Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-160 — Generation-fenced HostExecutor replacement (2026-12-07):** added active executor generations and dynamic dispatch from existing NativeFunction adapters. Replacing an executor publishes the new generation immediately, drains old-generation calls, then closes the retired executor exactly once. Capability grants are invariant across replacement; HostRegistry.Close retires and closes all managed generations after in-flight work completes. Added regression tests for draining, routing, capability drift, and same-instance rejection. Overall M language completion estimate remains approximately 38% (33–43%, low confidence); host integration progress is tracked separately. Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-161 — Cancellable executor replacement and lifecycle snapshots (2026-12-07):** added ReplaceExecutorContext with pre-publication cancellation checks and prompt cancellation while the old generation drains. Cancellation after publication does not abandon cleanup: the retired generation remains tracked and is closed asynchronously after its in-flight calls finish. Added deterministic ExecutorStatuses snapshots with generation IDs, active/draining state, and in-flight counts; HostRegistry.Close clears generation tracking after resource closure. Added regressions for pre-canceled contexts, canceled drain waits, continued cleanup, and status transitions. Overall M-language completion remains approximately 38% (33–43%, low confidence); this is host lifecycle progress, not M compatibility coverage. Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-162 — Context-aware graceful HostRegistry shutdown (2026-12-07):** added CloseContext(ctx) and retained Close() as a background-context wrapper. Shutdown stops accepting new calls, tracks per-invocation cancellation functions, and cancels active host call contexts when the shutdown deadline expires. The shutdown process continues asynchronously and closes executors only after Execute calls actually return; a non-cooperative executor is never force-closed underneath an active call. Added deadline, cancellation, close-ordering, idempotence, and graceful-drain tests. Overall M-language completion remains approximately 38% (33–43%, low confidence); this is host lifecycle work, not language compatibility coverage. Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-163 — Per-generation host execution metrics (2026-12-07):** added immutable ExecutorMetrics snapshots for active, draining, and closed generations. Metrics track total/active calls, successes, failures, cancellations, cumulative duration, and average duration. Invocation outcomes are settled under the registry lock; retired-generation metrics remain queryable after replacement and shutdown. Added tests for outcome accounting, duration metrics, and retained history. Overall M-language completion remains approximately 38% (33–43%, low confidence); this host observability work is not counted as language compatibility coverage. Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-164 — Bounded metrics history retention (2026-12-07):** added configurable closed-generation metric retention (default 128), immediate pruning when the limit is reduced, and zero-retention mode. Active/draining snapshots remain visible. Added tests for oldest-generation eviction, repeated replacement, limit changes, and invalid input. Exact-HEAD formatting, compilation, tests, race checks, and vet remain unverified.


- **P10-204 — Strict terminal resource lifecycle validation (2026-12-07):** expanded the read-only pool invariant checker to detect invalid creation/failure overlap while preserving valid cleanup-retry transitions, active lease accounting during release, missing release cleanup callbacks, and orphaned zero-reference entries. Added focused regression cases. This improves resource-lifecycle diagnostics and does not increase the estimated M language compatibility percentage. Tests, race detection, and vet remain unverified.


- **P10-205 — Explicit resource lifecycle snapshots (2026-12-07):** introduced an exported resource-entry state vocabulary and deterministic, detached lifecycle snapshots. Diagnostics now distinguish normal release from an in-progress retry that retains an earlier cleanup error. Added coverage for all states, ordering, snapshot isolation, and the end-to-end cleanup retry transition. This is runtime observability work and does not increase the estimated M language compatibility percentage. Compilation, tests, race detection, and vet remain unverified.


- **P10-206 — Bounded resource lifecycle event history (2026-12-07):** added a per-pool chronological event stream with monotonically increasing sequence numbers and a 256-event retention cap. The detached LifecycleEvents API records acquisition, final release, rollback, cleanup failure/retry, and shutdown transitions without retaining resource values or callbacks. Added ordering, failure detail, snapshot isolation, and bounded-retention regressions. This is runtime observability work and does not increase the estimated M language compatibility percentage. Compilation, tests, race detection, and vet remain unverified.


- **P10-207 — Manager-wide failed cleanup recovery (2026-12-07):** added ResourceManager.RetryFailedCleanups(ctx), which snapshots named pools and retries entries currently in cleanup_failed state in deterministic pool/key order. The method returns detached per-resource results, continues after independent failures, aggregates errors, records audit events, and checks context cancellation between attempts. Added coverage for ordering, partial recovery, aggregate failure reporting, and canceled contexts. This is runtime recovery infrastructure and does not increase the estimated M language compatibility percentage. Compilation, tests, race detection, and vet remain unverified.

 
- **P10-208 — Bounded resource recovery scheduler (2026-12-07):** added a fixed-worker, bounded-queue scheduler over ResourceManager.RetryCleanup. It deduplicates tasks by pool/key, applies configurable retry limits and capped exponential backoff, supports per-task context cancellation, exposes execution statistics, and drains accepted work during shutdown. Added regression tests for retry success/exhaustion, deduplication, cancellation, and close behavior. This runtime infrastructure milestone does not change the estimated M language compatibility percentage. Build, tests, race detection, and vet remain unverified.


- **P10-209 — Persisted resource recovery task lifecycle (2026-12-07):** added the ResourceRecoveryTaskStore abstraction and a concurrency-safe in-memory implementation. The scheduler now persists Pending/Running/Succeeded/Failed/Canceled records, restores pending or interrupted running tasks when recreated with the same store, tracks attempt counts and last errors, and exposes Task/Tasks history queries. Failed/canceled tasks can be explicitly resubmitted with a fresh retry budget. Added tests for snapshot detachment, restart restoration, and terminal-state persistence. The default memory store is process-local; durable restart guarantees require an embedding application to supply a durable store adapter. Build, tests, race detection, and vet remain unverified.


- **P10-210 — File-backed resource recovery task store (2026-12-07):** added FileResourceRecoveryTaskStore with a versioned JSON snapshot format, atomic temporary-file replacement with a recoverable backup fallback for platforms that cannot replace an existing file, file sync, owner-only permissions, deterministic listing, and strict corruption/version/state validation. The store implements the existing task-store interface and can be supplied to the scheduler to recover unfinished work after process recreation. Added tests for reopen persistence, upsert/order, corruption handling, concurrent writes, canceled contexts, and scheduler recovery through a reopened file store. Concurrency is scoped to one store instance; multi-process or multi-instance concurrent writers are not supported. Build, tests, race detection, and vet remain unverified.


- **P10-211 — Recovery task leases and execution timeouts (2026-12-07):** recovery records now persist a lease owner and expiry. A scheduler claims a Running task and renews its lease while cleanup executes. Scheduler startup reclaims expired or legacy Running records and refuses to start when a task still has an unexpired lease, preventing silent lease theft. Added configurable TaskTimeout for the cleanup callback and a distinct persisted TimedOut terminal state and metric; timeout stops automatic retries. Tests cover stale lease reclamation, active lease protection, lease heartbeat during long cleanup, timeout cancellation, metrics, and file-store persistence. Cleanup callbacks must cooperate with context cancellation; cross-process CAS is not provided, so one active scheduler per task store remains the supported model. Build, tests, race detection, and vet remain unverified.

## 2026-12-07 coordination-store integration update

- P10-238 introduced the aggregate durable coordination snapshot (global revision, groups, leases, ownership tokens, and committed effects).
- P10-239 adds the first compatibility adapter: `ResourceRecoveryTaskConsumerCoordinationGroupStateStore` implements the existing group-state store contract over the aggregate snapshot. The existing group coordinator can use it without changing its constructor or call sites.
- The adapter maps a successful per-group CAS to one global snapshot CAS, returns detached group state, and rejects stale group revisions. Concurrent changes in other domains can still cause a global revision conflict; callers must reload and reconcile.
- This is integration progress, not evidence of broader M-language compatibility. The overall project estimate remains **approximately 38% (plausible range 33–43%, low confidence)**. The P10 coordination integration milestone is in progress; lease, owner/fenced-effect adapters and a multi-domain rebalance handoff transaction remain unfinished.
- Validation on the exact P10-239 HEAD is not established. The push workflow was created but failed; three jobs report failure and two remained queued, and job logs were unavailable. No local gofmt, compilation, unit tests, race, or vet result is claimed.

## 2026-12-07 P10-240 lease integration update

- Added `ResourceRecoveryTaskConsumerCoordinationLeaseStore`, implementing the existing lease-store and lease-validator interfaces over the aggregate snapshot.
- Acquire, Renew, Release, and Validate now observe the same lease state across independent aggregate-store instances. Mutations use global revision CAS with bounded conflict retries.
- Lease generation remains stable on same-owner renewal and advances after expiry/release. Stale lease tokens are rejected.
- Aggregate snapshot validation intentionally blocks a lease owner replacement while task-owner tokens still reference the old consumer/generation. The future handoff coordinator must update group membership, lease, and owner tokens in one transaction rather than weakening this invariant.
- P10-240 has regression tests for lifecycle, cross-instance visibility, stale tokens, and prevention of orphaned ownership. Exact-HEAD CI and local Go validation remain unverified.
- Overall project estimate remains approximately 38% (33–43%, low confidence); the estimate is not raised by coordination integration alone.

## 2026-12-07 P10-241 ownership/effect integration update

- Added `ResourceRecoveryTaskConsumerCoordinationOwnershipStore`, implementing both the ownership activator and fenced-effect store contracts over the unified aggregate snapshot.
- Ownership activation is monotonic across assignment epochs and member/lease generations. Same-epoch consumer replacement and generation rollback are rejected.
- Fenced effect writes compare the complete active ownership token and append the immutable payload/hash record in the same global CAS transaction.
- Effect IDs are idempotent per group/task; a repeated ID with different bytes is rejected. Reads return detached payload copies.
- Regression tests cover valid aggregate fixtures, activation, idempotent and conflicting writes, old-epoch fencing, concurrent duplicate commits, and invalid/cancelled inputs.
- P10-241 is an adapter milestone, not yet the complete group/lease/owner/effect handoff. The current snapshot validator deliberately requires owner references to resolve to a group member and lease generation.
- Exact-HEAD Go formatting, compilation, tests, race, vet, and CI remain unverified. Overall project estimate remains approximately 38% (33–43%, low confidence).

## 2026-12-07 P10-242 atomic handoff update

- Added `ResourceRecoveryTaskConsumerCoordinationHandoffStore.CommitHandoff` to atomically replace one group's committed assignment, lease, and task-owner token set through one aggregate snapshot CAS.
- Handoff plans carry an expected aggregate revision. Stale plans fail rather than being silently rebased.
- Group revision and assignment epoch advance exactly once; lease generation is preserved for same-holder continuation or incremented once for a consumer change.
- Every assigned task must have exactly one owner token matching the new group epoch, lease holder, lease generation, and member generation. Old owner tokens for the group are replaced atomically; immutable effect history is retained.
- Regression coverage includes A-to-B handoff, old-owner fencing, new-owner acceptance, historical effect retention, stale revision, token mismatch, and multi-holder rejection.
- Important schema limitation: the current aggregate snapshot stores one lease per group. P10-242 explicitly rejects assignments requiring multiple simultaneous lease holders. A future schema version must introduce per-consumer leases before claiming support for multi-consumer group ownership.
- Exact-HEAD gofmt, compilation, unit tests, race detector, vet, and CI are not yet verified. Overall completion estimate remains approximately 38% (33–43%, low confidence).

## 2026-12-07 P10-243 multi-consumer schema foundation

- Added an explicit v2 coordination snapshot with leases keyed by group and consumer, allowing the schema to represent multiple lease holders in one group.
- Added v2 validation for group/member/lease/owner identity, duplicate task owners/effects, payload hashes, and effect-owner history.
- Added deep cloning for nested lease maps and effect payloads.
- Added a validated v1-to-v2 migration helper preserving revision, groups, lease generation, owner tokens, and committed effect history.
- This milestone does not switch the v1 file store or adapters to v2; persisted format and runtime integration remain a follow-up. No compatibility cutover is claimed.
- Exact-HEAD gofmt, compilation, unit tests, race detector, vet, and CI remain unverified. Overall project estimate remains approximately 38% (33–43%, low confidence).

- **P10-244 — v2 file persistence and v1 read migration:** added a separate v2 file store using the existing local filesystem lock and atomic temporary-file replacement strategy. It detects v1/v2 envelopes, validates and migrates v1 snapshots on load without rewriting the source file, and writes version 2 on the next successful CAS. Added coverage for v1 migration, v2 multi-consumer lease round-trip, unknown-version rejection, and file permissions. The legacy v1 store and lease/ownership adapters remain unchanged; runtime adapter cutover is still pending. Exact-HEAD formatting, compilation, unit/race/vet and CI results must be confirmed before acceptance. Overall estimate remains approximately 38% (33–43%, low confidence).

- **P10-245 — v2 store contract and memory implementation:** introduced the exported v2 coordination-store interface and a concurrency-safe in-memory implementation. Both memory and file stores now satisfy the same Load/CompareAndSwap contract. The memory implementation validates snapshots before locking, checks the expected global revision under the write lock, requires exactly one revision increment, and returns detached snapshots. Added stale-CAS and concurrent single-winner tests. Existing v1 APIs remain intact; adapters are the next integration layer. Exact-HEAD Go validation remains unverified; overall estimate stays approximately 38% (33–43%, low confidence).

- **P10-246 — multi-consumer v2 lease adapter:** added an opt-in v2 lease adapter implementing the existing lease-store/validator interfaces over the v2 global CAS store. Acquire/Renew/Validate/Release address leases by (group, consumer), permit independent consumers in one group, preserve generation on renewal, and increment generation independently after release/expiry. Reacquisition is rejected while a persisted owner token still references the prior generation, preventing orphaned ownership. Added lifecycle, isolation, generation and owner-protection tests. The v1 adapter remains unchanged; v2 group/ownership/effect adapters remain pending. Exact-HEAD Go validation is unverified due inaccessible Actions logs and no local execution. Overall estimate remains approximately 38% (33–43%, low confidence).

- **P10-247 — v2 ownership and fenced effects:** added an opt-in v2 ownership/effect adapter implementing the existing activation and fenced-effect interfaces. Activation verifies committed assignment epoch, task membership, live member generation and the consumer-specific live lease. Fenced commits repeat those checks and compare the active owner in the same v2 global CAS that appends the immutable effect. Added idempotency, changed-payload rejection, stale assignment/lease, handoff fencing, concurrent duplicate commit and snapshot-history tests. v1 remains unchanged. A complete v2 rebalance still needs a v2 group-state adapter and atomic multi-consumer handoff; exact-HEAD Go test status is unverified.

- **P10-248 — v2 group state and multi-consumer handoff:** added a v2 group-state adapter and atomic handoff store. Ordinary group updates share the global CAS and are prevented from changing assignment epoch/task ownership while owner history exists. Handoff verifies the current live persisted lease for every assigned consumer, validates one owner token per task, and atomically replaces the assignment and owner set while retaining effect history. Added multi-consumer handoff, fencing, stale revision, invalid lease and group-domain-preservation tests. v2 lease/group/ownership/handoff adapters now form the main multi-consumer coordination path; end-to-end coordinator wiring and clean CI remain outstanding. Go compilation/tests remain unverified because no local execution was available and Actions logs are inaccessible.

- **P10-249 — v2 runtime composition and end-to-end rebalance:** added a v2 composition root wiring the aggregate store, group, per-consumer lease, ownership/effect, handoff and durable group coordinator adapters. Added memory/file constructors, ownership-token issuance and an atomic CommitRebalance entry point. The group adapter now permits durable next-epoch staging and revoke-ack progression while retaining the old assignment; final publication replaces assignment and owner set in one aggregate CAS. Added end-to-end multi-consumer rebalance, stale-owner fencing, effect commit and file-reopen tests. V2 consumers must use RuntimeV2.CommitRebalance rather than the legacy two-step coordinator commit path. Exact-HEAD compile/test remains unverified.

- **P10-250 — v2 restart recovery inspection:** added a read-only Recover API on the v2 runtime. It validates the persisted aggregate and reports active/expired leases, owner fences tied to expired members/leases, in-flight Preparing/Ready rebalances and global revision. Recovery is intentionally non-destructive: it never deletes owners, renews leases or publishes grants. Added deterministic report and no-mutation tests. Full local/CI validation remains unavailable.

- **P10-251 — atomic expired-lease recovery handoff:** resolved the recovery deadlock between safe lease acquisition (which must not orphan existing owner history) and normal handoff (which requires live leases). Added CommitRecoveryHandoff and RuntimeV2.CommitRecoveryRebalance. An expired persisted lease may advance exactly one generation only when its predecessor is expired; the new lease, committed assignment and complete owner-token set are published in one aggregate CAS. Live leases cannot be generation-bumped, expired members are not resurrected, and unused leases are rejected. Added store-level and runtime-level recovery tests. Exact-HEAD build/test remains unverified due unavailable local Go execution and inaccessible Actions logs.

- **P10-252 — persist lease generations during atomic recovery handoff:** fixed the v2 handoff transaction so every supplied assigned-consumer lease is copied into the same aggregate snapshot as the committed assignment and replacement owner set. This is required when recovery advances an expired lease generation; otherwise the new owner tokens would reference a generation that the persisted lease map does not contain, violating snapshot fencing invariants. The update preserves leases for other consumers and other groups. Extended the recovery regression test to assert that a non-recovered consumer lease remains byte-for-byte unchanged. GitHub-side edits are committed; Go test execution and CI status remain unverified.

- **P10-253 — concurrent expired-lease takeover fencing:** added a two-coordinator concurrency regression test. Both independent handoff adapters race to recover the same expired lease from the same expected aggregate revision; exactly one may publish, the aggregate revision advances once, the lease generation advances exactly once, and the resulting owner/snapshot graph must pass full v2 validation. This exercises the runtime's single-CAS winner semantics and guards against duplicate generation advancement or competing owner publication. GitHub Actions check runs for the commit completed as failures in roughly 1–2 seconds across all five jobs; this indicates an environment/workflow startup issue is plausible, but the exact failure annotations could not be retrieved. No Go test pass is claimed.

- **P10-254 — deterministic handoff time boundary:** added an injectable clock to the v2 aggregate handoff store and capture exactly one transaction timestamp for all predecessor-lease, replacement-lease, and group-member expiry checks. This removes inconsistent repeated wall-clock reads inside a single validation/commit attempt. Added deterministic recovery tests for the equality boundary (expiry exactly at transaction time is expired) and the one-nanosecond-after boundary (predecessor is still live and cannot be taken over). GitHub-side changes committed; Go formatting, compilation, unit tests and race tests remain unverified.

- **P10-255 — cross-instance file-store CAS fencing:** added a regression test that opens two independent file-store instances on the same snapshot, loads the same aggregate revision, and races both through `CompareAndSwap`. The test requires exactly one successful commit and one revision conflict, then reopens the store and validates the durable snapshot. This directly exercises the file lock + reload + revision-check transaction boundary rather than only racing two adapters over one in-memory store. Go formatting, compilation, unit tests and race tests remain unverified in this environment.

- **P10-256 — file-lock cancellation and deadline semantics:** added regression tests proving that a pre-canceled read waiting on the lock returns `context.Canceled`, and a CAS blocked by a held lock returns `context.DeadlineExceeded`. Both tests assert that no snapshot file is created or modified after the operation aborts. This covers cancellation at the cross-instance lock boundary; formatting, compilation, unit and race tests remain unverified locally.

- **P10-257 — scoped abandoned temporary-file recovery:** file-store refresh now removes abandoned temp files matching the current snapshot's own basename-specific pattern, only while the cross-instance lock is held. New temp files use the same scoped naming convention. Added a regression test proving the current store's interrupted temp is removed while a neighboring store's temp file is untouched. Stale lock directories remain fail-closed; no unsafe age-based lock stealing is introduced. Go formatting, compilation, unit and race tests remain unverified locally.

- **P10-258 — snapshot durability and literal-path recovery:** replaced glob-based abandoned-temp discovery with exact directory-entry prefix/suffix matching, so snapshot filenames containing glob metacharacters cannot broaden cleanup. Cleanup now removes only regular files and leaves symlinks/directories untouched. Directory open/sync/close failures after atomic replacement are no longer swallowed: the store updates its in-memory revision and returns an explicit 'installed but durability uncertain' error. Added tests for literal special-character paths and the post-install directory-sync failure/reopen behavior. Go formatting, compilation, unit and race tests remain unverified locally.

- **P10-259 — injectable file persistence failures:** added injectable temporary-file creation and atomic-replacement operations plus a narrow temp-file interface for deterministic write/sync/close failures. A table-driven regression test injects create, write, temp sync, close, and replace failures after seeding revision 1, then reopens the store and verifies the previous valid snapshot remains at revision 1. Directory-sync failure remains a distinct post-install uncertainty case covered by P10-258. Formatting, compilation, unit and race tests remain unverified locally.

- **P10-260 — short-write rejection in durable snapshots:** the file store now checks the byte count returned by the temporary file's `Write`; a nil error with fewer bytes than requested is treated as `io.ErrShortWrite`, and the temporary file is not installed. Extended the pre-install failure matrix with a deterministic short-write case and verifies reopening still yields the previous valid revision. Formatting, compilation, unit and race tests remain unverified locally.

- **P10-261 — reconcile ambiguous atomic-replacement outcomes:** if the replacement hook reports an error, the file store re-reads and validates the on-disk snapshot while still holding the cross-instance lock. Canonical JSON comparison distinguishes the requested snapshot (treat as installed and continue directory sync), the previous snapshot (return the replacement error), and unreadable/unexpected state (return an explicit uncertainty error). Regression tests cover all three outcomes. Local Go test execution remains unavailable in this run.


## 2026-12-07 WAL hardening update

- P10-442 adds recursive duplicate-key rejection to the Linux file-backed WAL recovery Journal reader. This tightens durable metadata parsing but does not materially change the whole-language completion estimate.
- Overall estimate remains approximately 38% (plausible range 33–43%, low confidence); WAL infrastructure is a supporting runtime capability, not a proxy for M grammar, standard-library, or differential compatibility.
- Exact-HEAD formatting, compilation, tests, race detection, vet, and CI remain unverified for this batch.


## 2026-12-07 WAL JSON parser regression update

- P10-443 expands strict Journal JSON tests to nested objects, array-contained objects, escaped-equivalent duplicate keys, trailing values, and truncated input. The whole-project estimate remains approximately 38% (33–43%, low confidence); this is focused durability hardening, not a broad compatibility milestone.
- Exact-HEAD gofmt, compilation, focused/full tests, race, vet, and CI remain unverified.


## 2026-12-07 CI observation

- Push workflow run `47762668949` for P10-443 completed with failure across all five jobs. GitHub exposed neither job steps nor downloadable logs (BlobNotFound); root cause is unknown and must not be attributed to the code without evidence.
- Exact-HEAD validation remains unresolved; overall project estimate remains approximately 38% (33–43%, low confidence).


## 2026-12-07 P10-444 WAL Manifest parsing hardening

- File-backed WAL Manifest loading now rejects duplicate JSON object keys recursively before decode and digest calculation. This closes a representation ambiguity at the boundary used by rotation intent's existing source/target Manifest digest checks.
- Scope clarification recorded: process lock-recovery Journal and WAL rotation Intent are distinct durable records; no incorrect cross-link fields were added to the lock-recovery Journal.
- Overall Go-M estimate remains approximately 38% (33–43%, low confidence); this is a focused persistence-integrity improvement, not a language-compatibility milestone.
- Exact-HEAD formatting, compilation, focused/full tests, race detector, vet, and CI are unverified.


- P10-444 follow-up also rejects unknown top-level and nested WAL Manifest fields before canonical digest use. This preserves a single schema interpretation for the persisted manifest bytes.


## 2026-12-07 P10-445 Rotation recovery target digest binding

- Recovery now validates the reconstructed target Manifest SHA-256 against the durable Rotation Intent before the source-to-target Manifest CAS. A mismatched target digest cannot publish a Manifest that the intent cannot later prove.
- Added positive and negative regressions: matching digest completes recovery; mismatching digest preserves the source Manifest and the unadvanced intent.
- This closes a specific gap in the existing source/target digest binding; it does not establish broader M language compatibility.
- Overall Go-M estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD Go validation and CI remain unverified.


- P10-445 CI observation: push run 14198 (`47763857285`) failed in all five jobs, including runner/artifact smoke. GitHub exposed no job steps or logs, so the cause remains unknown; no passing test result is claimed.


## 2026-12-07 P10-465 WAL cleanup retirement replay

- Added idempotent handling for an already-absent completed cleanup tombstone and a regression that repeats retirement while verifying the authoritative Manifest digest remains unchanged.
- This is a narrow WAL lifecycle reliability improvement; it does not materially change whole-language capability coverage. Retain the prior estimate at approximately 38% (plausible range 33–43%, low confidence).
- Cross-process cleanup contention, subprocess crash/restart tests, and exact-HEAD validation remain outstanding. No Go test or CI pass is claimed.


- P10-465 follow-up adds a synchronized two-process retirement race test. It validates cooperating-process convergence and Manifest immutability, but remains unexecuted pending a functioning Go validation runner. The whole-project estimate remains approximately 38% (33–43%, low confidence); this reliability work does not materially expand language compatibility.


- CI observation for the subprocess regression: push run 14333 completed with all five jobs marked failure; job-step summaries were absent and the unit-test log endpoint returned BlobNotFound. The cause is unknown, so no regression is attributed to this change and no test pass is claimed. The whole-project estimate remains approximately 38% (33–43%, low confidence).


## 2026-12-07 P10-466 — Fresh-process WAL cleanup replay

- Added a subprocess restart regression for the Prepared tombstone state after sidecar unlink but before phase advancement. The child process reopens the Manifest store and uses the public cleanup executor; parent assertions verify SidecarRemoved, absent sidecar, and successful subsequent replay.
- This improves WAL lifecycle recovery test coverage, not the M language feature surface. Overall estimate remains approximately 38% (33–43%, low confidence).
- Test is committed but unexecuted. CI history currently contains failures with inaccessible job logs; no pass or root cause is asserted.


- P10-466 validation observation: push run 14343 completed with all five jobs marked failure, but GitHub's job-log endpoint returned BlobNotFound and step summaries were unavailable. The root cause remains unknown; no Go test pass is claimed. Overall capability estimate remains approximately 38% (33–43%, low confidence).


## 2026-12-07 P10-467 — WAL retirement durability confirmation

- Corrected retry semantics after tombstone unlink / directory-sync uncertainty: an absent tombstone now triggers a fresh directory sync before success.
- Added injectable retirement remove/sync operations and tests for pre-unlink sync failure, post-unlink sync failure, and successful retry confirmation.
- This is WAL durability hardening and does not materially increase M language feature compatibility. Overall estimate remains approximately 38% (33–43%, low confidence). Tests are committed but unexecuted; no validation pass is claimed.


- P10-467 CI observation: push run 14352 completed with all five jobs marked failure, with no step summaries available from the job listing. Root cause is unknown; the regression remains committed but unverified. No pass is claimed; overall estimate remains approximately 38% (33–43%, low confidence).

- P10-468 WAL cleanup retirement cancellation boundary: added a regression for cancellation after the pre-retirement directory fsync succeeds but before the cleanup tombstone is unlinked. The test asserts that cancellation is returned, the unlink operation is not invoked, and the tombstone remains available for a later retry. This extends the P10-467 durability-failure matrix with a cancellation boundary; it does not increase the M compatibility estimate. The test is committed but has not been executed in this environment; exact-HEAD CI remains required.

- P10-469 WAL cleanup tombstone unlink retry: added deterministic fault injection for an unlink failure after the pre-retirement directory barrier. The regression verifies the completed tombstone remains readable, the failed remove is attempted exactly once, and a subsequent retirement pass safely removes the same tombstone without recreating or retaining the ownership sidecar. This covers the retry boundary before successful tombstone retirement; it does not increase the M compatibility estimate. Test committed; execution and exact-HEAD CI are not yet confirmed.

- P10-470 WAL cleanup retirement disappearance race: added a deterministic test for the case where the tombstone disappears between retirement validation and unlink (the remove operation returns os.ErrNotExist). Retirement must still execute both the pre-unlink and post-unlink directory barriers and converge successfully. This protects the durability contract under an external unlink race; it does not change M-language compatibility coverage. Test committed; local execution and exact-HEAD CI are not confirmed.

- P10-471 WAL rotation recovery ordering: fixed a retry dead-end where the committed rotation intent could survive a failed unlink after its cleanup tombstone was persisted, while a later cleanup pass advanced that tombstone to SidecarRemoved. A subsequent rotation now retires the still-present committed intent while its matching durable tombstone is available, then retires the tombstone. Added a regression that injects the original intent unlink failure, completes sidecar cleanup, and verifies a later rotation publishes the next generation. This is a WAL lifecycle recovery fix, not an increase in M-language compatibility. Code and regression are committed; local execution and exact-HEAD CI remain unconfirmed.

- P10-472 WAL startup recovery after intent-unlink failure: added a regression that leaves a committed intent on disk after its cleanup tombstone is durable, completes ownership-sidecar removal to SidecarRemoved, and then invokes the public startup recovery sequence. It verifies startup recovery retires the surviving intent, retains the completed tombstone as the durable cleanup record, and leaves the authoritative Manifest byte-identical. This exercises the recovery entry point separately from the normal rotation retry path. Test committed; local execution and exact-HEAD CI are not confirmed.

- P10-473 WAL rotation reconciliation namespace binding: the public read-only reconciliation API previously loaded the intent from its `directory` argument and the authoritative Manifest from an independently supplied store without verifying that both paths belonged to the same directory. This allowed a caller to receive a classification assembled from two unrelated lifecycle namespaces; the no-intent fast path also bypassed any such check. Reconciliation now resolves the directory and rejects a mismatch against the Manifest store directory before reading either durable record. Added a regression specifically for the no-intent path. Code and test committed; local execution and exact-HEAD CI remain unverified.

- P10-474 WAL retention proof input descriptor binding: the retention executor previously `Lstat`ed and opened the active WAL, verified that the opened descriptor referred to the inspected inode, then discarded that descriptor and called `os.ReadFile(activePath)`. A pathname replacement between the identity check and the second open could therefore make the retention proof consume bytes from a different inode than the one validated. The executor now reads with `io.ReadAll(activeFile)` from the already-verified descriptor and closes that same descriptor before appending its bytes to the proof input. This closes the TOCTOU gap without changing the on-disk format or transaction protocol. Code committed; local execution and CI remain unverified.

- P10-475 M expression runtime `as` / `is`: parser and AST already represented `ast.AsExpr` and `ast.IsExpr`, and the standard library already exposed structural `Value.As` / `Value.Is` conformance checks, but the expression evaluator did not dispatch either AST node. Both source operators therefore fell through to `ErrUnsupportedExpression`. Added evaluator support using the shared `valueMatchesType` rules: `is` returns a logical conformance result; `as` returns the original value unchanged on success (preserving metadata and declared type) and wraps `ErrTypeMismatch` on failure. Added primitive, nullable, closed-record, mismatch, and metadata-preservation regressions. This is direct M-language runtime coverage rather than WAL infrastructure work. Code and tests committed; local execution is unavailable, and CI has not yet completed.

- P10-476 composite `as` / `is` conformance coverage: extended the expression-level regression suite beyond primitive and record cases to cover homogeneous lists, heterogeneous lists, empty lists, and function signatures (including parameter-type mismatch). These cases exercise the operator AST dispatch against the existing recursive runtime type checker and callable variance rules, rather than testing only the `Value.Is` library wrapper. Test source committed; local execution remains unavailable.

- P10-477 — nested table type-check depth accounting: fixed the recursive depth budget so validating each table row increments the same bounded type-check depth used by list, record, and nested table validation. Previously the row recursion reused the table's current depth, allowing table-row nesting to avoid consuming a depth unit. Added a focused boundary regression test that starts at the configured maximum and requires `ErrValueTypeCheckDepthLimit`. Source and test committed; local execution is not available in this workflow.

- P10-478 M table `as` / `is` regression coverage: added source-level checks for a table with conforming numeric rows, a declared column-type mismatch, and an empty table. These exercise the table-specific branch of the recursive type checker rather than only testing list/record/function values. The tests are committed; no local Go execution is available, so formatting, focused/full tests, race, vet, and exact-HEAD CI are not claimed.

- P10-479 — Extended M table type-assertion source coverage to distinguish declared schema compatibility from actual row-value conformance, and added optional/closed/open row-shape cases plus the `as` mismatch boundary. This is a runtime conformance-test expansion, not a new completed capability claim. The overall project estimate remains unchanged pending exact-HEAD validation and the broader compatibility audit. Go formatting, focused/full tests, race, vet, and CI are unverified for this batch.
- P10-480 — Hardened table type-check entry and schema preflight against nil evaluation contexts and cancellation. Added regressions proving a pre-cancelled check does not open a lazy iterator. Validation is pending; no test pass is claimed.
- P10-481 — Added Table type-check lifecycle regressions for combined traversal/Close errors and Close failure after row mismatch; both assert exactly-once upstream cleanup. Validation remains pending; no passing test claim.
- P10-482 — Fixed asymmetric List type-check row accounting: materialized lists previously bypassed row charges, while generated lists performed a full length traversal before checking. A single shared-context ListIterator now charges each item exactly once, including nested lists. Added three targeted regressions; validation pending.
- P10-483 — Accounted for Record type-check temporary maps and closed-record scratch before allocation, with nested checks sharing one byte budget. Table type checking now reads the immutable Value-owned snapshot rather than cloning all materialized rows and reserves schema-map scratch before allocation. Added three focused regressions; validation pending.


## 2026-12-07 P10-511 — Dynamic RemoveLastN retry boundary

- Hardened dynamic count-based `List.RemoveLastN` with retryable transient failures, terminal permanent-error memoization, and cancellation checks around length/item publication.
- This is a focused List runtime reliability improvement. Retain the existing whole-project estimate at approximately 38% (plausible range 33–43%, low confidence); it does not materially expand grammar coverage, standard-library breadth, or differential compatibility.
- Implementation and regression sources are committed, but local formatting, focused/full tests, race, and vet were not executed. Do not count this milestone as validated until exact-HEAD CI and local checks are available.


## 2026-12-07 P10-512 — List suffix cancellation boundaries

- Added cancellation checks after length discovery, predicate source-item reads, and retained output reads in count/predicate `List.LastN` and `List.RemoveLastN` adapters.
- Whole-project estimate remains approximately 38% (33–43%, low confidence); this is a runtime reliability refinement, not a broad increase in grammar or standard-library compatibility.
- Local formatting/tests/race/vet and exact-HEAD CI were not verified.


## 2026-12-07 P10-513 — Predicate Skip recovery

- Repaired the predicate Skip adapter's active-context reference and added cancellation-safe pending-item/predicate-result regression tests.
- Whole-project estimate remains approximately 38% (33–43%, low confidence); this is a targeted List runtime correctness fix.
- Go formatting, focused/full tests, race, vet, and exact-HEAD CI have not been verified.


### CI note for P10-513

- Exact recorded HEAD has a completed failing GitHub Actions run (`47802682914`); all five jobs are marked failed, but job steps/logs are unavailable (BlobNotFound). Root cause remains unknown and no test success is claimed.


## 2026-12-07 P10-514 — List iterator context hardening

- Hardened predicate FirstN/Skip callbacks against nil consumer contexts and tested count-based Skip retry after cancellation during source item production.
- Reused the iterator's existing post-read cancellation/cursor-publication contract rather than adding duplicate buffering.
- Overall project estimate remains approximately 38% (33–43%, low confidence). This is a narrow runtime reliability increment, not a major feature milestone.
- Go formatting, focused/full tests, race, vet, and exact-HEAD CI are not verified.


## 2026-12-07 P10-515 — Streaming slice retry coverage

- Added cancellation/retry regression coverage for dynamic FirstN, Take, and Range offset traversal.
- Confirmed current adapter cursor increments are placed after successful iterator reads; this milestone protects existing behavior with tests.
- Overall project estimate remains approximately 38% (33–43%, low confidence). No feature-completion percentage increase is warranted from this focused reliability work.
- Formatting, focused/full tests, race, vet, and exact-HEAD CI are unverified.


## 2026-12-07 P10-516 — List differential and lifecycle coverage

- Added finite-list versus dynamic-generator comparisons for five slicing operations.
- Added iterator close idempotence, independent cursor isolation, and dynamic Remaining/EOF tests.
- This remains reliability/test infrastructure work; overall project estimate stays approximately 38% (33–43%, low confidence).
- No production behavior changed. Formatting, tests, race, vet, and exact-HEAD CI remain unverified.


## 2026-12-07 P10-517 — Dynamic Range boundary coverage

- Added boundary tests for zero count, exact EOF offsets, omitted count, explicit count, and out-of-range dynamic offsets.
- Captured the intended eager-versus-lazy validation difference between finite and dynamic sources.
- No production behavior changed; overall project estimate remains approximately 38% (33–43%, low confidence).
- Test execution, formatting, race, vet, and exact-HEAD CI remain unverified.


## 2026-12-07 P10-518 — Iterator budget isolation

- Added coverage proving two independent iterators over one dynamic Generator share produced values but retain independent cursors and row budgets.
- A budget-rejected cursor can retry the same cached item with a fresh context after another cursor consumes it.
- No production behavior changed. Overall progress remains approximately 38% (33–43%, low confidence).
- Test execution, formatting, race, vet, and exact-HEAD CI remain unverified.


## 2026-12-07 P10-537 — List.Generate transition retry correctness

- Fixed the successful-`next`-callback cancellation boundary: the new state is committed before the post-callback cancellation is surfaced, so a fresh consumer resumes at condition evaluation without repeating a completed state transition.
- This is a narrow lazy-runtime correctness improvement, not a broad language-compatibility milestone. Retain the conservative whole-project estimate at approximately 38% (plausible range 33–43%, low confidence); the capability-weighted inventory remains approximately 40.75% before the existing uncertainty discount.
- P10-537 code and regression test are committed. Exact-HEAD gofmt, focused/full tests, race, vet, and CI remain unverified; do not count the regression as validated until those checks run.


## 2026-12-07 P10-538 — List.Generate callback result commit matrix

- Extended success-before-cancellation publication to initial, condition (including terminal false), and selector callbacks; selector output is retained across a transient cancellation and reused on retry. The next-state commit rule from P10-537 remains.
- Added condition/selector cancellation regressions and strengthened initial cancellation coverage to require one invocation after successful completion.
- This is focused runtime reliability work, not a broad compatibility milestone. Keep the conservative whole-project estimate at approximately 38% (33–43%, low confidence); do not increase it based on this batch.
- Source and tests are committed but exact-HEAD formatting, focused/full tests, race, vet, and CI have not been verified.


### P10-538 CI observation

- Exact-HEAD push workflow `47812907026` completed with all five jobs marked failed. GitHub's job-log downloads returned `BlobNotFound` for all five jobs, so no actionable step-level diagnosis is available. The root cause is unknown; do not attribute the failures to the P10-538 source changes without evidence. No test pass is claimed.


## 2026-12-07 P10-539 — Nested List.Generate runtime coverage

- Added M-source integration tests covering nested `List.Generate → List.Transform → List.FirstN` composition, cancellation after selector success, Row Budget/Byte Budget retry, and 24 same-index concurrent consumers.
- This improves confidence in lazy runtime composition; it does not establish additional M language feature compatibility. Keep whole-project completion estimate at approximately 38% (33–43%, low confidence).
- New tests are committed but not yet validated by exact-HEAD Go tooling or CI.


### 2026-12-07 P10-539 follow-up — callback completion boundary

- Added scoped `EvaluationContext` post-cancellation deferral for `List.Generate` callbacks. This was necessary because native and interpreted function invocation previously converted a callback's successful return into `context.Canceled` before the generator could commit it.
- Pre-invocation cancellation remains enforced; `List.Generate` checks the host context after committing callback results. Outside this scoped generator callback, ordinary cancellation behavior is unchanged.
- This closes a correctness gap discovered during integration review. Compatibility estimate remains approximately 38% (33–43%, low confidence); no feature-completion credit is inferred.


### P10-539 CI follow-up

- Workflow run `47813685437` for the preceding P10-539 test/documentation commit failed in all five jobs. A rerun of failed jobs (attempt 2) also failed in all five jobs.
- Both attempts returned empty job-step lists; job-log downloads returned `BlobNotFound`, and the run exposed no artifacts. This indicates the jobs did not provide actionable execution diagnostics; the exact infrastructure or workflow failure cause remains unknown.
- Do not interpret this as a source-test failure or as a passing validation. Exact-HEAD formatting, unit tests, race, vet, and fuzz campaigns remain unverified.


## 2026-12-07 P10-540 — Callback cancellation lifecycle tests

- Added regression coverage for ordinary versus scoped cancellation semantics across NativeFunction and interpreted Closure invocation.
- Added typed callback result tests, deferral cleanup assertions for success/error/panic, and idempotent cleanup coverage.
- This is correctness and regression coverage only; whole-project M compatibility estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD Go validation and CI remain pending.


### P10-540 CI note

Workflow `47815691238` failed in all five jobs; the API exposed no job steps or logs. The failure cause remains unknown. This is not evidence that the new tests failed, nor evidence that they passed. Exact-HEAD local Go validation remains outstanding.


- A subsequent workflow run on the latest P10-540 test commit, `47815846562`, also failed in all five jobs (Unit tests, Pinned Unicode table validation, Static analysis and race detector, Runner and artifact smoke test, Lexer/parser fuzz campaigns). The job API again returned no actionable step output. This reinforces that CI is currently non-diagnostic; it does not establish whether source tests pass or fail.


### P10-540 validation-boundary refinement

- Added typed-result mismatch regressions to ensure scoped cancellation deferral does not mask Native or Closure return-type violations.
- Compatibility estimate unchanged; Go tests and race/vet remain unverified.


- Workflow run `47816132834` for the latest typed-validation regression commit also failed in all five jobs (unit tests, pinned Unicode validation, static analysis/race, runner/artifact smoke, lexer/parser fuzz). Job records contain no actionable step output; the cause remains undetermined. Local Go validation has not been performed, so source correctness is not yet established.


- P10-541 callback-scope isolation follow-up: nested post-cancellation scopes now have explicit restoration/idempotence regression coverage, and callback-error precedence is tested when cancellation occurs in the same callback. This is runtime reliability coverage, not a broad M compatibility milestone. The whole-project estimate remains approximately 38% (plausible range 33–43%, low confidence); exact-HEAD validation remains unverified.


- P10-542 callback-scope concurrency follow-up: added concurrent repeated restoration coverage across 32 independent deferral handles on one EvaluationContext, with post-restoration count and cancellation-boundary assertions. This tests restore synchronization only and does not imply general concurrent evaluation support. Overall project estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation remains unverified.


- P10-543 List.Generate waiter cancellation isolation: added a bounded integration regression proving that canceling one consumer blocked behind an in-flight producer wakes only that waiter, while the producer can finish and publish its item for subsequent consumers. This locks down existing behavior; no production change was required. Overall project estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation remains unverified.

- P10-544: added a second cancellation-handoff regression. It covers cancellation of the active producer (not merely a waiting consumer) while an independent waiter is blocked, and checks that the waiter takes over without repeating the committed initial callback. Validation remains pending.

- P10-545: expanded List.Generate cancellation coverage to multiple simultaneous waiters with independent host contexts. Two canceled waiters must wake independently while a third live waiter receives the same published item. Validation remains pending.

- P10-545 validation note: GitHub Actions run `47818509461` and its failed-job retry both report all five jobs failed, including runner smoke; no steps or downloadable logs are exposed (`BlobNotFound`). Root cause is therefore unknown and cannot be attributed to source changes. CI is currently failed/unexplained; local Go commands have not been run.

- P10-546: implemented `List.Accumulate` as a source-order fold over the context-aware list iterator. Added numeric, text, empty-list, list-state, generated-source, argument/error, and row-budget coverage. Standard library version advanced to 84; test and CI validation remain pending.

- P10-546 CI observation: exact-HEAD run `47819895695` completed in about four seconds with all five jobs failed, including the runner-only smoke test. Job logs are not available, so this remains an unexplained Actions/runner failure rather than an attributable source test result. No local Go test, race, or vet run is claimed.

- Latest exact-HEAD CI run `47820326378` (HEAD `fb5549f6e9d5d7a882b94309bb85fa5f3179650b`) completed in about four seconds with all five jobs failed, including runner smoke. No job logs are available. CI remains an infrastructure-level unexplained failure; local tests/race/vet have not been executed.


## 2026-12-07 P10-551 — List membership equation criteria

- Added optional equation criteria to `List.Contains`, `List.ContainsAll`, and `List.ContainsAny`, covering structural equality, key selectors, custom three-way comparers, and selector/comparer pairs.
- Added M-source coverage for matching, short-circuiting, callback failures, invalid criteria, invalid comparer results, and optional-argument metadata. Standard-library version advanced from 86 to 88.
- This is a bounded standard-library compatibility increment. Keep the conservative whole-project estimate at approximately 38% (33–43%, low confidence); API additions do not justify a broad completion increase.
- Exact-HEAD formatting, compilation, focused/full tests, race, vet, and CI remain unverified. No passing result is claimed.


## P10-552 — List.PositionOf equation criteria

- Extended `List.PositionOf(list, value)` with an optional `equationCriteria` argument, sharing the List membership criteria model: structural equality, unary key selectors, binary three-way comparers, and selector/comparer pairs.
- Kept source traversal iterator-backed and short-circuiting at the first match; preserves zero-based index and `-1` for no match, propagates callback/comparer/cancellation failures, and closes the iterator on all return paths.
- Added M-source regression coverage for built-in ordinal-ignore-case comparer, selector, selector/comparer pair, custom comparer, default behavior, missing values, and invalid criteria.
- Advanced `StandardLibraryVersion` from 88 to 89.
- Exact-HEAD gofmt, focused/full tests, race, vet, and CI are not yet verified; no passing result is claimed.


## P10-552 compatibility correction

- Corrected the initial implementation to the documented four-parameter signature: `list`, `value`, optional `occurrence`, optional `equationCriteria`. The occurrence values are `First=0`, `Last=1`, and `All=2`; omitted/null defaults to First.
- `Occurrence.All` returns all matching zero-based positions; no match returns -1. The fourth argument accepts the equation-criteria forms, including logical custom equality predicates and numeric three-way comparers.
- See `docs/P10-552.md` for the corrected contract. Exact-HEAD formatting and tests remain unverified.


## P10-553 — List.PositionOfAny

- Added `List.PositionOfAny(list, values, optional occurrence, optional equationCriteria)` with First/Last/All modes and the same key-selector/comparer criteria model as `List.PositionOf`.
- Traverses the source once in source order; materializes the requested-values list once; each source item is emitted at most once even if it matches multiple requested values. Returns -1 when no match is found, including `Occurrence.All`.
- Supports logical custom equality predicates and numeric three-way comparers, checks cancellation, reserves output budget for All results, and closes the source iterator on every exit path.
- Added M-source regression tests for default/empty inputs, all occurrence modes, case-insensitive comparer, key selector, custom comparer, and invalid arguments. `StandardLibraryVersion` advanced from 89 to 90.
- Exact-HEAD gofmt, focused/full tests, race, vet, and GitHub Actions remain unverified; no passing result is claimed.

## P10-554 — Shared equation-criteria comparison executor

- Extracted the repeated key-selector, comparer invocation, structural equality, and cancellation checks into `listValuesEqualWithCriteria`.
- `List.PositionOf` and `List.PositionOfAny` now share the same comparison path, including logical equality predicates and numeric three-way comparers.
- `List.Contains`, `List.ContainsAll`, and `List.ContainsAny` also use the shared helper but explicitly retain their existing three-way comparer contract; this refactor does not broaden their accepted comparer result types.
- Added regression coverage for PositionOfAny logical predicates and selector/comparer pairs.
- This is an internal refactor and does not change the standard-library inventory version (90).
- Exact-HEAD gofmt, focused/full tests, race, vet, and GitHub Actions remain unverified.

## P10-555 — PositionOfAny key preparation

- Split equation criteria execution into key selection and prepared-key comparison primitives.
- `List.PositionOfAny` now evaluates the unary key selector once per requested value and once per visited source value, rather than once for every source/target pair.
- Comparer calls remain pairwise and preserve First short-circuit behavior.
- Added a direct regression test asserting selector invocation count (two target keys plus three visited source keys).
- No standard-library inventory change; version remains 90.
- Exact-HEAD Go tests and CI remain unverified.

## P10-555 follow-up — Empty target short-circuit

An empty `values` list now returns -1 before opening or forcing the source iterator. This preserves the result while avoiding needless work and preventing irrelevant deferred source errors. A lazy-source regression test asserts zero generator calls.

## P10-556 — Shared occurrence scanner

- Extracted occurrence validation and source iterator scanning into shared helpers used by both Position APIs.
- Centralized First short-circuit, Last tracking, All output collection, cancellation-aware iterator reads, output-budget charging, and iterator close-error propagation.
- Added cross-API First/Last/All regression coverage and an All-mode output-budget test.
- No public API inventory change; StandardLibraryVersion remains 90.
- Exact-HEAD Go tests and hosted CI are not verified.


## P10-557 — Table.ExpandListColumn cancellation handoff

- Added a cancellation check immediately after the upstream table iterator yields an outer row. The row is first retained in the expansion iterator, then cancellation is returned before list initialization, item reads, or output-row construction.
- This preserves the single-consumer cursor invariant: a source read that completes concurrently with consumer cancellation is neither lost nor repeated; a fresh evaluation context can resume expansion from the retained row.
- Added a focused regression covering cancellation during the source-row read, subsequent two-item resumption, exactly-once upstream advancement, and exactly-once close.
- This is a narrow runtime reliability fix; it does not increase the M language compatibility estimate or standard-library inventory version (90).
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.

## P10-558 — Table.ExpandTableColumn cancellation handoff

- Added explicit cancellation boundaries after successful outer-row and nested-row reads in Table.ExpandTableColumn.
- Both cursor results are committed to iterator-owned pending state before cancellation is surfaced. A fresh EvaluationContext resumes from the retained row rather than rereading or skipping the upstream item.
- Added separate outer-source and nested-source regressions. Each cancels from inside a successful Next, verifies the corresponding pending row is retained, resumes with a fresh context, and asserts exactly-once source advancement and cleanup.
- This aligns the table-expansion iterator with the pending-row handoff contract established for Table.ExpandListColumn in P10-557. It does not change M compatibility or standard-library inventory version (90).
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI remain unverified. No passing result is claimed.

### P10-558 CI observation

- Exact-HEAD workflow run 47881915741 failed in all five jobs. A failed-job rerun (attempt 2) also failed in all five jobs; every job again exposed zero execution steps. The run therefore remains non-diagnostic and does not establish whether the Go source or tests pass. No validation success is claimed.

## P10-560 — Table.ExpandRecordColumn cancellation handoff regression

- Added an end-to-end regression through the real ExpandRecordColumn lazy-table pipeline. The upstream source iterator successfully yields its outer row while canceling the consumer context.
- The test requires the first read to surface context cancellation, then resumes with a fresh EvaluationContext and verifies the selected record field is emitted without rereading the source row.
- The test also asserts exactly-once source advancement and exactly-once iterator cleanup. ExpandRecordColumn already uses the shared transformTableIterator, whose pending-row and post-transform publication checks provide the implementation contract; this task adds coverage rather than duplicating that state machine.
- This does not change M compatibility or the standard-library inventory version (90). Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified.


## P10-561 — ExpandTableColumn field-evaluation and nested-open cancellation boundaries

- Added a cancellation checkpoint immediately after evaluating the outer row's nested-table field. If a lazy field thunk cancels the consumer while returning a value, the iterator retains the outer row and does not discard optional/null state or open the nested iterator in that canceled turn.
- Added a cancellation checkpoint after a nested iterator is successfully opened and its ownership is committed to the ExpandTableColumn iterator. Cancellation during the factory therefore returns without advancing the nested cursor, while explicit Close still owns and releases both iterators.
- Added regressions for cancellation from a lazy outer-field thunk and cancellation inside the nested iterator factory. Both resume with a fresh EvaluationContext and assert no duplicate outer read/open, correct output, and exactly-once cleanup.
- This closes two cancellation gaps beyond the earlier Next-yield boundaries; it does not change the M compatibility estimate or standard-library inventory version (90).
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-562 — Consistent cancellation checkpoints during Expand field evaluation

- Table.ExpandListColumn now checks cancellation immediately after evaluating its lazy list-column field. The source row remains pending and list initialization is deferred until a fresh EvaluationContext is supplied.
- Table.ExpandRecordColumn now checks cancellation after resolving the record-valued source, after each selected nested field, and after each pass-through field. A lazy field thunk that cancels the consumer stops the current transformation before later fields are evaluated; the shared transform iterator retains the source row for retry.
- Added regressions proving that list expansion resumes without rereading its source, and record expansion does not evaluate later selected fields after cancellation but completes them on retry.
- Together with P10-561, ExpandListColumn, ExpandRecordColumn, and ExpandTableColumn now have explicit cancellation boundaries around source acquisition, lazy field evaluation, and (for nested-table expansion) iterator opening and row publication.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-563 — TransformRows cancellation-safe row and result handoff

- Added a cancellation checkpoint after the source iterator is opened and after a source row is acquired. If a factory or source cancels the consumer while returning a usable cursor/row, TransformRows retains ownership and defers cursor advancement, row charging, and callback execution until a fresh context is used.
- Added a pending-result slot. If the user transform callback successfully returns a value while canceling the consumer, TransformRows retains that completed result and publishes it on retry without invoking user code a second time.
- Added regressions for source-yield cancellation and callback-success-plus-cancellation. They assert that the callback is not started under an already canceled context and that a completed callback result is not replayed.
- This aligns the memoized TransformRows generator more closely with the table transform iterator's pending-row/pending-result contract.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-564 — TransformColumns field-snapshot cancellation boundary

- Added a cancellation checkpoint immediately after `FieldsWithContext` completes and the materialized field slice is committed to iterator state.
- This covers the final lazy field thunk successfully returning while canceling the consumer: the iterator retains the completed field snapshot, returns cancellation before invoking any column transform, and resumes from that snapshot under a fresh context.
- Added a regression asserting the lazy field thunk runs once, no transform callback runs in the canceled turn, and retry transforms/publishes the row exactly once.
- Existing per-cell progress and pending-result handling remain unchanged.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-565 — MatchingRows comparer-result cancellation handoff

- The matching-row iterator now checks host cancellation immediately after acquiring and retaining a source row, before starting comparison work.
- After a rule comparison returns successfully, it commits the rule cursor and match decision before checking cancellation. A successful comparer that cancels its caller therefore does not run again when the iterator resumes with a fresh evaluation context.
- A committed match is retained across the cancellation boundary. ReplaceMatchingRows can publish the corresponding replacement on retry; RemoveMatchingRows can discard the matched source row without replaying the comparer.
- Added a regression for a two-argument equationCriteria comparer that returns true while canceling the caller; retry publishes the replacement and the comparer invocation count remains one.
- This change covers the comparer callback's completed-result boundary. Stateful progress inside a multi-stage unary key-selector comparison and detailed lazy-field substeps remain separate audit targets.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-566 — Unary matching key-selector staged resume

- Extended matching-row iterator state to retain the source-row key and lookup-row key independently for one-argument `equationCriteria` selectors.
- A successful source-key selector that cancels the caller is now committed before returning cancellation. A fresh-context retry proceeds to the lookup-key selector instead of invoking the source selector again.
- The lookup-key selector has the same independent commit boundary. Once both keys exist, equality is evaluated and the rule decision is committed by the existing match-result checkpoint.
- Added a regression test that cancels from the first selector call and verifies the resumed operation invokes exactly one selector for each row and produces the replacement.
- The iterator Close path clears both staged keys and their presence flags.
- Multi-field non-function equality still needs finer-grained checkpoints around lazy field materialization and value comparison; this increment does not claim that entire path is cancellation-resumable.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-567 — Multi-column matching comparison resume

- Replaced the one-shot multi-column equality path in the matching-row iterator with staged field comparison state.
- The iterator now retains the current column index and independently materialized left/right field values. If a lazy field thunk succeeds while canceling the caller, the value is kept and the retry continues at the next unfinished stage rather than forcing the thunk again.
- Successful field comparisons commit the column cursor before the cancellation checkpoint. A mismatch is retained as a completed rule decision, so a cancellation at that boundary does not restart the mismatching field.
- Close clears the staged field values, key-selector values, and their presence flags.
- Added a two-column replacement regression where the second source field thunk cancels after returning. The retry must publish the replacement without re-evaluating either source field.
- Equality internals for nested composite values may still require a deeper audit if their own comparison traversals invoke cancellable lazy work; this increment covers top-level selected-column staging.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-568 — Nested composite equality traversal resume

- Matching-row comparison now owns a `valueEqualityState` for the active selected-column pair. The traversal stack therefore survives cancellation or traversal-budget exhaustion inside nested Lists, Records, Tables, and Error reasons instead of restarting through `valuesEqualWithContext`.
- The same resumable equality state is used for the two staged keys produced by a unary `equationCriteria` selector.
- A completed equality state is cleared only after it returns a result; interrupted traversal remains attached to the current column/key pair. The existing column cursor and rule-decision checkpoints then commit the completed result.
- Added a nested-list regression with two lazy child lists. The second child cancels after yielding; retry resumes the equality traversal and does not re-force the first child.
- Exact-HEAD gofmt, focused/full tests, race, vet, and hosted CI have not been verified. No passing result is claimed.


## P10-664 — Explicit matching criteria preserve lazy lookup fields

- `prepareMatchingRowRules` now enumerates lookup fields only for default/null criteria. Explicit text/list criteria validate only their selected fields, preserving lazy demand and preventing unrelated lookup-field errors.
- Added direct runtime regression coverage for both `Table.RemoveMatchingRows` and `Table.ReplaceMatchingRows`.
- This is a semantic/laziness correction within the existing Table compatibility surface; it does not materially change the whole-project completion estimate.
- Local Go validation and exact-HEAD CI remain unverified; no passing result is claimed.


## P10-665 — Matching-row rule storage budget admission

The matching-row preparation path now reserves the retained rule-vector backing storage before allocating it. The charge uses `unsafe.Sizeof(matchingRowRule{})` with checked multiplication, and the new regression verifies rejection one byte below the required capacity and success at the exact boundary. This closes one specific retained-allocation gap; per-rule field-name copies and criterion-list materialization remain separate audit items. No overall M compatibility percentage increase is claimed. Exact-HEAD validation remains unverified.


## P10-666 — Matching-row criteria and fallback snapshot accounting

The matching-row preparation path now shares normalized explicit comparison columns across all rules, budgets list conversion staging and column-name storage, and pre-reserves default-criteria field snapshots before forcing lazy records. Avoidable fallback copies and the duplicate-check map were removed. Added exact-budget coverage for text criteria, list criteria, and fallback field admission. This closes specific preparation-time allocation gaps; it does not claim complete accounting for every allocation inside the source values or textList. Overall capability estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


## P10-667 — Bounded replacement-pair inspection

`Table.ReplaceMatchingRows` now inspects each pair with indexed reads rather than materializing its entire list. It reads the old row, replacement row, and at most one trailing item to prove exact pair cardinality. Dynamic `List.Generate` tests cover a valid pair and an overlong list with bounded callback demand. This removes one intermediate allocation per replacement and avoids forcing an arbitrarily long replacement pair. Outer rule-list materialization remains a separate API boundary. Overall capability estimate is unchanged at approximately 38% (33–43%, low confidence); validation remains pending.


## P10-668 — Incremental MatchingRows rule preparation

The standard-library matching-row functions now feed their input list directly into an iterator-backed preparation path. This avoids building a second complete `[]Value` snapshot before constructing the retained rule vector. Known-length lists reserve exact rule capacity; dynamic lists grow with pre-reserved backing storage. Added tests cover generated input and early termination at the shared row budget. This is an incremental improvement: rule objects are still retained because the matching operation needs them while scanning source rows. Validation remains pending; no test pass is claimed.


## P10-669 — Replacement normalization input budgeting

Added a pre-allocation reservation for the one-element `[]Value` passed into replacement-row normalization. A boundary test verifies that an insufficient byte budget rejects the operation before the normalization constructor is invoked. This closes one explicit temporary-slice gap; it does not imply all allocations inside table normalization are newly covered. Validation remains pending.


## P10-670 — Reserve dynamic rule capacity before list demand

Dynamic MatchingRows rule storage is now reserved before requesting the next list entry. This ensures a byte-budget failure does not first invoke a lazy list generator or consume its row budget. An explicit cancellation check also prevents allocating the next capacity for an already-cancelled operation. Regression tests cover both initial reservation and geometric-growth boundaries. Local validation remains pending.


## P10-671 — Budget List.Buffer backing-array growth

List.Buffer now reserves each replacement backing array before growing its output slice, in addition to its existing per-item byte charge. Growth follows the runtime's shared budgeted-slice policy: the full new backing array is charged while the previous array remains live during copying. Regression tests cover exact one-item admission, rejection when the logical item charge does not fit after the backing allocation, and the 1-to-2 capacity replacement boundary. Overall capability estimate remains approximately 38% (33–43%, low confidence); this is a memory-accounting correction, not a broad compatibility milestone. Local validation remains pending.


P10-671 validation note: the push-triggered Actions run for implementation commit 95ad83e7df0dc8b877a311b890b13ce130f89f7f failed in all five jobs with empty step lists. This is a runner/setup-level, non-diagnostic failure; no test pass or runtime failure is inferred. Local Go validation remains pending.


## P10-672 — Validate List range arguments before forcing elements

List.InsertRange, List.RemoveRange, and List.ReplaceRange now validate their scalar index/count arguments before materializing the source list. Invalid scalar arguments therefore fail without forcing a lazy/generated source or consuming its producer state. Added a regression matrix using generated lists and verifies zero source callbacks for malformed index/count values. This is an evaluation-order and lazy-demand correctness improvement, not a broad M compatibility milestone. Keep the overall estimate at approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


## P10-673 — Validate List.Split page size before source materialization

List.Split now validates that pageSize is an integer greater than zero before materializing its input list. Invalid page sizes no longer force generated source items or trigger producer side effects. Added regressions for non-integer and zero page sizes, both asserting zero source-generator calls. This extends the List eager-materializer evaluation-order audit; no broad compatibility percentage increase is claimed. Overall estimate remains approximately 38% (33–43%, low confidence); exact-HEAD validation pending.


P10-673 validation note: Actions run 47898235447 for HEAD f59b3745ce3d8f0c02ae996907caa7102c71b9d8 failed across five jobs with no step summaries. This is non-diagnostic; local Go validation is still pending and no pass is claimed.


## P10-674 — Verify List.Split output-buffer budget boundaries

Added exact-budget regression coverage for List.Split's complete published output: three inner page slots plus two outer page-list slots. A budget one byte below that total must fail with ErrEvaluationByteLimit without charging any output slots. The test also verifies the 2+1 page partition. The implementation already reserves the combined page and outer slots before allocating buffers; this stage locks that invariant down with boundary tests. Overall compatibility estimate remains approximately 38% (33–43%, low confidence); no broad feature-coverage increase is claimed.


P10-674 validation note: Actions run 47898963814 failed in all five jobs with no step summaries. This is non-diagnostic; local Go validation remains pending and no pass is claimed.


## P10-675 — List range output budget boundaries

Added exact-budget and one-byte-under tests for List.InsertRange, List.RemoveRange, and List.ReplaceRange. The test matrix checks output values, exact Value-slot accounting (3, 2, and 4 slots respectively), and zero retained output bytes when reservation is rejected. Runtime behavior was already correctly ordered, so this is regression coverage rather than a semantic change. Overall M compatibility estimate remains approximately 38% (33–43%, low confidence).


## P10-1187 — Preserve accuracy lineage when the frontier does not prune

The Join-order DP frontier's all-fit fast path now preserves each selected candidate's existing heuristic flag. Frontier retention is not an approximation when all candidates fit within the limit; only the bounded/pruning path marks retained candidates heuristic. Added regression coverage for exact and pre-existing heuristic states, duplicate-signature representative selection, and baseline reservation on/off. Source, tests, and task note are committed. Go tests have not been executed in this environment; no passing result is claimed.


## P10-1188 — Align randomized frontier oracle with all-fit accuracy lineage

Updated the randomized sorted-reference oracle to preserve candidate accuracy lineage when the raw candidate slice fits within the frontier limit. Baseline reservation and heuristic marking remain part of the bounded/pruning case only. The production implementation is unchanged; this corrects stale test expectations and ensures randomized coverage includes the all-fit boundary. Tests have not been executed in this environment.


## P10-1189 — Expand randomized Frontier lineage coverage

Expanded randomized sorted-reference differential coverage to include both pre-existing exact and heuristic candidates, plus bounded, exact-fit, and over-capacity frontier limits. The generated states continue to include duplicate signatures and differing feedback/path lineage. The oracle checks preservation of the selected representative's accuracy flag when all candidates fit, and heuristic marking plus baseline reservation when pruning is required. Production code unchanged. Tests have not been run in this environment. Details: `docs/P10-1189.md`.


## P10-1190 — Stress canonical Join state signatures

Added 100-round deterministic randomized map-insertion-order coverage for canonical Join DP signatures using delimiter-rich keys and exact-frequency values, plus allocation benchmarks across singleton and multi-entry distribution shapes. This strengthens signature stability guarantees and establishes comparable allocation profiles for future optimization. Tests and benchmarks have not yet been executed locally; push-triggered CI status is checked separately. Details: `docs/P10-1190.md`.


## P10-1191 — Reuse Join DP transition scratch buffers

Reused candidate predicate-index and residual-selectivity-factor scratch slices across sequential Join DP transitions, eliminating two recurring temporary-slice allocations per candidate expansion without retaining scratch storage in DP states or public plans. Existing chain/topology benchmarks cover 8, 10, and 12 relations, but no performance claim is made until they execute. CI investigation: five push jobs fail before exposing any steps; the Jobs API has no step records and log download returns 404 BlobNotFound, so the cause remains unresolved. Local Go tests and benchmarks were not run. Details: `docs/P10-1191.md`.


## P10-1192 — Precompute Join predicate ranking keys

Changed connecting-predicate ordering to compute each predicate's estimated denominator and formatted tie-break identity once, then sort the prepared records. This preserves the prior ascending denominator/identity order while removing repeated string construction from the O(N log N) sort comparator. The rank records use a per-optimization reusable scratch slice. Existing 8/10/12-relation star and sparse topology benchmarks cover the intended workload. Tests/benchmarks have not been run locally; no measured speedup is claimed. Details: `docs/P10-1192.md`.


## P10-1193 — Lazy exact-frequency map allocation

Changed Join DP singleton initialization and candidate transitions to leave `valueFrequency` nil unless a complete exact value-frequency distribution is available or produced. This avoids allocating an empty outer map on ordinary states. Exact-distribution transitions still own their outer map and share only the immutable cloned bucket map between equivalent key identities. Added a regression test proving nil and empty statistics maps have identical state signatures, and adjusted the no-distribution signature benchmark to use nil. Tests/benchmarks have not been run locally; no measured improvement is claimed. Details: `docs/P10-1193.md`.


## P10-1194 — Copy-on-write Join DP statistics maps

Changed `distinct` and `maxFrequency` propagation to share immutable parent maps until a value actually changes. The first real mutation clones the map; subsequent writes remain branch-local. Untouched branches reuse the parent map directly. Added focused tests for unchanged-write sharing, branch isolation, new-key insertion, and fallback lookup. This preserves the existing flat-map state/signature representation and does not introduce overlay chains. Tests/benchmarks have not been run locally; no measured allocation reduction is claimed. Details: `docs/P10-1194.md`.


## P10-1195 — Reusable Join DP signature workspace

Introduced an optimizer-local `joinOrderSignatureWorkspace` that reuses distinct-key, value-distribution-key, and bucket-value sorting slices across singleton and candidate-state signatures. The optimizer also reuses the sorted signature-key slice across subset frontiers, and the standalone Frontier-ranking helper reuses a workspace across each candidate batch. Signatures are still returned as independent strings, and workspace buffers remain local to one optimizer invocation. Added randomized insertion-order coverage with repeated workspace reuse, mixed-shape workspace regression coverage, a workspace allocation benchmark, and eager-clone/COW unchanged-write/first-mutation benchmarks. Existing 8/10/12-relation star and sparse topology benchmarks already cover the requested shapes. Tests and benchmarks have not been run locally; no measured performance claim is made. Details: `docs/P10-1195.md`.


## P10-1196 — Builder-based Join DP signature encoding

Replaced the temporary byte-slice-plus-string conversion in canonical Join DP signatures with a pre-sized `strings.Builder`. Added stack-buffer uint64 decimal writing to avoid temporary formatted strings. The builder is local to each signature call and is not modified after `String()`, while the optimizer-local workspace continues reusing sorted-key slices. Added uint64 boundary tests and an explicit canonical-encoding compatibility test; existing randomized map-order/workspace-reuse tests and allocation benchmarks continue to cover the path. Textual signature format and Frontier de-duplication semantics are preserved. Go tests and benchmarks have not been run locally; no measured allocation or latency claim is made. Details: `docs/P10-1196.md`.


## P10-1197 — Skip singleton Join signature sorting scratch

Changed Join DP signature workspace sizing so the reusable bucket-value sorting slice is allocated only when at least one exact value-frequency bucket contains multiple entries. Singleton buckets already use direct encoding and do not need sorting scratch. Added regression coverage for the no-allocation singleton path and the subsequent multi-value path, including canonical-signature parity. The signature format and workspace ownership are unchanged. Go tests and benchmarks have not been executed in this environment; no measured allocation or latency improvement is claimed. Details: `docs/P10-1197.md`.


## P10-1198 — Clear retained Join signature scratch references

Join signature workspaces now clear the full backing arrays of their reusable key and value sorting slices after encoding, then retain the zero-length slices for capacity reuse. This prevents strings from prior candidate states remaining reachable through unused tail slots after large-to-small workspace reuse. The signature output is already materialized as an independent string before scratch cleanup, so canonical encoding and caller ownership are unchanged. Added a regression test that exercises large-to-small reuse and inspects the complete backing arrays. Tests and benchmarks have not been run locally; no measured performance claim is made. Details: `docs/P10-1198.md`.


## P10-1199 — Clear only populated Join signature scratch prefixes

Reduced per-signature scratch cleanup work. The previous call clears each entire backing array, so every invocation begins with a clean buffer. During the current invocation only the populated prefixes can acquire references. The workspace now clears the exact populated prefixes for distinct keys and value-distribution keys, and clears the maximum bucket-value prefix used during the invocation (not merely the final bucket's length, because a later smaller bucket can follow a larger one). This preserves the full-backing-array cleanliness invariant while avoiding a scan over unused capacity. Added a regression test with oversized preallocated buffers and mixed large/singleton bucket distributions; it checks complete backing-array cleanliness and capacity retention. Tests and benchmarks have not been run; no measured speedup is claimed. Details: `docs/P10-1199.md`.


## P10-1200 — High-cardinality Join DP frontier reference and benchmarks

Added a deterministic randomized differential test for bounded Join DP frontier retention. The reference implementation deduplicates by signature, ranks all unique representatives, applies the Top-K limit, and reserves the cheapest non-feedback lineage; the production heap implementation must return the same states and heuristic markings. Added allocation-reporting benchmarks at 256 unique candidates, 1,024 mixed candidates, and 4,096 duplicate-heavy candidates. This expands coverage of the frontier's high-cardinality and duplicate-heavy behavior without changing planner semantics. Tests and benchmarks have not yet been run in this environment.


## P10-1201 — Compare Join frontier relation orders in one pass

The ranked-frontier comparator previously called the lexicographic predicate twice for equal or ordered relation prefixes: once in each direction to distinguish less-than from equality. Replaced that pair with a three-way comparator that scans the common prefix once and then resolves strict-prefix ordering by length. The frontier heap and final sort now share this single-pass comparison path; the existing boolean helper delegates to it so other planner call sites retain identical ordering semantics. Added 5,000 deterministic randomized comparisons against the prior two-direction reference plus explicit strict-prefix checks. This is an algorithmic reduction in comparison work; benchmark results are not yet available and no measured speedup is claimed.


## P10-1202 — Cache best representatives for discarded Join frontier signatures

The bounded Join DP frontier now remembers the best representative for signatures currently outside the Top-K heap. Repeated equal or worse candidates for those signatures are skipped without re-comparing against the heap root. If a later path improves a discarded signature enough to enter the frontier, it is promoted and the displaced heap root is recorded. Retained signatures continue to use the existing indexed-heap update path, and the cheapest non-feedback baseline is still tracked across every input candidate. Added a sorted-reference differential test covering rejected duplicates, a later improving duplicate, eviction, and baseline reservation, plus allocation benchmarks with 4/16/64 repeated copies across 1,024 signatures. Tests and benchmarks have not been run in this environment.


## P10-1203 — Bound discarded Join frontier signature cache

The rejected-signature memo introduced in P10-1202 is now bounded by a FIFO window sized to four times the frontier capacity, with a floor of 64 and a ceiling of 4,096 entries. This prevents high-cardinality inputs from retaining an additional entry for every rejected signature while preserving recent duplicate suppression. Cache eviction affects only memoization: a forgotten signature is re-evaluated against the authoritative heap, so Top-K correctness and baseline reservation do not depend on cache residency. Added randomized sorted-reference differential coverage with 1,800 candidates per iteration and enough distinct signatures to force cache eviction, plus high-cardinality allocation benchmarks at 512, 4,096, and 16,384 unique signatures. Go tests and benchmarks have not been run in this environment.


## P10-1204 — Reduce sparse Join discard-cache allocation

P10-1203 bounded the discarded-signature memo but still reserved the full configured capacity on its first insertion. This iteration changes both the memo map and FIFO key slice to start with capacity 8 and grow on demand up to the existing bound. A workload that rejects only one or a few distinct signatures no longer eagerly reserves the entire cache window. Added allocation-reporting benchmarks for 1, 8, 64, and 512 distinct rejected signatures, each repeated four times. Existing randomized sorted-reference differential coverage continues to exercise bounded-cache eviction semantics. No Go test or benchmark execution is claimed.


## P10-1205 — Generate Join frontier signatures on demand

The state-based frontier wrapper previously materialized a second slice of ranked candidates, duplicating one struct per candidate while retaining the original candidate slice. The frontier core now accepts an indexed candidate provider. The state-based path computes each signature only when the core consumes that candidate, eliminating the full-size intermediate ranked slice; the already-ranked path remains available and shares the same core algorithm. Added randomized equivalence coverage between both paths and allocation-reporting benchmarks comparing generated and pre-ranked inputs at 256, 1,024, and 4,096 candidates. Go tests and benchmarks have not been run in this environment.


## P10-1206 — Remove per-call candidate-provider closures

Refined the P10-1205 on-demand candidate path to use a small source descriptor with direct indexed access instead of passing capturing closures into the frontier core. The descriptor supports both state-backed candidates (signature generated on access) and already-ranked candidates (direct slice access). This avoids introducing a closure allocation as a side effect of eliminating the full intermediate ranked slice. The P10-1205 differential test and generated-vs-ranked allocation benchmark cover both paths. No Go test or benchmark execution is claimed.


## P10-1207 — Pass Join frontier candidate source by value

The candidate-source descriptor introduced in P10-1206 contains only slice headers and a workspace pointer. It is now passed to the shared frontier core by value, and its accessors use value receivers. This removes the explicit descriptor pointer allocation pattern (`&joinOrderFrontierCandidateSource{...}`) while preserving on-demand signature generation and direct ranked-slice access. Whether this changes actual heap allocations depends on compiler escape analysis and must be verified with the existing allocation benchmarks; no measured result is claimed.


## P10-1210 — Join optimizer predicate-order invariance

Added a metamorphic regression that rotates a dense nine-relation predicate set through every non-zero cyclic shift. It verifies that caller predicate ordering does not change the selected relation order, estimated rows, estimated NDV, work, or heuristic marker. Caller-relative predicate evidence indexes are intentionally excluded because their values are defined by each input slice. This adds planner determinism coverage without changing runtime behavior. Go tests and benchmarks have not been run in this environment; exact-HEAD CI remains required. Details: `docs/P10-1210.md`.


## P10-1211 — Join optimizer relation-index permutation invariance

Added a metamorphic regression that permutes the eight-relation dense graph's Relations slice and consistently remaps predicate endpoints. The resulting plan is translated back to original relation identities and compared with the baseline for logical order, per-step row/NDV/skew estimates, estimated work, and heuristic marker across four deterministic permutations. This complements P10-1210 predicate-input ordering coverage and guards against accidental dependence on caller-local integer indexes. The regression exposed an actual tie-break dependency: DP state replacement, bounded-frontier ranking, and final plan selection now use ranks derived from unique relation names; predicate tie identities likewise use relation names. Go tests and benchmarks have not been run in this environment; exact-HEAD CI remains required. Details: `docs/P10-1211.md`.


## P10-1212 — Stable-rank Top-K frontier verification

Added focused regression coverage for stable-rank Top-K retention. A 96-candidate equal-cost fixture deliberately places caller-local indexes out of stable-name order and checks the retained frontier against a complete sorted reference, including signature membership and heuristic lineage. A second test verifies equivalent logical relation sequences compare identically across index namespaces. No production code changed. Tests have not been executed in this environment; exact-HEAD Go validation remains required. Details: `docs/P10-1212.md`.


## P10-1213 — Cardinality-aware frontier reservation

The optimizer's bounded frontier previously ranked candidates by accumulated work alone. This can discard a prefix with fewer intermediate rows even when that prefix would be substantially cheaper to extend. Added a cardinality-aware retention wrapper that reserves the minimum-row candidate while preserving the existing work-ranked Top-K; feedback mode also protects the cheapest non-feedback baseline. Added two focused regression tests. No public API or dependency change. Validation remains pending because Go execution is unavailable in this environment. Details: `docs/P10-1213.md`.


## P10-1214 — Conservative Pareto pruning

Added a conservative multi-dimensional Pareto pass to Join DP frontier pruning. It removes only states dominated across accumulated work, intermediate rows, per-key NDV, and maximum bucket frequency, while requiring matching exact distributions and protecting exact-accuracy paths from heuristic replacements. The production pass is skipped when order-specific execution feedback is configured, since future feedback matching depends on the ordered prefix. Incomparable trade-offs remain available to the bounded Top-K stage. Added deterministic regression coverage. No public API or dependency change. Validation remains pending. Details: `docs/P10-1214.md`.


## P10-1215 — Exhaustive Join-order oracle

Added a test-only exhaustive search oracle for connected left-deep join orders in a constrained single-equality-edge model. A nine-relation star exercises a large permutation space and compares the bounded optimizer's result against the exhaustive minimum under the same cardinality estimator. This provides a baseline for measuring future frontier-pruning loss without claiming general exactness across unsupported statistics and feedback modes. Details: `docs/P10-1215.md`.


## P10-1216 — Multi-predicate exhaustive Join oracle

Extended the exhaustive Join-order oracle to cover cyclic graphs where adding one relation activates multiple equality predicates against the current prefix. Added independent predicate ranking, multi-predicate selectivity composition, composite-key handling, and rational residual selectivity, with comparison against the exhaustive optimum. Feedback and exact frequency distributions remain explicitly out of scope pending separately defined oracle semantics. Details: `docs/P10-1216.md`.


## P10-1217 — Join-order oracle quality metrics

Added measurable exhaustive-search diagnostics: complete orders, visited prefixes, legal transitions, bounded-plan cost, absolute regret, and relative regret in basis points. Relative-gap calculations use overflow-safe big-integer arithmetic. These test-only metrics prepare the next stage: adversarial graphs that actually exceed the bounded Frontier and quantify whether pruning loses the exhaustive optimum. Details: `docs/P10-1217.md`.


## P10-1218 — High-NDV continuation reservation

Found a second continuation blind spot in work-ranked Join frontiers: a candidate with equal current rows but much higher NDV on a future join key can be the cheapest continuation while ranking outside the 128-state no-feedback Top-K. The frontier now reserves the highest per-key NDV candidate as well as the smallest-row candidate, retaining the feedback-baseline policy. A 129-state Pareto-incomparable regression captures the issue. End-to-end graph validation and CI remain pending. Details: docs/P10-1218.md.


## P10-1219 — Independent continuation reservations

A review of the new high-NDV reserve found an early-return interaction: if the minimum-row candidate was already in Top-K, the NDV reserve never ran. The helper now applies row and NDV reservations independently and protects the feedback baseline during either replacement. The regression explicitly verifies the early-return case. A full optimizer-graph counterexample and executable validation remain pending. Details: docs/P10-1219.md.

## P10-1220 — Per-key Join frontier continuation reservations

Join DP frontier retention now reserves the highest-NDV continuation independently for each future join-key identity instead of selecting one global maximum that may belong to an unrelated key. The minimum-row candidate and previously selected per-key candidates are protected from later replacements, while the feedback baseline and fixed frontier bound remain intact. Added a regression covering two distinct future keys, an unrelated high-NDV key, and an already-retained minimum-row candidate. Source and tests are committed; Go tests, race, vet, and end-to-end graph validation remain pending. Details: `docs/P10-1220.md`.

## P10-1221 — Deterministic per-key NDV tie-breaking

Added a focused regression proving that equal-NDV candidates for the same future join key are resolved by the existing stable work/order/signature ranking, while the minimum-row continuation remains protected. Production behavior required no additional change because the P10-1220 selector already uses that comparator. The prior workflow's job logs were unavailable from GitHub's log endpoint; the new commit will produce a fresh CI run. Local Go tests and vet remain unverified. Details: `docs/P10-1221.md`.

## P10-1222 — Fair bounded allocation across per-key Join continuations

When the frontier limit cannot accommodate every future-key NDV winner, selection no longer depends on lexical key order. Per-key winners are deduplicated by candidate signature and admitted in stable work/order/signature rank, while minimum-row and feedback-baseline protections remain in force. Added a capacity-constrained regression where a cheaper continuation on a lexically later key must win. The frontier limit remains unchanged. Local Go tests, race, vet, and fresh CI results are not yet verified. Details: `docs/P10-1222.md`.

## P10-1223 — End-to-end Join frontier permutation regression

Added a production-optimizer integration test over a dense ten-relation complete equality graph. The fixture is intended to exceed the legacy per-subset frontier budget, then reruns optimization after reversing relation input order and remapping predicate endpoints. It exercises the dense bounded-search path and asserts that named relation order, estimated work, and the selected plan's heuristic-lineage flag remain identical. The lineage flag is not treated as a proxy for whether any candidate was pruned. This covers DP expansion and frontier retention together, without claiming exhaustive optimality. Local tests, race, vet, and fresh CI remain unverified. Details: `docs/P10-1223.md`.

## P10-1224 — Dense-graph exhaustive regret measurement

Added an eight-relation complete equality graph with 28 predicates. Corrected the complete-order expectation to 8! = 40,320 (the previous 5,040 assertion was an off-by-one-relation error). The independent oracle and production bounded optimizer run on the same fixture; the test logs optimal and bounded work, absolute regret, regret basis points, visited prefixes, legal transitions, and both plans. Added a separate topology cross-check for seven-relation complete, star, and cycle graphs, with expected connected-order counts of 5,040, 1,440, and 224 respectively. Each topology also checks that bounded estimated work does not undercut the oracle. Local tests, race, vet, and CI remain unverified. Details: `docs/P10-1224.md`.

## P10-1225 — Predicate-order invariance for dense Join graphs

Added an eight-relation complete equality graph regression that reverses predicate order and swaps each predicate's left/right endpoints and key names. The production optimizer must return the same named relation order and estimated work. This checks determinism across predicate representation, complementing P10-1223's relation-input permutation test. The earlier GitHub Actions run and its retry both report five failed jobs, but the integration exposes no step logs or details, so the cause is unresolved. Local Go tests, race, and vet remain unverified. Details: `docs/P10-1225.md`.

## P10-1226 — Frontier pruning continuation preservation

Added a focused frontier-level regression with eight distinct candidates and a three-state budget. The strongest NDV candidate for a future equality-join key is intentionally the most expensive candidate, forcing ordinary Top-K to drop it; the production cardinality-reservation path must retain it alongside the minimum-cardinality state. This directly exercises a constrained frontier rather than inferring pruning from heuristic metadata. The prior P10-1225 workflow reported five failed jobs without accessible logs; cause remains unknown. This new change has not yet been validated locally or by CI. Details: `docs/P10-1226.md`.

## P10-1227 — Multi-key continuation reservation priority

Added an eight-candidate, three-slot frontier fixture with four distinct future join-key winners competing for two continuation slots after minimum-cardinality protection. The expected survivors are the minimum-cardinality candidate plus the two highest-priority continuation candidates; the test repeats with reverse key insertion order to ensure map/key iteration cannot affect the selected set. This characterizes deterministic work-first reservation under capacity pressure, not global optimality. Details: `docs/P10-1227.md`. CI/local execution remain unverified; recent Actions runs report five failed jobs without accessible logs.

## P10-1228 — Frontier retention invariance under candidate ordering

Extended the multi-key, capacity-constrained Frontier regression to compare original candidate/key insertion order, reversed key insertion order, and reversed candidate slice order. All three representations must retain the same semantic candidate identities. This checks that candidate generation order and map iteration do not influence which continuation reservations fit. It establishes determinism, not global optimality of work-first ranking; downstream regret still requires a full multi-stage cost comparison. Details: `docs/P10-1228.md`. CI and local Go execution remain unverified; recent Actions runs expose five failed jobs without logs.


## P10-1229 — Join frontier candidate-order permutation stress

Extended the multi-key continuation-reservation regression with 128 deterministic candidate-source permutations. Every permutation must retain the same semantic candidates `[0, 4, 5]`, supplementing the original/reversed source-order and key-insertion-order cases. The local deterministic generator keeps failures reproducible and adds no dependency. This establishes fixture-level candidate-order invariance only; global optimality still requires downstream multi-stage regret analysis. Details: `docs/P10-1229.md`. Go tests, race, vet, and CI remain unverified; current workflow logs are unavailable through the GitHub log endpoint.
## P10-1945 — AddIndexColumn staging reservation rollback

Fixed a second schema-staging cleanup path: Table.AddIndexColumn now joins deferred reservation refund failures into the returned error and preserves failed cleanup ownership for retry. Added rollback and successful-path accounting tests. This is a narrow resource-lifecycle hardening change; whole-project estimate remains **43–53% (central estimate 48%, low confidence)**. No validation pass or broad capability increase is claimed.

## P10-1946 — TransformColumns working-set cleanup propagation

The lazy TransformColumns iterator now surfaces temporary working-set refund errors, suppresses row publication on cleanup failure, and retains the failed owner for retry on the next demand. Regression coverage exercises ledger repair and successful retry while ensuring the callback result is not recomputed. No local test or CI pass is claimed.


P10-1946 close-path hardening: explicit iterator Close now retries any retained failed working-set refund and preserves the owner if the refund still fails. Its error is joined with the underlying iterator close result.

## P10-1947 — Unpublished result invalidation

Table.AddIndexColumn and Table.DuplicateColumn now clear their unpublished result if staging reservation cleanup fails, while retaining the failed reservation token for retry. A direct regression test covers error propagation, result suppression, and successful cleanup retry after ledger repair. This is resource-lifecycle correctness work, not a broad feature-completion milestone. Overall estimate remains **43–53% (central estimate 48%, low confidence)**. No local validation pass is claimed.

## P10-1948 — ReplaceValue argument snapshot

Table.ReplaceValue now snapshots old/new values rather than retaining a mutable caller-owned argument slice in its lazy callback. A regression test covers mutation after lazy operator construction. This improves deterministic lazy evaluation and closure ownership; it does not materially change feature coverage. Keep the overall estimate at **43–53% (central estimate 48%, low confidence)**. No local validation pass is claimed.

## P10-1949 — Schema staging cleanup

Table.RemoveRowsLazyWithContext and Table.Schema now use the shared cleanup-and-invalidate contract. Added RemoveRows staging budget tests. This is resource-lifecycle correctness work, not a feature-coverage milestone. Keep the overall estimate at **43–53% (central estimate 48%, low confidence)**. No local validation pass is claimed.



## P10-1950 — Iterator working-set lifecycle

Fixed the fused Project/Filter iterator's ignored working-set cleanup error. The iterator now owns the reservation across calls and retries cleanup before consuming another source row. This improves resource-lifecycle reliability, not broad language feature coverage. Keep the overall estimate at **43–53% (central estimate 48%, low confidence)** until feature conformance is measured systematically.


## P10-1951 — Iterator resource lifecycle

Extended the working-set ownership fix to Filter → Project and generic transform iterators. This closes two more ignored-cleanup paths and improves retry safety; it does not materially change language feature coverage. Keep the overall estimate at **43–53% (central estimate 48%, low confidence)** until conformance is measured systematically.


## P10-1952 — Streaming Join resource ownership

Extended retryable cleanup to the streaming Join operator, covering several retained reservation categories and source-cursor boundaries. This improves runtime reliability and resource-accounting correctness; it does not materially increase M-language feature coverage. Overall estimate remains **43–53% (central estimate 48%, low confidence)** pending systematic conformance measurement.


P10-1952 follow-up extended coverage to right-tail snapshot/match-bitmap release and cancellation rollback. No language-feature completion credit is claimed for these reliability changes.


## P10-1953 — Group streaming lifecycle coverage

Added a targeted regression test for local Group's retained active-row/key-vector refund failure and explicit cleanup retry. This increases resource-lifecycle test coverage, not M-language feature coverage; overall estimate remains **43–53% (central estimate 48%, low confidence)**.


P10-2202 — Validation gate status (2026-12-11)

The latest source commit remains `fe7b2d85060bdd2115c265dfefff56178daa258d`. GitHub Actions run `48729688123` was retried through attempt 3; all five jobs again failed before reporting any steps (no step records or logs). This does not establish a source-level test failure, and it does not establish a pass. The available environment has Go 1.23.2 but no repository checkout, while remote GitHub access from the shell is unavailable. Consequently no formatting, build, unit, race, vet, fuzz, or Unicode check was executed locally against this commit. Whole-project completion estimate is unchanged; current implementation breadth must not be confused with verified compatibility. Further source changes are paused until an executable validation path is restored.


## P10-2203 — Recheck failed-job retry and preserve exact-HEAD evidence (2026-12-11)

- Retried all five failed jobs from workflow run 48731456742 for exact HEAD 6051f04dc613773ec3c6bc7154cfe3a73f191446; GitHub accepted the retry and created a new attempt with five newly queued job IDs.
- The retry then completed with all five jobs failed. The job summaries still expose no step records (`steps: null`), so no checkout, Go setup, shell command, unit test, race detector, vet, fuzz campaign, or Unicode validation can be confirmed as executed.
- Attempted to retrieve decoded logs for representative unit-test, runner-smoke, and static-analysis jobs; GitHub returned `BlobNotFound` (404). No test output or actionable runner diagnostic is available from this retry.
- This remains a pre-step CI/runner evidence failure, not a source-level test failure and not a passing validation. Do not weaken workflow gates or stack runtime changes on the unverified candidate.
- Workflow configuration was re-inspected: five jobs use `ubuntu-latest`; push, pull_request, and workflow_dispatch triggers are present. The workflow file alone cannot diagnose account-level Actions quota, billing, policy, or hosted-runner allocation.
- Next: repository owner needs to inspect GitHub Actions usage/billing and repository/organization runner policy, or provide a local Go 1.22 checkout. Once an execution path exists, run gofmt, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`, configured fuzz campaigns, and pinned Unicode regeneration/comparison on the exact HEAD. Runtime feature work remains gated on inspectable validation evidence.



## P10-2210 — Hosted-runner retry and Lazy Table workstream hold (2026-12-17)

Retried all failed jobs for exact `main` HEAD `b04c9bcf10a4b150648e403ab652786ba5a21070` in workflow run [49967845179](https://github.com/jilieryuyi/go-m/actions/runs/49967845179). Attempt 2 again failed before runner allocation: every job reports `runner_id=0`, empty runner name, and no steps. No Go or validation command executed. This remains an infrastructure failure, not a source test verdict or pass. See `docs/P10-2210.md` and infrastructure Issue #2.

Reviewed the lazy iterator implementation: `validatingTableIterator.Next` still creates a temporary one-row table during normalization. The schema/index reuse and row-retained-storage accounting task remains tracked in Issue #3 and is held until the mandatory quality gates can execute on the exact candidate SHA. No runtime change or test pass is claimed. Overall estimate remains **43–53% (central 48%, low confidence)**.


## P10-2211 — Runner retry and Lazy Table implementation preparation (2026-12-17)

Retried all five failed jobs from latest main workflow 50080108829. Attempt 2 again ended with `runner_id=0`, empty runner names, and no steps for Unit tests, smoke, Unicode, static/race, and fuzz. Job-log retrieval returned `BlobNotFound`; no test or validation command ran. Static review refined the Issue #3 design: iterator-owned schema/index lifetime, row-only retained allocation accounting, temporary staging refunds, and retryable schema/index cleanup while preserving pending normalized rows. Runtime code remains unchanged pending a real exact-HEAD validation path. Overall completion estimate remains **43–53% (central 48%, low confidence)**. See `docs/P10-2211.md` and Issues #2/#3.


## P10-2212 — Runner context and reservation design (2026-12-17)

Confirmed repository visibility is private, but the exact hosted-runner dispatch cause remains unknown: the available integration cannot inspect billing/usage, Actions policy, or annotation payloads. Run 50080794173 on documentation-only HEAD `7f7ca3b5635f4ab2ba8fce0332a004dbc8fc25dd` failed all five jobs before runner allocation (`runner_id=0`, no steps). Static review refined Issue #3 ownership: schema/index reservation persists per iterator and transfers between EvaluationContexts; pending normalized row has a separate reservation transferred on retry and detached only when published; temporary staging is refunded; Close retries local reservation refunds. Existing 438-byte test expectation must be replaced with accounting invariants, not a smaller guessed constant. No source changes or quality-gate passes. Overall estimate remains **43–53% (central 48%, low confidence)**. See `docs/P10-2212.md`.


Latest main checkpoint `de3793fb8faa306036cd3a19d48034720354b5a1` triggered run 50081406601; all five jobs again failed before runner allocation and no validation step ran. Issue #3 remains at design-preparation only; Runtime source unchanged. See `docs/P10-2212.md`.


## P10-2213 — Deferred row path audit (2026-12-17)

Refined Issue #3 design after inspecting the constructor's deferred-row branch: `normalizeLazyTableRow` has its own per-row map, slots, presence bitmap, and ordered thunk slice. The refactor must reuse schema/index on this path too, preserve non-forcing laziness and optional omission, and distinguish retained ordered fields from temporary staging. Materialized structural rows still need their separate type-checking and staging path. Close must retain failed local refunds for retry. Latest workflow 50081611108 again failed all five jobs before runner assignment; no tests ran. Runtime unchanged. See `docs/P10-2213.md`.


## P10-2214 — Critical reservation-token ownership gap (2026-12-17)

The validating iterator retains a normalized row after row-budget publication fails, but `newTableWithContext` has already detached its reservation before returning the temporary Table. The iterator has no token to transfer to a subsequent EvaluationContext or refund on early Close. The implementation must expose an internal ownership-aware row-normalization helper and keep a pending-row token until publication. No Runtime source change was made because mandatory exact-HEAD validation remains unavailable. See `docs/P10-2214.md`.


## P10-2215 — Transfer atomicity refinement (2026-12-17)

Sequential transfer of separate schema and pending-row reservations can partially commit. The preferred design is one iterator working-set token containing schema/index and pending-row retained bytes, with partial detach of only row bytes on successful publication. This preserves single-token atomic context transfer while keeping published row ownership detached and schema ownership alive until Close. Existing fresh-context retry coverage currently expects zero bytes in the new context; it must instead assert exact transfer from old to new context. No Runtime source changes yet. See `docs/P10-2215.md`.


## P10-2216 — Preserve existing temporary working-set semantics (2026-12-17)

The repository already defines `tableWorkingSet` in `runtime/table_resource.go`, but it is explicitly scoped to temporary allocations within one blocking invocation and is always released on return. Reusing it as a persistent iterator owner would silently alter many existing call sites. Keep it unchanged; introduce a dedicated iterator-lifetime owner over `retainedByteReservation` with atomic single-token Transfer and partial row-byte Detach. See `docs/P10-2216.md`.


## P10-2216 code increment (2026-12-17)

Implemented `retainedByteReservation.DetachBytes(n)` with bounds validation, unchanged context charge, preservation of the remaining token, and terminal behavior when all bytes are detached. Added three focused regression tests in the existing reservation detach test file. Iterator integration remains pending. CI remains blocked before runner allocation; no test pass is claimed.


## P10-2217 — Exact-HEAD runner availability checkpoint (2026-12-17)

Rechecked main candidate 6d0a2ed8654e6b7e72e5778c0f1623f34cdc185c and push workflow run https://github.com/jilieryuyi/go-m/actions/runs/50084199607. All five jobs failed before runner allocation (runner_id=0, empty runner name, no steps). No Go or repository quality-gate command can be confirmed as executed. This is an infrastructure blocker, not a source-level failure or a passing result.

The partial reservation detach primitive exists, but validating-iterator ownership integration remains pending. Next implementation must keep same-module tests together: reservation tests in runtime/table_reservation_test.go, iterator ownership and retry tests in runtime/table_iterator_test.go. Runtime changes remain gated on a working Go 1.22 execution path. Overall estimate unchanged at 43–53% (central 48%, low confidence).


## P10-2218 — Reservation test organization (2026-12-17)

Merged `runtime/table_reservation_detach_test.go` into `runtime/table_reservation_test.go` and deleted the redundant file. Reservation ownership, transfer, partial refund/detach, materialization, and cleanup regressions now share one test file. No test pass is claimed; executable Go validation remains blocked by runner allocation. Overall capability estimate unchanged at 43–53% (central 48%, low confidence).


## P10-2219 — Hosted Actions dispatch investigation (2026-12-17)

Retried the five failed jobs for exact main HEAD `2986864843000f9c30abb898370d4c56ae7dc9fb`; attempt 2 again failed before runner assignment. All five jobs report `runner_id=0`, blank runner name, and no executed steps. Reviewed both the regular CI workflow and the minimal hosted-runner probe. One check annotation is advertised per failed job, but direct annotation retrieval is unavailable through the current inspection integration, and job logs cannot be retrieved. Root cause remains undiagnosed; no Go tests, race, vet, fuzz, formatting, or Unicode validation can be claimed.

This checkpoint is infrastructure-only: Runtime source is unchanged, Issue #3 remains gated, and overall capability estimate stays 43–53% (central 48%, low confidence). Owner-side billing/policy and Summary-annotation inspection are required. See `docs/P10-2219.md` and Issue #2.



## P10-2220 — Iterator test consolidation (2026-12-17)

Merged all 14 iterator test files into `runtime/table_iterator_test.go` (198 test functions) and removed the 13 redundant files. Corrected the merged import block and statically checked for duplicate package-level functions. This is a test-organization change only: no Runtime implementation was changed, and no Go formatting/test result is claimed. Await exact-HEAD workflow 50089053528, then run gofmt and focused tests when a runner is available. Overall capability estimate remains unchanged.



## P10-2221 — Deferred-row accounting audit (2026-12-17)

Audited both table-construction paths and identified an uncharged deferred-row normalization path: temporary name-index/slots/presence/order allocations and retained lazy-record storage bypass the materialized-row reservation branch. The shared normalizer must reuse one charged schema index and report staging and retained deltas separately; the iterator owner must hold schema/index plus unpublished row bytes in one transferable token. Added the concrete finding and regression requirements to Issue #3 and `docs/P10-2221.md`. No Runtime implementation or test pass is claimed. Validation remains blocked by GitHub Actions failing before job steps and unavailable local GitHub DNS. Overall capability estimate unchanged.


## P10-2222 — Iterator ownership lifecycle checkpoint (2026-12-17)

Confirmed the validating iterator still lacks a lifetime reservation owner for its pending normalized row; normalization detaches the temporary constructor reservation and Close cannot refund/retry that ownership. The shared lazy-row normalizer also rebuilds the schema index and allocates unaccounted staging buffers. Recorded exact-HEAD workflow 50090118980: all five jobs failed before any steps were exposed; no Go tests, race, vet, fuzz, formatting, or Unicode checks are confirmed. Runtime implementation remains gated on executable validation. No Runtime source changed; completion estimate unchanged. See docs/P10-2222.md.


## P10-2223 — Exact-HEAD CI retry (2026-12-17)

Repeated the failed push workflow on exact main HEAD fe3d8d41e719442245ebeda5278035028c15894c. Retry run 50090707122 failed all five jobs with steps=null and logs_url=null, including the runner-smoke job. No executable Go quality gate is available; no Runtime code was changed and no test pass is claimed. Next gate: repository owner restores GitHub Actions runner allocation and verifies a real smoke-job step/artifact, then focused and full validation precedes iterator ownership implementation. See docs/P10-2223.md.


## P10-2224 — Isolated hosted-runner dispatch probe (2026-12-17)

The independent minimal ubuntu-24.04 probe was wired to run on the P10-2224 checkpoint and successfully triggered alongside the normal Go workflow. Probe run `50091281151` and Go run `50091281055` both failed before any job step; all six jobs report `steps=[]`, with log retrieval returning `BlobNotFound`. The independent probe confirms the runner allocation/dispatch problem affects both runner labels and is not caused by project Go commands or checkout. Exact root cause remains unknown; owner-side Actions billing/usage/budget/policy review or GitHub Support is required. Runtime remains unchanged pending a working exact-HEAD validation path. See `docs/P10-2224.md`.


## P10-2225 — Cross-image runner allocation comparison (2026-12-17)

A same-workflow, shell-only probe was executed against both `ubuntu-latest` and `ubuntu-24.04`. Probe run `50091669246` shows both jobs failed before the first step (`steps=null`); normal Go run `50091669257` shows the same result for all five Go jobs. The probe workflow is active. The main branch is currently unprotected (`protected=false`). This strengthens the hosted-runner allocation/dispatch diagnosis while leaving the precise billing, policy, availability, or GitHub-side cause unresolved. Repository owner action is required to inspect private-repository Actions usage/budget and repository/organization policy, then escalate with run/job IDs if needed. Runtime changes remain gated; no Go checks ran. See `docs/P10-2225.md`.


## P10-2226 — Main-branch validation enforcement audit (2026-12-17)

Rechecked main at `db190ed19fd1c4da40515d3265666b00dd829898`: Go run `50091825293` still fails all five jobs before steps (`runner_id=0`). The two-label minimal probe also failed before steps for both Ubuntu labels. The branch endpoint reports protection disabled; rulesets could not be inspected because the endpoint returned HTTP 403, so their existence is unknown. Documented the distinct runner execution and merge-enforcement gaps, the required owner actions, and acceptance criteria in `docs/P10-2226.md`. No Runtime source or tests changed and no quality gate passed. Next step is owner-side runner recovery and effective required-check protection, followed by exact-SHA focused and full validation before iterator retained-owner work.


## P10-2227 — Latest main run and check-annotation access checkpoint (2026-12-17)

Rechecked main at `468e037984d841a989649526c9982f211373608e`. Go run `50092307390` failed all five jobs before steps; each job has no logs URL. Check-run metadata exposes `annotations_count=1` for every failed check, but annotation bodies are inaccessible through the current integration, so the exact rejection reason is still unknown. Added `docs/P10-2227.md` and preserved the owner action to inspect annotations in GitHub UI and review Actions billing/policy. Runtime remains unchanged and unverified; no tests passed.


## P10-2228 — Repeated runner/log retrieval confirmation (2026-12-17)

Latest Go run `50092662725` on main again failed all five jobs before steps. Three job-log retrieval attempts returned `BlobNotFound`; two preceding runs also had no steps. Runner dispatch remains unresolved. No Go tests or other quality gates ran or passed, and Runtime remains unmodified/unverified. Added `docs/P10-2228.md`.


## P10-2229 — Validating iterator accounting design (2026-12-17)

Advanced Issue #3 from general static review to an implementation-ready ownership design. The concrete path is now documented: reusable schema index, direct Record normalization (no temporary one-row Table), iterator-owned pending-row reservation, publication-time detach, atomic context transfer, and retryable local cleanup. Added a focused acceptance matrix to `docs/P10-2229.md`. Runtime remains unchanged pending executable validation; latest Go run `50093059449` failed before steps.


## P10-2230 — Iterator test gap audit (2026-12-17)

Completed a targeted inventory of the shared validating iterator test file (198 test functions). Confirmed substantial existing retry/cancellation/Close coverage and narrowed new regression work to retained-byte ownership, amortized schema metadata, retryable refund, schema-index reuse, deferred staging, and context transfer. Added `docs/P10-2230.md`. Runtime implementation remains gated on runner recovery; no source or test code was changed.


P10-2287 — Exact-HEAD runner availability and local checkout recheck (2026-12-21)

Rechecked main at `35aa6e076bea7c66830955de4f7a907ab39a9c12`. Go workflow #24483 targets this exact SHA but remains pending with zero jobs; preceding attempts were cancelled with no job records. An independent shallow clone also failed before checkout because this environment cannot resolve `github.com`. P10-2286's nested terminal equality cleanup regression remains implemented but unverified. No gofmt, focused/full Go tests, race, vet, fuzz, or pinned Unicode pass is claimed. This is a validation-infrastructure checkpoint only; whole-project estimate remains 43–53% (central 48%, low confidence). Next: restore an executable runner or accessible exact-HEAD checkout, then run every mandatory quality gate without weakening the workflow.


P10-2288 — Nested equality cleanup plus reservation refund recovery (2026-12-21)

Added a combined regression in the existing equality staggered-cleanup test file. It drives two independently retryable nested cursor Close failures, then a retained-byte reservation refund failure caused by inconsistent aggregate accounting. The test checks all historical diagnostics, reservation-token ownership, successful refund after repairing the aggregate balance, and no replay of completed cursor cleanup. No production change or new test file. Source-reviewed only; executable validation remains pending. Whole-project estimate unchanged at 43–53% (central 48%, low confidence).


P10-2289 — Recheck exact-HEAD CI runner dispatch after combined regression (2026-12-21)

The exact-HEAD Go workflow #24485 for `dad3f301b8c6d4025fff00a1f94f969a8a5ddc91` is queued and now exposes all five expected jobs (Unicode, fuzz, static/race, unit tests, runner/artifact smoke). This differs from the previous zero-job cancelled runs and indicates that job dispatch is now observable. All jobs remain queued; no test steps have run and no pass is claimed. P10-2288 remains unverified. Whole-project estimate unchanged at 43–53% (central 48%, low confidence).


P10-2290 — Repair Unicode reproducibility and Linux test helper collision (2026-12-21)

CI #24485 exposed two real failures: pinned Unicode generation differed at the gofmt-normalized runeRange declaration (byte 327, line 8), and go vet reported a duplicate package-level process-helper environment constant across two Linux test files. Corrected the generated declaration and renamed the recovery-file identifier while preserving the process environment string. Fixes are source changes; a new exact-HEAD CI run must validate them. Whole-project estimate unchanged at 43–53% (central 48%, low confidence).


P10-2291 — Group child-close and retained-reservation retry composition (2026-12-21)

Added combined failure/retry regression in the existing Group reservation test file; no new test file. It covers child Close failure, reservation refund failure, independent retry completion, and no replay of completed child cleanup. Validation pending; project estimate unchanged (43–53%, central 48%, low confidence).


P10-2291 follow-up — normalized the existing Group retry test file import ordering to gofmt's lexical order. No local formatter/test execution is claimed; CI is still pending.


P10-2291 follow-up — added the complementary cleanup ordering: successful reservation refund must not be repeated while a child iterator remains pending and is retried. No local test execution is claimed.


P10-2292 — Completed CI log follow-up for #24485: repaired the confirmed Table.Combine return-arity compiler error, equality cleanup test fixture field mismatch, and two missing Linux test imports. Exact-HEAD validation remains pending.


P10-2293 — Scoped CI gofmt validation to Go files changed by the current commit/PR diff after #24492 showed the repository-wide gate fails on numerous unchanged baseline files. Exact-HEAD CI verification remains pending.


P10-2293 follow-up — increased the Unit Tests checkout depth to 2 to ensure the parent commit required by the changed-file gofmt diff is available in shallow CI checkouts.


P10-2294 — Added combined Group cleanup regression for nested equality and source child failures with independently retained reservations. Exact-HEAD validation pending.

P10-2294 — Extended the existing Group cleanup retry test file with a complementary completed-nested-cleanup diagnostic case. The combined regressions now cover both pending nested cleanup recovery and completed nested cleanup diagnostics while the Group source independently retries. No new test file or production change. Exact-HEAD validation remains pending; project estimate unchanged at 43–53% (central 48%, low confidence).


P10-2343 — Fixed the package-level duplicate test helper reported by CI #24638. `go vet ./...` had failed because `completedDiagnosticEqualityCloseIterator` was declared in both `evaluator_value_equality_test.go` and `evaluator_value_equality_staggered_cleanup_test.go`. Removed the redundant declaration and reused the existing fixture; no production behavior or test-file count changed. Exact-HEAD formatting, tests, and CI validation remain pending. Whole-project estimate unchanged at 43–53% (central 48%, low confidence).


P10-2344 — Fixed the Unit tests gofmt gate reported by Run #24638. Aligned fields in the completed Equality diagnostic fixture and removed redundant blank spacing in `runtime/evaluator_value_equality_test.go`. Formatting-only source change; no production behavior or new test files. Exact-HEAD CI validation remains pending; project estimate unchanged at 43–53% (central 48%, low confidence).


P10-2344 follow-up — normalized the remaining repeated blank line in `runtime/evaluator_value_equality_test.go` as part of the same formatting-only cleanup. Exact-HEAD CI remains the validation gate.

P10-2346 — CI #24654 exposed four runtime test compile errors: a missing Linux test import, one unused Group retry result binding, and two stale adaptive-decision encoder calls. Repaired all four in the existing test files; no production code or new test files. The same run's changed-file gofmt step passed, but Unit Tests failed before runtime tests could execute. Follow-up exact-HEAD CI is pending; no Unit Tests/Vet/Race/Fuzz/Unicode pass is claimed. Whole-project estimate remains 43–53% (central 48%, low confidence).


P10-2346 validation checkpoint (2026-12-21): all four test-compilation diagnostics from Run #24654 were repaired in existing test files. Exact-main workflow #24662 targets `4a50e433c1b508d1dc9919afb964a8c26395341d` and remains Pending with zero job records at inspection time. No post-fix Go tests, Vet, Race, Fuzz, or pinned Unicode pass is claimed. Overall capability estimate remains 43–53% (central 48%, low confidence); the repair closes a CI compile blocker but does not materially expand M-language capability.


P10-2347 (2026-12-21): Added a focused GroupLazy cleanup ownership regression to the existing Group lifecycle test file. It asserts that materialized plan references are released on first Close while a retryable output child remains owned; closed Next preserves the initial diagnostic, retry releases the child, and terminal Close does not replay it. No production change or new test file. Executable validation is pending; no gofmt/test/CI pass is claimed. Overall M-language capability estimate remains 43–53% (central 48%, low confidence).


P10-2347 follow-up: added a second regression in the same existing Group lifecycle test file for two consecutive retryable child Close failures. The assertions ensure GroupLazy releases plan references after each failed attempt while retaining the child owner, recovers on the third Close, and does not replay cleanup thereafter. This is test-only; gofmt and executable tests remain unverified.

P10-2347 test review corrected the repeated-cleanup test to use the existing package-level retry iterator fixture. This keeps test support centralized and avoids adding another helper or file. CI validation is still pending.


P10-2348: Extended the existing Group lifecycle regression to assert LocalGroup releases schema, active-row, lookahead, aggregation, stats and node references on first Close even while nested Equality and source cleanup remain pending. Reused the existing test file; no production code or extra test file. Validation remains pending.

P10-2348 follow-up: the existing LocalGroup lifecycle test now injects a reservation-ledger deficit while Equality/source cleanup is pending, verifies ownership survives, restores the ledger, and checks successful refund on retry with historical diagnostics retained. No new test file or production change; validation remains pending.


P10-2348 follow-up: added closed-Next coverage for the combined pending-child plus reservation-refund failure state. The test asserts stable cached diagnostics, cancellation precedence, no cleanup retry from Next, and successful ownership recovery through a later Close. Existing test file reused; no production change or new test file. P10-2348 is 4/6 checkpoints (67%); gofmt and executable validation remain pending. No test pass is claimed.

P10-2348 follow-up: added closed-Next coverage for simultaneous nested Equality and LocalGroup source cleanup failures, including completed historical diagnostics, retryable ownership, cancellation precedence, stable cached errors, and no cleanup replay from Next. The test remains in `runtime/table_group_lazy_lifecycle_followup_test.go`; no new test file or production change. Progress: 5/6 checkpoints (83%); gofmt, focused/full tests and exact-HEAD CI validation remain pending. No test pass is claimed.

P10-2348 latest checkpoint (2026-12-21): extended the existing Group lifecycle test file with closed-Next coverage for simultaneous nested Equality and LocalGroup source failures, preserving completed diagnostics and retryable ownership while preventing cancellation masking, cached-error drift, and cleanup replay. No production change or new test file. P10-2348 is 5/6 checkpoints (83%); executable validation remains incomplete.

CI #24705 (run ID `50728902131`) targets exact main SHA `a234f010969a30285faa52f5824d8447b23d0f2a`. Reinspection confirms Pending status, zero job records, and no artifacts. No runner steps or Go checks have executed. This is consistent with the previously documented Actions dispatch/runner allocation blocker, not evidence of source-level test failure or success. Per `docs/QUALITY_GATES.md` and P10-2241, avoid identical reruns and gate further Runtime changes on a real runner or accessible exact-HEAD Go environment. Repository/account owner must inspect Actions policy, runner access, billing/usage/budget, and run annotations. Whole-project estimate remains 43–53% (central 48%, low confidence).

P10-2252 / current main checkpoint (2026-12-21): the validating-table-iterator normalization work, including sparse Lazy Record normalization and the nested cleanup-ownership correction (implementation `5ae6a2f`, regression `fe6a279`), is present in the main history. The plan's implementation items are checked off, but exact-HEAD gofmt, focused/full tests, race, vet, fuzz, pinned Unicode, and the 4,096-column sparse benchmark comparison remain unverified; no performance improvement is claimed. Latest main is `ce30c29368b1f22b11e5eda137e42e46a31749ca`; workflow #24709 (run `50729073233`) is Pending with zero jobs and zero artifacts. P10-2348 remains at 5/6 checkpoints (83%), also awaiting executable validation. The runner blocker is tracked in Issue #2; do not treat missing execution as a pass or advance dependent Runtime work until a real exact-HEAD validation environment is available.

## Current main checkpoint — 2026-12-21 (P10-2252 / P10-2348 / CI #24711)

- Current main before this progress-note update: `13638caed3d253d0ac890794e2078934991c8c9d`.
- P10-2252: implementation and regression commits remain present in main history. Exact-HEAD gofmt, focused/full tests, race, vet, fuzz, pinned Unicode validation, and the sparse 4,096-column benchmark comparison remain unverified. No performance claim is made.
- P10-2348: remains 5/6 checkpoints (83%). The combined LocalGroup/Equality/source cleanup ownership regressions are committed in the existing lifecycle follow-up test file; formatting and executable validation remain pending.
- Source review re-confirmed visible gofmt deviations in `runtime/table_group_numeric_accumulators.go`. This is a source-inspection finding, not an executed CI failure. The canonical repository-wide formatting inventory and cleanup must wait for a checkout/runner that can execute gofmt; no manual approximation was applied.
- Workflow #24711 (run `50729421283`) targets `13638caed3d253d0ac890794e2078934991c8c9d`, remains Pending, and exposes zero jobs and zero artifacts. No Go command has run. Previous runs #24710 and #24709 are cancelled, not passing validations.
- The workflow already contains a dedicated runner-smoke job plus Unit, static/race, Unicode and fuzz jobs. Keep these gates unchanged; do not add duplicate probes or repeatedly rerun identical jobs. Issue #2 records the owner-side Actions runner investigation.
- Next executable checkpoint: restore hosted-runner dispatch or provide a reproducible exact-HEAD Go checkout; run repository-wide gofmt first, then the complete quality gates on one SHA. Until then, dependent Runtime work remains gated and all validation statuses stay explicitly incomplete.

## Main checkpoint — WAL recovery timestamp fix and CI evidence (2026-12-21)

- Current main at checkpoint: 5d5f564cf1afdb10c51571f9a31a2e07dbb362b4; timestamp-preservation implementation and its regression entered main in bba6d131beb52fba20df07564eb68a3f333d4623, followed by a formatting-only source commit.
- P10-2367 addresses a real WAL recovery defect: phase timestamps filled in a by-value journal copy were not carried into later caller updates. The fix inherits already persisted immutable timestamps and adds one regression to the existing WAL recovery test file. Status remains 3/4 (75%) because executable validation is not complete.
- CI #24798 Unit failed at changed-file gofmt and skipped unit tests. The two reported paths are the WAL recovery journal Linux source and its existing Linux test file. This is a source formatting blocker, not evidence of runtime test failure.
- The same run's runner smoke, pinned Unicode, and Vet passed. Fuzz and Race were still in progress at inspection; no final status is asserted.
- CI #24799 for current main is Pending with zero jobs at inspection. It is not a pass. A local shallow clone also failed because this environment could not resolve github.com, so local gofmt and Go tests were not run.
- Whole-project estimate remains 43–53% (central estimate 48%, low confidence). The WAL fix improves recovery correctness but does not materially change the broader M-language conformance estimate. Major remaining work spans grammar/parser edge coverage, semantic conformance, evaluator/lazy runtime semantics, standard-library breadth, Table/query compatibility, host integration, and release hardening.
- Next evidence required: gofmt and focused WAL recovery tests, then full Unit, Vet, Race, maintained Fuzz, pinned Unicode and exact-HEAD CI on one commit. Keep same-module test consolidation and do not add another WAL test file.


## Main checkpoint — CI serialization and Runtime Race findings (2026-12-21)

- Current main: `955edbc4c9fa08333265158e7a6eb92712466cad`.
- #24798 targets old SHA `bba6d131beb52fba20df07564eb68a3f333d4623`: Runner smoke, pinned Unicode and Vet passed; Unit stopped at changed-file gofmt (no unit tests ran); Race command ran and failed many Runtime assertions; Fuzz remained active at last inspection.
- #24805 targets current main and is Pending with zero jobs. The workflow's per-ref concurrency group plus `cancel-in-progress: false`, together with #24798 still In Progress, explains this as queued/serialized execution unless later evidence shows otherwise.
- The formatting-only corrections to both WAL files are committed, but no exact-HEAD gofmt or test pass is yet confirmed. Race failures span Equality, M Source, Table budgets, Join/Pipeline, WAL recovery and conversion budgets; no `WARNING: DATA RACE` marker appeared in the inspected excerpt.
- Next: let #24798 complete, inspect Fuzz, then verify #24805. Prioritize focused WAL recovery tests and grouped Runtime regression triage after the format gate. No new runtime changes or unverified test claims in this checkpoint.

P10-2370 follow-up (2026-12-21): aligned the table-wide lineage graph with the per-column graph for partially stale multi-input mappings. Explicit source branches are now resolved independently; valid sibling edges remain while stale branches mark the output unresolved. Regression is in the existing table-wide lineage test file. No new test file. Implementation progress 6/7 (86%); focused/full/Race/Vet/Fuzz/Unicode validation remains pending on exact HEAD.

CI repair checkpoint (2026-12-21): corrected MatchingRows comparer helper's Value/bool mismatch by validating and returning the logical result while retaining native completion-boundary semantics. CI #24818 exposed this as a Vet failure and skipped Race. Formatting and exact-HEAD Unit/Vet/Race validation remain pending; temporary formatting workflow will be removed after canonical source formatting is committed.

MatchingRows CI repair follow-up (2026-12-21): added a non-logical comparer-result contract regression in the existing cancellation-boundary test file; expanded the temporary formatter to gofmt both changed MatchingRows Go files. Formatter/Go runs #1/#2/#24825/#24826 were queued or pending with no Jobs at inspection; old #24818 fuzz job remains in progress. Formatting and exact-HEAD Unit/Vet/Race/Fuzz validation remain unconfirmed.

CI evidence update (2026-12-21): #24818 completed with Unit blocked at gofmt, Vet failed on the now-fixed old MatchingRows Value/bool mismatch, and Race skipped. Lexer (5m) and parser (1m) fuzz campaigns passed on old HEAD 91dfccd0; runtime fuzz failed to build on the same compile error. Added non-logical comparer result regression in the existing MatchingRows cancellation-boundary test file. Temporary formatter workflow formats both changed files and commits canonical output to main; it is queued and must be removed immediately after its formatter commit. P10-2370 remains 6/7 implementation checkpoints (86%); exact-HEAD quality gates remain open.


## Main checkpoint — Issue #3 implementation audited; exact-HEAD Actions queue still blocked (2026-12-21)

- Current main: `7952872e6a5c1232b3689f379abe2c8c09d0ef6b`.
- Corrected P2 in `docs/DEVELOPMENT_PLAN.md`: Issue #3 lazy table row normalization is implementation-complete by source review. Schema/index reuse, retained-row accounting, pending-row retry/cancellation, context-transfer ownership, and retryable cleanup are present; related tests stay in `runtime/table_iterator_test.go`. Issue #3 remains open pending executable validation.
- Go #24835 (`50767468997`) targets this exact HEAD but is Pending with zero jobs. Older Go #24827 (`50765623086`) is Queued with five jobs on stale `fda8eca0`; obsolete formatter #4 is also Queued. Formatter #3 completed on stale `fda8eca0`, and its artifact was deliberately not applied.
- Issue #2 has been updated with queue evidence and an owner-side request to clear obsolete queued runs. The suspected concurrency blockage is not confirmed. No exact-HEAD formatting, Unit, Vet, Race, Fuzz, or Unicode pass is claimed.
- No runtime code was changed in this checkpoint; no test files were added. Next: recheck Actions dispatch, execute exact-HEAD gates once jobs start, and continue P10-2370 semantic triage without weakening gates.


Lineage execution-schedule checkpoint (2026-12-21): corrected cached-intermediate traversal so reusable nodes terminate dependency expansion for that output. The scheduler now derives its required recompute set from all output paths and retains shared descendants only when another output independently needs them. Regression coverage is consolidated in the existing multi-output schedule test file and includes a cached-only descendant that must be pruned. Commits: `b3d3512`, `f15d83a`, `dfaa625`. Implementation committed; exact-HEAD Unit/Vet/Race/Fuzz/Unicode and formatting verification remain pending.


P10-2373 dispatch follow-up (2026-12-21): After the three planning/status commits, Go run #24845 (`50770948497`) for `ef4b98c3e45859b26abfe489dd36a05bee12fa02` was still Pending with no Jobs or check-run records. This atomic documentation follow-up advances `main` and triggers a new exact-HEAD run; all mandatory quality gates remain unverified until actual steps complete.


## Lazy Table follow-up (2026-12-21)

- P10-2374 committed on `main` as `792437a2a8fe191b1fd32dd5d134dc2885a4b6e4`: release source list and schema references at lazy records iterator EOF, explicit Close, and terminal non-transient failure. Transient failures remain retryable.
- Added lifecycle regressions to the existing lazy records test file. Existing tests already cover 64-row wide-schema accounting, cancellation/budget retry, and materialized-vs-lazy accounting.
- Exact-head Go workflow #24848 is Pending; no test execution evidence yet. P10-2374 is 3/4 (75%) with quality-gate validation outstanding. Issue #3 remains open; no test is claimed to have passed.


## NestedJoin staging budget follow-up (2026-12-21)

- runtime/table.go: account temporary per-left-row NestedJoin match slice capacity before growth, guard aggregate staging-byte overflow, and release the temporary reservation immediately after the nested Table constructor copies/adopts its own row storage.
- Commits: 5da33ac14e70da77efdcf4e9ba2708e2e113eafb, 577ac70f4502cb6056fa29e87b5ce1c948dfbadd.
- Existing join-kind, cancellation/retry, and output-only retained-byte tests remain the regression baseline. Exact-head tests have not yet run; validation remains open.


## Current main checkpoint — WAL lifecycle-gate hook and formatting repair (2026-12-21)

- Base HEAD: `e3a9c59fc7e1d83781ce5be98c87b757ce027b4b`. CI #24902 (run `50785465883`) obtained a hosted runner; Unit job failed the changed-file gofmt gate on `runtime/resource_scheduler_consumer_coordination_wal_writer_lifecycle_gate_linux_v1.go`, and unit tests were skipped. This is a real formatting failure, not a test failure.
- Corrected compact one-line conditionals in the changed Linux source to canonical multiline Go formatting. The behavioral directory-validation hook remains after directory type, permissions, and ownership checks and before opening the gate.
- P10-2389 is implemented but unverified. Exact-HEAD focused tests, Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke are still required. Do not infer a pass from the formatting repair or earlier cancelled runs.


## Current main checkpoint — WAL journal JSON key ambiguity (2026-12-21)

- P10-2390 closes a strict JSON decoding gap: exact duplicate-key checks did not reject case-folded collisions that Go's encoding/json may map to the same struct field. The recursive scanner now rejects case-insensitive collisions and the existing Linux strict-journal test file covers the regression.
- No new test file was added. Exact-HEAD gofmt, focused tests, Unit, Vet, Race, Fuzz, pinned Unicode and runner smoke remain pending; workflow #24903 targets the previous HEAD and remains queued.


- P10-2390 follow-up review caught malformed structural quoting in raw-string JSON regression fixtures. Correct fixtures before trusting focused test results; #24906 has smoke and Unicode successful, Static/Race in progress, Unit and Fuzz queued on previous HEAD.


## Current main checkpoint — WAL temp cleanup socket resilience (2026-12-21)

- P10-2391 handles Unix-domain socket candidates whose openat returns ENXIO. Such non-regular entries are now skipped rather than aborting the cleanup pass; eligible stale regular temps continue to be removed.
- Regression is colocated in the existing WAL temp-cleanup test file. Exact-HEAD Unit, Vet, Race, Fuzz, Unicode and smoke checks remain pending; no local execution is claimed.


## Current main checkpoint — P10-2391 formatting gate repair (2026-12-21)

- CI #24910 on HEAD 8df8305c983615cde4f8a558f910f21b5c7932b2 failed the changed-file gofmt gate on runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_temp_cleanup_linux_v1_test.go; Unit tests were skipped. Other jobs remained queued.
- Reworked formatting in the existing test file and kept all cleanup regressions together, including Unix socket handling. No new test file. The next exact-HEAD workflow must confirm formatting and execute tests before this task can be considered validated.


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


## P10-2403 - NestedJoin deferred payload validation regression (2026-12-21)

- Added one focused regression in the existing runtime NestedJoin/Expand cancellation test file. It checks that NestedJoin does not force a lazy payload, retains the nested table structural type, and evaluates the payload exactly once when consumed.
- No new test file and no production source change in this follow-up; the implementation change is the preceding main commit a9ed21de7570e5a379d42f7ce7c425b3be546130.
- Exact resulting-HEAD formatting and test execution remain pending. The preceding exact-source Go run #25001 was Pending with zero job records; no test result is inferred.
- Whole-project completion remains 43-53% (central 48%, low confidence). This is a focused runtime laziness regression checkpoint, not a broad conformance milestone.


## P10-2404 - CI compile blocker repairs (2026-12-21)

- Inspected Go #25000 / run 50805136445, which checked out ancestor SHA 847cdc7dc4bf1ce9875b44ea4d89420514c5ec2c. Unit formatting passed, but Unit failed to compile runtime; Vet failed before Race could start.
- Exact Unit/Fuzz diagnostics: runtime/resource_scheduler_consumer_coordination_wal_lock_recovery_journal_linux_v1.go:236 declared unused local phaseRank; runtime/stdlib_list_test.go:1011-1041 used first and want fields absent from the test-case struct. Incremental Runtime Fuzz failed to build for the same seven compiler diagnostics. This is a compile failure, not a fuzz-discovered input or behavioral assertion failure.
- Lexer and Parser fuzz campaigns passed; pinned Unicode and Runner/artifact smoke passed on that ancestor. Race was skipped after Vet failed. These results do not validate the current HEAD.
- Fixed both source blockers on main: removed only the unused local (the phase-rank helper remains used for monotonic phase validation at the later transition check); added the missing Value and string fields to the existing List short-circuit test table. No test assertion was removed or weakened and no new test file was created. A follow-up source-format review also aligned the expanded struct fields before exact-HEAD formatting validation.
- Fix commit is being recorded against prior HEAD 62f267816ee7ead598fdbf9138f95c336fa0f2a4. The exact-HEAD Go run #25002 / run 50806905057 was Pending with zero job records at inspection; a new push should dispatch validation for the fixes.
- Local Go commands were not run. Confirm gofmt, Unit, Vet and incremental Runtime Fuzz on the new exact HEAD, then complete Race, remaining Fuzz, Unicode and smoke.
- P10-2404: 3/5 (60%); whole-project estimate remains 43-53% (central 48%, low confidence). This repairs validation blockers and adds no M-language capability estimate.


## P10-2404 exact-HEAD checkpoint update (2026-12-21)

- Latest main HEAD is 21682123936bf755af70cbe974d55683b33ee9f6; the short-circuit test table field alignment was corrected after source review.
- Go run #25003 targets the immediately preceding commit f449cb021544c1522146abc477c0104759d0adac and remains Pending with zero jobs; it is not exact-HEAD validation. The latest commit has no completed workflow evidence yet.
- Go #25000 still runs on ancestor 847cdc7dc4bf1ce9875b44ea4d89420514c5ec2c; Unit and Vet fail at compile blockers now fixed in main, Race is skipped, and its fuzz job is still running at the last observation.
- Whole-project estimate remains 43-53% (central 48%, low confidence); exact-current-head validation remains the next gate.


## P10-2405 - NestedJoin empty nested schema regression (2026-12-21)

- Extended the existing runtime/m_source_nested_join_expand_cancel_retry_test.go regression. In addition to the matched lazy-payload case, it now constructs a left-outer unmatched row and asserts the resulting zero-row nested table preserves the typed payload column, enumerates cleanly to EOF, and does not increase the payload thunk call count.
- No new test file and no production-code change in this checkpoint.
- Current branch baseline before this test extension: 3438eb3b598908666e36faff879324cf6daed6b7. The Go workflow #25005 / run 50807454348 is still Pending with no allocated Jobs; it targets the preceding docs-only HEAD and does not validate the new test.
- Local execution is unavailable because this environment cannot resolve github.com for cloning. Gofmt, focused tests and all CI gates remain unverified on the resulting HEAD.
- P10-2405: 2/4 (50%). Overall capability estimate unchanged at 43-53% (central 48%, low confidence).


## P10-2405 CI formatting repair (2026-12-21)

- Exact HEAD b79352154ca947d2327343e6adbe8d849f37295f passed pinned Unicode validation, but Unit failed the changed-Go-file gofmt gate on runtime/m_source_nested_join_expand_cancel_retry_test.go. Unit tests were skipped as a result.
- Formatted the appended NestedJoin lazy-payload and unmatched-empty-schema regression with gofmt; assertions and test grouping are unchanged.
- Re-run all exact-HEAD gates after this formatting-only correction. Overall project estimate remains 43-53% (central 48%, low confidence).


## P10-2406 NestedJoin comparer cancellation coverage (2026-12-21)

- Added a targeted test to the existing runtime/table_join_test.go for cancellation initiated inside a user-supplied NestedJoin comparer. It asserts context.Canceled, no partial result, and exactly one comparer invocation.
- This locks down the cancellation check already present in the comparer invocation path; no production change or new test file.
- Exact-HEAD execution remains pending. Whole-project estimate unchanged at 43-53% (central 48%, low confidence).


## P10-2406 comparer cancellation follow-up (2026-12-21)

- Strengthened the existing NestedJoin cancellation test with two key columns and distinct comparer callbacks. Cancellation in the first callback must prevent the second callback from running, in addition to preventing publication of a partial result.
- Test remains grouped in runtime/table_join_test.go; no new file or production change. Exact-HEAD validation remains pending.


## P10-2407 Local Group stats follow-up (2026-12-21)

- Race log for ancestor #25006 exposed `TestTableIterateWithStatsCapturesLocalGroupRetainedState`: GroupRetainedBytes included temporary candidate comparison-key vectors and reported 144 instead of the expected 72 bytes for three retained row slots.
- Removed the transient key-vector contribution from the retained-row metric and documented its scope. Resource-budget reservations and candidate-key lifetime are unchanged.
- Existing coverage remains in `runtime/table_stats_test.go`; no new test file. Exact-HEAD test and full CI confirmation are pending; project estimate remains 43-53% (central 48%, low confidence).


## 2026-12-21 — Equality cleanup and budget-pause follow-up

- On the Race baseline, the panicking cursor test reported Close=1 probe=1, contradicting its one-shot panic contract. Updated the shared close-failure helper to recognize the wrapped panic error and detach without probing the same iterator again.
- The right-table factory failure regression exposed stale diagnostic retention: a cursor explicitly marked pending returned a transient Close error, then recovered on retry, but the first error remained in state.cleanupErr and poisoned the successful equality comparison. Removed only that stale-cache path; completed cleanup diagnostics are still recorded by the shared helper.
- The Equality Table parent-index pause test's row limit of 1 stopped at the second table read, before a child frame existed. Increased that fixture to 2 so the test exercises the documented child-field budget pause after publishing the child.
- Commits: a56a053c06cff53007576862537b3c65b055b12e and 6348b93ae59f9c79b89863721e85332844363663; test budget correction 22ca71b691cf16a9a162203e446f2c9a681abc26.
- No new test files. Exact-HEAD CI is not yet available: Go #25024 Pending with zero Jobs; WAL formatting workflow #18 Queued. No local Go commands were executed and no validation gate is marked passed.


## 2026-12-21 — Historical Race triage and exact-main queue

- Go #25107 targets ancestor `2730c78b91d03ed6080421695ccdc165a47725d1`: Unit stopped at changed-Go gofmt; Vet, Runner smoke and pinned Unicode passed; Race failed with Join/Group retained-reservation and cleanup symptoms, aggregation replay, cross-context retained bytes, StreamJoin key-cache accounting, join-pipeline zero-row output and join-order oracle timeout. Fuzz remained in progress at last inspection (six campaigns passed, one running, three pending).
- The reported ValueEquality formatting file was corrected in commit `e627620d334e901e31b544c17b9d37d777a1307d`, already included in current main `4ddcd5359665d509be68b047d9041ec732b440d1`.
- Exact-main Go #25113 remains Pending with zero Jobs. No current-head quality gate is claimed as passed. Historical Race symptoms require exact-main reproduction before source repair.


## 2026-12-21 — P10-2433 Race diagnostics and main queue

- Current main: `f4c86226fd2f9c9620489e488e30a15a1600e1c1`; exact-HEAD Go #25114 is Pending with zero jobs.
- Historical #25107 Unit stopped at gofmt on ancestor `2730c78b91d03ed6080421695ccdc165a47725d1`; it did not execute Unit tests. Later ValueEquality formatting fix is in current main.
- Historical Race failure families include Group aggregation replay/reservation ownership, Distinct retry and cleanup, lazy Filter/Project evaluation, StreamJoin key-cache reservation, Join/Group lifecycle/output, and join-order oracle timeout. Treat as ancestor evidence pending exact-main reproduction.
- Current Group source inspection found no isolated safe fix absent exact-main failure reproduction. No production/test source changed; no new test files.
- P10-2433: 4/6 (67%); current-main CI acceptance remains open.
