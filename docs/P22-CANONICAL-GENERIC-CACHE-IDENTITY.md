# P22 — Align generic instantiation cache identity with semantic type identity

## Finding

The semantic type fingerprint already treats record field declaration order and function formal parameter names as non-semantic. The generic instantiation cache had a separate encoder that included both details. This caused semantically equivalent signatures to occupy separate cache entries and made cache behavior disagree with type compatibility.

## Change

- Route generic-instantiation signature and substitution type keys through the canonical structural type fingerprint encoder.
- Retain a length-delimited boundary around each encoded type when composing the complete cache key.
- Preserve the cache's versioned key namespace, substitution-name sorting, cycle-safe structural encoding, and detached cache values.

## Regression coverage

- A function signature whose parameter contains a Record with reordered fields has the same cache identity.
- Different formal parameter names do not split equivalent function signatures into separate entries.
- The test verifies a cache hit and a single stored entry.

## Compatibility boundary

This changes cache identity, not type assignability or generic inference semantics. Cache entries are process-local; any future persisted cache format must carry an explicit encoding version.

## Validation

Implementation and regression coverage are committed. Exact-HEAD Go tests remain unverified because recent GitHub Actions jobs fail before runner allocation.
