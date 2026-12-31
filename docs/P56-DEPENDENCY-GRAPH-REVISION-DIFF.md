# P56 — Dependency Graph Revision Diff

Date: 2026-12-05

## Purpose

P55 introduced stable section-member identities across reparses. P56 adds a structural comparison between old and new dependency graphs, so callers no longer need to manually enumerate changed declarations.

## Public API

```go
diff := semantic.CompareDependencyGraphs(previousGraph, currentGraph)
affected := diff.AffectedMembers(previousGraph, currentGraph)
```

The diff exposes:

- `Added`: identities present only in the new graph.
- `Removed`: identities present only in the old graph.
- `Modified`: declarations whose AST structure changed.
- `DependenciesChanged`: declarations whose resolved section-member dependency set changed.
- `Ambiguous`: identities with duplicate declarations in either graph; these are deliberately excluded from automatic matching.

A member may appear in both `Modified` and `DependenciesChanged`. The categories describe independent facts.

## Structural comparison

Member structure is compared using a deep AST clone with source spans cleared. This avoids false modifications when unrelated text is inserted before an unchanged declaration. Semantic fields remain part of the comparison, including:

- literal and operator changes;
- identifier spelling and quoted-identifier metadata;
- function signatures and nested expressions;
- member attributes;
- the `shared` modifier.

Dependency sets are compared by stable target identity, not pointer or source offset.

## Invalidation across deletion

A removed member cannot be a node in the new graph, and references to it may no longer resolve. Therefore `AffectedMembers` first expands the changed identities through the old graph, translates the old affected members to stable identities, then resolves and expands those identities in the new graph.

The returned slice contains only members belonging to the current graph.

## Determinism and safety

- Change lists and ambiguous identities are sorted by section then member name.
- The affected-member list retains the dependency graph's deterministic source ordering.
- Duplicate identities are reported as ambiguous rather than paired arbitrarily.
- No runtime values or thunks are reused by this API.

## Tests

Coverage includes additions, removals, expression changes, dependency changes, source-offset-only shifts, deleted-member consumers, duplicate identity ambiguity, and shared-modifier changes.

## Next step

P57 can connect graph diffs to evaluation sessions. Before reusing any cached value, it must prove expression equivalence, dependency compatibility, and that the value does not retain closures or lazy computations bound to an older environment.
