# Tester review — 2027-01-01 (latest root debug.log)

## Artifact and tested revision

- Latest log upload: root `debug.log`, blob `229c700e3d91d4192177e5106529d6cb5be63268`, 19,625 characters / 265 lines.
- Upload commit: `1bb898c25150adab1a1f725fc2ec1105c9d359df` (`debug test`).
- Tester started at `1e603b355` and pulled to `6d7f32aac`. The pull changed only `docs/DEVELOPMENT_PLAN.md` and `docs/DEVELOPMENT_STATUS.md`; therefore the tested production source tree is the same as at `1e603b355`. The upload commit itself changes only `debug.log`.
- `git checkout .` reported zero updated tracked paths. The log has no final `git status`, so untracked files and final worktree cleanliness remain unknown.
- `go.mod` declares Go 1.26. Tester log does not explicitly record the installed Go version.

## Results

- `go build ./...`: PASS.
- `go test ./... -timeout=300s`: FAIL. Multiple independent failures were reported before the 5-minute timeout. The timeout occurred while running `TestFileStorePersistsEmptyAuditSnapshot`; the captured stack was in Windows `os.RemoveAll` cleanup / `CloseHandle`. This stack identifies where the timeout was observed, not a proven root cause.
- `go test ./runtime -timeout=60s`: FAIL by timeout in `TestWALManifestV1FailedAcquisitionCleanupRemovesOwnedDirectory`; stack was in Windows `os.Remove` / `RemoveDirectory`, called by `removeOwnedWALManifestLockDirectoryV1`. This is a separate observed hang from the full-suite cleanup stack; root cause is not established.
- `go vet ./...`: exit 1; no diagnostic text was retained. Do not report vet as passing.
- Group/FillUp focused gate: 0/2 PASS:
  - `TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure`: Source.Close failure is still classified as a terminal read error.
  - `TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce`: explicit Join.Close replays the completed FillUp source-Close diagnostic. Diagnostic snapshot: outer validator completed-child = `FillUp source close failed`; Join `closeErr` and `closedResultErr` both contain it; terminal fields are nil; `left=nil`, `leftCloseComplete=true`.
- Group retry-history gate: lazy and plain local-streaming subtests pass; `local_streaming_with_GroupLazy_child` fails because the final retry retains only `final child cleanup failure`, losing the earlier cleanup diagnostic. `TestGroupCloseCachesChildRetryDiagnosticAcrossReservationRecovery` passes.
- WAL isolation:
  - `TestWALRetentionIntentTempCleanupPreservesSubstitutedQuarantineOnRenameFailureV1`: PASS (0.31s).
  - `TestRecoverFileWALRotationV1ReconcilesUncertainCASInsideRecovery`: PASS (5.00s).
  - These isolated passes do not explain the full-suite timeout or the separate 60-second timeout in the WAL manifest lock-directory cleanup test.
- The log contains no new Expand EOF Cleanup or LocalGroup retry/handoff focused run; their previous 5/5 results are not re-established by this run.
- No race, coverage, fuzz, benchmark, or final worktree-status result is present.

## Failure clusters to keep separate

1. Iterator cleanup classification/publication: Group Source.Close vs terminal read error; completed FillUp Close replayed by Join.Close; GroupLazy nested child loses earlier retry diagnostic.
2. Windows filesystem/test cleanup: full suite hangs in TempDir RemoveAll; Runtime suite hangs in owned WAL lock directory Remove. Do not infer a common cause from stack locations alone. Two other WAL tests pass in isolation.
3. Independent Runtime behavior/budget failures reported by the full suite: ListValueSet structural/statistics behavior; Record/Table/CSV allocation reservation and conversion; NestedJoin lineage; typed lazy argument validation and EmbeddedDocument descriptors; nested type-match scratch accounting; MatchingRows storage/growth ordering; lazy projection allocations; Combine/Distinct semantics and retained-budget/context transfer; Distinct comparer checkpoint; and fused Project/Distinct plan shape.

## Next focused validation

Run on current main after pulling it, preserving all existing assertions:

```powershell
go test ./runtime -run '^(TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError|TestExpandWrappersKeepNestedNextCleanupFailureRetryable|TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable|TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals|TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError)$' -count=1 -v -timeout=180s

go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce)$' -count=1 -v -timeout=120s

go test ./runtime -run '^TestGroupClose(RetainsEarlierDiagnosticWhenRetryCompletesWithError|CachesChildRetryDiagnosticAcrossReservationRecovery)$' -count=1 -v -timeout=120s

go test ./runtime -run '^(TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure|TestGroupFilterProjectDistinctRetriesSourceCloseAfterEOF|TestGroupFilterProjectDistinctRetriesRepeatedSourceCloseFailuresAfterEOF|TestConsumeLocalGroupNextCloseHandoffRetiresPublicationButPreservesDescendant|TestClearTableIteratorCloseAttemptedFromNextRetiresLocalGroupDescendantHandoff)$' -count=1 -v -timeout=180s

go test ./runtime -run '^(TestWALManifestV1FailedAcquisitionCleanupRemovesOwnedDirectory|TestWALRetentionIntentTempCleanupPreservesSubstitutedQuarantineOnRenameFailureV1|TestRecoverFileWALRotationV1ReconcilesUncertainCASInsideRecovery)$' -count=1 -v -timeout=180s
```

Only after the focused gates complete should Runtime and repository-wide suites be retried. Capture the complete new log and final `git status --short --branch` including untracked files.

## Execution provenance

No assistant-local checkout or Go command was run. This review is based on the Tester-uploaded log and GitHub source readback only; no local build/test/vet/race/coverage/fuzz/benchmark result is claimed.


## Follow-up Tester review — latest root debug.log (upload 2027-01-01)

### Artifact and tested source
- Latest log: root `debug.log`, blob SHA `1822c1b422d64182766cca53086ede79e4debfc8`, 34,556 characters / 349 lines.
- Upload commit: `41d599a240e05fc988e3c0c2950d6c60b3a69023` (`debug test`); commit diff changes only `debug.log`.
- Tester pulled `1bb898c25..0470a3447`, adding only `docs/TESTER_REVIEW_2027-01-01_latest.md`. Therefore it tested the same production source state as the previous log; no production fix was included.
- `go.mod`: Go 1.26. No final `git status` appears in the log; worktree cleanliness, especially untracked files, is unknown.
- The GitHub connector available in this session can fetch files/commits but does not expose recursive Git Tree retrieval. I did not claim a fresh complete-tree enumeration.

### Results in this run
- `go build ./...`: PASS.
- `go test ./... -timeout=300s`: FAIL by timeout at 301.878s in `TestWALRetentionRecoveryPreservesCandidatesWhenDirectoryBecomesSymlinkV1`. Stack is in Windows `os.Lstat`, called at `recoverQuarantinedWALRetentionSegmentWithExpectedInfoV1` (retention-finalize source around line 295). This records the observed blocking point, not a proven root cause.
- `go test ./runtime -timeout=60s`: FAIL by timeout at 61.854s in `TestWALManifestV1FileStoreCASAndRestart`; stack is in Windows `os.RemoveAll` / `Deleteat` during `testing.T.TempDir` cleanup. This is distinct from the full-suite Lstat hang.
- `go vet ./...`: exit 1; no diagnostic text retained.
- Expand EOF Cleanup gate: 5/5 PASS.
- Group/FillUp classification gate: 0/2 PASS. Group Source.Close is still misclassified as a terminal read error; explicit Join.Close still replays the already-published FillUp source-Close diagnostic. Join snapshot remains: outer completed-child and Join close/closed-result contain the same error; Join terminal fields nil; left detached and marked close-complete.
- Group Close retry-history gate: one of two top-level tests PASS. Lazy and plain local-streaming subtests pass; local-streaming with a GroupLazy child still loses the earlier cleanup failure and returns only the final child cleanup failure. Reservation-recovery history test passes.
- LocalGroup/fused wrapper retry/handoff gate: 5/5 PASS, including the P10-2327 retry; source Close count reaches 2, retry returns nil, outer pending state clears, and semantic LocalGroup detaches.
- WAL focused gate: 3/3 PASS: `TestWALManifestV1FailedAcquisitionCleanupRemovesOwnedDirectory` (0.25s), `TestWALRetentionIntentTempCleanupPreservesSubstitutedQuarantineOnRenameFailureV1` (0.46s), and `TestRecoverFileWALRotationV1ReconcilesUncertainCASInsideRecovery` (4.33s).
- No race, coverage, fuzz, or benchmark result. No final Tester worktree status.

### Interpretation and next work
1. The previously isolated WAL tests pass, but the full Runtime suite now hangs in a different WAL test's TempDir cleanup, while the full repository suite hangs in a symlink-directory recovery path at Lstat. Do not merge these into one root cause. Run each exact hanging test alone with `-count=1 -v -timeout=...`, then inspect whether the hang is reproducible outside suite ordering and whether Windows symlink support/cleanup leaves a path that blocks metadata lookup.
2. Keep Group Source.Close classification, Join duplicate publication, and GroupLazy first-error retention as three independent unresolved iterator defects. No production source was changed in this Tester run.
3. Preserve the newly reconfirmed Expand 5/5 and LocalGroup retry/handoff 5/5 gates.
4. Next commands:
   ```powershell
   go test ./runtime -run '^TestWALRetentionRecoveryPreservesCandidatesWhenDirectoryBecomesSymlinkV1$' -count=1 -v -timeout=120s
   go test ./runtime -run '^TestWALManifestV1FileStoreCASAndRestart$' -count=1 -v -timeout=120s
   go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce)$' -count=1 -v -timeout=120s
   go test ./runtime -run '^TestGroupClose(RetainsEarlierDiagnosticWhenRetryCompletesWithError|CachesChildRetryDiagnosticAcrossReservationRecovery)$' -count=1 -v -timeout=120s
   ```
5. No assistant-local checkout or Go commands were run. All build/test/vet statements above are from the uploaded Tester log; no local verification is claimed.

## 2027-01-01 — latest Tester log and Group cleanup repair (validation pending)

- Latest root `debug.log`: blob `e7606e7bdb3b0af44adea491f43645f65a5d5d70`, 21,582 bytes / 293 lines. Complete recursive Git Tree: 5,314 entries, `truncated=false`; only root `debug.log`. `go.mod` is Go 1.26.
- Tester pulled `41d599a24..886521d09`, which changed only documentation. The uploaded log commit `38b6b7b9` also changed only `debug.log`; therefore all Tester results below are for the unchanged production source state at `886521d`.
- Tester: `go vet ./...` PASS; `go build ./...` exit 1 without retained diagnostics; `go test ./... -timeout=300s` timed out at 301.045s during TempDir `RemoveAll` in `TestFileTaskResultRunIndexConcurrentWritersRemainConsistent`; `go test ./runtime -timeout=60s` timed out at 61.435s during `os.MkdirTemp` in `TestWALManifestV1AtomicWriterJoinsPrimaryAndTempCloseFailures/chmod`. These are distinct observed Windows filesystem stacks; no shared root cause is established.
- WAL isolation tests `TestWALRetentionRecoveryPreservesCandidatesWhenDirectoryBecomesSymlinkV1` and `TestWALManifestV1FileStoreCASAndRestart` both passed. Group/FillUp classification: 0/2; Group Close retry-history: 1/2, with nested GroupLazy child losing the first cleanup failure. No new Expand or LocalGroup handoff run; no race, coverage, fuzz, benchmark, or final Tester worktree status.
- Repair commit `7ee55f4c6df63b6dccf4a93f2d77a80763fe43b0` (`fix(runtime): preserve Group cleanup diagnostic history`) changes `runtime/table_iterator.go` and `runtime/table_group_lazy.go`. It keeps a completed LocalGroup Close-only diagnostic out of validator `terminalErr` when no stable read/operation cause exists; `closedResultErr` remains the Next replay snapshot and Close history remains independently observable. It also retains GroupLazy's first concrete child cleanup failure outside the LocalGroup published-handoff retirement set, so a completing retry that reports a second error does not erase the first.
- These are remote GitHub Git Data API changes; no assistant-local checkout, gofmt, build, test, vet, race, coverage, fuzz, or benchmark was run. Both production fixes are UNVERIFIED pending a Tester log that includes commit `7ee55f4`. Public API, resource ownership, concurrency, and allocation policy are unchanged.
- Still open: FillUp/Join explicit Close duplicate publication; independent List/Record/Table budget and conversion failures; NestedJoin lineage; typed lazy validation/EmbeddedDocument; MatchingRows and lazy projection admission; Combine/Distinct context and plan behavior; Windows filesystem timeout investigations. Do not merge these clusters into one root cause.
- Next focused commands after pulling current main:

```powershell
go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce)$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestGroupClose(RetainsEarlierDiagnosticWhenRetryCompletesWithError|CachesChildRetryDiagnosticAcrossReservationRecovery)$' -count=1 -v -timeout=120s
go test ./runtime -run '^(TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure|TestGroupFilterProjectDistinctRetriesSourceCloseAfterEOF|TestGroupFilterProjectDistinctRetriesRepeatedSourceCloseFailuresAfterEOF|TestConsumeLocalGroupNextCloseHandoffRetiresPublicationButPreservesDescendant|TestClearTableIteratorCloseAttemptedFromNextRetiresLocalGroupDescendantHandoff)$' -count=1 -v -timeout=180s
go test ./runtime -run '^(TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError|TestExpandWrappersKeepNestedNextCleanupFailureRetryable|TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable|TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals|TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError)$' -count=1 -v -timeout=180s
go vet ./...
```

- Whole-project estimate unchanged at 43–53% (central 48%, low confidence); no milestone progress is claimed.

## Follow-up — 2027-01-01 (latest root debug.log at 93d8940)

- Current remote main at review: `93d894000e5a8f5dfc54582ad8b82c1cc32ddcc4` (`debug test`); its only changed path is root `debug.log`. Recursive Git Tree contains 5,314 entries and reports `truncated=false`. Exactly one root-level `debug*.log` exists: `debug.log`, blob `84e51eb8700af5b12687e693b608f9f44188fd75`, 6,030 bytes. The preceding source commit is `eaa322716aa212b28935e97ef531511fb9659367`; the Tester log says it pulled `38b6b7b9e..eaa322716`, including documentation and Group cleanup changes.
- Latest Tester log: `go vet ./...` exited 1; no diagnostic text was retained, so cause is unknown. `go test ./... -timeout=300s` timed out at 300.881s in Runtime while `TestRecoverFileWALRotationV1RejectsNonRegularCommittedActivePath/directory` was running. Captured stack blocks in Windows `syscall.ReadFile` / `io.ReadAll` from `LoadFileResourceRecoveryTaskConsumerWALRotationIntentV1` (intent loader), reached through fixture intent rewrite/commit. This identifies the observed blocking location only; it does not establish why the read blocked or prove a production defect. The log contains no `go build ./...` result, no focused Expand or Group gate, no race/coverage/benchmark result, and no final `git status`.
- `git checkout .` reported zero updated tracked paths and `git pull` succeeded. Because the log omits final status, do not infer the Tester worktree was clean or that no untracked files existed. The Tester run used source HEAD `eaa3227`; current `93d8940` adds only the uploaded log.
- Expand remains a priority, but this log does not rerun the five required Expand EOF-cleanup tests. The earlier documented 5/5 result is historical and is not a fresh result for this run. The Group cleanup fixes in `7ee55f4` likewise were not exercised by this log's focused gates; the latest full-suite timeout does not prove those targeted fixes pass or fail.
- No assistant-local checkout or Go command was executed. No production source was changed in this review. All validation results above are Tester-provided. Root cause of the Windows WAL intent read timeout and the `go vet` exit remain unresolved; keep them separate from iterator cleanup defects.

### Next focused validation after pulling current main

```powershell
go test ./runtime -run '^(TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError|TestExpandWrappersKeepNestedNextCleanupFailureRetryable|TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable|TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals|TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError)$' -count=1 -v -timeout=180s
go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce)$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestGroupClose(RetainsEarlierDiagnosticWhenRetryCompletesWithError|CachesChildRetryDiagnosticAcrossReservationRecovery)$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestRecoverFileWALRotationV1RejectsNonRegularCommittedActivePath/directory$' -count=1 -v -timeout=120s
go vet ./...
```

- If the isolated WAL subtest still blocks, inspect the complete stack and the exact intent-file path/metadata before changing file-open or read behavior. Do not weaken the regular-file identity checks or change retry semantics based only on the current stack. Only after focused gates finish should Runtime/full-suite tests be retried.


## Follow-up — 2027-01-01 (latest root debug.log at db59e29)

- Current remote `main` at review: `db59e2956f2b8ca6d0622cde8741fd9331d61aea` (`debug test`), parent `bab51a71499dbb2d4712a1d27a01177e45f7ecda`; this commit changes only root `debug.log`. Recursive Git Tree has 5,314 entries, `truncated=false`. The only root-level `debug*.log` is `debug.log`, blob `0a0c2fc858216e2f74a84e13ae8d8f7de97f7a2a`, 32,248 bytes. The tester pulled `93d8940..bab51a7`; the tested source is therefore `bab51a7` and this `db59e29` commit only adds the log.
- `git checkout .` and `git pull` both exited 0. As before, the log does not include final `git status`; worktree cleanliness and untracked-file state are unknown.
- `go vet ./...` exited 0. A later separate `go vet` invocation exited 1 with “no Go files in D:\\github\\go-m”; this is a command invocation without package arguments, not a diagnostic from `go vet ./...`.
- `go test ./... -timeout=300s` exited 1. There are 26 unique failing test names (29 failure records because the two Group/F​​illUp cases repeat in the focused run), spanning distinct clusters: ListValueSet structural/scalar indexing (2); Record rename/reorder/from-table/to-table workspace accounting (4); Table.FromList and Table.ToList CSV peak scratch budget (2); NestedJoin right-outer synthetic-column lineage (1); typed-lazy validation, EmbeddedDocument type/value integration and nested record scratch (3); MatchingRows rule/capacity reservation order (5); lazy column projection allocation accounting (4 subtests); Combine/Distinct reservation transfer, explicit table type, comparer retry, fused plan, and host-cancel handoff (5); plus FillUp/Join and Group/Filter/Project/Distinct cleanup propagation/retry (3). Keep these as separate root-cause clusters; do not loosen exact budget assertions or combine them under a generic resource-budget issue.
- The full Runtime run timed out after 301.088s in `TestTaskResultPaginationAcrossStores/file`. The captured Windows stack is blocked in `syscall.FlushFileBuffers` / `os.File.Sync`, called by `FileTableIncrementalTaskResultStore.writeRecord` at `runtime/table_incremental_execution_result_store.go:269`, via `writeRecordWithIndex` and `Begin`. This differs from the previous WAL-intent `ReadFile` timeout. The WAL directory subtest now passes independently in 2.15s; do not treat the earlier timeout as persistent without reproduction.
- Expand required gate: 5/5 passed, including both wrapper orders (`expand-list-over-expand-table` and `expand-table-over-expand-list`). Group diagnostic retention gates: 2/2 passed. WAL non-regular-directory recovery subtest: passed. These are fresh Tester results on source `bab51a7`.
- Group/F​​illUp cleanup propagation gate: both tests failed. `TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce` reports the completed FillUp source Close failure again from explicit Join Close even though Next already published it and the left/right source Close counts remain 1/1. `TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure` reports that a completed LocalGroup source Close diagnostic is stored in `validatingTableIterator.terminalErr`, violating the separation between terminal operation errors and completed Close history. `TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure` also fails: the first and retry Close boundaries do not complete the retained cleanup; the test observes a second leaf Close call but the cleanup remains pending. The diagnostic stack shows the source Close originated inside nested `validatingTableIterator.finish` → `localGroupStreamingIterator.pullCandidate` → `filterThenProjectDistinctTableIterator.Next`; this is an ownership/handoff chain, not evidence that Group's already-passing diagnostic-history tests regressed. Root cause is not yet fully established; no speculative production patch was applied.
- No assistant-local checkout, gofmt, Go build, Go test, race, coverage, fuzz, or benchmark was run. No production source was modified. All validation results above are Tester-provided. The exact Windows flush timeout must be isolated before changing file sync semantics.

### Next focused validation after pulling current main

```powershell
go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce|TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure)$' -count=1 -v -timeout=180s
go test ./runtime -run '^TestTaskResultPaginationAcrossStores/file$' -count=1 -v -timeout=180s
go test ./runtime -run '^(TestListValueSetAddWithContextResumesStructuralDuplicateCheck|TestListValueSetStatsSeparateScalarAndStructuralWork|TestRecordRenameFieldsReservesPairProcessingWorkspaceAtomically|TestRecordFromTableChargesRetainedFieldBeforeAppend|TestRecordReorderFieldsReservesWorkspaceBeforeAllocation|TestRecordToTableReservesRowBeforeForcingLazyField|TestTableFromListDynamicSourceStopsAtRowBudgetWithoutPublishingTable|TestTableToListCSVQuotePeakScratchBudgetBoundary|TestNestedJoinRightOuterExpandAllUnmatchedRowsAndNullableSchema|TestNativeArgumentValidationDoesNotConsumeTypedLazyTable|TestEmbeddedDocumentParticipatesInValueAndRecordStandardLibrary|TestEmbeddedDocumentWorksAsTypeDescriptorAndErrorRecord|TestValueMatchesNestedRecordTypesShareScratchBudget|TestMatchingRowsReservesRuleStorageBeforeAllocation|TestMatchingRowsBudgetsExplicitCriteriaColumnsOnce|TestMatchingRowsBudgetsExplicitListCriteriaMaterialization|TestMatchingRowsDynamicCapacityBudgetPrecedesListDemand|TestMatchingRowsDynamicGrowthBudgetStopsBeforeNextEntry|TestCombineDistinctTransfersOnlyRetainedBudgetAcrossContexts|TestStandardLibraryTableCombineAcceptsExplicitTableType|TestDistinctComparerArgumentBudgetFailureDoesNotInvokeCallbackAndRetries|TestProjectDistinctUsesFusedIteratorAndPreservesProjectedSemantics|TestDistinctComparerCheckpointSurvivesHostCancelAndBudgetHandoff)$' -count=1 -v -timeout=180s
go test ./runtime -run '^(TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError|TestExpandWrappersKeepNestedNextCleanupFailureRetryable|TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable|TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals|TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError)$' -count=1 -v -timeout=180s
go vet ./...
```

- First priority is to repair and retest the three Group/F​​illUp ownership-boundary failures without reclassifying Close-only diagnostics as terminal reads or skipping a caller-visible retry boundary. Then isolate the file-store sync test. Continue the remaining budget, lineage, value-type, and plan-semantic clusters independently. Only after these gates stabilize should the full Runtime and repository suites be rerun.


## Follow-up — 2027-01-01 (Tester log at 48bbb8f)

- Latest root log: `debug.log`, blob `4664c5fa6ffd7eefb80e80a30b7c399ae2e973f3`, 21,022 bytes. Recursive Git Tree: 5,314 entries, `truncated=false`; this is the only root `debug*.log`. The log commit `48bbb8f1` changes only `debug.log`; its parent `930d2990` is the source/documentation state pulled by Tester. No final `git status` was recorded, so worktree cleanliness is unknown.
- Tester: `go vet ./...` exit 1 with no diagnostic text retained. `go test ./... -timeout=300s` timed out at 302.900s in `TestWALRetentionIntentV1RetriesPublishedPhaseAfterDirectorySyncFailure`; the captured Windows stack blocks in `os.Lstat` inside `validateResourceRecoveryTaskConsumerWALRetentionDirectoryV1` (retention-intent source line 312), reached through intent Load/Save and test line 401. This is a new observed hang; do not merge it with prior WAL ReadFile, FlushFileBuffers, or TempDir cleanup timeouts.
- Focused Group/F​​illUp gate remains 0/3: duplicate FillUp Close diagnostic from explicit Join.Close; semantic LocalGroup Close-only diagnostic appears in validator.terminalErr; P10-2327 retry still returns a stale retained-cleanup marker after the leaf Close retry and LocalGroup detaches. Keep these as separate defects.
- `TestTaskResultPaginationAcrossStores/file` passed (5.26s). Required Expand EOF-cleanup gate passed 5/5. These are fresh Tester results on source `930d2990`.
- Root-cause review found two narrow state-channel issues and applies two production changes: (1) when a completed Close-only result belongs to a semantic LocalGroup but its Next-handoff marker has already been consumed by a transparent/fused wrapper, keep it in the cleanup history channel rather than assigning it to validator.terminalErr; (2) reset streamJoinIterator.closedResultErr at each explicit Close so the Close result is rebuilt from current ownership state, while immutable terminal Next replay remains in terminalResultErr. Existing focused regression tests cover both behaviors.
- P10-2327 retry/handoff remains unresolved; no change was made to its retry boundary. The WAL directory Lstat timeout remains unisolated. No assistant-local checkout, gofmt, build, test, vet, race, coverage, fuzz, or benchmark was run. The source changes are remote Git objects and remain unverified until Tester runs the focused gates.

### Next focused validation

```powershell
go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce)$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure$' -count=1 -v -timeout=180s
go test ./runtime -run '^TestWALRetentionIntentV1RetriesPublishedPhaseAfterDirectorySyncFailure$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestTaskResultPaginationAcrossStores/file$' -count=1 -v -timeout=120s
go test ./runtime -run '^(TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError|TestExpandWrappersKeepNestedNextCleanupFailureRetryable|TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable|TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals|TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError)$' -count=1 -v -timeout=180s
go vet ./...
```


## Follow-up — 2027-01-01 (Tester log at e1ded19)

- Latest root log: `debug.log`, blob `34eabe22282398bafbacfd0883dd085ae48d990a`, 21,523 bytes. Recursive Tree: 5,314 entries, `truncated=false`; this is the only root `debug*.log`. Tester pulled `48bbb8f1..0f49d008`; tested source HEAD is `0f49d008`. Latest log commit `e1ded196` changes only `debug.log`. No final `git status` was captured; do not infer worktree cleanliness.
- `go vet ./...` exited 1 with no retained diagnostic text. `go test ./... -timeout=300s` timed out at 301.068s in `TestWALRetentionIntentV1DurablePhaseProgression`; the Windows stack blocks in `os.Rename` / `internal/syscall/windows.MoveFileEx` at `saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1` line 253 while publishing the next intent phase. This is distinct from the previous `Lstat` hang. The isolated `TestWALRetentionIntentV1RetriesPublishedPhaseAfterDirectorySyncFailure` passes in 1.17s, so that earlier isolated case is not currently reproduced.
- Focused Group/F​​illUp propagation: both selected tests still fail. FillUp's completed Close diagnostic is still replayed by explicit Join.Close; Group's pure source Close failure is still classified as a terminal read error. P10-2327 retry still fails: leaf Close call 2 occurs, the nested LocalGroup detaches and reports no remaining cleanup ownership, but its `closeErr` and the root result retain the stale `pipeline cleanup remains pending` marker. These remain separate issues.
- `TestTaskResultPaginationAcrossStores/file` passes (8.38s); Expand EOF cleanup gate passes 5/5; isolated `RetriesPublishedPhaseAfterDirectorySyncFailure` passes. These results are fresh on source `0f49d008`.
- Follow-up root-cause correction: the prior LocalGroup fix changed a later Close-only classification branch, but missed the earlier `cleanupOnly` branch that can assign a completed child Close result directly to `terminalErr`. The stable-operation channel can also mirror the semantic LocalGroup's Close diagnostic; now strip the exact semantic group's known cleanup causes before retaining a terminal operation error. For FillUp/Join, outer validator inference now marks the Join's own completed-FillUp publication flag; explicit Join.Close snapshots the previously published result before rebuilding its cache, allowing exact duplicate suppression while still recalculating current cleanup state.
- P10-2327 stale handoff reconciliation and the Windows `MoveFileEx` hang remain unmodified pending more precise isolation. No assistant-local checkout, gofmt, build, test, vet, race, coverage, fuzz, or benchmark was run. All test results above are Tester-provided; new source changes are remote and await Tester validation.

### Next focused validation

```powershell
go test ./runtime -run '^(TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure|TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce)$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure$' -count=1 -v -timeout=180s
go test ./runtime -run '^TestWALRetentionIntentV1DurablePhaseProgression$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestWALRetentionIntentV1RetriesPublishedPhaseAfterDirectorySyncFailure$' -count=1 -v -timeout=120s
go test ./runtime -run '^TestTaskResultPaginationAcrossStores/file$' -count=1 -v -timeout=120s
go test ./runtime -run '^(TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError|TestExpandWrappersKeepNestedNextCleanupFailureRetryable|TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable|TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals|TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError)$' -count=1 -v -timeout=180s
go vet ./...
```
