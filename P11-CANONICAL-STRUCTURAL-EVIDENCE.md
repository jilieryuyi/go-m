# P11 — Canonical structural generic evidence

## Change

Generic record evidence merging now sorts the merged field set by field name.
Record field order is not semantically significant, so preserving whichever
input happened to be merged first made equivalent evidence produce different
type strings and cache/diagnostic identities.

The merge retains the existing structural rules:

- Shared fields recursively merge their types.
- A field absent from one evidence shape becomes optional.
- Record openness is widened when either input is open.
- The resulting field order is canonical and independent of evidence order.

## Regression coverage

Tests cover:

- Commutativity: merging A with B matches B with A.
- Idempotence: merging A with itself preserves A.
- Associativity across three disjoint record shapes.
- Stable alphabetical field ordering.
- Optionality for fields absent from some evidence.
- Nested record merges inside list types.

## Validation

GitHub Actions has repeatedly reported failure before assigning a runner
(`runner_id: 0`, empty runner name, and no workflow steps). Consequently the
repository's Go test suite has not been executed by those runs. Do not interpret
the workflow conclusion as a source-level test failure or as a passing test.

## Next

Extend canonical structural merging to function parameter domains and
investigate whether record/table/function evidence merges satisfy the same
algebraic laws under nullable and open-shape combinations.
