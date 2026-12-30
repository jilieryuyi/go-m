# P7-795 — Strongly connected components for generic relations

## Purpose

Generic subtype relations form a directed graph. A group of variables in the same strongly connected component is mutually reachable, so each variable in that group participates in a recursive constraint cycle.

## Implementation

- Add `RelationComponents` to return all strongly connected components, including isolated variables that have bounds.
- Add `CyclicRelationComponents` to return only recursive groups.
- Use iterative Kosaraju traversal, avoiding recursion depth proportional to user-controlled graph size.
- Sort adjacency lists, members, and components for deterministic results.
- Return newly allocated slices so callers cannot mutate the constraint set through the result.

## Regression coverage

- Two separate cycles connected by a one-way edge remain separate components.
- An isolated bounded variable is represented as a singleton component.
- Results are stable and detached from caller mutation.
- A 2,048-variable acyclic chain completes without recursive graph traversal.

## Scope

This adds graph introspection without changing inference semantics or the current worklist solver. Integrating SCC condensation into scheduling is a separate optimization and will be benchmarked before adoption.
