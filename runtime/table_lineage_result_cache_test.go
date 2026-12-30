package runtime

import (
	"fmt"
	"sync"
	"errors"
	"testing"
)

func TestMemoryTableLineageResultCacheOperationsAndStats(t *testing.T) {
	cache:=NewMemoryTableLineageResultCache()
	if value,ok:=cache.Get("missing");ok || value!=nil { t.Fatalf("unexpected miss result: %v, %v",value,ok) }
	cache.Set("node-a",42)
	if value,ok:=cache.Get("node-a");!ok || value!=42 { t.Fatalf("cache get = %v, %v",value,ok) }
	if !cache.Delete("node-a") { t.Fatal("expected existing key to be deleted") }
	if cache.Delete("node-a") { t.Fatal("second delete should report absent key") }
	stats:=cache.Stats()
	if stats.Entries!=0 || stats.Hits!=1 || stats.Misses!=1 || stats.Writes!=1 || stats.Deletes!=1 {
		t.Fatalf("unexpected stats: %#v",stats)
	}
}

func TestMemoryTableLineageResultCacheSupportsNilAndClear(t *testing.T) {
	cache:=NewMemoryTableLineageResultCache()
	cache.Set("nil",nil)
	if value,ok:=cache.Get("nil");!ok || value!=nil { t.Fatalf("nil value must be distinguishable from miss: %v %v",value,ok) }
	cache.Set("other","value")
	cache.Clear()
	if cache.Stats().Entries!=0 { t.Fatalf("clear left entries: %#v",cache.Stats()) }
	if cache.Stats().Writes!=2 { t.Fatalf("clear should preserve counters: %#v",cache.Stats()) }
}

func TestTableLineageResultCacheKeyIncludesExecutionContext(t *testing.T) {
	first,err:=TableLineageResultCacheKey("fingerprint","source-v1|tenant-a")
	if err!=nil { t.Fatal(err) }
	second,err:=TableLineageResultCacheKey("fingerprint","source-v2|tenant-a")
	if err!=nil { t.Fatal(err) }
	third,err:=TableLineageResultCacheKey("fingerprint","source-v1|tenant-b")
	if err!=nil { t.Fatal(err) }
	if first==second || first==third || second==third { t.Fatal("execution contexts must produce isolated cache keys") }
	if _,err:=TableLineageResultCacheKey("","context");err==nil { t.Fatal("expected empty fingerprint error") }
	if _,err:=TableLineageResultCacheKey("fingerprint","");err==nil { t.Fatal("expected empty execution context error") }
}

func TestMemoryTableLineageResultCacheConcurrentAccess(t *testing.T) {
	cache:=NewMemoryTableLineageResultCache()
	const workers=12
	const iterations=100
	var wg sync.WaitGroup
	for worker:=0;worker<workers;worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i:=0;i<iterations;i++ {
				key:=fmt.Sprintf("%d:%d",worker,i)
				cache.Set(key,i)
				if _,ok:=cache.Get(key);!ok { t.Errorf("missing concurrent key %q",key); return }
			}
		}(worker)
	}
	wg.Wait()
	stats:=cache.Stats()
	if stats.Entries!=workers*iterations || stats.Writes!=workers*iterations || stats.Hits!=workers*iterations {
		t.Fatalf("unexpected concurrent stats: %#v",stats)
	}
}


func TestMemoryTableLineageResultCacheEvictsLeastRecentlyUsed(t *testing.T) {
	cache:=NewBoundedMemoryTableLineageResultCache(2)
	cache.Set("a",1); cache.Set("b",2)
	if _,ok:=cache.Get("a");!ok { t.Fatal("expected a hit") }
	cache.Set("c",3)
	if _,ok:=cache.Get("b");ok { t.Fatal("least-recently-used b should be evicted") }
	if value,ok:=cache.Get("a");!ok || value!=1 { t.Fatalf("recently-used a missing: %v %v",value,ok) }
	stats:=cache.Stats()
	if stats.Entries!=2 || stats.Capacity!=2 || stats.Evictions!=1 { t.Fatalf("unexpected LRU stats: %#v",stats) }
}

func TestMemoryTableLineageResultCacheDeleteMany(t *testing.T) {
	cache:=NewBoundedMemoryTableLineageResultCache(0)
	for _,key:=range []string{"a","b","c"} { cache.Set(key,key) }
	result:=cache.DeleteMany([]string{"a","b","a","missing"},"upstream_changed")
	if result.Requested!=4 || result.Removed!=2 || result.Reason!="upstream_changed" { t.Fatalf("unexpected invalidation: %#v",result) }
	stats:=cache.Stats()
	if stats.Entries!=1 || stats.Deletes!=2 || stats.Invalidations!=1 { t.Fatalf("unexpected stats: %#v",stats) }
}

func TestTableLineageGraphNodeResultCacheKeysDeduplicatesAndValidates(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p",Operation:"Project",Column:"out"},
			{ID:"leaf",PlanNodeID:"s",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"leaf"}},
	}
	keys,err:=TableLineageGraphNodeResultCacheKeys(graph,[]string{"leaf","root","leaf"},"snapshot-1")
	if err!=nil { t.Fatal(err) }
	if len(keys)!=2 || keys[0]==keys[1] { t.Fatalf("unexpected keys: %v",keys) }
	if _,err:=TableLineageGraphNodeResultCacheKeys(graph,[]string{"missing"},"snapshot-1");err==nil { t.Fatal("expected unknown node error") }
	if _,err:=TableLineageGraphNodeResultCacheKeys(graph,[]string{"root"},"");err==nil { t.Fatal("expected empty context error") }
}


func TestInvalidateTableLineageGraphNodesCascadesToDependents(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"middle",PlanNodeID:"transform",Operation:"Map",Column:"mid"},
			{ID:"leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"root",To:"middle"},{From:"middle",To:"leaf"}},
	}
	cache:=NewMemoryTableLineageResultCache()
	for _,id:=range []string{"root","middle","leaf"} {
		key,err:=TableLineageGraphNodeResultCacheKey(graph,id,"snapshot-1"); if err!=nil { t.Fatal(err) }
		cache.Set(key,id)
	}
	result,err:=InvalidateTableLineageGraphNodes(cache,graph,[]string{"leaf"},"snapshot-1","source_changed")
	if err!=nil { t.Fatal(err) }
	if result.Requested!=3 || result.Removed!=3 || result.Reason!="source_changed" { t.Fatalf("unexpected cascade invalidation: %#v",result) }
	if cache.Stats().Entries!=0 { t.Fatalf("dependent entries remain: %#v",cache.Stats()) }
}

func TestTableLineageGraphAffectedCacheNodesValidatesIDsAndDeduplicates(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"a",NodeID:"a"},{OutputName:"b",NodeID:"b"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"a",PlanNodeID:"a",Operation:"Project",Column:"a"},
			{ID:"b",PlanNodeID:"b",Operation:"Project",Column:"b"},
			{ID:"shared",PlanNodeID:"s",Operation:"Source",Column:"x",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"a",To:"shared"},{From:"b",To:"shared"}},
	}
	got,err:=TableLineageGraphAffectedCacheNodes(graph,[]string{"shared","shared"})
	if err!=nil { t.Fatal(err) }
	if len(got)!=3 || got[0]!="a" || got[1]!="b" || got[2]!="shared" { t.Fatalf("unexpected affected nodes: %v",got) }
	if _,err:=TableLineageGraphAffectedCacheNodes(graph,[]string{"missing"});err==nil { t.Fatal("expected unknown node error") }
}

func TestMemoryTableLineageResultCacheSetManyValidatesBeforeWriting(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	err := cache.SetMany([]TableLineageCacheEntry{
		{Key: "valid", Value: 1},
		{Key: "", Value: 2},
	})
	if err == nil {
		t.Fatal("expected empty batch key to be rejected")
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("invalid batch partially changed cache: %#v", stats)
	}
}

func TestMemoryTableLineageResultCacheSetManyPublishesAndEvictsAsBatch(t *testing.T) {
	cache := NewBoundedMemoryTableLineageResultCache(2)
	if err := cache.SetMany([]TableLineageCacheEntry{
		{Key: "a", Value: 1},
		{Key: "b", Value: 2},
		{Key: "c", Value: 3},
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Get("a"); ok {
		t.Fatal("oldest batch entry should be evicted by capacity")
	}
	if value, ok := cache.Get("c"); !ok || value != 3 {
		t.Fatalf("latest batch entry = %v, %v", value, ok)
	}
	if stats := cache.Stats(); stats.Entries != 2 || stats.Writes != 3 || stats.Evictions != 1 {
		t.Fatalf("unexpected batch stats: %#v", stats)
	}
}


func TestInvalidateRemovedRevisionNodesPurgesObsoleteFingerprintsAndRetainsShared(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "stable", PlanNodeID: "source-stable", Operation: "Source", Column: "value", Terminal: true},
			{ID: "obsolete", PlanNodeID: "source-old", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "stable", SourceInputIndex: 0}, {From: "root", To: "obsolete", SourceInputIndex: 1}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "stable", PlanNodeID: "source-stable", Operation: "Source", Column: "value", Terminal: true},
			{ID: "added", PlanNodeID: "source-new", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "stable", SourceInputIndex: 0}, {From: "root", To: "added", SourceInputIndex: 1}},
	}
	cache := NewMemoryTableLineageResultCache()
	beforeKeys := make(map[string]string)
	for _, id := range []string{"root", "stable", "obsolete"} {
		key, err := TableLineageGraphNodeResultCacheKey(before, id, "ctx")
		if err != nil { t.Fatal(err) }
		beforeKeys[id] = key
		cache.Set(key, id)
	}
	result, err := InvalidateRemovedTableLineageGraphRevisionNodes(cache, before, after, "ctx", "revision_advanced")
	if err != nil { t.Fatal(err) }
	if result.Requested != 2 || result.Removed != 2 || result.Reason != "revision_advanced" {
		t.Fatalf("unexpected cleanup result: %#v", result)
	}
	for _, id := range []string{"root", "obsolete"} {
		if _, ok := cache.Get(beforeKeys[id]); ok { t.Fatalf("obsolete cache entry %q survived", id) }
	}
	if value, ok := cache.Get(beforeKeys["stable"]); !ok || value != "stable" {
		t.Fatalf("shared unchanged dependency was removed: %v, %v", value, ok)
	}
}

func TestInvalidateRemovedRevisionNodesRetainsRegeneratedSemanticIdentity(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "value", NodeID: "old-id"}},
		Nodes: []ColumnLineageGraphNode{{ID: "old-id", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "value", NodeID: "new-id"}},
		Nodes: []ColumnLineageGraphNode{{ID: "new-id", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true}},
	}
	cache := NewMemoryTableLineageResultCache()
	key, err := TableLineageGraphNodeResultCacheKey(before, "old-id", "ctx")
	if err != nil { t.Fatal(err) }
	cache.Set(key, "reusable")
	result, err := InvalidateRemovedTableLineageGraphRevisionNodes(cache, before, after, "ctx", "revision_advanced")
	if err != nil { t.Fatal(err) }
	if result.Requested != 0 || result.Removed != 0 {
		t.Fatalf("regenerated semantic node should not be purged: %#v", result)
	}
	if value, ok := cache.Get(key); !ok || value != "reusable" {
		t.Fatalf("regenerated semantic cache entry lost: %v, %v", value, ok)
	}
}

func TestInvalidateRemovedRevisionNodesValidatesInputs(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}},
	}
	cache := NewMemoryTableLineageResultCache()
	if _, err := InvalidateRemovedTableLineageGraphRevisionNodes(nil, graph, graph, "ctx", "test"); err == nil { t.Fatal("expected nil cache error") }
	if _, err := InvalidateRemovedTableLineageGraphRevisionNodes(cache, graph, graph, "", "test"); err == nil { t.Fatal("expected empty context error") }
	invalid := graph
	invalid.Nodes = append(invalid.Nodes, ColumnLineageGraphNode{ID: "broken"})
	if _, err := InvalidateRemovedTableLineageGraphRevisionNodes(cache, invalid, graph, "ctx", "test"); err == nil { t.Fatal("expected invalid before graph error") }
}


func TestTableLineageResultCacheKeyUsesUnambiguousLengthEncoding(t *testing.T) {
	// These pairs collided when the cache key used a caller-representable separator.
	first, err := TableLineageResultCacheKey("left\\x00middle", "right")
	if err != nil { t.Fatal(err) }
	second, err := TableLineageResultCacheKey("left", "middle\\x00right")
	if err != nil { t.Fatal(err) }
	if first == second { t.Fatalf("distinct inputs produced the same key: %q", first) }

	third, err := TableLineageResultCacheKey("left\x00middle", "right")
	if err != nil { t.Fatal(err) }
	fourth, err := TableLineageResultCacheKey("left", "middle\x00right")
	if err != nil { t.Fatal(err) }
	if third == fourth { t.Fatalf("embedded NUL bytes produced the same key: %q", third) }
	if first == third || second == fourth { t.Fatal("literal escape text and NUL bytes must encode differently") }
}


func TestInvalidateTableLineageGraphNodesRejectsTypedNilCache(t *testing.T) {
	var cache *MemoryTableLineageResultCache
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}},
	}
	if _, err := InvalidateTableLineageGraphNodes(cache, graph, []string{"root"}, "ctx", "test"); err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
}


func TestMemoryTableLineageResultCacheRejectsSupersededRevisionPublication(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	oldGeneration, err := cache.BeginRevision("ctx")
	if err != nil { t.Fatal(err) }
	newGeneration, err := cache.BeginRevision("ctx")
	if err != nil { t.Fatal(err) }
	if newGeneration <= oldGeneration {
		t.Fatalf("generation did not advance: old=%d new=%d", oldGeneration, newGeneration)
	}
	if err := cache.SetManyForRevision("ctx", newGeneration, []TableLineageCacheEntry{
		{Key: "shared", Value: "new"},
		{Key: "new-only", Value: "new-only"},
	}); err != nil {
		t.Fatalf("new generation publication failed: %v", err)
	}
	err = cache.SetManyForRevision("ctx", oldGeneration, []TableLineageCacheEntry{
		{Key: "shared", Value: "old"},
		{Key: "old-only", Value: "old-only"},
	})
	if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
		t.Fatalf("old publication error = %v, want superseded", err)
	}
	if value, ok := cache.Get("shared"); !ok || value != "new" {
		t.Fatalf("older generation overwrote newer value: %v, %v", value, ok)
	}
	if _, ok := cache.Get("old-only"); ok {
		t.Fatal("superseded batch partially published")
	}
	if value, ok := cache.Get("new-only"); !ok || value != "new-only" {
		t.Fatalf("new batch value missing: %v, %v", value, ok)
	}
}

func TestMemoryTableLineageResultCacheGenerationIsScopedByExecutionContext(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	first, err := cache.BeginRevision("ctx-a")
	if err != nil { t.Fatal(err) }
	other, err := cache.BeginRevision("ctx-b")
	if err != nil { t.Fatal(err) }
	if err := cache.SetManyForRevision("ctx-a", first, []TableLineageCacheEntry{{Key: "a", Value: 1}}); err != nil {
		t.Fatalf("independent context A was fenced: %v", err)
	}
	if err := cache.SetManyForRevision("ctx-b", other, []TableLineageCacheEntry{{Key: "b", Value: 2}}); err != nil {
		t.Fatalf("independent context B was fenced: %v", err)
	}
}

func TestMemoryTableLineageResultCacheRejectsInvalidRevisionBatchWithoutMutation(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	generation, err := cache.BeginRevision("ctx")
	if err != nil { t.Fatal(err) }
	err = cache.SetManyForRevision("ctx", generation, []TableLineageCacheEntry{
		{Key: "valid", Value: 1},
		{Key: "", Value: 2},
	})
	if err == nil {
		t.Fatal("expected invalid batch key error")
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("invalid revision batch partially mutated cache: %#v", stats)
	}
	if err := cache.SetManyForRevision("ctx", generation, nil); err != nil {
		t.Fatalf("valid empty batch should be accepted: %v", err)
	}
}


// TestMemoryTableLineageResultCacheRevisionGenerationExhaustionDoesNotWrap
// verifies that generation exhaustion is a hard boundary and leaves the
// current fencing token unchanged.
func TestMemoryTableLineageResultCacheRevisionGenerationExhaustionDoesNotWrap(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	const context = "ctx"
	const exhausted = ^uint64(0)
	cache.revisionGenerations = map[string]uint64{context: exhausted}

	generation, err := cache.BeginRevision(context)
	if err == nil {
		t.Fatal("expected generation exhaustion error")
	}
	if generation != 0 {
		t.Fatalf("failed allocation returned generation %d", generation)
	}
	if got := cache.revisionGenerations[context]; got != exhausted {
		t.Fatalf("generation changed after exhaustion: got %d, want %d", got, exhausted)
	}

	if err := cache.SetManyForRevision(context, exhausted, []TableLineageCacheEntry{
		{Key: "current", Value: "still-current"},
	}); err != nil {
		t.Fatalf("exhausted current generation should remain usable: %v", err)
	}
	if value, ok := cache.Get("current"); !ok || value != "still-current" {
		t.Fatalf("current generation publication lost: %v, %v", value, ok)
	}
}


func TestMemoryTableLineageResultCacheRejectsSupersededRevisionCleanup(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	oldGeneration, err := cache.BeginRevision("ctx")
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.SetManyForRevision("ctx", oldGeneration, []TableLineageCacheEntry{
		{Key: "shared", Value: "old"},
		{Key: "obsolete", Value: "old-only"},
	}); err != nil {
		t.Fatal(err)
	}

	newGeneration, err := cache.BeginRevision("ctx")
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.SetManyForRevision("ctx", newGeneration, []TableLineageCacheEntry{
		{Key: "shared", Value: "new"},
		{Key: "current", Value: "new-only"},
	}); err != nil {
		t.Fatal(err)
	}

	stale, err := cache.DeleteManyForRevision("ctx", oldGeneration, []string{"shared", "obsolete"}, "stale_cleanup")
	if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
		t.Fatalf("stale cleanup error = %v, want superseded", err)
	}
	if stale.Removed != 0 {
		t.Fatalf("stale cleanup removed entries: %#v", stale)
	}
	for key, want := range map[string]any{"shared": "new", "obsolete": "old-only", "current": "new-only"} {
		if got, ok := cache.Get(key); !ok || got != want {
			t.Fatalf("stale cleanup changed %q: got %v, present=%v, want %v", key, got, ok, want)
		}
	}

	current, err := cache.DeleteManyForRevision("ctx", newGeneration, []string{"shared", "shared", "obsolete"}, "current_cleanup")
	if err != nil {
		t.Fatalf("current cleanup failed: %v", err)
	}
	if current.Requested != 3 || current.Removed != 2 || current.Reason != "current_cleanup" {
		t.Fatalf("unexpected current cleanup result: %#v", current)
	}
	if _, ok := cache.Get("shared"); ok {
		t.Fatal("current cleanup did not remove shared entry")
	}
	if _, ok := cache.Get("obsolete"); ok {
		t.Fatal("current cleanup did not remove obsolete entry")
	}
	if got, ok := cache.Get("current"); !ok || got != "new-only" {
		t.Fatalf("unrequested current entry changed: %v, %v", got, ok)
	}
}


func TestMemoryTableLineageResultCacheConcurrentBeginAndCleanupIsLinearizable(t *testing.T) {
	const iterations = 128
	for i := 0; i < iterations; i++ {
		cache := NewMemoryTableLineageResultCache()
		context := fmt.Sprintf("ctx-%d", i)
		oldGeneration, err := cache.BeginRevision(context)
		if err != nil {
			t.Fatal(err)
		}
		if err := cache.SetManyForRevision(context, oldGeneration, []TableLineageCacheEntry{
			{Key: context + "/old", Value: "old"},
		}); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var cleanupErr error
		var cleanupResult TableLineageCacheInvalidation
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			cleanupResult, cleanupErr = cache.DeleteManyForRevision(
				context, oldGeneration, []string{context + "/old"}, "racing_cleanup",
			)
		}()

		close(start)
		newGeneration, err := cache.BeginRevision(context)
		if err != nil {
			t.Fatal(err)
		}
		wg.Wait()

		if cleanupErr != nil && !errors.Is(cleanupErr, ErrTableLineageRevisionSuperseded) {
			t.Fatalf("iteration %d: unexpected cleanup error: %v", i, cleanupErr)
		}
		if cleanupErr == nil && cleanupResult.Removed != 1 {
			t.Fatalf("iteration %d: cleanup linearized before BeginRevision but removed %d entries", i, cleanupResult.Removed)
		}
		if errors.Is(cleanupErr, ErrTableLineageRevisionSuperseded) && cleanupResult.Removed != 0 {
			t.Fatalf("iteration %d: superseded cleanup partially removed %d entries", i, cleanupResult.Removed)
		}

		newKey := context + "/new"
		if err := cache.SetManyForRevision(context, newGeneration, []TableLineageCacheEntry{
			{Key: newKey, Value: i},
		}); err != nil {
			t.Fatalf("iteration %d: current publication failed: %v", i, err)
		}
		if got, ok := cache.Get(newKey); !ok || got != i {
			t.Fatalf("iteration %d: current publication missing or changed: got %v, present=%v", i, got, ok)
		}
	}
}
