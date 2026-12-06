# P9-85 — Incremental change summaries

## Implementation

- Added `MemberChangeSummary` and `DependencyGraphDiff.ChangeSummaries()`.
- Consolidates multiple change categories for one declaration into a single deterministic record.
- Preserves fine-grained `MemberModificationKind` flags.
- Carries added and removed direct dependency identities from edge diffs.
- Edge-only diffs still produce a dependency-change summary.
- Duplicate kinds and dependency identities are collapsed; all returned slices are detached.

## Regression coverage

- Merged structural and dependency change reasons for one member.
- Sorted member summaries, change kinds, and dependency identities.
- Deduplicated repeated dependency edges.
- Covered edge-only and empty diffs.
- Verified returned dependency slices do not alias later results.

## Validation

Changes are committed. Go formatting, unit tests, race, vet, and exact-HEAD CI remain unverified until a runner executes the repository workflow.
