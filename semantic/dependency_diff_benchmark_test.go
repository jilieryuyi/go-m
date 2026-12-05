package semantic

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func BenchmarkCompareDependencyGraphs(b *testing.B) {
	for _, members := range []int{100, 1000} {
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
