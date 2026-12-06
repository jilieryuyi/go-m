package semantic

import "testing"

func TestMemberTypeCacheRetainSnapshots(t *testing.T) {
	build := func(source string) *DependencyGraph {
		t.Helper()
		program := parseDependencyProgram(t, source)
		return BuildDependencyGraph(program, Resolve(program))
	}

	old := build(`section Main; A = 1;`)
	current := build(`section Main; A = 2;`)
	future := build(`section Main; A = 3;`)
	clone := current.CloneSnapshot()
	cache := NewMemberTypeCache()

	for _, graph := range []*DependencyGraph{old, current, future} {
		member := findUniqueCacheMember(t, graph, "A")
		if !cache.Store(graph, member, primitive("number")) {
			t.Fatalf("failed to seed snapshot %d", graph.SnapshotVersion())
		}
	}
	if removed := cache.RetainSnapshots(current.SnapshotVersion(), clone.SnapshotVersion(), current.SnapshotVersion()); removed != 2 {
		t.Fatalf("removed %d entries, want old and future entries (2)", removed)
	}
	if _, ok := cache.Get(old, findUniqueCacheMember(t, old, "A")); ok {
		t.Fatal("old snapshot entry survived retention")
	}
	if _, ok := cache.Get(future, findUniqueCacheMember(t, future, "A")); ok {
		t.Fatal("future snapshot entry survived retention")
	}
	for _, graph := range []*DependencyGraph{current, clone} {
		if _, ok := cache.Get(graph, findUniqueCacheMember(t, graph, "A")); !ok {
			t.Fatalf("retained snapshot %d (or its clone) missed", graph.SnapshotVersion())
		}
	}
	stats := cache.Stats()
	if stats.Invalidated != 2 || stats.Entries != 1 {
		t.Fatalf("stats after retention = %#v, want 2 invalidated and 1 entry", stats)
	}
}

func TestMemberTypeCacheRetainSnapshotsEmptySetClearsEntries(t *testing.T) {
	program := parseDependencyProgram(t, `section Main; A = 1; B = 2;`)
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCache()
	for _, name := range []string{"A", "B"} {
		if !cache.Store(graph, findUniqueCacheMember(t, graph, name), primitive("number")) {
			t.Fatalf("failed to seed %s", name)
		}
	}
	if removed := cache.RetainSnapshots(); removed != 2 {
		t.Fatalf("empty retention set removed %d entries, want 2", removed)
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.Invalidated != 2 {
		t.Fatalf("stats after empty retention = %#v", stats)
	}
	if removed := cache.RetainSnapshots(graph.SnapshotVersion()); removed != 0 {
		t.Fatalf("retaining an empty snapshot removed %d entries, want 0", removed)
	}
}
