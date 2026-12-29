package semantic

import (
	"sync"
	"testing"
	"time"
)

func TestMemberTypeCacheSetOptionsImmediatelyEnforcesSnapshotLimit(t *testing.T) {
	graphs := make([]*DependencyGraph, 3)
	cache := NewMemberTypeCache()
	for i := range graphs {
		program := parseDependencyProgram(t, "section Main; A = 1;")
		graphs[i] = BuildDependencyGraph(program, Resolve(program))
		if !cache.Store(graphs[i], findUniqueCacheMember(t, graphs[i], "A"), primitive("number")) {
			t.Fatalf("store snapshot %d failed", i)
		}
	}
	if _, ok := cache.Get(graphs[0], findUniqueCacheMember(t, graphs[0], "A")); !ok {
		t.Fatal("expected snapshot zero hit")
	}

	result := cache.SetOptions(MemberTypeCacheOptions{MaxSnapshots: 2})
	if result.EvictedPartitions != 1 || result.EvictedEntries != 1 {
		t.Fatalf("maintenance result = %#v", result)
	}
	if _, ok := cache.Get(graphs[0], findUniqueCacheMember(t, graphs[0], "A")); !ok {
		t.Fatal("least-recently-used snapshot was retained incorrectly")
	}
	if _, ok := cache.Get(graphs[1], findUniqueCacheMember(t, graphs[1], "A")); ok {
		t.Fatal("least-recently-used snapshot was not evicted")
	}
	if stats := cache.Stats(); stats.Partitions != 2 || stats.Entries != 2 {
		t.Fatalf("snapshot limit not applied: %#v", stats)
	}
}

func TestMemberTypeCacheSetOptionsEnforcesEntryLimitAndExpiration(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCache()
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("store failed")
	}
	time.Sleep(time.Millisecond)
	result := cache.SetOptions(MemberTypeCacheOptions{TTL: time.Nanosecond})
	if result.ExpiredEntries != 1 || result.ExpiredPartitions != 1 {
		t.Fatalf("expiration maintenance result = %#v", result)
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.ExpiredEntries != 1 {
		t.Fatalf("expired cache state = %#v", stats)
	}

	cache = NewMemberTypeCache()
	if !cache.Store(graph, findUniqueCacheMember(t, graph, "A"), primitive("number")) {
		t.Fatal("second store failed")
	}
	result = cache.SetOptions(MemberTypeCacheOptions{MaxEntries: 0})
	if result.EvictedEntries != 0 || cache.Stats().Entries != 1 {
		t.Fatalf("zero limit should disable capacity bound: %#v / %#v", result, cache.Stats())
	}
}

func TestMemberTypeCacheHitRateIsDerivedFromLookups(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCache()
	member := findUniqueCacheMember(t, graph, "A")
	otherProgram := parseDependencyProgram(t, "section Main; A = 2;")
	otherGraph := BuildDependencyGraph(otherProgram, Resolve(otherProgram))
	otherMember := findUniqueCacheMember(t, otherGraph, "A")
	cache.Get(graph, member)
	cache.Store(graph, member, primitive("number"))
	cache.Get(graph, member)
	cache.Get(otherGraph, otherMember)
	stats := cache.Stats()
	if stats.Hits != 1 || stats.Misses != 2 || stats.HitRate < 0.333 || stats.HitRate > 0.334 {
		t.Fatalf("unexpected lookup statistics: %#v", stats)
	}
}

func TestMemberTypeCacheSetOptionsConcurrentWithReadsAndStores(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	member := findUniqueCacheMember(t, graph, "A")
	cache := NewMemberTypeCache()
	if !cache.Store(graph, member, primitive("number")) {
		t.Fatal("initial store failed")
	}

	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				switch worker % 3 {
				case 0:
					cache.Get(graph, member)
				case 1:
					cache.Store(graph, member, primitive("number"))
				case 2:
					cache.SetOptions(MemberTypeCacheOptions{
						MaxSnapshots: 4,
						MaxEntries: 16,
						TTL: time.Hour,
					})
				}
			}
		}(worker)
	}
	wg.Wait()
	if stats := cache.Stats(); stats.Entries < 0 || stats.Partitions < 0 || stats.Entries > 16 {
		t.Fatalf("invalid state after concurrent option updates: %#v", stats)
	}
}

func TestMemberTypeCacheSetOptionsNormalizesNegativeValues(t *testing.T) {
	cache := NewMemberTypeCache()
	cache.SetOptions(MemberTypeCacheOptions{
		MaxSnapshots: -1,
		MaxEntries: -2,
		TTL: -time.Second,
		MaxIdleTime: -time.Second,
	})
	if cache.options != (MemberTypeCacheOptions{}) {
		t.Fatalf("negative options were not normalized: %#v", cache.options)
	}
}

func TestMemberTypeCacheSetOptionsTrimsEntriesWithoutDroppingPartition(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1; B = 2; C = 3;")
	graph := BuildDependencyGraph(program, Resolve(program))
	cache := NewMemberTypeCache()
	for _, name := range []string{"A", "B", "C"} {
		if !cache.Store(graph, findUniqueCacheMember(t, graph, name), primitive("number")) {
			t.Fatalf("store %s failed", name)
		}
	}
	result := cache.SetOptions(MemberTypeCacheOptions{MaxEntries: 2})
	stats := cache.Stats()
	if result.EvictedEntries != 1 || result.EvictedPartitions != 0 {
		t.Fatalf("entry trim result = %#v", result)
	}
	if stats.Entries != 2 || stats.Partitions != 1 {
		t.Fatalf("entry trim removed the whole partition: %#v", stats)
	}
}
