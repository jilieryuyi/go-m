# P7-797 — Generic constraint propagation routes

## Change

Generic constraint conflicts now retain both the structural origin and a variable-level propagation route.

`GenericConstraintError` exposes:

- `FirstPath` / `SecondPath`: the structural source paths already collected by inference;
- `FirstPropagation` / `SecondPropagation`: the route through generic variables taken while solving.

The error string includes the route when available. For example, an argument bound flowing through `A <: B <: C` can report `A -> B -> C` when it conflicts with a bound declared at `C`.

## Route selection

Each concrete bound is initially attributed to its owning variable. When it crosses a subtype relation, the target variable is appended to the route.

If the same bound reaches a variable through multiple paths, the solver retains the route with the fewest relation hops; ties are broken lexically. This gives stable, compact explanations and ensures cycles cannot make routes grow indefinitely.

Routes are maintained separately for lower and upper bounds because their propagation directions differ:

- lower bounds flow from `Sub` to `Super`;
- upper bounds flow from `Super` to `Sub`.

The existing source-path aggregation remains unchanged.

## Tests

- A lower-bound conflict after a two-edge chain reports the complete variable route.
- An upper-bound conflict identifies its local owner.
- Competing routes choose the shortest route and resolve equal-length ties deterministically.

## Scope

This change improves diagnostics only. It does not change bound collection, type merging, assignability, or the worklist's propagation semantics.
