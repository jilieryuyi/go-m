# P10-121 — Reject duplicate dependency identities in incremental plans

Date: 2026-12-06

## Finding

The generic incremental-plan validator normalized each member's dependency list into a set while checking dependency ordering. That made repeated references to the same dependency invisible to validation. The session-bound validator also compares dependency sets, so a malformed detached plan could carry duplicate entries while still matching the current graph.

## Changes

- Reject repeated dependency identities within an individual scheduled member.
- Keep dependency validation non-forcing and linear in the number of declared dependency entries.
- Preserve valid shared dependencies across different members; uniqueness is enforced per member only.

## Tests

Added a regression plan containing the same dependency twice and asserted that validation rejects it with the owning member identified in the error. Existing dependency-first and SCC-internal dependency handling remains unchanged.

## Validation status

Implementation and regression test are committed. GitHub Actions has not supplied usable successful execution evidence for the current series; no passing test result is claimed.

## Compatibility

No public API changes, no third-party dependencies, and no evaluation-semantic changes. This tightens validation of malformed plan metadata.
