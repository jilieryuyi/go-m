# P7-791 — Nested generic constraint diagnostics

## Problem

The generic inference engine already rejected incompatible repeated evidence, but its call-site diagnostic only said that an argument did not satisfy a generic parameter. For nested record shapes this concealed the actual point of disagreement.

## Implementation

- Added a structural mismatch-path helper that descends through List and Table containers and nested Record fields.
- Ordinary generic argument inference now reports the first conflicting record field when a previously inferred concrete shape disagrees with new evidence.
- Callback generic result inference reports a conflicting result field when the disagreement is in a callback's covariant return shape.
- Kept the existing atomic unification behavior: diagnostic enrichment does not commit partial substitutions.

Example diagnostic context:

`conflicting record field: Meta.Count`

## Tests

- End-to-end M invocation with two nested records whose `Meta.Count` fields have incompatible types.
- Unit coverage for nested Table → Record → List → Record paths.
- Coverage that compatible optional extra fields do not produce a conflict path.

## Verification

Changes and tests are committed to `main`. GitHub Actions has been failing before job steps are exposed; no passing CI or local test result is claimed.
