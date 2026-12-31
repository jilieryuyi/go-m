# P9-83 — Declaration change classification and incremental plans

## Implementation

- Extended MemberChange with a bitmask describing modifications to an existing declaration: value expression, literal attributes, and shared/export flag, and quoted/generalized identifier form.
- Kept the existing broad MemberModified category for compatibility; callers can now inspect ModificationKinds for the precise cause.
- Comparisons ignore source spans and isolate the value and attribute subtrees, so source movement does not create false modifications.
- Added IncrementalAnalysisPlan and DependencyGraphDiff.PlanIncrementalAnalysis.
- The plan combines the original diff, current-snapshot affected members, dependency-first SCC schedule, and affected cyclic SCCs.
- Removed declarations remain represented in the diff, while the executable worklist contains only declarations present in the current graph.
- Plan diff slices are detached from the source diff to prevent caller mutation from leaking across API boundaries.

## Regression coverage

- Value-only, attribute-only, shared-flag-only, and combined declaration modifications.
- Source movement does not count as a semantic modification.
- Incremental plans retain affected SCC ordering and identify affected cycles.
- Nil and empty graph handling.
- Plan output does not alias mutable diff slices.

## Validation

Implementation, tests, and documentation are committed to main. CI execution remains unverified until GitHub Actions successfully provisions a runner.
