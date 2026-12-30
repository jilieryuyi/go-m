# P10-120 — Modification reason and dependency-edge invariants

Date: 2026-12-06

## Finding

The incremental diff validator checked the change category and declaration pointers, but did not validate the semantic reason bitmask on structural modifications. It also accepted contradictory edge metadata (the same edge listed as both added and removed) and dependency-change records without any corresponding edge evidence.

## Changes

The generic execution-plan validator now:

- Requires every modified declaration to carry at least one known `MemberModificationKind`.
- Rejects unknown modification-reason bits.
- Requires added and removed declarations, as well as dependency-only change records, to carry no structural modification-reason bits.
- Rejects a dependency edge that is simultaneously classified as added and removed.
- Requires every `DependenciesChanged` identity to have at least one added or removed edge record.

The existing rule that edge consumers must be present in `DependenciesChanged` remains in force. Together, the checks enforce a two-way relationship between changed consumers and their edge evidence.

## Tests

Added a revision-diff fixture with a changed expression and a rewired dependency. It verifies rejection of:
- A modified declaration with no reason bits.
- Unknown modification-reason bits.
- An added declaration carrying modification-reason bits.
- An edge listed in both added and removed sets.
- A dependency-change identity with all edge evidence removed.

## Validation status

Implementation, tests, and this document are committed. Tests have not been executed in this environment. CI results are checked separately; no passing result is claimed without an actual successful run.

## Compatibility

No public API changes, no third-party dependencies, and no change to evaluation semantics. The validator now enforces invariants already represented by the existing semantic diff model.
