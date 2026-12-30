# P9-88 / P9-90 — Incremental plan consistency validation

## Implementation

Added `IncrementalPlanValidation` and `ValidateIncrementalAnalysisPlan`.

The validator checks the relationship between three independent plan views:

1. The affected-member worklist.
2. The dependency-first SCC schedule.
3. The old/current invalidation provenance.

It reports:
- affected members without a provenance path;
- affected members omitted from the schedule;
- current declarations reached by a path but omitted from the worklist;
- duplicate scheduled identities;
- identities that cannot be verified uniquely;
- malformed paths, unknown snapshots, ambiguous steps, repeated nodes, or path steps that are not actual reverse-dependency edges.

The validator is read-only and returns deterministic, detached diagnostic slices. SCC schedules may include additional members in an affected strongly connected component; this is intentional and is not treated as an error.

## Regression coverage

- Accepts a consistent plan.
- Detects missing paths and missing schedule entries.
- Rejects forged edges and detects valid provenance omitted from the worklist.
- Detects duplicate scheduled identities.
- Accepts an empty plan with nil graph snapshots.

## Validation status

The source and tests are committed. No Go test pass is claimed: the repository still needs a functioning Actions runner or a local Go environment to run formatting, compilation, tests, race, and vet.
