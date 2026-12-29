# P10-118 — Incremental removed-member metadata validation

Date: 2026-12-06

## Finding

Session-bound plan validation already verified that current members form a complete partition between scheduled SCCs and unaffected members. The plan also exposes removed identities and the underlying dependency diff, but those two representations were not cross-checked.

A malformed plan could omit a removed identity, duplicate it, provide a non-removal diff entry, or claim that a member still present in the current graph was removed.

## Changes

The generic plan validator now:

- Rejects empty and duplicate identities in `Removed`.
- Verifies each `Diff.Removed` entry has `MemberRemoved` kind, a non-nil previous declaration, and no current declaration.
- Rejects duplicate diff removal entries.
- Requires the public removed-identity list to match the dependency diff exactly.
- Rejects identities that are simultaneously removed and scheduled or unaffected.

The session-bound validator additionally rejects any removed identity that still exists in the current dependency graph.

All checks are linear in the size of the removal metadata and current identity set. No graph rebuild or extra dependency traversal is introduced.

## Tests

A removal-and-rewire fixture removes `Main!B` while retaining `Main!A` and `Main!C`. The test verifies the valid plan and rejects:
- An omitted removed identity.
- A duplicate removed identity.
- A diff entry with the wrong change kind.
- A forged removal for a member still present in the current graph.

## Validation status

Changes and tests are committed. They have not been executed in this environment. CI has recently failed before providing actionable job-step logs; no passing status is claimed.

## Compatibility

No public API changes, no external dependencies, and no change to M evaluation semantics. The existing plan fields are now cross-validated rather than trusted independently.
