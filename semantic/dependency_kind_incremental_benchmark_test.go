package semantic

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func BenchmarkKindAwareIncrementalPlanVersusGraphRebuild(b *testing.B) {
	for _, count := range []int{100, 500, 1000} {
		var oldSource, newSource strings.Builder
		oldSource.WriteString("section Bench;\n")
		newSource.WriteString("section Bench;\n")
		for index := 0; index < count; index++ {
			expression := "1"
			if index > 0 { expression = fmt.Sprintf("N%d + 1", index-1) }
			fmt.Fprintf(&oldSource, "shared N%d = %s;\n", index, expression)
			if index == count/2 { expression = fmt.Sprintf("N%d + 2", index-1) }
			fmt.Fprintf(&newSource, "shared N%d = %s;\n", index, expression)
		}
		oldProgram, oldDiagnostics := parser.Parse(oldSource.String())
		newProgram, newDiagnostics := parser.Parse(newSource.String())
		if len(oldDiagnostics) != 0 || len(newDiagnostics) != 0 { b.Fatalf("parse %d-member benchmark programs", count) }
		oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
		newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
		diff := CompareDependencyGraphs(oldGraph, newGraph)
		b.Run(fmt.Sprintf("members_%d/rebuild", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ { _ = BuildDependencyGraph(newProgram, Resolve(newProgram)) }
		})
		b.Run(fmt.Sprintf("members_%d/incremental_plan", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = diff.PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyValue|MemberDependencyType)
			}
		})
	}
}
