package runtime

import (
	"fmt"
	"sync"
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
