package runtime

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestMemberValueCacheRetainUnchangedEmptyCacheSkipsGraphWork(t *testing.T) {
	previousProgram, diagnostics := parser.Parse("section Main; shared A = 1;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse previous: %v", diagnostics)
	}
	currentProgram, diagnostics := parser.Parse("section Main; shared A = 2; shared B = A + 1;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse current: %v", diagnostics)
	}
	previousGraph := semantic.BuildDependencyGraph(previousProgram, semantic.Resolve(previousProgram))
	currentGraph := semantic.BuildDependencyGraph(currentProgram, semantic.Resolve(currentProgram))
	diff := semantic.CompareDependencyGraphs(previousGraph, currentGraph)
	cache := NewMemberValueCache()
	environment := NewEnvironment(nil)
	cache.BindEnvironment(environment)

	retained, report := cache.RetainUnchangedWithReport(diff, previousGraph, currentGraph)
	if retained.Len() != 0 {
		t.Fatalf("retained cache Len() = %d; want 0", retained.Len())
	}
	if !reflect.DeepEqual(report, MemberValueCacheRetentionReport{}) {
		t.Fatalf("empty-cache report = %+v; want zero report", report)
	}
	if !retained.MatchesEnvironment(environment) {
		t.Fatal("empty retained cache did not preserve environment fingerprint")
	}
}

func TestMemberValueCacheRetainUnchangedEmptyCacheWithNilGraphs(t *testing.T) {
	cache := NewMemberValueCache()
	retained, report := cache.RetainUnchangedWithReport(semantic.DependencyGraphDiff{}, nil, nil)
	if retained.Len() != 0 || !reflect.DeepEqual(report, MemberValueCacheRetentionReport{}) {
		t.Fatalf("empty-cache retention = Len %d, report %+v; want zero values", retained.Len(), report)
	}
}
