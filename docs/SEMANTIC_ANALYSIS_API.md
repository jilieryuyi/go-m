# Semantic Analysis API

This document describes the supported lifecycle for consumers of the Go M semantic package.

## Entry points

Use `AnalyzeProgram` when model indexing, name resolution, and conservative type inference are sufficient:

```go
result := semantic.AnalyzeProgram(program, registry)
```

This entry point does not build the optional member dependency graph.

Use `AnalyzeProgramWithDependencies` when a consumer needs the graph, or use the options-based entry point when several policies must be explicit:

```go
result, err := semantic.AnalyzeProgramWithOptions(program, semantic.AnalysisOptions{
    Builtins:            registry,
    IncludeDependencies: true,
    Validate:            true,
})
if err != nil {
    // result is retained for inspection when validation fails.
}
```

The zero value of `AnalysisOptions` preserves the graph-free behavior. Builtins are explicit and versioned; the semantic package does not silently assume a particular host library inventory.

## Result lifecycle

The recommended lifecycle for a retained result is:

1. Parse source into an AST.
2. Analyze using the lightest entry point that supplies the required passes.
3. Inspect `Diagnostics` and inferred types.
4. Call `Validate` at trust boundaries or before retaining a composed result.
5. Call `Snapshot` when another component needs independently mutable analysis containers.
6. Validate the retained snapshot if it crosses a subsystem boundary.

`AnalysisResult.Validate` is diagnostic-only. It reports inconsistent cross-pass indexes and identity relationships; it never repairs or normalizes them. Empty and partial results are supported, and absent passes are skipped.

## Snapshot ownership

`AnalysisResult.Snapshot` detaches the model, resolver, inference, dependency-graph, and diagnostic containers. Canonical AST node and declaration pointers intentionally remain shared so all passes continue to refer to the same syntax tree.

Consumers must therefore treat the source AST as immutable for as long as any analysis result or snapshot refers to it. A snapshot is not a deep copy of the AST.

For callers that only need diagnostic data, `DiagnosticsSnapshot` returns a detached diagnostic slice, including nested related-information records. Mutating the returned slice does not mutate the analysis result.

## Concurrency

Detached containers reduce accidental write sharing, but they do not make shared AST nodes safe for concurrent mutation. Treat ASTs and published analysis snapshots as immutable after publication. Build a new parse/analysis generation rather than editing a published AST in place.

## Compatibility and performance

- Existing `AnalyzeProgram` and `AnalyzeProgramWithDependencies` entry points remain available.
- Dependency graph construction remains opt-in.
- No third-party dependencies are introduced.
- Type inference is conservative and does not execute M expressions.
- A valid semantic result does not imply full M language or Power Query conformance.


## Resolver snapshot detail

A resolution snapshot clones the scope graph and preserves its parent topology, then reuses one cloned Symbol object wherever the source graph shared a symbol. Binding records and their scope/symbol references are detached. Dependency adjacency maps, nested dependency-reference maps, reference-detail slices, reverse declaration-reference slices, and diagnostics are copied. AST node, section, and member pointers intentionally remain canonical identity references. A nil resolution receiver returns nil; an empty resolution without a model can still be snapshotted.


## Snapshot performance measurement

The semantic package includes allocation-reporting benchmarks for resolver-only and complete analysis snapshots at 100 and 1,000 member declarations. Fixtures are parsed and analyzed before the timed loop so the measurements isolate snapshot creation. No baseline numbers are published until a Go runner executes the benchmarks on a recorded revision.


The benchmark suite also covers dependency graph cloning and repeated analysis snapshot generations. To establish a comparable baseline, record the exact commit, Go version, GOOS/GOARCH, and the standard benchmark columns (`ns/op`, `B/op`, `allocs/op`). Results should only be compared across runs with matching environment metadata.


For reproducible benchmark commands, environment capture, output interpretation, and optimization acceptance criteria, see `docs/SEMANTIC_SNAPSHOT_BENCHMARKS.md`. The chained-generation benchmark snapshots the preceding result repeatedly; it does not retain every intermediate generation simultaneously.


Session constructors clone the caller-owned AST and build the dependency graph from that same cloned program generation. The caller must not mutate the input AST concurrently with session construction; after publication, treat the session's AST and graph as immutable. Incremental child sessions own a new AST generation rather than reusing declaration pointers from their parent.
