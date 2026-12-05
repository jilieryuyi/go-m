# P7-796 — Generic constraint SCC condensation graph

## Correctness fix

A relation endpoint can exist only in `relations`, without having an explicit lower or upper bound. The SCC implementation previously initialized vertices from the bounds map and could omit a relation-only sink. The graph builder now registers both endpoints of every directed relation before traversal.

## Condensation graph

Add `RelationComponentGraph`, returning:

- the deterministic SCC list;
- deduplicated directed edges between SCC indexes;
- a deterministic topological order of the condensation DAG.

The order follows the original relation direction: for `Sub <: Super`, the component containing `Sub` precedes the component containing `Super`. Cycles are collapsed and intra-component edges are omitted.

Kahn's algorithm uses a min-heap over stable component indexes, avoiding map-iteration-dependent output.

## Tests

- A relation-only sink appears as a singleton SCC.
- Two recursive groups connected by a one-way edge remain distinct.
- The condensation graph contains only inter-component edges.
- Topological ordering respects every edge.
- Repeated graph construction is deterministic.
- A nil constraint set returns an empty graph.

## Scope

The graph is currently an analysis API. The solver continues to use its existing worklist until benchmark and equivalence tests justify SCC-aware scheduling.
