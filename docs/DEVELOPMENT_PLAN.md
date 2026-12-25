### P10-3395 — Trace partial Distinct reservation transfer in fused retries (2026-12-26)

- [x] Re-read the current `main` implementation and existing Distinct comparer/fallback budget regressions; preserve tests in their existing module files.
- [x] Verify that one `retainedByteReservation.Transfer` is transactional, while sequentially transferring several independent tokens can still leave a partially migrated owner set.
- [x] Trace the fused Join → Filter → Project → Distinct retry boundary: an initialized `streamJoinIterator` returned from `initialize` without rebinding its retained reservations, and both fused Distinct wrappers omitted callback-token handoff.
- [x] Trace the Filter → Project success path: callback tuple tokens were accumulated until Close despite the predicate decision already being committed.
- [x] Reuse the existing retry/budget assertions; no temporary diagnostics or additional test files were necessary.
- [x] Apply the focused fixes in the existing Join, fusion and reservation modules.
- [ ] Execute targeted and full Go tests; the current GitHub-only workspace cannot run Go commands. Ignore CI.
- Status: 6/7 checkpoints complete (85.7%). Code changes are committed; test execution remains outstanding.

### P10-3396 — Resolve Join handoff and fused projection temporary-budget regressions (2026-12-26)

- [ ] Attribute the exact 1173-byte and 974-byte balances to each individual Join token; the missing steady-state handoff boundary is identified, but per-token byte decomposition is not yet measured.
- [x] Transfer the live Join build snapshot, hash index, match bitmap, fallback probe-key cache and unpublished output reservations as one aggregate operation when the initialized iterator resumes in a new context. A destination budget failure leaves all tokens with the original shared owner.
- [x] Transfer callback argument tokens atomically at the start of both fused Filter→Project→Distinct iterator retry paths, before resuming pending work.
- [x] Release Filter→Project and Project→Filter callback tuple reservations after their predicate decision is committed; failed refunds retain the tokens and pending decision for retry.
- [x] Add an aggregate-transfer failure/success lifecycle regression to the existing `runtime/table_reservation_transfer_lifecycle_test.go`; keep the Join and projection assertions in their existing test files.
- [ ] Run the supplied Join/Distinct and fused projection regressions, adjacent reservation-handoff tests, and full `go test ./...`. Ignore CI.
- Status: 4/6 checkpoints complete (66.7%). Production changes and a focused reservation lifecycle test are committed; no Go test result is available from this workspace.
