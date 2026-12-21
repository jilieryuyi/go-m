package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestMemberTypeCacheInvalidatesIdentityThatBecomesAmbiguous(t *testing.T) {
	oldProgram := parseDependencyProgram(t, `section Main; A = 1; TypeConsumer = type nullable (A); Stable = 3;`)
	newProgram := parseDependencyProgram(t, `section Main; A = 1; A = 2; TypeConsumer = type nullable (A); Stable = 3;`)
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	diff := CompareDependencyGraphs(oldGraph, newGraph)
	if len(diff.Ambiguous) != 1 || diff.Ambiguous[0] != (MemberIdentity{Section: "Main", Member: "A"}) {
		t.Fatalf("ambiguous identities = %#v, want Main!A", diff.Ambiguous)
	}
	plan := diff.PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyType)
	invalidated := make(map[MemberIdentity]bool, len(plan.InvalidatedIdentities))
	for _, identity := range plan.InvalidatedIdentities {
		invalidated[identity] = true
	}
	for _, identity := range []MemberIdentity{{Section: "Main", Member: "A"}, {Section: "Main", Member: "TypeConsumer"}} {
		if !invalidated[identity] {
			t.Fatalf("invalidation closure omitted %s: %#v", identity, plan.InvalidatedIdentities)
		}
	}

	find := func(graph *DependencyGraph, name string) *ast.SectionMember {
		t.Helper()
		for member := range graph.Nodes {
			if member.Name != nil && member.Name.Name == name && graph.IdentityCount(MemberIdentity{Section: "Main", Member: name}) == 1 {
				return member
			}
		}
		t.Fatalf("unique member %q not found", name)
		return nil
	}
	oldA := find(oldGraph, "A")
	oldConsumer := find(oldGraph, "TypeConsumer")
	oldStable := find(oldGraph, "Stable")
	cache := NewMemberTypeCache()
	if !cache.Store(oldGraph, oldA, primitive("number")) || !cache.Store(oldGraph, oldConsumer, primitive("type")) || !cache.Store(oldGraph, oldStable, primitive("logical")) {
		t.Fatal("failed to seed old snapshot cache")
	}

	if removed := cache.ApplyPlan(plan); removed != 2 {
		t.Fatalf("invalidated %d entries, want ambiguous A and its type consumer (2)", removed)
	}
	newStable := find(newGraph, "Stable")
	if _, ok := cache.Get(newGraph, newStable); !ok {
		t.Fatal("unaffected Stable cache entry was not migrated")
	}
	if stats := cache.Stats(); stats.Entries != 1 || stats.Invalidated != 2 {
		t.Fatalf("cache stats = %#v", stats)
	}
}
