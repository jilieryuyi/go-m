

### P10-3729 — Investigate repeated cancellation in Window → Filter → Project → Distinct composition (2026-12-27)

- [x] Confirm current `main` HEAD and inspect the Window iterator implementation plus the existing Filter → Project → Distinct repeated-cancellation regression group.
- [x] Keep related regression coverage in the existing module test files (`runtime/table_pipeline_composition_acceptance_test.go` and `runtime/table_pipeline_fusion_test.go`); no additional test file is needed.
- [x] Reconcile the reported tests with `runtime/table_pipeline_composition_acceptance_test.go`; the repeated-cancellation and order/demand regressions are already grouped in that module's acceptance test file. The independent fusion EOF regression is in the existing `runtime/table_pipeline_fusion_test.go`.
- [x] Add fused Filter/Project/Distinct EOF cleanup retry in `runtime/table_pipeline_fusion.go` (first pass; user rerun showed this alone was insufficient).
- [x] Fix the lower ownership boundary in `validatingTableIterator.finish`: cleanup-only EOF now drains that validator's complete child cleanup chain through bounded `retryTableIteratorEOFCleanup` before returning clean EOF. This prevents a validator's one-shot Close from consuming a nested deferral and leaking the synthetic pending marker to the public iterator.
- [x] Correct the cleanup-only classification binding in `finish` (`cleanupOnly := errors.As(...)`) so the new branch is defined before it is tested; this was caught by source review before local compilation.
- [x] Preserve the distinction between concrete cleanup failures and synthetic deferred-cleanup markers: the latter must remain visible at EOF and wait for the caller's explicit `Close`, rather than being consumed by an eager retry in fused or validating `Next`.
- [x] Handle the complementary clean-EOF shape `(ok=false, err=nil)` when a descendant already advertises Next-close provenance and pending resources; fused iterators now surface a cleanup-only handoff instead of eagerly draining it.
- [x] Extend the randomized deferred-EOF regression across both fused iterator orders and assert child ownership remains attached until explicit Close succeeds.
- [x] Align the regression comment with its two-order coverage; source review confirms the clean-EOF handoff is applied symmetrically in both fused Next paths.
- [ ] Run the focused Window/Filter/Project/Distinct tests and the local full suite; ignore all CI results.
- Status: 4/5 checkpoints complete (80%); production cleanup retry and both deferred-EOF entry shapes updated, focused/local executable validation pending. No test pass claimed.
