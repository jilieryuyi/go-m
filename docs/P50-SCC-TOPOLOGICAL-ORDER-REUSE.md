# P50 — Avoid copying the SCC topological order

Date: 2026-12-05

## Change

The generic-constraint solver used to copy the complete SCC topological order for each propagation polarity and reverse the copy for upper-bound propagation.

The solver now indexes the existing topological-order slice directly. Lower-bound propagation walks it forward; upper-bound propagation selects the mirrored index. This removes the per-solve component-order allocation and the in-place reversal work.

## Correctness constraints

- Lower bounds still follow the graph's topological order.
- Upper bounds still follow the exact reverse order.
- The graph-owned order is read-only during solving.
- Incoming cross-component arcs are still consumed before local SCC fixed-point processing.
- No propagation semantics or tie-breaking rules change.

## Validation

Existing SCC schedule, insertion-order equivalence, long-chain, cycle, and differential solver tests cover the relevant ordering and propagation behavior. GitHub Actions for the preceding documentation commit reported a failed job with no runner assigned and no steps recorded; its logs endpoint was unavailable. The current commit's CI must be checked independently before considering the change validated.
