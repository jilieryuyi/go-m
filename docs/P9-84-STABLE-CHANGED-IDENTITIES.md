# P9-84 — Stable changed-identity projection

## Implementation

- Added `DependencyGraphDiff.ChangedIdentities()` as a stable, sorted projection of changed declarations.
- The result combines added, removed, structurally modified, and dependency-changed declarations.
- Duplicate identities across categories are emitted once; ambiguous identities are excluded because they cannot be matched safely.
- Edge endpoints are not independently treated as changed declarations: edge changes are attributed to their consumer member.
- Returned slices are newly allocated and can be modified by callers without affecting the diff.

## Regression coverage

- Mixed change categories produce deterministic, unique identity ordering.
- Duplicate identities across categories are collapsed.
- Ambiguous diagnostics and edge endpoints do not leak into the declaration-change set.
- Empty diffs return an empty result.
- Returned results are detached from subsequent calls.

## Validation

Source and regression tests are committed. Go formatting, unit tests, race, vet, fuzz, and exact-HEAD CI remain unverified because the repository's recent Actions jobs have failed before runner assignment. No passing-test claim is made.
