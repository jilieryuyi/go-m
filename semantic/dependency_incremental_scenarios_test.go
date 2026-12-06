package semantic

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func assertIncrementalPlanMatchesOracle(t *testing.T, previousSource, currentSource string, kinds MemberDependencyKind) {
	t.Helper()
	previousProgram := parseDependencyProgram(t, previousSource)
	currentProgram := parseDependencyProgram(t, currentSource)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	if err := previous.Validate(); err != nil { t.Fatalf("previous graph invalid: %v", err) }
	if err := current.Validate(); err != nil { t.Fatalf("current graph invalid: %v", err) }
	diff := CompareDependencyGraphs(previous, current)
	plan := diff.PlanIncrementalAnalysisByKind(previous, current, kinds)
	wantInvalidated, wantCurrent := oraclePlanInvalidated(previous, current, diff, kinds)
	gotCurrent := identitySetFromMembers(current, plan.AffectedMembers)
	if !reflect.DeepEqual(sortedIdentitySet(gotCurrent), sortedIdentitySet(wantCurrent)) {
		t.Fatalf("current closure mismatch: got %#v, want %#v", sortedIdentitySet(gotCurrent), sortedIdentitySet(wantCurrent))
	}
	if !reflect.DeepEqual(plan.InvalidatedIdentities, sortedIdentitySet(wantInvalidated)) {
		t.Fatalf("invalidated identities mismatch: got %#v, want %#v", plan.InvalidatedIdentities, sortedIdentitySet(wantInvalidated))
	}
	assertPlanComponentsMatchCurrentSchedule(t, current, plan)
}

func assertPlanComponentsMatchCurrentSchedule(t *testing.T, graph *DependencyGraph, plan KindAwareIncrementalAnalysisPlan) {
	t.Helper()
	affected := identitySetFromMembers(graph, plan.AffectedMembers)
	want := make([][]MemberIdentity, 0)
	for _, component := range graph.DependencyOrderByKind(plan.Kinds) {
		identities := make([]MemberIdentity, 0, len(component))
		intersects := false
		for _, member := range component {
			identity, ok := graph.IdentityOf(member)
			if !ok { continue }
			identities = append(identities, identity)
			if _, exists := affected[identity]; exists { intersects = true }
		}
		if intersects && len(identities) > 0 { want = append(want, identities) }
	}
	if !reflect.DeepEqual(plan.Components, want) {
		t.Fatalf("scheduled components mismatch: got %#v, want %#v", plan.Components, want)
	}
	cyclic := make([][]MemberIdentity, 0)
	for _, component := range graph.CyclicComponentsByKind(plan.Kinds) {
		identities := make([]MemberIdentity, 0, len(component))
		intersects := false
		for _, member := range component {
			identity, ok := graph.IdentityOf(member)
			if !ok { continue }
			identities = append(identities, identity)
			if _, exists := affected[identity]; exists { intersects = true }
		}
		if intersects && len(identities) > 0 { cyclic = append(cyclic, identities) }
	}
	if !reflect.DeepEqual(plan.CyclicComponents, cyclic) {
		t.Fatalf("cyclic components mismatch: got %#v, want %#v", plan.CyclicComponents, cyclic)
	}
}

func TestIncrementalPlanBoundaryEditScenariosMatchOracle(t *testing.T) {
	tests := []struct { name, previous, current string; kinds MemberDependencyKind }{
		{ name: "rename with downstream consumer", previous: `section Main; A = 1; B = A + 1; C = B + 1;`, current: `section Main; Renamed = 1; B = Renamed + 1; C = B + 1;`, kinds: MemberDependencyValue },
		{ name: "duplicate declaration becomes ambiguous", previous: `section Main; A = 1; Consumer = A + 1; Stable = 9;`, current: `section Main; A = 1; A = 2; Consumer = A + 1; Stable = 9;`, kinds: MemberDependencyValue | MemberDependencyType },
		{ name: "dependency moves across sections", previous: `section Source; A = 1; section Consumer; B = Source[A] + 1; C = B + 1;`, current: `section Source; A = 2; section Consumer; B = Source[A] + 2; C = B + 1;`, kinds: MemberDependencyValue },
		{ name: "cycle introduced", previous: `section Main; A = B + 1; B = 2; C = A + 1;`, current: `section Main; A = B + 1; B = A + 2; C = A + 1;`, kinds: MemberDependencyValue },
		{ name: "cycle broken", previous: `section Main; A = B + 1; B = A + 2; C = A + 1;`, current: `section Main; A = B + 1; B = 2; C = A + 1;`, kinds: MemberDependencyValue },
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) { assertIncrementalPlanMatchesOracle(t, test.previous, test.current, test.kinds) })
	}
}

var _ = (*ast.SectionMember)(nil)
