# P10-117 — Mixed SCC cycle-metadata coverage

Date: 2026-12-06

## Scope

Extend the P10-116 validation fix with a single plan containing multiple SCC shapes. This guards against an implementation that only recognizes one cycle form or accidentally propagates a cycle flag to neighboring acyclic components.

## Test graph

The source program contains:

- A and B in a two-member mutual-reference SCC.
- C in a singleton self-reference SCC.
- D as an acyclic singleton.
- E as an acyclic singleton depending on D.

The generated incremental plan must contain four SCC steps, exactly two marked cyclic, and pass session-bound validation.

The test then flips the cycle flag independently on every step. Every forged plan must be rejected with the cycle-metadata validation error.

## Validation status

The test is committed but has not been executed in this environment. CI results have recently failed before exposing job-step logs, so no passing status is claimed.

## Compatibility

No public API changes, no new dependencies, and no change to M evaluation semantics.
