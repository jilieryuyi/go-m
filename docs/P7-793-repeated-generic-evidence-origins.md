# P7-793 — Preserve repeated evidence origins during collection

## Problem

The constraint set deduplicates identical concrete bounds. Before this change, adding the same bound again with a different structural path overwrote the original source entry. Later graph propagation could merge origins from different variables, but could not recover origins already discarded at collection time.

## Change

- Merge source paths when an existing lower bound is observed again.
- Apply the same rule to upper bounds.
- Reuse the canonical, sorted, duplicate-free provenance merger.
- Keep type-bound deduplication unchanged; only diagnostic metadata is accumulated.

## Regression coverage

A repeated lower bound added from two distinct argument paths, followed by an incompatible upper bound, must report both paths exactly once.

## Verification boundary

The regression test is committed. GitHub Actions execution for the exact commit remains the authoritative verification.
