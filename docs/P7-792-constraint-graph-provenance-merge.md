# P7-792 — Merge provenance across constraint graphs

## Problem

A generic type variable may receive the same concrete bound through multiple incoming subtype edges. Bound deduplication correctly stores the concrete type once, but retaining only the first source path hides the other call-site evidence. This is especially misleading in diamond-shaped relation graphs.

## Change

- Merge provenance paths when lower bounds propagate from subtype to supertype.
- Merge provenance paths when upper bounds propagate in the reverse direction.
- Canonicalize paths lexically and remove duplicates.
- Treat provenance changes as fixed-point changes, so newly discovered origins continue through downstream edges.
- Keep the representation finite in cyclic graphs by making path merging idempotent.

## Regression coverage

- A diamond graph reports both independent lower-bound origins in one conflict.
- A cyclic relation graph reaches a stable provenance fixed point without duplicating paths.

## Verification boundary

The regression tests are committed. GitHub Actions has queued a run for the exact commit; the run must complete successfully before this change is considered verified.
