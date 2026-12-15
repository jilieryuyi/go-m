package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func findUniqueCacheMember(t *testing.T, graph *DependencyGraph, name string) *ast.SectionMember {
	t.Helper()
	identity := MemberIdentity{Section: "Main", Member: name}
	if graph.IdentityCount(identity) != 1 {
		t.Fatalf("%s identity count = %d, want 1", identity, graph.IdentityCount(identity))
	}
	for member := range graph.Nodes {
		if got, ok := graph.IdentityOf(member); ok && got == identity {
			return member
		}
	}
	t.Fatalf("member %s not found", identity)
	return nil
}

func TestMemberTypeCacheIdentityLifecycleAmbiguousAndRestored(t *testing.T) {
	sources := []string{
		`section Main; A = 1; Consumer = A + 1; Stable = 7;`,
		`section Main; A = 1; A = 2; Consumer = A + 1; Stable = 7;`,
		`section Main; A = 3; Consumer = A + 1; Stable = 7;`,
	}
	cache := NewMemberTypeCache()
	previousProgram := parseDependencyProgram(t, sources[0])
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	for _, name := range []string{"A", "Consumer", "Stable"} {
		if !cache.Store(previous, findUniqueCacheMember(t, previous, name), primitive("number")) {
			t.Fatalf("failed to seed %s", name)
		}
	}

	for transition := 1; transition < len(sources); transition++ {
		currentProgram := parseDependencyProgram(t, sources[transition])
		current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
		diff := CompareDependencyGraphs(previous, current)
		plan := diff.PlanIncrementalAnalysisByKind(previous, current, MemberDependencyType|MemberDependencyValue)
		wantRemoved := 2
		if transition == 2 {
			wantRemoved = 1
		}
		if removed := cache.ApplyPlan(plan); removed != wantRemoved {
			t.Fatalf("transition %d invalidated %d cache entries, want %d", transition, removed, wantRemoved)
		}
		if current.IdentityCount(MemberIdentity{Section: "Main", Member: "A"}) == 1 {
			if _, hit := cache.Get(current, findUniqueCacheMember(t, current, "A")); hit {
				t.Fatalf("transition %d reused A cache across an ambiguity transition", transition)
			}
			if _, hit := cache.Get(current, findUniqueCacheMember(t, current, "Consumer")); hit {
				t.Fatalf("transition %d reused Consumer cache across A identity transition", transition)
			}
			if !cache.Store(current, findUniqueCacheMember(t, current, "A"), primitive("number")) ||
				!cache.Store(current, findUniqueCacheMember(t, current, "Consumer"), primitive("number")) {
				t.Fatalf("transition %d failed to seed recomputed entries", transition)
			}
		} else {
			if _, hit := cache.Get(current, func() *ast.SectionMember {
				for member := range current.Nodes {
					if member.Name != nil && member.Name.Name == "A" {
						return member
					}
				}
				return nil
			}()); hit {
				t.Fatal("ambiguous A unexpectedly produced a cache hit")
			}
			if !cache.Store(current, findUniqueCacheMember(t, current, "Consumer"), primitive("number")) {
				t.Fatal("failed to seed Consumer while A is ambiguous")
			}
		}
		if _, hit := cache.Get(current, findUniqueCacheMember(t, current, "Stable")); !hit {
			t.Fatalf("transition %d failed to preserve unrelated Stable entry", transition)
		}
		previous = current
	}
}

func TestMemberTypeCacheSnapshotVersionIsolationAndClone(t *testing.T) {
	program := parseDependencyProgram(t, `section Main; A = 1;`)
	graph := BuildDependencyGraph(program, Resolve(program))
	clone := graph.CloneSnapshot()
	if clone.SnapshotVersion() != graph.SnapshotVersion() {
		t.Fatalf("clone version = %d, want preserved version %d", clone.SnapshotVersion(), graph.SnapshotVersion())
	}
	nextProgram := parseDependencyProgram(t, `section Main; A = 2;`)
	next := BuildDependencyGraph(nextProgram, Resolve(nextProgram))
	if next.SnapshotVersion() == graph.SnapshotVersion() {
		t.Fatal("fresh graph build reused snapshot version")
	}
	cache := NewMemberTypeCache()
	oldMember := findUniqueCacheMember(t, graph, "A")
	nextMember := findUniqueCacheMember(t, next, "A")
	if !cache.Store(graph, oldMember, primitive("number")) {
		t.Fatal("failed to store old snapshot entry")
	}
	if _, hit := cache.Get(next, nextMember); hit {
		t.Fatal("new snapshot unexpectedly hit old snapshot cache entry")
	}
	if _, hit := cache.Get(clone, oldMember); !hit {
		t.Fatal("snapshot clone should share the original snapshot version and cache namespace")
	}
	if !cache.Store(next, nextMember, primitive("logical")) {
		t.Fatal("failed to store new snapshot entry")
	}
	if _, hit := cache.Get(graph, oldMember); !hit {
		t.Fatal("storing new snapshot entry disturbed old snapshot entry")
	}
}
