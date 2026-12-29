# Semantic snapshot benchmarks

This page defines the reproducible procedure for measuring semantic snapshot costs. The benchmark suite is in `semantic/snapshot_benchmark_test.go`.

## Requirements

- Go 1.22.x (the repository's `go.mod` language/toolchain baseline).
- Run from the repository root.
- Use the same OS, architecture, Go patch version, and machine class when comparing revisions.
- Do not compare numbers collected under materially different CPU power, virtualization, or load conditions.

The benchmark fixtures are parsed and analyzed before the timed loops. The measured operation is snapshot creation, not parsing or semantic analysis.

## Run the suite

Run all snapshot benchmarks with memory allocation reporting:

```sh
go test ./semantic -run '^$' -bench 'Snapshot' -benchmem -count=5
```

Run a specific benchmark family:

```sh
go test ./semantic -run '^$' -bench '^BenchmarkResolutionSnapshot$' -benchmem -count=5
go test ./semantic -run '^$' -bench '^BenchmarkAnalysisSnapshot$' -benchmem -count=5
go test ./semantic -run '^$' -bench '^BenchmarkDependencyGraphSnapshot$' -benchmem -count=5
go test ./semantic -run '^$' -bench '^BenchmarkAnalysisSnapshotGenerations$' -benchmem -count=5
```

Capture a revision's output and environment metadata together:

```sh
mkdir -p .bench-results
{
  echo "commit=$(git rev-parse HEAD)"
  echo "go_version=$(go version)"
  echo "goos=$(go env GOOS)"
  echo "goarch=$(go env GOARCH)"
  echo "gomaxprocs=$(go env GOMAXPROCS)"
  echo
  go test ./semantic -run '^$' -bench 'Snapshot' -benchmem -count=5
} | tee ".bench-results/semantic-snapshot-$(git rev-parse --short HEAD).txt"
```

The `.bench-results/` directory is intended for local measurement artifacts. Do not commit machine-specific raw output unless a change explicitly establishes a checked-in performance baseline.

## Results format

For every benchmark row, retain the standard Go fields:

| Field | Meaning |
|---|---|
| `ns/op` | Time per snapshot operation |
| `B/op` | Bytes allocated per operation |
| `allocs/op` | Allocations per operation |

Always retain the header metadata: commit SHA, exact Go version, GOOS, GOARCH, and GOMAXPROCS. For publishable comparisons, also record CPU model, runner type, and whether the machine was shared or dedicated.

## Interpretation

- `BenchmarkResolutionSnapshot` isolates resolver snapshot copying.
- `BenchmarkAnalysisSnapshot` measures a complete analysis-result snapshot, including its optional dependency graph.
- `BenchmarkDependencyGraphSnapshot` isolates dependency graph cloning.
- `BenchmarkAnalysisSnapshotGenerations` repeatedly snapshots the preceding generation. It measures chained generation creation; it does not retain every generation simultaneously.

The 100- and 1,000-member cases are scale points, not claims of representative production workloads. Add realistic fixtures before making broad performance conclusions.

## Optimization acceptance rule

A snapshot optimization is acceptable only when:
1. the relevant benchmark shows a repeatable improvement under matching environments;
2. all semantic snapshot ownership and identity tests remain green;
3. source results remain valid after mutating detached snapshots;
4. canonical AST identity and within-generation Symbol identity are preserved.

Never trade away isolation guarantees for a lower allocation count. Do not publish performance claims until a Go runner has executed the benchmark at a recorded commit.
