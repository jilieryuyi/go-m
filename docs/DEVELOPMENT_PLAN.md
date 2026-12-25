### P10-3395 — Trace partial Distinct reservation transfer in fused retries (2026-12-26)

- [x] Re-read the current `main` HEAD and the P10-3394 implementation: `distinctTableIterator.reserveResource` now transfers only the retained index/fallback reservation; comparer callback-token migration is in standalone `distinctTableIterator.Next`.
- [x] Re-read both reported regression tests and confirm their exact byte-balance assertions are unchanged and still require callback reservations to remain with their originating contexts in fused iterators.
- [ ] Reconcile the reported `1664/768` failed-transfer split and `1152/5248` fallback-growth split against the exact current-main call path; inspect `retainedByteReservation.Transfer` and the EvaluationContext byte-transfer primitive for partial mutation or an alternate callback-token transfer path.
- [ ] Add temporary diagnostics only to the two existing fused Distinct tests (no new test file) to identify which reservation token changes owner and at which call boundary; remove diagnostics once the owner is proven.
- [ ] Apply the smallest owner-specific correction, then run the two reported tests, standalone Distinct handoff tests, adjacent fused cleanup/retry tests, and full `go test ./...`. Ignore CI.
- Status: 2/5 checkpoints complete (40%). This is a diagnostic follow-up; no speculative production change is authorized until the 768-byte movement is attributed to a concrete token.

undefined