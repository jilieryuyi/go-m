### P10-3395 — Trace partial Distinct reservation transfer in fused retries (2026-12-26)

- [x] Re-read the current `main` HEAD and the P10-3394 implementation: `distinctTableIterator.reserveResource` transfers only the retained index/fallback reservation; comparer callback-token migration is in standalone `distinctTableIterator.Next`.
- [x] Re-read the existing Distinct comparer/fallback budget tests and confirm they assert exact ownership/refund balances; retain these tests in their existing module files rather than creating new files.
- [x] Inspect `runtime/table_reservation.go`: an individual `retainedByteReservation.Transfer` delegates the balance move to `EvaluationContext.transferBytesTo` and changes its owner pointer only after that call succeeds. The token itself therefore has no post-transfer partial-update window.
- [x] Inspect current fused Join/Filter/Project/Distinct paths against the newly supplied failures. `streamJoinIterator.initialize` transfers the materialized build snapshot only while building; once initialized, the retained Join index and match-tracking reservations have no visible per-Next context handoff. Fused Distinct wrappers also explicitly leave their callback reservation slices with the invoking context.
- [x] Confirm the projection budget regression is in the existing `runtime/table_pipeline_fusion_budget_test.go`; no new test file is needed.
- [ ] Trace exact byte ownership for the Join's `materializedRightReservation`, `indexReservation`, `matchTrackingReservation`, fallback key cache and the fused filter callback tokens; establish which tokens account for 1173 and 974 bytes.
- [ ] Correct the Join/fused reservation handoff and successful callback temporary-budget release without changing cumulative work charges or retry semantics.
- [ ] Run the three supplied tests, adjacent Join/Distinct handoff and fused projection budget tests, then `go test ./...`. Ignore CI.
- Status: 5/8 checkpoints complete (62.5%). Source inspection identifies concrete missing handoff/release paths, but exact byte attribution and Go validation remain outstanding.

### P10-3396 — Resolve Join handoff and fused projection temporary-budget regressions (2026-12-26)

- [ ] Reproduce and attribute the 1173-byte and 974-byte first-context balances to individual retained reservation tokens.
- [ ] Transfer every live Join-owned reservation required by the active iterator state when a retry arrives with a new EvaluationContext; preserve transactional failure behavior and do not migrate cumulative non-owned work charges.
- [ ] Align fused Filter→Project→Distinct callback reservation ownership with the established cross-context retry contract; keep committed callback decisions from being replayed.
- [ ] Release successful Filter→Project callback temporary budget after its decision is committed; preserve failed-refund owners for retry and keep existing cleanup error behavior.
- [ ] Add/adjust regression assertions in the existing `runtime/table_join_filter_project_distinct_retry_test.go` and `runtime/table_pipeline_fusion_budget_test.go` only.
- [ ] Run targeted tests and full `go test ./...`; ignore CI.
- Status: 0/6 checkpoints complete (0%). No production code changed yet; Go test execution is unavailable through the current GitHub-only repository connection.
