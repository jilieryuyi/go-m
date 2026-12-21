# P39 — Recursive type fingerprint back-reference identity

## Objective

Make the structural type fingerprint distinguish recursive graphs whose cycle edges target different active ancestors, while remaining deterministic across independent allocations and canonical record-field order.

## Implementation

- Replace the boolean active-pointer set with a deterministic active-node ID map.
- Assign traversal IDs when entering pointer-backed type nodes.
- Encode a back-reference with the ID of its exact active target.
- Keep IDs local to one fingerprint traversal; never encode pointer addresses or allocation order.
- Continue expanding shared but inactive subgraphs structurally, so pointer sharing without a recursive edge does not become semantic identity.
- Preserve record field sorting and the existing omission of formal function parameter names.

## Regression coverage

- Existing independently allocated recursive graph fingerprints remain equal.
- Existing recursive record field-order canonicalization remains equal.
- Existing recursive-versus-acyclic distinction remains covered.
- Added a regression where two list graphs share the same two-node prefix but close their cycles at different nodes; their fingerprints must differ.

## Compatibility and boundaries

The generic constraint store still rejects cyclic concrete lower/upper bounds. This change makes fingerprinting total and structurally more discriminating; it does not claim that recursive bound propagation or solving is supported. The solver's finite-tree bound contract remains unchanged.

## Validation

- Source and regression test changes are committed on `main`.
- Local Go commands were not available in this workflow.
- GitHub Actions must complete on the exact resulting HEAD before tests, race detection, vet, fuzzing, or acceptance are claimed.
