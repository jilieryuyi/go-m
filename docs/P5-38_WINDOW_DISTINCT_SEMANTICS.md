# P5-38 — Window and Distinct semantic boundary

## Contract

`Table.DistinctLazy` preserves first occurrence order. `TakeRowsLazy(n)` limits the rows presented to the next operator. These operations are not commutative:

- `Distinct -> Take(n)` first removes duplicates, then takes up to `n` unique rows.
- `Take(n) -> Distinct` first limits the source prefix, then removes duplicates only within that prefix.

For source keys `1, 1, 2, 2, 3`, the first ordering with `n=2` returns `1, 2`; the second returns only `1`.

## Implementation and acceptance

- Added regression coverage for both logical plan shapes and their intentionally different results.
- Added a lazy-source consumption test proving that a window above Distinct stops after obtaining the requested number of distinct outputs; it does not scan the remaining source.
- Added non-zero offset regressions for both operator orderings, demonstrating that the window's prefix selection changes which duplicate rows are visible to Distinct.
- Do not push a Window below Distinct, or move Distinct across a Window, as a generic rewrite.
- A future optimizer may perform such a rewrite only when it can prove the source key uniqueness or otherwise establish equivalence for the concrete input contract.
- Existing operator timings remain inclusive wall time within `Next` calls; nested operator timings overlap and must not be summed.

## Remaining work

- Added non-zero-offset, source-error, cancellation, and offset-overflow regression coverage. Zero-limit source non-opening remains covered by the existing window suite.
- Added allocation-reporting benchmarks for duplicate-heavy and mostly-unique data, including offset-sensitive comparisons. Benchmark numbers have not yet been collected.
- Add stable per-plan-node attribution only after each physical iterator, including fused iterators, has an explicit unambiguous node mapping.
- Benchmark the two orderings on duplicate-heavy and mostly-unique inputs; do not encode timing thresholds into unit tests.
