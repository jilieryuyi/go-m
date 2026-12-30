# P10-31 / P10-32 — Snapshot identity and stale-plan protection

Each graph created by `BuildDependencyGraphFromModel` receives a process-local, monotonically allocated non-zero `SnapshotVersion`. `CloneSnapshot` preserves that version because it is an independent container copy of the same logical snapshot. A separate build receives a different version even when its source text and semantic graph are equivalent. Manually assembled graphs remain version zero and are not eligible for version-based plan validation.

`IncrementalAnalysisPlan` now records the previous and current snapshot versions used to derive it. `ValidateSnapshots(previous, current)` rejects missing, unversioned, or mismatched snapshots. This is an explicit application-time guard: callers must invoke it before consuming a stored plan. It does not make graph mutation safe; snapshots remain read-only, and a new build requires a new plan.

Tests cover non-zero version assignment, clone preservation, distinct versions for independent equivalent builds, acceptance of the original snapshots and their clones, and rejection of a separately built equivalent graph or missing source graph.

Versions are process-local identities, not persistent IDs and not content hashes. Do not serialize them as cross-process identifiers. The counter is safe for concurrent graph construction; the graph contents themselves remain subject to the existing immutable-snapshot contract.
