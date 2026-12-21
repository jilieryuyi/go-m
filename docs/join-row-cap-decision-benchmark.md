# Join row-cap decision reuse and benchmark

## Change

Join DP now computes the row-cap decision once per candidate transition and reuses it for both inherited NDV and maximum-frequency maps. The two maps still receive independent value clamping, but no longer repeat the same state predicate.

## Benchmark coverage

`BenchmarkJoinOrderStatsNeedRowCap` exercises 0, 1, 64, and 256 entries for bounded non-selective and selective transitions. It reports allocations so later changes can distinguish constant-time decision cost from full-map cap work.

## Expected complexity

- Empty or already bounded non-selective state: O(1) decision, independent of map cardinality.
- Selective transition: O(NDV entries + maximum-frequency entries) to clamp inherited values.
- The benchmark measures the decision helper, not the complete optimizer. End-to-end claims require the optimizer benchmark matrix.

## Validation

Code, benchmark, and documentation were committed through GitHub. Go tests and benchmarks have not been executed in this environment; no performance improvement is claimed without measurements.
