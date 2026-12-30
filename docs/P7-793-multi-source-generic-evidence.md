# P7-793 — Multi-source generic evidence chains

## Purpose

A generic variable may be constrained by several arguments before a later argument conflicts. Reporting only the first source loses useful context. This change retains the complete ordered set of successful evidence sources.

## Implementation

- Generic evidence source tracking now stores an ordered list per type variable.
- Successful ordinary arguments and callback arguments append their parameter names.
- Duplicate parameter names are ignored and empty names are not recorded.
- Conflict diagnostics identify all earlier evidence parameters, in first-seen order.
- The existing structural conflict path and atomic type-variable unification remain unchanged.

## Regression coverage

- End-to-end M invocation supplies compatible evidence through `left` and `middle`, then conflicts through `right`; the diagnostic must list both earlier sources.
- Unit test verifies stable ordering, duplicate suppression, and empty-source handling.

## Verification

Committed to `main`. GitHub Actions has historically failed before runner steps and logs are made available. No passing test result is claimed.