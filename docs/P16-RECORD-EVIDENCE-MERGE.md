# P16 — Record evidence merge canonicalization

## Purpose

P14 normalized Record field ordering in structural type fingerprints. That
identity is also used when GenericConstraintSet deduplicates bounds. P16
connects those two layers with an integration regression test.

## Coverage

Two independently collected lower bounds describe the same open Record:
- the same two field names and primitive field types,
- the same required/optional flags,
- the same open-record flag,
- opposite field declaration order,
- different diagnostic source paths.

The test merges the evidence in both orders and verifies:
- the bounds collapse to one structural representative,
- both provenance paths survive in deterministic order,
- the resulting constraint fingerprints are equal.

This guards against a split-brain state where type fingerprints consider two
records equivalent but constraint merging or provenance handling does not.

## Validation

The integration regression test is committed. CI has not yet produced a
successful runner execution, so the test result remains unverified.
