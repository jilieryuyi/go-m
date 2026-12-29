# P10-33 — Target-snapshot plan validation

Added `IncrementalAnalysisPlan.ValidateCurrentSnapshot(current)` for consumers that persist or queue a plan but retain only the target graph. It checks the non-zero target snapshot version and rejects nil or independently rebuilt snapshots. `ValidateSnapshots(previous, current)` now validates the previous source version and delegates target validation to this method.

Tests cover the exact target snapshot, a `CloneSnapshot` of that target, an independently rebuilt but semantically equivalent target, and a missing target. This separates two useful checks: validating the full provenance pair when both snapshots are retained, and validating only the graph against which the worklist will execute.

The API remains an explicit guard; callers must invoke it before applying a plan. Snapshot versions are process-local and do not replace immutable snapshot ownership.
