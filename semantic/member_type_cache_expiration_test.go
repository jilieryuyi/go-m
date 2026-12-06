package semantic

import (
	"testing"
	"time"
)

func TestMemberTypeCachePruneExpiredByTTL(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{TTL: time.Minute})
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("store failed")
	}
	if removed := cache.PruneExpired(time.Now().Add(2 * time.Minute)); removed != 1 {
		t.Fatalf("pruned %d entries, want 1", removed)
	}
	stats := cache.Stats()
	if stats.Entries != 0 || stats.Partitions != 0 ||
		stats.ExpiredEntries != 1 || stats.ExpiredPartitions != 1 {
		t.Fatalf("TTL expiration stats = %#v", stats)
	}
	if stats.Invalidated != 0 || stats.EvictedEntries != 0 {
		t.Fatalf("expiration polluted other removal counters: %#v", stats)
	}
}

func TestMemberTypeCachePruneExpiredByIdleTime(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{MaxIdleTime: time.Minute})
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("store failed")
	}
	if _, ok := cache.Get(graph, findUniqueCacheMember(t, graph, "A")); !ok {
		t.Fatal("expected cache hit to refresh idle deadline")
	}
	if removed := cache.PruneExpired(time.Now().Add(2 * time.Minute)); removed != 1 {
		t.Fatalf("pruned %d entries after idle deadline, want 1", removed)
	}
}

func TestMemberTypeCacheExpiredPartitionCannotBeRevivedByStore(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{TTL: time.Nanosecond})
	member := findUniqueCacheMember(t, graph, "A")
	if !cache.Store(graph, member, primitive("number")) {
		t.Fatal("initial store failed")
	}
	time.Sleep(time.Millisecond)
	if !cache.Store(graph, member, primitive("text")) {
		t.Fatal("store should create a fresh partition after expiration")
	}
	if got, ok := cache.Get(graph, member); !ok || got.Name != "text" {
		t.Fatalf("new partition lookup = %#v, %v", got, ok)
	}
	stats := cache.Stats()
	if stats.ExpiredPartitions != 1 || stats.ExpiredEntries != 1 {
		t.Fatalf("expired partition counters = %#v", stats)
	}
}

func TestMemberTypeCacheJanitorCanBeStopped(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{TTL: time.Nanosecond})
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("store failed")
	}
	stop := cache.StartJanitor(time.Millisecond)
	deadline := time.Now().Add(time.Second)
	for cache.Stats().Entries != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	stop()
	if got := cache.Stats().Entries; got != 0 {
		t.Fatalf("janitor left %d expired entries", got)
	}
}

func TestMemberTypeCacheMigrationDoesNotCarryExpiredDestination(t *testing.T) {
	oldProgram := parseDependencyProgram(t, "section Main; A = 1; B = 2;")
	newProgram := parseDependencyProgram(t, "section Main; A = 3; B = 2;")
	oldGraph := BuildDependencyGraph(oldProgram, Resolve(oldProgram))
	newGraph := BuildDependencyGraph(newProgram, Resolve(newProgram))
	cache := NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{TTL: time.Minute})
	if !cache.Store(oldGraph, findUniqueCacheMember(t, oldGraph, "B"), primitive("logical")) {
		t.Fatal("failed to seed previous snapshot")
	}
	// Seed the destination partition and make its absolute lifetime expire.
	if !cache.Store(newGraph, findUniqueCacheMember(t, newGraph, "A"), primitive("number")) {
		t.Fatal("failed to seed destination snapshot")
	}
	cache.PruneExpired(time.Now().Add(2 * time.Minute))
	// Re-seed only the previous partition after pruning using a fresh cache
	// clock baseline, then advance the destination's timestamp independently.
	cache = NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{TTL: time.Hour})
	if !cache.Store(oldGraph, findUniqueCacheMember(t, oldGraph, "B"), primitive("logical")) {
		t.Fatal("failed to seed previous snapshot after reset")
	}
	if !cache.Store(newGraph, findUniqueCacheMember(t, newGraph, "A"), primitive("number")) {
		t.Fatal("failed to seed destination snapshot after reset")
	}
	cache.mu.Lock()
	cache.entries[newGraph.SnapshotVersion()].createdAt.Store(time.Now().Add(-2 * time.Hour).UnixNano())
	cache.mu.Unlock()

	plan := CompareDependencyGraphs(oldGraph, newGraph).PlanIncrementalAnalysisByKind(oldGraph, newGraph, MemberDependencyType)
	cache.ApplyPlan(plan)
	if got := cache.Stats(); got.ExpiredEntries != 1 {
		t.Fatalf("expired destination was not discarded before migration: %#v", got)
	}
	if _, ok := cache.Get(newGraph, findUniqueCacheMember(t, newGraph, "B")); !ok {
		t.Fatal("unaffected previous entry was not migrated into a fresh destination partition")
	}
}
