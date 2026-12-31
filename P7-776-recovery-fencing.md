# P7-776 — Recovery execution fencing

## Concurrency contract

Recovery executions sharing one `TableIncrementalExecutionRun` are serialized by a run-owned mutex. This prevents two executor instances using the same in-memory run from racing through sink application, receipt publication, scheduler completion, and checkpointing.

## Closing the plan-validation race

The executor performs the following sequence:

1. Acquire the per-run recovery mutex.
2. Validate the content-addressed recovery plan using the current preflight and strict audit.
3. Acquire the run's producer commit gate, excluding in-process producer batches.
4. Acquire the cooperating file barrier when the result journal and completion manifest stores are file-backed and share a directory.
5. Re-enumerate the journal and compare its canonical digest and record count with the immutable plan.
6. Keep the gates held until sink reconciliation, receipt verification, scheduler updates, and checkpoint persistence finish.

If the journal changes between initial plan validation and barrier acquisition, execution stops before the first sink side effect.

## Scope and limitations

The run mutex is process-local. The file barrier coordinates cooperating processes only when both file-backed journal and manifest stores share a directory. A custom store, remote database, or independently deployed worker fleet must supply equivalent distributed locking/fencing semantics; this implementation does not claim a universal distributed lease.

## Tests

The concurrent-executor regression starts two executions against the same immutable plan and asserts that exactly one completes while the other observes a stale plan.

## Verification status

Committed to `main`. Package tests, race detector, vet, and successful GitHub Actions execution remain unverified. The current Actions job metadata does not expose steps or a log URL; downloading logs returns `BlobNotFound`.
