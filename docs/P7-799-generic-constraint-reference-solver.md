# P7-799 — Full-scan reference and differential propagation tests

## Reference implementation

Added a deliberately simple full-scan reachability solver in test code. It repeatedly scans all directed subtype relations until no new lower-bound reachability is discovered. It does not reuse the production worklist queue or adjacency index.

## Differential coverage

Deterministic pseudo-random graph cases compare production `Solve` substitutions against the reference implementation. The generated graphs include cycles, disconnected vertices, multiple seeds, and varying edge density.

A second generated test exercises upper-bound direction independently. For each graph, it places an upper bound at a selected target and lower bounds at every vertex. A reverse-graph traversal predicts the lexically first variable that must report the incompatibility. The production solver's conflict variable is checked against that prediction.

A fixed regression also covers a recursive component and a disconnected component.

## Scope

The reference tests currently focus on propagation reachability and conflict location for uniform primitive evidence. They intentionally do not duplicate the production type-merging implementation; compatibility/merge semantics remain covered by the existing dedicated constraint tests.

The production solver remains the worklist implementation. No SCC scheduling change is made until broader semantic equivalence and actual benchmark measurements are available.

## Validation

GitHub Actions continues to report a failed job, but its logs endpoint returns a missing blob and no report artifact is available. Consequently, this change is committed without claiming that tests passed. The workflow currently includes unit tests, pinned Unicode regeneration, fuzz campaigns, vet, and race detection; the exact failing step remains unknown.
