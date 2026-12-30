# P15 — Record fingerprint permutation fuzzing

## Scope

P14 made Record type fingerprints independent of field declaration order.
P15 adds property-based regression coverage so future changes to the encoder
cannot silently reintroduce order-sensitive cache identities.

## Fuzz invariant

For every generated Record with unique field names, identical field types,
identical optionality, and identical openness, reversing the field slice must
produce byte-identical fingerprints.

The generated cases vary:
- field count (bounded to keep fuzz cases small),
- primitive field types,
- optional versus required fields,
- empty records.

The property intentionally changes only declaration order. It does not claim
that records with different field metadata are equivalent.

## Validation

The fuzz target and deterministic seed corpus are committed. A successful
Go test or fuzz execution has not yet been observed in GitHub Actions.
