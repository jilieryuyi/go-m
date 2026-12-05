# P7-791 — Preserve provenance through merged generic bounds

## Problem

Constraint solving propagates lower-bound evidence through subtype relations and merges compatible evidence before checking upper bounds. A merged candidate can have a new structural type that does not equal any individual input. Looking up its source path by the merged type therefore loses the origins and reports `unspecified`.

## Change

- Track the source path of the selected lower-bound candidate while merging.
- Accumulate distinct source paths as compatible evidence contributes to the merged type.
- Use the accumulated origin when a merged candidate violates an upper bound.
- Preserve a known origin when another contributing bound has no explicit path.

## Regression coverage

- Compatible nullable widening propagated across a subtype edge retains both argument paths in an upper-bound conflict.
- Unspecified evidence does not erase a known source path.

## Verification boundary

The regression tests are committed. They have not been executed in this environment; exact-HEAD CI must pass before this change is considered verified.
