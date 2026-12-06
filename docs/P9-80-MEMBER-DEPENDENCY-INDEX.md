# P9-80 — Member-level dependency indexing and invalidation

## Problem

Section-level dependency edges are useful for coarse invalidation, but they overstate the work required when a single member changes. The resolver already knows the canonical declaration selected for each identifier; this information can support a finer dependency graph without reparsing expressions.

## Implementation

- Added forward and reverse member dependency indexes to Resolution.
- While resolving each section member, the resolver tracks the member whose value is currently being bound.
- A bound identifier that resolves to a section-member declaration records an edge from the current member to that declaration. This captures local member references, cross-section shared references, and the member side of explicit Section!Member access.
- Dependency edges are deduplicated while all reference sites are retained in deterministic traversal order.
- Self-references are retained as self-edges so later cycle analysis can identify them.
- Added defensive-copy query APIs MemberDependenciesOf and MemberDependentsOf, plus cycle-safe breadth-first AffectedMembers.

## Regression coverage

- Same-section and cross-section dependencies are indexed together.
- Multiple consumers of a member appear in reverse dependency order.
- Transitive invalidation is stable and visits each member once.
- Cyclic dependencies terminate; self-references remain visible in the graph.
- Query results cannot mutate internal graph slices.

## Validation

The implementation and focused tests are committed to main. GitHub Actions jobs have been failing before runner assignment, with runner_id=0 and no executed steps. Consequently, Go tests, race detection, and vet remain unverified; no passing test result is claimed.
