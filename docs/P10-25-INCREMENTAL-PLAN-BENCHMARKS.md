# P10-25 — Incremental planning versus full graph rebuild benchmarks

Added BenchmarkIncrementalPlanVsFullGraphRebuild in semantic/dependency_test.go. The benchmark covers 100, 500, and 1,000 declarations at 1%, 10%, and 50% edit densities. Each fixture is a deterministic dependency chain; changed declarations are placed near the chain tail so the benchmark exercises reverse invalidation propagation through consumers.

The benchmark has three paths: fresh graph-diff comparison plus lightweight plan construction; fresh graph-diff comparison plus full provenance-path plan construction; and resolver execution plus construction of a new dependency graph from the current parsed AST. All paths report allocations. Parsing source text is deliberately outside the timed region so the measurement isolates semantic graph work rather than parser throughput.

Interpretation caveat: this is a microbenchmark of planning versus graph reconstruction, not end-to-end incremental evaluation. It does not include AST edits, expression evaluation, or cache retention costs. No speedup claim is made until the benchmark runs on a stable Go runner with repeated samples.

Suggested command:
- go test ./semantic -run '^
 -bench '^BenchmarkIncrementalPlanVsFullGraphRebuild
 -benchmem -count=5
