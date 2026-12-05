package semantic

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"

	"github.com/jilieryuyi/go-m/parser"
)

var (
	resolutionSnapshotBenchmarkSink *Resolution
	analysisSnapshotBenchmarkSink   *AnalysisResult
)

func snapshotBenchmarkProgram(b *testing.B, members int) *ast.Program {
	b.Helper()
	var source strings.Builder
	source.Grow(members * 40)
	source.WriteString("section Main;\n")
	for index := 0; index < members; index++ {
		name := fmt.Sprintf("Value%05d", index)
		source.WriteString(name)
		source.WriteString(" = ")
		if index == 0 {
			source.WriteString("1")
		} else {
			source.WriteString(fmt.Sprintf("Value%05d + 1", index-1))
		}
		source.WriteString(";\n")
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		b.Fatalf("parse benchmark fixture: %v", diagnostics)
	}
	return program
}

func BenchmarkResolutionSnapshot(b *testing.B) {
	for _, members := range []int{100, 1000} {
		b.Run(fmt.Sprintf("members_%d", members), func(b *testing.B) {
			program := snapshotBenchmarkProgram(b, members)
			resolution := Resolve(program)
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				resolutionSnapshotBenchmarkSink = resolution.Snapshot()
			}
		})
	}
}

func BenchmarkAnalysisSnapshot(b *testing.B) {
	for _, members := range []int{100, 1000} {
		b.Run(fmt.Sprintf("members_%d", members), func(b *testing.B) {
			program := snapshotBenchmarkProgram(b, members)
			result := AnalyzeProgramWithDependencies(program, nil)
			if result == nil || result.Resolution == nil || result.Dependencies == nil {
				b.Fatal("benchmark fixture did not produce complete analysis")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				analysisSnapshotBenchmarkSink = result.Snapshot()
			}
		})
	}
}

func BenchmarkDependencyGraphSnapshot(b *testing.B) {
	for _, members := range []int{100, 1000} {
		b.Run(fmt.Sprintf("members_%d", members), func(b *testing.B) {
			program := snapshotBenchmarkProgram(b, members)
			resolution := Resolve(program)
			graph := BuildDependencyGraph(program, resolution)
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				dependencyGraphSnapshotBenchmarkSink = graph.CloneSnapshot()
			}
		})
	}
}

func BenchmarkAnalysisSnapshotGenerations(b *testing.B) {
	for _, members := range []int{100, 1000} {
		b.Run(fmt.Sprintf("members_%d", members), func(b *testing.B) {
			program := snapshotBenchmarkProgram(b, members)
			result := AnalyzeProgramWithDependencies(program, nil)
			if result == nil || result.Dependencies == nil {
				b.Fatal("benchmark fixture did not produce complete analysis")
			}
			b.ReportAllocs()
			b.ResetTimer()
			current := result
			for index := 0; index < b.N; index++ {
				current = current.Snapshot()
			}
			analysisSnapshotBenchmarkSink = current
		})
	}
}

var dependencyGraphSnapshotBenchmarkSink *DependencyGraph
