# P7-775 — Recovery executor

## Execution contract

`TableIncrementalExecutionRecoveryExecutor.Execute` accepts a content-addressed recovery plan and validates it against the current read-only preflight and strict journal audit before any sink or receipt-store mutation.

Actions are grouped by task and processed deterministically. Tasks still pending on dependencies are deferred; a pass that cannot make progress fails closed.

## Per-operation protocol

1. Load the journal entry and require exact run, task, idempotency-key, committed-state, and fencing-token identity.
2. If a receipt already exists, validate its plan/task/key/payload binding and verify the corresponding durable sink record and payload.
3. If no receipt exists, call the transactional sink's idempotent `Apply`. This is safe after a crash between sink commit and receipt persistence because the same key and payload return the prior sink result.
4. Persist an immutable action receipt bound to the recovery plan.
5. Re-read every receipt and sink record for the task before changing scheduler state.

## Task and run barriers

The executor checks that each task's action set exactly matches its completion manifest. It marks the task successful only after every operation has both a valid durable receipt and matching sink evidence. It writes the run checkpoint once after all planned tasks have been reconciled.

A sink receipt is not a task completion manifest; an action receipt is not scheduler success; scheduler success is not durable until the checkpoint is saved.

## Regression coverage

- Successful multi-operation task recovery and checkpoint.
- Simulated crash after sink commit but before receipt persistence, followed by idempotent retry.
- Rejection when an existing action receipt has no corresponding durable sink record.
- Tampered plan rejected before any sink side effect.

## Verification

The changes are committed to `main`. Exact-HEAD gofmt, `go test ./...`, race detector, vet, and Actions confirmation remain outstanding. GitHub's job-log download endpoint returned `BlobNotFound`, so the prior CI failure's underlying test output could not be inspected.
