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