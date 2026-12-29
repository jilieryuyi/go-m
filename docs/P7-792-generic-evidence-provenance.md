# P7-792 — Generic evidence provenance

## Purpose

Generic constraints can be contributed by multiple arguments to one invocation. A conflict diagnostic should identify not only the current argument and nested record field, but also the earlier parameter that established the incompatible evidence.

## Implementation

- Collect distinct generic type variables recursively through nullable/list/table/record/function shapes.
- Track the first successful argument parameter that contributes evidence for each variable during invocation inference.
- When ordinary argument or callback result inference conflicts with an existing binding, append the earlier parameter name to the diagnostic.
- Preserve the existing per-unification atomicity and structural mismatch path reporting.

## Regression coverage

- End-to-end generic invocation verifies a nested `Meta.Count` conflict also identifies the earlier `left` parameter as the source of the initial evidence.
- Unit test verifies nested variable collection and deduplication.

## Verification status

Changes are committed to `main`. GitHub Actions has continued to fail before exposing runner steps or logs; no passing test result is claimed.