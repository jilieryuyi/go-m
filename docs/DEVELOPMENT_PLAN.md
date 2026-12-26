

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
- [x] Preserve child cleanup-only diagnostics in both fused Next error paths without spending another Close attempt inside the same Next call.
- [x] Treat an authoritative pending-cleanup probe as sufficient to defer plain EOF in both fused iterator orders, even when a Close-attempt marker is absent.
- [x] Strengthen the existing randomized regression so both fused orders exercise pending EOF with and without Close-attempt provenance; keep the cases in the existing module test file.
- [x] Make both fused cleanup-state probes distinguish retained child ownership from actual pending cleanup; include local row checkpoints/reservations and conservatively retain unknown or panicking child state.
- [x] Propagate child cleanup-state results through validating, filter/project/transform/Distinct, deferred, Window/Condition/LastN, and Unpivot owners; preserve each wrapper's independent local reservations and working sets.
- [x] Drain synthetic nested validating-iterator Next-triggered Close deferrals at the Window EOF ownership boundary; keep concrete cleanup failures pending for the caller's next explicit Close retry.
- [x] Make the first caller-driven Close after a Next-triggered deferral advance the retained child's retry (rather than consuming a second synthetic skip), and preserve cleanup-only classification while a closed validator still owns a deferred child boundary.
- [x] Keep Window's ordinary clean-EOF Close to one attempt; only a synthetic deferred-cleanup handoff is drained by the bounded retry helper.
- [x] Keep Window's nil-but-incomplete Close marker attempt-local: do not persist synthetic deferred cleanup in durable `closeErr`, so a later successful explicit Close clears the diagnostic.
- [x] On successful child detachment, scrub any previously cached synthetic deferred-cleanup marker from Validating and Window `closeErr`; classify a closed validator's retained-child handoff from the replayed error itself, not only its local diagnostic fields.
- [x] Honor explicit cleanup-state evidence at Validating EOF even when the child lacks a Close-attempt marker; keep the first Close deferred and let the next explicit owner Close retry it.
- [x] Extend the existing fusion regression to cover completed and pending descendants through nested validating/deferred and adjacent iterator-owner wrappers.
- [x] At clean EOF, preserve an explicitly pending child that has no Close-attempt provenance as a cleanup-only handoff; defer its next Close to the caller instead of issuing a duplicate attempt during the same finish stack.
- [x] Release the fused Project/Filter/Distinct source-row ownership checkpoint before closing/detaching the child; retain the child and retry the row refund if release fails. Extend the existing retryable-pending-row regression to assert cleanup state is clear after successful Close.
- [x] Treat a deferred-cleanup error as a handoff only when it consists solely of the synthetic marker; if it also carries a concrete cleanup failure, continue the bounded nested EOF retry.
- [x] Drop an initial cleanup diagnostic after a previously pending owner chain successfully settles; preserve a concrete failure from the final retry.
- [x] Preserve the validating iterator's first Close diagnostic when TransformRows publishes a terminal source-read failure, and keep that combined terminal snapshot stable across later cleanup retries.
- [x] Make the fused retryable-row test fixture include a cleanup-aware child owner, so it exercises a valid source-row ownership chain rather than an impossible owned-row-without-child state.
- [x] Deduplicate an EOF Close cause when the retry returns the same underlying failure, so CountRows reports the original single Close diagnostic.
- [x] Treat a nested validator's pure synthetic EOF marker as a retryable parent-owned boundary when the child published its Next deferral; expose that boundary through Close-attempt provenance and drain the nested chain at the parent owner.
- [x] Do not mistake an unmarked pending cleanup probe during a terminal Next error for a prior Close attempt; let the validator perform the first Close and snapshot that failure before TransformRows can retry.
- [x] Treat a settled pure retained-resource EOF handoff as successful when the retry detaches the owner, even if the initial cleanup-state probe could not see through the closed wrapper.
- [x] Include the validating iterator's published first-Close snapshot when TransformRows captures terminal cleanup diagnostics.
- [x] Separate TransformRows' first caller diagnostic (source read plus first Close attempt) from the source-only stable error returned to callers that waited for concurrent terminal publication.
- [x] Preserve a concrete error returned by the final Close attempt even when it settles a previously pure synthetic EOF handoff; add the regression to the existing iterator test file.
- [ ] Run gofmt, the focused validator EOF regressions, adjacent Window/fused cleanup tests, and the local full suite; ignore all CI results.
- Status: 5/6 checkpoints complete (83%); fused cleanup-state probes now distinguish ownership references from real child cleanup, focused/local executable validation remains pending. No test pass claimed.
