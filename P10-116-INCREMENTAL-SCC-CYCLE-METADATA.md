# P10-116 — Incremental SCC cycle metadata validation

Date: 2026-12-06

## Finding

The session-bound incremental plan validator already checked SCC membership, member counts, graph dependencies, dependency-first ordering, and complete graph partitioning. It did not verify the exported `IncrementalExecutionStep.Cyclic` metadata against the authoritative session graph.

A caller could therefore provide a structurally partitioned plan whose cyclic flag was forged or omitted. The evaluator currently schedules SCCs as indivisible units, but this metadata is part of the public plan contract and must not drift from the graph.

## Change

`ValidateIncrementalExecutionPlanForSession` now derives cyclic status while traversing the session's dependency-order SCCs:

- Any SCC containing more than one declaration is cyclic.
- A singleton SCC is cyclic when its member has a self-dependency.
- Every scheduled step's `Cyclic` field must exactly match the corresponding graph SCC.

The check uses the graph snapshot already traversed by validation and does not introduce another graph walk or mutate session state.

## Tests

- Reject a forged cyclic flag on an acyclic singleton SCC.
- Accept a correctly marked self-referential singleton SCC.
- Reject a self-cycle whose cyclic flag was cleared.

## Validation status

Code and tests are committed. They have not been executed in this environment; recent GitHub Actions runs have failed before exposing actionable step logs. No passing test status is claimed.

## Constraints

Direct commits to main; pure Go and standard library only; no external dependencies; preserve public APIs and Power Query M semantics.
