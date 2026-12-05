package semantic

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func BenchmarkCompareDependencyGraphs(b *testing.B) {
	for _, members := range []int{100, 250} {
		var source strings.Builder
		source.WriteString("section Bench;\n")
		for index := 0; index < members; index++ {
			if index == 0 {
				fmt.Fprintf(&source, "shared N%d = 1;\n", index)
			} else {
				fmt.Fprintf(&source, "shared N%d = N%d + 1;\n", index, index-1)
			}
		}
		program, diagnostics := parser.Parse(source.String())
		if len(diagnostics) != 0 { b.Fatalf("parse %d-member graph: %v", members, diagnostics) }
		graph := BuildDependencyGraph(program, Resolve(program))
		b.Run(fmt.Sprintf("self/%d-members", members), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				_ = CompareDependencyGraphs(graph, graph)
			}
		})
	}
}


func BenchmarkInvalidationPaths(b *testing.B) {
	for _, members := range []int{100, 1000} {
		for _, changedEvery := range []int{10, 2} {
			var previousSource, currentSource strings.Builder
			previousSource.WriteString("section Bench;\n")
			currentSource.WriteString("section Bench;\n")
			for index := 0; index < members; index++ {
				value := "1"
				if index > 0 { value = fmt.Sprintf("N%d + 1", index-1) }
				fmt.Fprintf(&previousSource, "shared N%d = %s;\n", index, value)
				if index%changedEvery == 0 {
					value = "2"
				}
				fmt.Fprintf(&currentSource, "shared N%d = %s;\n", index, value)
			}
			oldProgram, oldDiagnostics := parser.Parse(previousSource.String())
			newProgram, newDiagnostics := parser.Parse(currentSource.String())
			if len(oldDiagnostics) != 0 || len(newDiagnostics) != 0 {
				b.Fatalf("parse %d-member graph", members)
			}
			oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
			newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
			diff := CompareDependencyGraphs(oldGraph, newGraph)
			b.Run(fmt.Sprintf("%d-members/%d-change-stride", members, changedEvery), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for index := 0; index < b.N; index++ {
					_ = diff.InvalidationPaths(oldGraph, newGraph)
				}
			})
		}
	}
}


func BenchmarkInvalidationMembers(b *testing.B) {
	for _, members := range []int{100, 250, 1000} {
		for _, changedEvery := range []int{10, 2} {
			var previousSource, currentSource strings.Builder
			previousSource.WriteString("section Bench;\n")
			currentSource.WriteString("section Bench;\n")
			for index := 0; index < members; index++ {
				value := "1"
				if index > 0 { value = fmt.Sprintf("N%d + 1", index-1) }
				fmt.Fprintf(&previousSource, "shared N%d = %s;\n", index, value)
				if index%changedEvery == 0 { value = "2" }
				fmt.Fprintf(&currentSource, "shared N%d = %s;\n", index, value)
			}
			oldProgram, oldDiagnostics := parser.Parse(previousSource.String())
			newProgram, newDiagnostics := parser.Parse(currentSource.String())
			if len(oldDiagnostics) != 0 || len(newDiagnostics) != 0 { b.Fatalf("parse %d-member graph", members) }
			oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
			newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
			diff := CompareDependencyGraphs(oldGraph, newGraph)
			b.Run(fmt.Sprintf("%d-members/%d-change-stride", members, changedEvery), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for index := 0; index < b.N; index++ { _ = diff.InvalidationMembers(oldGraph, newGraph) }
			})
		}
	}
}


func BenchmarkIncrementalPlanModes(b *testing.B) {
	for _, members := range []int{100, 250} {
		var previousSource, currentSource strings.Builder
		previousSource.WriteString("section Bench;\n")
		currentSource.WriteString("section Bench;\n")
		for index := 0; index < members; index++ {
			value := "1"
			if index > 0 { value = fmt.Sprintf("N%d + 1", index-1) }
			fmt.Fprintf(&previousSource, "shared N%d = %s;\n", index, value)
			if index%10 == 0 { value = "2" }
			fmt.Fprintf(&currentSource, "shared N%d = %s;\n", index, value)
		}
		oldProgram, oldDiagnostics := parser.Parse(previousSource.String())
		newProgram, newDiagnostics := parser.Parse(currentSource.String())
		if len(oldDiagnostics) != 0 || len(newDiagnostics) != 0 { b.Fatalf("parse %d-member plan graph", members) }
		oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
		newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
		diff := CompareDependencyGraphs(oldGraph, newGraph)
		b.Run(fmt.Sprintf("%d-members/light", members), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				_ = diff.PlanIncrementalAnalysisWithOptions(oldGraph, newGraph, IncrementalAnalysisOptions{})
			}
		})
		b.Run(fmt.Sprintf("%d-members/full", members), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ { _ = diff.PlanIncrementalAnalysis(oldGraph, newGraph) }
		})
	}
}


func BenchmarkDependencyGraphCloneSnapshot(b *testing.B) {
	for _, members := range []int{100, 1000, 5000} {
		var source strings.Builder
		source.WriteString("section Bench;\n")
		for index := 0; index < members; index++ {
			if index == 0 { fmt.Fprintf(&source, "shared N%d = 1;\n", index) } else {
				fmt.Fprintf(&source, "shared N%d = N%d + 1;\n", index, index-1)
			}
		}
		program, diagnostics := parser.Parse(source.String())
		if len(diagnostics) != 0 { b.Fatalf("parse %d-member graph: %v", members, diagnostics) }
		graph := BuildDependencyGraph(program, Resolve(program))
		b.Run(fmt.Sprintf("%d-members", members), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ { _ = graph.CloneSnapshot() }
		})
	}
}
