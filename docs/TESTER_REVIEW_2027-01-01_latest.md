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
