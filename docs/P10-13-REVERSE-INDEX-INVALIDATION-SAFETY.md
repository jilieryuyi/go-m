# P10-13 — Reverse-index integrity during invalidation

`AffectedByChanges` previously trusted every entry in a precomputed reverse-dependency index. A manually assembled or stale graph could therefore enqueue nil members or members absent from `Nodes`; final deterministic sorting could then dereference nil, and invalid members could leak into the worklist.

The traversal now validates each reverse-index candidate against the current graph before enqueueing it. Invalid and stale entries are ignored, duplicate valid entries remain deduplicated, and the returned closure remains deterministic.

Regression coverage constructs a reverse index containing nil, dangling, and duplicate entries and verifies that only valid in-snapshot members are returned.

Validation remains pending a functioning Go runner; no passing test result is claimed.
