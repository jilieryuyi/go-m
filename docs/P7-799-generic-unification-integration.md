# P7-799 — Integrating bound solving into generic unification

## Integration point

`unifyTypeVariables` already works transactionally: it clones the caller's substitution map, performs structural unification on the candidate, and publishes the candidate only after success. P7-799 inserts the generic bound solver between structural unification and publication.

## Behavior

- Each concrete candidate substitution contributes lower-bound evidence to a detached `GenericConstraintSet`.
- Alias chains are first resolved against the complete candidate map, so an earlier `T = U` binding can become concrete when later evidence binds `U`.
- Unresolved aliases are preserved instead of being assigned an arbitrary upper or default type.
- The solver's detached result is copied back into the candidate, which is then committed atomically.

## Tests

Added coverage for resolving a prior alias from later concrete evidence and for convergence of a cyclic subtype-relation graph.

## Scope

This is the first integration seam. Structural unification still determines variance-aware evidence locations. A follow-up should collect explicit upper/lower bounds directly from those structural positions rather than treating every already-unified concrete substitution as lower evidence.

## Verification

Implementation and tests are committed. Exact-HEAD formatting, semantic and full test suites, race detector, vet, and CI remain pending.
