package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func benchmarkMemberGraph(b *testing.B, members int) (*semantic.DependencyGraph, *MemberValueCache) {
	b.Helper()
	var source strings.Builder
	source.WriteString("section Bench; ")
	for i := 0; i < members; i++ {
		if i == 0 {
			source.WriteString("shared M0000 = 0; ")
			continue
		}
		fmt.Fprintf(&source, "shared M%04d = M%04d + 1; ", i, i-1)
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		b.Fatalf("parse benchmark program: %v", diagnostics)
	}
	graph := semantic.BuildDependencyGraph(program, semantic.Resolve(program))
	cache := NewMemberValueCache()
	for member := range graph.Nodes {
		identity, ok := graph.IdentityOf(member)
		if !ok {
			continue
		}
		if err := cache.Store(identity, NumberFromInt64(1)); err != nil {
			b.Fatalf("store %v: %v", identity, err)
		}
	}
	return graph, cache
}

func BenchmarkRetainUnchangedWithReportLargeGraph(b *testing.B) {
	graph, cache := benchmarkMemberGraph(b, 1000)
	diff := semantic.CompareDependencyGraphs(graph, graph)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		retained, report := cache.RetainUnchangedWithReport(diff, graph, graph)
		if report.Retained != 1000 {
			b.Fatalf("retained = %d; want 1000", report.Retained)
		}
		_ = retained
	}
}
