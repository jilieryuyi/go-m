# P10-14 / P10-15 — Reverse-index and identity-index query integrity

`DependentsOf` previously returned the cached reverse-index slice without checking whether its entries still existed in the current graph. It now filters nil and stale candidates, deduplicates repeated entries, and restores deterministic source order. The fallback scan for graphs without a reverse index remains available.

Identity lookups now follow the same current-snapshot membership rule. `MembersWithIdentity` filters nil, dangling, and duplicate pointer entries; `IdentityCount` counts only valid unique members; `AffectedByIdentities` resolves through the validated lookup; and `IdentityOf` rejects members that are no longer valid graph nodes.

Regression tests cover stale and duplicated reverse-index entries, stale identity members, identity count consistency, identity-based invalidation, and stale reverse identity mappings.

Validation commands:
- `go test ./semantic -run 'TestDependencyGraph(DependentsOfFiltersStaleReverseIndex|IdentityQueriesFilterStaleMembers|IdentityOfRejectsStaleMemberEntries)'`
- `go test ./semantic`

These commands have not been executed in a working runner during this batch. No passing result is claimed.
