# P9-82 — Member dependency provenance and classification

## Implementation

- Added MemberDependencyKind with distinct value and type dependency categories.
- Added MemberDependencyReference to associate each dependency edge with its exact AST reference node and semantic kind.
- Extended MemberDependency with defensive-copy views for all references, value-only references, type-only references, and ordered reference details.
- Resolver type traversal now enters a type-dependency context. References discovered through TypeFromExpression are classified as type dependencies; ordinary expression references remain value dependencies.
- A single source/target edge can retain both kinds when a member references the same declaration in both value and type positions. The graph topology remains deduplicated.

## Regression coverage

- Value-only member reference.
- Type-only reference inside a first-class type expression.
- A mixed member containing both kinds of reference to the same declaration.
- Exact reference nodes and kind metadata are retained.

## Validation

Code, focused tests, and documentation are committed to main. GitHub Actions has not reached executable job steps because runner provisioning fails; Go test, race, and vet results remain unverified.

## Incremental invalidation

- Added `AffectedMembersByKind`, which computes a transitive dependent closure while following only edges that match the requested value/type dependency kinds.
- The traversal applies the filter at every hop, so unrelated branches are excluded rather than included and filtered only at the end.
- A zero kind mask returns no result; the existing `AffectedMembers` API continues to include all dependency kinds.
- Added tests for value-only, type-only, combined, and empty invalidation masks.
