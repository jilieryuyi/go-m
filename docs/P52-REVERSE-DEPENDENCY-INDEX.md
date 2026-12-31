# P52 — Reverse dependency index

Date: 2026-12-05

## Change

The dependency graph now builds a reverse adjacency index once, after forward dependencies have been collected:

`dependency -> direct consumers`

The index is source-ordered and keyed by section-member pointer identity, matching the graph's declaration identity model.

## Runtime behavior

- `DependentsOf` now reads the precomputed index instead of scanning every graph node and every outgoing edge.
- It returns a detached slice, so callers cannot mutate the graph's internal adjacency list.
- `AffectedByChanges` traverses the internal index directly during breadth-first invalidation, avoiding a slice copy for every visited member.
- Manually assembled `DependencyGraph` values without an index retain the previous scan-based fallback.

Graph construction adds one pass over deduplicated edges plus sorting each reverse adjacency list. Thereafter, direct dependent lookup is proportional to the number of direct consumers rather than the total graph size.

## Tests

Added coverage for:
- detached result slices;
- fallback behavior for manually assembled graphs;
- unchanged transitive invalidation behavior and cycle termination.

## Validation

Changes are committed to `main`. GitHub Actions continues to report job failures without usable step logs in this repository's current runs. No claim is made that Go tests or race tests passed; they still need a functioning runner.
