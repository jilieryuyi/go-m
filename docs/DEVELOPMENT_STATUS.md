

## 2026-12-27 — P10-3729: Repeated cancellation in Window/Filter/Project/Distinct

- Latest user-reported local failure: `TestWindowFilterProjectDistinctRecoversAcrossRepeatedCancellations`.
- Confirmed current `main` HEAD before editing: `1725e8af749113155c72cb9aa795094c2c271e63`. Inspected `runtime/table_window.go` and the existing `runtime/table_filter_project_distinct_repeated_cancel_test.go` regression group.
- The exact reported test name is not present in the current-main runtime test tree. The closest committed coverage, `TestFilterProjectDistinctResumesAcrossRepeatedProjectionCancellation`, already lives in the shared repeated-cancellation test file and verifies retained projection fields, source-row ownership, and callback counts across two canceled contexts.
- No production change was made: without the exact failing fixture/body, changing Window or fused-pipeline ownership would be speculative and risks masking a fixture mismatch or breaking retry semantics. Next step is to reconcile the local test body with current main, add it to the existing test group, then patch the precise state boundary.
- Plan: P10-3729 is 2/5 checkpoints complete (40%); implementation and local execution pending. This GitHub-only session cannot run Go tests or gofmt. CI results are intentionally ignored; no test pass claimed.
