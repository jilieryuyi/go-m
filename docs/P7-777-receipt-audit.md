# P7-777 — Cross-store recovery receipt audit

## API

`TableIncrementalExecutionRecoveryExecutor.AuditActionReceipts(plan)` is a read-only verification operation. It does not change scheduler state, checkpoint data, journal records, receipts, or sink contents.

## Verification chain

For every action named by the immutable plan, the audit verifies:

1. The recovery plan's content identity and run identity.
2. The full committed Journal and Completion Manifest audit still matches the plan's audit digest and journal digest.
3. The journal record belongs to the expected run, task, and idempotency key, and is committed with a nonzero fencing token.
4. The plan-scoped durable receipt has matching run, plan, task, operation, payload hash, and sink receipt.
5. The current sink record exists and contains the exact committed payload hash and a non-stale fencing token.

The audit holds the producer commit gate and the cooperating file barrier across the cross-store checks, after rechecking the journal digest under those barriers. This avoids treating a point-in-time journal audit as if it remained stable after its locks were released.

## Receipt outcome invariant

A sink receipt must represent exactly one outcome: `Applied` or `Duplicate`. Both true and both false are invalid. The distinction is preserved for diagnostics; either outcome proves the idempotent sink accepted the operation.

## Tests

- Successful receipt audit after complete recovery.
- Missing receipt rejection.
- Ambiguous sink receipt outcome rejection.
- Missing sink record rejection even when a durable receipt exists.

## Limitations

The receipt store interface intentionally exposes point lookups, not enumeration. This audit proves every receipt required by the supplied plan; it does not claim that the store contains no unrelated or orphaned receipt files. A future store-index/audit API can add orphan detection without weakening compatibility.

## Verification status

Committed to `main`. GitHub Actions still fails without exposed step details or logs, and no test-report artifact is available. Exact-HEAD local `gofmt`, `go test ./...`, race, and vet remain outstanding.
