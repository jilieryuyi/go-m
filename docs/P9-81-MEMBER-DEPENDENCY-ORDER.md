# P9-81 — Member dependency ordering and cycle detection

## Implementation

- Added Resolution.MemberDependencyOrder, a stable Kahn topological sort over all named Section members in source order.
- Member dependencies are emitted before their dependents. Newly ready members are inserted according to source position, making ties deterministic.
- Added Tarjan strongly connected component detection for member dependencies, including single-member self-cycles.
- Members in cycles and members transitively blocked by those cycles are omitted from the returned evaluation order; independent members remain schedulable.
- Duplicate declarations remain represented in the source-order result, while dependency edges continue to follow the resolver's canonical first-wins bindings.

## Regression coverage

- Cross-section and same-section dependencies are ordered together.
- Multi-hop dependencies are emitted dependency-first.
- Cyclic components, self-cycles, and cycle-blocked members are identified.
- Independent members remain in the executable order.
- Duplicate declarations are retained in deterministic source order.

## Validation

Implementation, focused tests, and documentation are committed to main. GitHub Actions has continued to fail before runner assignment; Go test, race, and vet results remain unverified.
