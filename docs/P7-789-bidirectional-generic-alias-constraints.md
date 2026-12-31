# P7-789 — Bidirectional generic alias constraint propagation

## Motivation

An alias is a constraint relationship, not merely a placeholder. If `T` has already resolved to `number` and a later structural match equates `T` with unresolved `U`, leaving `U` unbound permits a later contradictory inference.

## Change

- When an already-bound pattern variable is unified with an unresolved actual variable, propagate the resolved concrete constraint to the actual variable.
- Run the occurs check before reverse propagation so a binding such as `T = list<U>` cannot be copied into `U`.
- Keep the public unification operation atomic, preserving the prior map when propagation conflicts or creates recursion.

## Regression coverage

- Propagate `T = number` through a later `T = U` constraint.
- Reject a later `U = text` conflict without changing the established binding.
- Reject reverse propagation that would create `U = list<U>`.

## Verification

Committed to `main`. GitHub Actions continues to report failure without steps or a downloadable job log; local tests have not been run in this environment.
