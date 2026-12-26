

### P10-3729 — Investigate repeated cancellation in Window → Filter → Project → Distinct composition (2026-12-27)

- [x] Confirm current `main` HEAD and inspect the Window iterator implementation plus the existing Filter → Project → Distinct repeated-cancellation regression group.
- [x] Confirm the existing regression coverage is grouped in `runtime/table_filter_project_distinct_repeated_cancel_test.go`; do not create a separate test file for this module.
- [ ] Reconcile the reported `TestWindowFilterProjectDistinctRecoversAcrossRepeatedCancellations` with the exact current-main fixture and identify which iterator boundary loses retry state. The reported test name is not present in the current-main test tree, so the local failure cannot yet be mapped to a committed test body.
- [ ] Add the regression beside the existing repeated-cancellation tests, then make the smallest production fix at the owning iterator boundary.
- [ ] Run the focused Window/Filter/Project/Distinct tests and the local full suite; ignore all CI results.
- Status: 2/5 investigation checkpoints complete (40%); implementation and executable validation pending. No test pass claimed.
