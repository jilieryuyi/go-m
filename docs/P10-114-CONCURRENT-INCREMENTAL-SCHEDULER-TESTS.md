# P10-114 — Concurrent incremental scheduler tests

Date: 2026-12-06

## Scope

Exercise the tracker's mutex-protected public operations under concurrent worker scheduling and concurrent terminal transitions.

## Coverage

- 12 workers concurrently claim and complete a 768-step graph containing 256 independent chains.
- Every step must be claimed exactly once and end in the completed state.
- Workers concurrently call Snapshot and Ready while other workers mutate the tracker.
- 96 independent roots are started and then failed or canceled concurrently.
- Each branch's transitive dependents must become blocked with the correct failure-versus-cancellation reason.

## Shared workspace safety

The concurrent failure/cancellation test specifically exercises the tracker-owned blocked-closure scratch queue. Fail and Cancel serialize through the same mutex; the test checks that parallel callers do not mix closure contents or reasons across branches.

## Validation status

Tests are committed but have not been run locally in this workflow. GitHub Actions has repeatedly reported immediate job failures without usable step logs. The race-detector workflow remains the required validation for these concurrency tests; no passing result is claimed.

## Constraints

Direct commits to main; pure Go and standard library only; no external dependencies; preserve public APIs and Power Query M semantics.
