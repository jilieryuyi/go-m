package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestMemberValueCacheRetentionReportDirectBranchesValidate(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	graph := semantic.BuildDependencyGraph(program, semantic.Resolve(program))
	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}

	var nilCache *MemberValueCache
	result, report := nilCache.RetainUnchangedWithReport(semantic.DependencyGraphDiff{}, graph, graph)
	if result == nil {
		t.Fatal("nil cache retention returned nil destination")
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("nil cache report validation: %v", err)
	}

	cache := NewMemberValueCache().BindEnvironment(nil)
	if err := cache.Store(identity, NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	_, nilGraphReport := cache.RetainUnchangedWithReport(semantic.DependencyGraphDiff{}, nil, graph)
	if nilGraphReport.PreviousValues != 1 || nilGraphReport.MissingCurrent != 1 {
		t.Fatalf("nil previous graph report = %+v; want one missing-current value", nilGraphReport)
	}
	if err := nilGraphReport.Validate(); err != nil {
		t.Fatalf("nil graph report validation: %v", err)
	}

	emptyProgram := parseSessionProgram(t, `section Empty;`)
	emptyGraph := semantic.BuildDependencyGraph(emptyProgram, semantic.Resolve(emptyProgram))
	_, missingPreviousReport := cache.RetainUnchangedWithReport(semantic.DependencyGraphDiff{}, emptyGraph, graph)
	if missingPreviousReport.MissingPrevious != 1 {
		t.Fatalf("empty previous graph report = %+v; want one missing-previous value", missingPreviousReport)
	}
	if err := missingPreviousReport.Validate(); err != nil {
		t.Fatalf("empty graph report validation: %v", err)
	}
}

func TestMemberValueCacheRetentionReportClassifiesAmbiguousCurrentIdentity(t *testing.T) {
	previousProgram := parseSessionProgram(t, `section Main; shared A = 1;`)
	currentProgram := parseSessionProgram(t, `section Main; shared A = 1; shared A = 2;`)
	previous := semantic.BuildDependencyGraph(previousProgram, semantic.Resolve(previousProgram))
	current := semantic.BuildDependencyGraph(currentProgram, semantic.Resolve(currentProgram))
	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}
	cache := NewMemberValueCache().BindEnvironment(nil)
	if err := cache.Store(identity, NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	diff := semantic.CompareDependencyGraphs(previous, current)
	_, report := cache.RetainUnchangedWithReport(diff, previous, current)
	if report.Ambiguous != 1 || report.PreviousValues != 1 {
		t.Fatalf("ambiguous identity report = %+v; want one ambiguous cached identity", report)
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("ambiguous report validation: %v", err)
	}
}

func TestMemberValueCacheRetentionReportRejectsMalformedInternalScalar(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	graph := semantic.BuildDependencyGraph(program, semantic.Resolve(program))
	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}
	cache := NewMemberValueCache().BindEnvironment(nil)
	// This bypasses Store's scalar-only contract to simulate corrupted internal
	// state. The projection must not silently claim the value was retained.
	cache.values[identity] = ListValue(NumberFromInt64(1))
	_, report := cache.RetainUnchangedWithReport(semantic.DependencyGraphDiff{}, graph, graph)
	if err := report.Validate(); err == nil {
		t.Fatalf("malformed internal cache produced an apparently complete report: %+v", report)
	}
}
