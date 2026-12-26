

### P10-3729 — Investigate repeated cancellation in Window → Filter → Project → Distinct composition (2026-12-27)

- [x] Confirm current `main` HEAD and inspect the Window iterator implementation plus the existing Filter → Project → Distinct repeated-cancellation regression group.
- [x] Keep related regression coverage in the existing module test files (`runtime/table_pipeline_composition_acceptance_test.go` and `runtime/table_pipeline_fusion_test.go`); no additional test file is needed.
- [x] Reconcile the reported tests with `runtime/table_pipeline_composition_acceptance_test.go`; the repeated-cancellation and order/demand regressions are already grouped in that module's acceptance test file. The independent fusion EOF regression is in the existing `runtime/table_pipeline_fusion_test.go`.
- [x] Fix both fused Filter/Project/Distinct iterator variants in `runtime/table_pipeline_fusion.go`: on cleanup-only or plain child EOF, call the bounded `retryTableIteratorEOFCleanup` on the complete fused ownership subtree. This clears nested Next-triggered Close deferrals and retries child cleanup plus Distinct/callback reservations before publishing EOF.
- [ ] Run the focused Window/Filter/Project/Distinct tests and the local full suite; ignore all CI results.
- Status: 4/5 checkpoints complete (80%); production fix committed, focused/local executable validation pending. No test pass claimed.
