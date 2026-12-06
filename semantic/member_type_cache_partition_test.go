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
