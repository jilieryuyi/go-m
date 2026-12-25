### P10-3395 — Trace partial Distinct reservation transfer in fused retries (2026-12-26)

- [x] Re-read the current `main` implementation and existing Distinct comparer/fallback budget regressions; preserve tests in their existing module files.
- [x] Verify that one `retainedByteReservation.Transfer` is transactional, while sequentially transferring several independent tokens can still leave a partially migrated owner set.
- [x] Trace the fused Join → Filter → Project → Distinct retry boundary: the initialized Join may not be re-entered when an upstream parent already retains its emitted row.
- [x] Trace the Filter → Project success path and distinguish callback tuple lifetime from the projection retry window.
- [x] Reuse existing retry/budget assertions; no new test file was created.
- [x] Apply focused fixes in the existing Join, fusion and reservation modules.
- [ ] Execute targeted and full Go tests; the current GitHub-only workspace cannot run Go commands. Ignore CI.
- Status: 6/7 checkpoints complete (85.7%). Further ownership-chain handling is tracked in P10-3396.

### P10-3396 — Resolve Join handoff and fused projection temporary-budget regressions (2026-12-26)

- [ ] Attribute the exact 1173-byte and 974-byte balances to each individual token; diagnostic failure output now reports the owner chain and token owner transitions.
- [x] Transfer live retained reservations across the complete iterator subtree at the outer validator retry boundary. This covers parent-held published child rows and Join state even when the Join's own Next is not called again; same-owner token groups transfer atomically.
- [x] Transfer fused Distinct callback tokens at retry boundaries without replaying committed callback decisions.
- [x] Keep Filter→Project callback tuple budget while projection is pending, then release it only after projection succeeds; rejected rows release immediately. This preserves the 384-byte callback charge on a transient projection-budget failure and refunds it after successful retry.
- [x] Add aggregate-transfer lifecycle coverage in the existing reservation lifecycle test and owner diagnostics in the existing Join retry test file.
- [ ] Run the supplied Join/Distinct and fused projection regressions, adjacent reservation-handoff tests, and full `go test ./...`. Ignore CI.
- Status: 4/6 checkpoints complete (66.7%). Latest fixes are committed; Go test execution remains unavailable in this workspace.

### P10-3397 — Verify complete iterator-subtree handoff (2026-12-26)

- [x] Compare the production reservation walker against the existing Join retry-test ownership walker; add the previously omitted `deferredTableIterator` edge so a lazily opened child Join is not skipped.
- [x] Add a focused deferred-subtree ownership-transfer regression to the existing `runtime/table_reservation_transfer_lifecycle_test.go`; no new test file.
- [ ] Run the two Join→Filter→Project→Distinct cancellation/handoff tests and inspect the per-token owner diagnostics if any first-context balance remains.
- [ ] Run `TestFusedProjectionOperatorsChargeTemporaryWorkingSetAndResume/filter-project` and verify callback tuple bytes remain charged on failed projection but return to zero after successful retry.
- [ ] Resolve any remaining token owner identified by diagnostics without weakening byte-budget assertions.
- [ ] Run adjacent reservation lifecycle and fused Distinct retry tests, then full `go test ./...`. Ignore CI.
- Status: 2/5 checkpoints complete (40%). Static ownership-walker audit found and fixed a missing deferred-iterator traversal edge, with a focused lifecycle regression added; Go test execution remains outstanding.
