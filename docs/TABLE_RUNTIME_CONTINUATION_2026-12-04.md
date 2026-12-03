# Table Runtime Continuation — 2026-12-04

## P7-160 — Table.FromRecords terminal and transient error contract

### Runtime behavior

- `recordsTableIterator` now retains permanent failures as terminal state.
- Repeated `Next` calls return the original terminal error rather than re-reading the same failing list item or re-forcing a permanently failing field.
- Transient evaluation failures (including evaluation budget failures and cancellation/deadline errors recognized by the runtime classifier) leave the current record index unchanged and remain retryable with a fresh context.
- Successful row production advances the index only after every selected field has been resolved and the output record has been constructed.
- Explicit `Close` remains idempotent; independent table traversals receive independent iterator state.

### Regression tests

- Permanent lazy field failure is evaluated once; repeated Next calls retain the same error.
- Transient lazy field failure is retried without advancing the record index, and the original row is returned after retry.

### Commits

- Runtime: `9438f067aa7ea412fabf252cd41c464643bfc747`
- Tests: `932a1df5516816fb86edce6e650820c84a4624b5`

### Validation

- Workflow definition includes gofmt, `go test ./...`, Unicode-table reproducibility, a five-minute lexer fuzz campaign, `go vet ./...`, and `go test -race ./...`.
- No Actions run is currently visible for the test commit. No local Go test run was available in this session; exact-HEAD validation remains pending.

## Next batch

1. Review `Table.ToRecords` and `Table.Column` adapters against the same transient/terminal contract, including Close failures.
2. Reconcile differences between list-generator caching and table iterator ownership.
3. Run exact-HEAD CI and address any compile, formatting, race, or semantic failures before expanding the compatibility surface.
