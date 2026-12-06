package semantic

import (
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

// This test is intended to run under -race as well as the ordinary test suite.
// Cache operations may overlap: a snapshot can be read while another goroutine
// migrates, invalidates, clears, or repopulates entries.
func TestMemberTypeCacheConcurrentLifecycle(t *testing.T) {
	oldProgram := parseDependencyProgram(t, `section Main; Root = 1; Consumer = Root + 1; Independent = 3;`)
	newProgram := parseDependencyProgram(t, `section Main; Root = 2; Consumer = Root + 1; Independent = 3;`)
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	plan := CompareDependencyGraphs(oldGraph, newGraph).PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyType)

	find := func(graph *DependencyGraph, name string) *ast.SectionMember {
		t.Helper()
		for member := range graph.Nodes {
			if member.Name != nil && member.Name.Name == name {
				return member
			}
		}
		t.Fatalf("member %q not found", name)
		return nil
	}
	oldRoot := find(oldGraph, "Root")
	oldIndependent := find(oldGraph, "Independent")
	newIndependent := find(newGraph, "Independent")

	cache := NewMemberTypeCache()
	if !cache.Store(oldGraph, oldRoot, primitive("number")) || !cache.Store(oldGraph, oldIndependent, primitive("logical")) {
		t.Fatal("failed to seed cache")
	}

	const workers = 8
	const iterations = 200
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		worker := worker
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				switch (worker + i) % 7 {
				case 0:
					cache.Get(oldGraph, oldRoot)
				case 1: cache.Store(oldGraph, oldRoot, primitive("number"))
				case 2:
					cache.ApplyPlan(plan)
				case 3:
					cache.InvalidateSnapshot(oldGraph.SnapshotVersion())
				case 4:
					cache.Get(newGraph, newIndependent)
				case 5:
					cache.Stats()
				case 6:
					cache.Clear()
				}
			}
		}()
	}
	wg.Wait()

	stats := cache.Stats()
	if stats.Entries > 2 {
		t.Fatalf("unexpected cache entry count after concurrent lifecycle: %#v", stats)
	}
}
