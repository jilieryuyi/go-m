# P10-28 — Derived-index refresh boundaries

`DependencyOrder` and `CyclicComponents` refresh SCC/schedule data when they detect topology drift in forward adjacency. That refresh is intentionally narrow: it does not regenerate reverse-dependency or identity indexes.

This distinction matters because a graph can have a current dependency-first schedule while still carrying stale reverse adjacency. In that state, scheduling queries alone are not evidence that invalidation queries are safe. `Validate` remains the integrity gate and must reject the stale reverse index.

A regression test edits a cloned graph's forward topology, requests a refreshed dependency order, then verifies `Validate` still reports the stale reverse index. The supported production boundary remains: do not mutate a built snapshot in place; rebuild from the current AST and resolution after edits.
