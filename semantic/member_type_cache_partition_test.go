package semantic

import "testing"

func TestMemberTypeCacheInvalidatesOnlyTargetSnapshotPartition(t *testing.T) {
	const snapshots = 32
	graphs := make([]*DependencyGraph, 0, snapshots)
	cache := NewMemberTypeCache()
	for i := 0; i < snapshots; i++ {
		program := parseDependencyProgram(t, "section Main; A = 1;")
		graph := BuildDependencyGraph(program, Resolve(program))
		graphs = append(graphs, graph)
		member := findUniqueCacheMember(t, graph, "A")
		if !cache.Store(graph, member, primitive("number")) {
			t.Fatalf("failed to seed snapshot %d", i)
		}
	}
	targetVersion := graphs[snapshots/2].SnapshotVersion()
	if removed := cache.InvalidateSnapshot(targetVersion); removed != 1 {
		t.Fatalf("target partition removed %d entries, want 1", removed)
	}
	for i, graph := range graphs {
		member := findUniqueCacheMember(t, graph, "A")
		_, ok := cache.Get(graph, member)
		if i == snapshots/2 && ok {
			t.Fatal("target snapshot remained cached")
		}
		if i != snapshots/2 && !ok {
			t.Fatalf("unrelated snapshot %d was invalidated", i)
		}
	}
	if stats := cache.Stats(); stats.Entries != snapshots-1 || stats.Invalidated != 1 {
		t.Fatalf("partition stats = %#v", stats)
	}
}

func TestMemberTypeCachePartitionEntryCountTracksMutations(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	newProgram := parseDependencyProgram(t, "section Main; A = 3; B = 2;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	cache := NewMemberTypeCache()

	oldA := findUniqueCacheMember(t, oldGraph, "A")
	oldB := findUniqueCacheMember(t, oldGraph, "B")
	if !cache.Store(oldGraph, oldA, primitive("number")) ||
		!cache.Store(oldGraph, oldB, primitive("number")) ||
		!cache.Store(oldGraph, oldA, primitive("text")) {
		t.Fatal("failed to store old snapshot entries")
	}
	if got := cache.Stats().Entries; got != 2 {
		t.Fatalf("entries after overwrite = %d, want 2", got)
	}

	plan := CompareDependencyGraphs(oldGraph, newGraph).PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyType)
	cache.ApplyPlan(plan)
	if got := cache.Stats().Entries; got != 1 {
		t.Fatalf("entries after migration = %d, want 1 unaffected entry", got)
	}
	if !cache.Store(newGraph, findUniqueCacheMember(t, newGraph, "A"), primitive("number")) {
		t.Fatal("failed to store new snapshot entry")
	}
	if got := cache.Stats().Entries; got != 2 {
		t.Fatalf("entries after new store = %d, want 2", got)
	}
	cache.Clear()
	if got := cache.Stats().Entries; got != 0 {
		t.Fatalf("entries after clear = %d, want 0", got)
	}
}
