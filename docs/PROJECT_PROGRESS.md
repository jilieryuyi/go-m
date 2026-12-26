## 2026-12-26 — P10-3680: Reconcile composed Group cleanup retries with latest regression report

- [x] Re-read the latest `main` source and confirmed P10-3679 is already present: LocalGroup distinguishes Next-triggered Close from the first explicit-Close deferral, and completed Equality alone no longer promotes a repaired reservation refund into a durable recovery diagnostic.
- [x] Confirmed the three reported regressions already exist together in `runtime/table_group_filter_project_distinct_explicit_close_error_test.go` and `runtime/table_group_local_key_equality_retry_test.go`; keep these tests colocated and do not create another test file.
- [x] Traced the LocalGroup Next error/EOF paths, the validating wrapper's `closeAttemptedFromNext` propagation, and the shared child-close retry helper. The remaining source-Next failure reports a second raw source Close during the same top-level cleanup attempt; the precise wrapper boundary still needs isolation before changing behavior.
- [ ] Instrument the existing regression's ownership/Close sequence using assertions (not production logging), identify which wrapper issues the duplicate Close, and make the smallest correction without weakening exactly-once/retry expectations.
- [ ] Reconcile the EOF cleanup diagnostic and Equality/reservation recovery assertions against the exact current `main` revision; retain original source/EOF errors and only suppress attempt-local refund failures after successful retry.
- [ ] Run the three reported tests plus adjacent Group/Distinct/LocalGroup cleanup-retry coverage, then `go test ./... -json -timeout=300s` on the exact resulting main SHA. Ignore CI.
- Status: 3/6 checkpoints complete (50%). This is a source-level audit only; no new production change or test pass is claimed in this entry.

