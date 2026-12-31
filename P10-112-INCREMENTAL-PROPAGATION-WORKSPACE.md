# P10-112 — Reuse incremental propagation workspace

Date: 2026-12-06

## Scope

Reduce temporary allocations when one incremental tracker processes multiple independent failures or cancellations.

## Changes

- Added a tracker-owned `blockedQueue` scratch buffer.
- Reused the buffer for both failure and cancellation dependent-closure walks.
- Reset the logical queue length after each traversal while retaining capacity for subsequent calls.
- Kept the buffer private and accessed only while the tracker's mutex is held.
- Added a test that verifies failure followed by cancellation reuses the same backing array and leaves the queue logically empty.
- Added a benchmark with 32 independent failure roots and 256 dependents per root to exercise repeated propagation on one tracker.

## Safety and concurrency

`Fail` and `Cancel` hold the same tracker mutex for the entire traversal. Therefore, the scratch buffer cannot be used concurrently by two propagation calls. The queue stores integer step indexes only; resetting its length does not retain object references.

## Validation

- Added `TestIncrementalExecutionTrackerReusesBlockedQueue`.
- Added `BenchmarkIncrementalExecutionTrackerRepeatedFailurePropagation`.
- Existing failure, cancellation, converging-DAG, and independent-branch tests remain applicable.
- GitHub Actions results must be checked for the new commits; no local test execution is claimed in this change record.

## Complexity

Traversal remains O(V + E) over the reachable dependent closure. After the first traversal grows the scratch buffer sufficiently, subsequent traversals whose queue fits the retained capacity avoid allocating a new queue backing array.

## Constraints

Direct commits to `main`; pure Go and standard library only; preserve public APIs and Power Query M semantics.
