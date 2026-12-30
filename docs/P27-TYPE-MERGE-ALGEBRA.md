# P27 — Algebraic laws for common-supertype merging

## Scope

`MergeTypes` is used to compute conservative common supertypes during schema inference. Its result should not depend on operand order, and merging identical concrete evidence should preserve that evidence. Associativity is also an important consistency property for multi-row schema aggregation.

## Change

Added a finite algebraic regression suite over representative concrete types: bottom (`never`), null, primitives, nullable primitives, lists, records with disjoint fields, tables, and function signatures.

The tests check:

- Commutativity: `MergeTypes(A, B) == MergeTypes(B, A)`.
- Idempotence: `MergeTypes(A, A) == A`.
- Associativity: `MergeTypes(MergeTypes(A, B), C) == MergeTypes(A, MergeTypes(B, C))`.

`unknown` and `any` are excluded from these laws because the current API deliberately widens either operand to `any`; this suite focuses on concrete evidence and the explicit bottom/null cases.

## Validation

The regression suite is committed but has not been executed on this HEAD. GitHub Actions jobs continue to fail before runner allocation, so algebraic test results remain unverified.
