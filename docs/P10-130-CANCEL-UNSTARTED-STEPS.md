# P10-130 — Cancel unstarted steps after in-flight cancellation

Date: 2026-12-06

## Runtime change

When an incremental execution has launched at least one worker and its context is canceled, the executor now waits for active workers to report, preserves blocked states for their dependents, and then marks all remaining Ready/Pending steps Canceled. A pre-canceled invocation remains non-mutating and leaves all steps Ready.

## Regression

The executor test runs one gated root with a single worker, two unrelated queued roots, and one dependent. It cancels after the gate starts and asserts three canceled steps, one blocked step, no published results, and no non-terminal scheduler states.

## Validation

No local Go test execution is available. Inspect exact-HEAD Actions before claiming test success.