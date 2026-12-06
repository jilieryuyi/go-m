package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func membersByIdentity(graph *DependencyGraph) map[MemberIdentity]*ast.SectionMember {
	result := make(map[MemberIdentity]*ast.SectionMember, len(graph.Nodes))
	for member := range graph.Nodes {
		if identity, ok := graph.IdentityOf(member); ok { result[identity] = member }
	}
	return result
}

func TestMemberTypeCacheMigratesAcrossConsecutiveSnapshots(t *testing.T) {
	sources := []string{
		`section Main; A = 1; B = A + 1; C = B + 1; Stable = 99;`,
		`section Main; A = 2; B = A + 1; C = B + 1; Stable = 99;`,
		`section Main; A = 2; B = A + 2; C = B + 1; Stable = 99;`,
		`section Main; A = 2; B = A + 2; C = B + 1; Stable = 100;`,
	}
	cache := NewMemberTypeCache()
	previousProgram := parseDependencyProgram(t, sources[0])
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	for _, member := range membersByIdentity(previous) {
		if !cache.Store(previous, member, primitive("number")) { t.Fatal("failed to seed initial cache") }
	}
	for transition := 1; transition < len(sources); transition++ {
		currentProgram := parseDependencyProgram(t, sources[transition])
		current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
		diff := CompareDependencyGraphs(previous, current)
		plan := diff.PlanIncrementalAnalysisByKind(previous, current, MemberDependencyType)
		invalidated := make(map[MemberIdentity]struct{}, len(plan.InvalidatedIdentities))
		for _, identity := range plan.InvalidatedIdentities { invalidated[identity] = struct{}{} }
		if removed := cache.ApplyPlan(plan); removed < 0 { t.Fatalf("transition %d returned negative invalidation count", transition) }
		for identity, member := range membersByIdentity(current) {
			_, shouldInvalidate := invalidated[identity]
			_, exists := cache.Get(current, member)
			if shouldInvalidate && exists { t.Fatalf("transition %d retained invalidated cache entry %v", transition, identity) }
			if !shouldInvalidate && !exists { t.Fatalf("transition %d failed to migrate unaffected cache entry %v", transition, identity) }
		}
		// Recompute every current member so the next transition starts from a fully populated snapshot.
		for _, member := range membersByIdentity(current) {
			if !cache.Store(current, member, primitive("number")) { t.Fatalf("transition %d failed to store recomputed type", transition) }
		}
		previous = current
	}
}
