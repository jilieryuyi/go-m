package semantic

import "testing"

func TestMemberTypeCacheBoundedLRUEvictsLeastRecentlyUsedSnapshot(t *testing.T) {
	graphs := make([]*DependencyGraph, 3)
	members := make([]interface{}, 0)
	_ = members
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{MaxSnapshots: 2, MaxEntries: 2})
	for i := range graphs {
		program := parseDependencyProgram(t, "section Main; A = 1;")
		graphs[i] = BuildDependencyGraph(program, Resolve(program))
		member := findUniqueCacheMember(t, graphs[i], "A")
		if !cache.Store(graphs[i], member, primitive("number")) {
			t.Fatalf("failed to store snapshot %d", i)
		}
		if i == 1 {
			if _, ok := cache.Get(graphs[0], findUniqueCacheMember(t, graphs[0], "A")); !ok {
				t.Fatal("expected first snapshot hit to refresh its LRU position")
			}
		}
	}
	if _, ok := cache.Get(graphs[0], findUniqueCacheMember(t, graphs[0], "A")); !ok {
		t.Fatal("recently used first snapshot was evicted")
	}
	if _, ok := cache.Get(graphs[1], findUniqueCacheMember(t, graphs[1], "A")); ok {
		t.Fatal("least recently used second snapshot was not evicted")
	}
	if _, ok := cache.Get(graphs[2], findUniqueCacheMember(t, graphs[2], "A")); !ok {
		t.Fatal("newest snapshot was not retained")
	}
	stats := cache.Stats()
	if stats.Entries != 2 || stats.Partitions != 2 ||
		stats.EvictedPartitions != 1 || stats.EvictedEntries != 1 {
		t.Fatalf("bounded LRU stats = %#v", stats)
	}
}

func TestMemberTypeCacheEntryLimitRejectsGrowthInProtectedPartition(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{MaxEntries: 1})
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("initial store failed")
	}
	if cache.Store(graph, findUniqueCacheMember(t, graph, "B"), primitive("number")) {
		t.Fatal("store exceeded hard entry limit without an evictable snapshot")
	}
	if stats := cache.Stats(); stats.Entries != 1 || stats.Partitions != 1 {
		t.Fatalf("entry limit not enforced: %#v", stats)
	}
}

func TestMemberTypeCacheInvalidationDoesNotCountAsLRUEviction(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{MaxSnapshots: 2})
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("store failed")
	}
	if removed := cache.InvalidateSnapshot(graph.SnapshotVersion()); removed != 1 {
		t.Fatalf("invalidated %d entries, want 1", removed)
	}
	stats := cache.Stats()
	if stats.Invalidated != 1 || stats.EvictedEntries != 0 || stats.EvictedPartitions != 0 {
		t.Fatalf("invalidation and eviction counters conflated: %#v", stats)
	}
}
