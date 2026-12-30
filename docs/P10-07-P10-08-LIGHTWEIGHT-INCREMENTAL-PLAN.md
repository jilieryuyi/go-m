# P10-07 / P10-08 — Lightweight incremental plans

## API

`IncrementalAnalysisOptions` controls whether detailed invalidation provenance is included. `PlanIncrementalAnalysisWithOptions(previous, current, IncrementalAnalysisOptions{})` returns the diff, current-snapshot affected members, dependency-first SCC schedule, and cyclic-component metadata without constructing root-to-member path records.

For compatibility, `PlanIncrementalAnalysis` delegates with `IncludeInvalidationPaths: true`, preserving the existing detailed result shape.

## Construction

Plan construction now computes `AffectedMembers` once and passes that worklist to `affectedComponentsForMembers`. This avoids recalculating the old/new dependency closure merely to derive the SCC schedule.

## Validation

Tests compare light and full scheduling results and ensure the invalidation summary contains every current-snapshot member in the established `AffectedMembers` worklist. `BenchmarkIncrementalPlanModes` compares allocation/time profiles for light and full plans at 100 and 250 members.

Run:

`go test ./semantic -bench='IncrementalPlanModes' -benchmem`

No benchmark result or speedup is claimed until the benchmark has actually run.
