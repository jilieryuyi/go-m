# P7-778 — Structural record selector inference

## Scope

This increment extends static inference for record field selectors and record projections. It does not execute expressions or attempt to infer values for dynamic selectors.

## Field selectors

- Known fields preserve their declared/inferred field type.
- Optional fields and optional selectors widen the result to a nullable type where the inner type is known.
- Unknown fields on closed records produce a type diagnostic.
- Unknown fields on open records remain permissive.
- Optional selection of a missing field does not produce a missing-field diagnostic.
- Field names are compared exactly; M identifiers are case-sensitive.
- Selecting a field from a statically known non-record value produces a type diagnostic.

## Record projections

- The result contains only requested fields, in source-requested order.
- Known field types and optionality are preserved.
- A missing field on a closed record is diagnosed unless the projection is optional.
- Optional projections represent missing projected fields as optional any fields.
- Duplicate projected names are diagnosed and are not duplicated in the inferred shape.
- Projection result shapes are closed even when the source record is open: the projection describes only the requested field set.

## Regression coverage

Tests cover ordinary and missing field access, optional missing-field selection, projection field order and types, missing-field diagnostics, optional projection, and case sensitivity.

## Verification

Changes are committed to main. The repository's current GitHub Actions workflow has continued to fail without publishing step details or downloadable logs. The new tests have therefore not yet been confirmed by CI; local gofmt and go test ./... have not been run in this environment.
