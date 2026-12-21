# P10-09 — Incremental/full-analysis consistency matrix

## Coverage

The semantic dependency-diff tests now exercise seven graph transitions:

- declaration addition;
- declaration removal;
- value-expression modification;
- dependency-edge rewiring;
- cycle introduction;
- cycle removal;
- unchanged snapshots.

For each transition, tests build independent previous and current semantic models and dependency graphs. They derive both detailed and lightweight incremental plans, verify the expected changed/unchanged classification, validate the detailed plan against the full current graph, and check that the compact invalidation summary contains every member in the current worklist.

The unchanged transition must produce no affected members, SCC schedule, cycle metadata, or invalidation paths.

## Scope boundary

This validates dependency analysis and plan consistency only. It does not claim that runtime evaluation is already incremental, nor does it establish equivalence of evaluated M values. That requires a later evaluator-level execution/cache design.

## Validation command

`go test ./semantic -run 'TestIncrementalPlanMatchesFullAnalysisAcrossChangeClasses'`

GitHub Actions has recently failed before runner assignment (`runner_id=0`, zero steps); until a runner executes this command, test execution is unverified.
