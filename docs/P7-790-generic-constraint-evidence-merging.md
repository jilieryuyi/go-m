# P7-790 — Merge generic constraint evidence

## Motivation

A generic variable can receive evidence from more than one argument or nested structural position. Treating every repeated binding as exact equality rejects compatible evidence such as `number` and `number?`, and loses useful record shape information.

## Behavior

Repeated generic bindings now use the semantic common-type operation:

- Non-nullable and nullable forms widen to the nullable form.
- Compatible record evidence merges fields; fields absent from one source become optional.
- Explicit `any` remains valid evidence and widens the binding to `any`.
- Incompatible concrete evidence, such as `number` and `text`, is rejected.
- Failed evidence merging remains atomic and does not alter prior substitutions.

The merge helper distinguishes an explicit `any` input from an `any` fallback produced by an incompatible merge.

## Regression coverage

Tests cover nullable widening, compatible record shape merging, conflicting concrete evidence with rollback, and explicit any.

## Verification

Changes and regression tests are committed to `main`. CI currently fails before exposing job steps or logs, and no local test run is available in this environment.
