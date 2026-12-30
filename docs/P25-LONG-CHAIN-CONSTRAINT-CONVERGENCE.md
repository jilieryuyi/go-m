# P25 — Long-chain generic constraint convergence

## Finding

The constraint solver propagates lower bounds along subtype edges and upper bounds in the reverse direction using a worklist. The worklist periodically compacts its consumed prefix to avoid retaining an ever-growing processed queue. Existing tests covered short chains, relation-order independence, and SCC cycles, but did not cross the compaction threshold.

## Change

Added a 1,536-edge reverse-inserted subtype chain regression. A concrete lower bound is seeded at the first variable and an upper bound at the final variable. The test verifies that both propagation directions reach checkpoints before, at, and after the 1,024-item compaction threshold, and that the terminal variable also receives the lower evidence.

## Correctness properties exercised

- Lower-bound evidence travels from subtype to supertype.
- Upper-bound evidence travels from supertype to subtype.
- Queue compaction does not discard the pending frontier.
- Relation insertion order does not become an implicit dependency of the propagation algorithm.

## Validation

The regression test is committed but has not been executed on the exact HEAD. GitHub Actions currently fails before allocating a runner, so no passing-test claim is made.
