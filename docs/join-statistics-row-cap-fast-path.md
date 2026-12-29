# Join statistics row-cap fast path

## Change

The Join DP row-cap predicate now checks whether inherited NDV or maximum-frequency maps contain entries before requesting a full-map cap pass.

A state with no inherited statistics has nothing to clamp. It can skip the pass even when it has not yet been marked as globally bounded. States with statistics retain the existing safety rule:

- An unbounded state must be capped.
- A bounded state must be revisited when the output row estimate decreases.
- A bounded non-selective or expanding transition can share its immutable maps.

## Regression coverage

The new table-driven test covers unbounded NDV and frequency maps, bounded non-selective and expanding transitions, selective transitions, empty maps, and zero-row outputs.

## Performance scope

This avoids entering the row-cap path when both inherited maps are empty. It does not establish an end-to-end optimizer speedup. The existing statistics-cardinality benchmark matrix (1, 64, and 256 unrelated statistics per relation) remains the measurement baseline.

## Validation status

The implementation and regression test are committed through GitHub. No local Go test or successful Actions run was available during this change, so test execution remains unverified.
