package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestMemberValueCacheRetainUnchangedEmptyDiff(t *testing.T) {
	program, diagnostics := parser.Parse("section Main; A = 1; B = A + 1;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	graph := semantic.BuildDependencyGraph(program, semantic.Resolve(program))
	cache := NewMemberValueCache()
	identities := []semantic.MemberIdentity{
		{Section: "Main", Member: "A"},
		{Section: "Main", Member: "B"},
	}
	for _, identity := range identities {
		if err := cache.Store(identity, NumberFromInt64(7)); err != nil {
			t.Fatalf("store %s: %v", identity, err)
		}
	}

	diff := semantic.CompareDependencyGraphs(graph, graph)
	retained, report := cache.RetainUnchangedWithReport(diff, graph, graph)
	if report.PreviousValues != len(identities) || report.Retained != len(identities) {
		t.Fatalf("retention report = %+v; want all %d entries retained", report, len(identities))
	}
	if report.Invalidated != 0 || report.MissingCurrent != 0 || report.Ambiguous != 0 || report.MissingPrevious != 0 {
		t.Fatalf("empty diff unexpectedly rejected entries: %+v", report)
	}
	for _, identity := range identities {
		if _, ok := retained.Lookup(identity); !ok {
			t.Errorf("retained cache is missing %s", identity)
		}
	}
	if stats := cache.Stats(); stats.Entries != len(identities) {
		t.Fatalf("source cache was mutated: stats = %+v", stats)
	}
}
