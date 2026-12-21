# Join statistics copy-on-write invariants

## Purpose

Join dynamic-programming states share inherited NDV and maximum-frequency maps until a transition actually changes a value. This reduces allocations, but it is correctness-sensitive: a child transition must never mutate a parent state's statistics.

## Regression coverage

The copy-on-write regression test verifies:

- Writing an unchanged inherited value leaves the branch map nil, preserving shared representation.
- The first changed value clones inherited entries into a branch-owned map.
- Updating or adding branch values does not mutate the parent map.
- A present zero-valued statistic remains distinguishable from an absent key.

These checks protect the immutable-parent assumption used by Join DP state expansion and frontier comparisons.

## Validation status

The regression test is committed. It has not yet been executed locally. Recent Actions runs ended before job steps were initialized and exposed no downloadable logs, so their failure does not establish a source-level test failure.
