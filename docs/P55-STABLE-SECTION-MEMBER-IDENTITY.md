# P55 — Stable Section Member Identity

Date: 2026-12-05

## Problem

AST pointers are allocation-specific. After an editor reparses a document, pointer-based dependency graph APIs cannot directly identify the corresponding declaration in the new graph.

## Stable identity

The semantic dependency graph now indexes each named section member by:

`MemberIdentity{Section: <decoded section name>, Member: <decoded member name>}`

Names remain case-sensitive, consistent with M identifier resolution. Section qualification prevents same-named members in different sections from colliding. The `String()` form quotes both names independently, so punctuation inside quoted M identifiers cannot create delimiter collisions.

## APIs

- `graph.IdentityOf(member)` obtains the stable identity for a member in the current graph.
- `graph.MembersWithIdentity(identity)` resolves an identity in this graph and returns a detached slice. Duplicate declarations may produce multiple results.
- `graph.AffectedByIdentities(changed...)` resolves changed identities in the current graph, then computes the transitive reverse-dependency closure.

A typical edit flow is:

1. Use the old graph's `IdentityOf` to capture the identity of each edited declaration.
2. Parse and analyze the new document, then build its dependency graph.
3. Pass those identities to the new graph's `AffectedByIdentities`.
4. Recompute the returned members in the new execution version.

## Guarantees and limits

- Identity is independent of AST pointer and source offset.
- Lookup distinguishes sections and preserves case.
- Results are deterministic through the existing dependency invalidation ordering.
- Unknown identities are ignored.
- Duplicate declarations are surfaced as multiple matches rather than silently collapsed.
- The API identifies invalidation candidates; it does not transfer old runtime values or thunks.

## Tests

Tests cover identity extraction from an old graph, lookup in a newly parsed graph, source-offset changes, reverse dependency closure, section scoping, detached result slices, and unknown identities.

## Next step

P56 can use the stable identity layer to compare old and new dependency graphs. Value reuse still requires a sound definition of expression equivalence and captured-environment compatibility; identity alone is not sufficient evidence that a cached result is reusable.
