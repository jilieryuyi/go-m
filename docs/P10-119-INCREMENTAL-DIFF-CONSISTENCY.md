# P10-119 — Incremental change-diff consistency validation

Date: 2026-12-06

## Finding

P10-118 closed the gap between the removed-identity list and `Diff.Removed`. The remaining change categories were still trusted independently: added, modified, dependency-changed, ambiguous identities, and edge-change records could be malformed or inconsistent with the execution schedule.

## Changes

The generic incremental execution-plan validator now validates change metadata before the tracker or evaluator consumes it:

- Added entries must have `MemberAdded`, no previous declaration, and a current declaration.
- Modified entries must have `MemberModified` and both declarations.
- Dependency-change entries must have `MemberDependenciesChanged` and both declarations.
- Each category rejects empty and duplicate identities.
- A member cannot be simultaneously added and modified/dependency-changed.
- Ambiguous identities are unique and cannot overlap identifiable change categories or removals.
- Added/removed dependency edges require non-empty endpoints, unique edge records, and a consumer listed in `Diff.DependenciesChanged`.
- Every added, modified, and dependency-changed member must occur in the execution schedule.

A member may legitimately occur in both `Modified` and `DependenciesChanged`: changing an expression can also change its dependency edges. This overlap remains allowed.

## Tests

Added a real revision-diff fixture where member `A` changes its expression and dependency from `B` to newly added `C`. It verifies the legitimate overlap and checks rejection of:
- Incorrect declaration pointers on an added entry.
- A changed identity absent from scheduled steps.
- Duplicate edge records.
- Edge consumers absent from dependency-change metadata.
- An identity simultaneously marked ambiguous and modified.

## Validation status

Source, tests, and this document are committed. Tests have not been executed in this environment. The latest GitHub Actions runs continue to fail without exposed step logs, so this change is not represented as passing.

## Compatibility

No public API changes, no third-party dependencies, and no change to evaluation behavior. This strengthens validation of the plan's existing metadata contract.
