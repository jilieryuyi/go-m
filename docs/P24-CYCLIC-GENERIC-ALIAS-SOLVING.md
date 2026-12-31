# P24 — Cyclic generic alias solving

## Scope

This increment verifies the integration boundary between substitution aliases and the generic constraint relation solver. Alias bindings are represented as equality by adding both subtype edges; the constraint solver condenses relation cycles into strongly connected components and propagates concrete lower-bound evidence through the resulting relation graph.

## Regression cases

- A mutually recursive alias pair (`A = B`, `B = A`) receives concrete evidence for only `B`; solving must resolve both variables to the same concrete type.
- Conflicting concrete evidence attached to members of the same alias component must fail.
- A failed solve must not publish a partial substitution into the candidate map.

## Design notes

- Unresolved alias-only cycles remain unresolved; the solver must not invent a concrete type.
- Concrete evidence is propagated through subtype relations, not resolved by arbitrarily selecting one alias as the representative.
- Existing SCC component ordering and relation-insertion-order tests remain the determinism contract.

## Validation status

Regression tests have been added to the Go test suite. Exact-HEAD execution remains unverified because GitHub Actions currently fails before runner allocation; no passing test claim is made.
