# P10-111 — Deduplicate incremental failure-closure traversal

Date: 2026-12-06

## Scope

Harden the SCC incremental execution tracker when a failed or canceled step has a large transitive dependent closure containing converging paths (for example, diamonds and layered fan-in/fan-out DAGs).

## Changes

- Extracted the shared transitive-blocking walk used by failure and cancellation into `blockDependentsLocked`.
- Mark dependent nodes as blocked when they enter the work queue. A node reachable through multiple paths is therefore enqueued and expanded only once.
- Replaced repeated front-slice reslicing with a head-index traversal.
- Kept failure and cancellation terminal states distinct and preserved the existing root-cause message on every blocked descendant.
- Added a regression test with 64 parallel branches converging on one hub and 256 downstream leaves.

## Complexity

The traversal is now bounded by the reachable vertices and outgoing edges in the dependent closure: O(V + E), with each reachable non-terminal step enqueued at most once. The queue uses O(V) worst-case auxiliary storage. This is a correctness and allocation-shape improvement; no benchmark result is claimed here.

## Validation

- Added `TestIncrementalExecutionTrackerFailurePropagationDeduplicatesDiamondClosure`.
- Existing tests continue to cover cancellation, shared blocked closures, multi-prerequisite failures, and independent branches.
- GitHub Actions runner availability is currently unreliable: the latest observed workflow attempt terminated immediately with all jobs marked failed and no runner steps/logs. The new commits have not yet been confirmed by a successful CI run. Re-run the complete workflow when a runner is available.

## Constraints

Direct commits to `main`; pure Go and standard library only; preserve public APIs and Power Query M semantics.
