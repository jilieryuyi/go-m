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

func TestMemberTypeCacheConcurrentRetentionAndMigration(t *testing.T) {
	oldProgram := parseDependencyProgram(t, `section Main; Root = 1; Consumer = Root + 1; Stable = 9;`)
	newProgram := parseDependencyProgram(t, `section Main; Root = 2; Consumer = Root + 1; Stable = 9;`)
	otherProgram := parseDependencyProgram(t, `section Main; Root = 3; Consumer = Root + 1; Stable = 9;`)
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	otherGraph := BuildDependencyGraph(otherProgram, Resolve(otherProgram))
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
	type target struct {
		graph *DependencyGraph
		member *ast.SectionMember
	}
	targets := make([]target, 0, 9)
	for _, graph := range []*DependencyGraph{oldGraph, newGraph, otherGraph} {
		for _, name := range []string{"Root", "Consumer", "Stable"} {
			member := find(graph, name)
			targets = append(targets, target{graph: graph, member: member})
		}
	}
	cache := NewMemberTypeCache()
	for _, item := range targets {
		if !cache.Store(item.graph, item.member, primitive("number")) {
			t.Fatal("failed to seed concurrent lifecycle cache")
		}
	}

	const workers = 12
	const iterations = 250
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		worker := worker
		go func() {
			defer wg.Done()
			<-start
			item := targets[worker%len(targets)]
			for i := 0; i < iterations; i++ {
				switch (worker + i) % 6 {
				case 0:
					cache.Get(item.graph, item.member)
				case 1:
					cache.Store(item.graph, item.member, primitive("number"))
				case 2:
					cache.RetainSnapshots(newGraph.SnapshotVersion(), otherGraph.SnapshotVersion())
				case 3:
					cache.ApplyPlan(plan)
				case 4:
					cache.InvalidateSnapshot(oldGraph.SnapshotVersion())
				case 5:
					cache.Stats()
				}
			}
		}()
	}
	close(start)
	wg.Wait()

	// Once concurrent writers stop, retention must establish an exact boundary.
	cache.RetainSnapshots(newGraph.SnapshotVersion())
	stats := cache.Stats()
	if stats.Entries > 3 {
		t.Fatalf("retained snapshot contains %d entries, maximum is 3", stats.Entries)
	}
	for _, name := range []string{"Root", "Consumer", "Stable"} {
		member := find(newGraph, name)
		if !cache.Store(newGraph, member, primitive("number")) {
			t.Fatalf("failed to seed final %s entry", name)
		}
	}
	if got := cache.Stats().Entries; got != 3 {
		t.Fatalf("final entries = %d, want 3", got)
	}
}
