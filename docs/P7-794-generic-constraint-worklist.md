# P7-794 — Worklist-based generic constraint propagation

## Motivation

The previous solver repeatedly scanned every subtype relation until no bound or provenance changed. This reaches a fixed point, including on cyclic graphs, but performs work on unrelated edges during every round.

## Implementation

- Expand each subtype relation into two directed propagation arcs: lower bounds travel from subtype to supertype; upper bounds travel in the reverse direction.
- Build deterministic outgoing-arc indexes.
- Seed a worklist with every arc, then enqueue only arcs whose source variable changed.
- Treat provenance changes as source changes, so newly discovered origins continue through downstream relations.
- Keep the existing finite bound deduplication and stable provenance merge, preserving cycle convergence.

## Regression test

A reverse-declared four-variable chain verifies that a lower bound and its origin reach the final variable even when one linear pass would not be sufficient. An incompatible upper bound at the destination verifies the resulting diagnostic.

## Complexity

The worklist avoids unconditional full-graph rescans. Actual work remains proportional to the number of bound/provenance updates and the outgoing arcs of variables affected by those updates. Dense graphs with many distinct bounds can still be expensive; further indexing and benchmarks remain future work.

## Verification

The change and regression test are committed. The repository's Actions workflow currently reports failures without retrievable job logs, so test success is not claimed.
