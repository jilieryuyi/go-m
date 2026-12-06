package runtime

import "testing"

func TestTableLineageGraphRevisionCacheLookups(t *testing.T) {
	before:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"old-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"old-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"old-leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"old-root",To:"old-leaf",SourceInputIndex:0}},
	}
	after:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"new-root"}},
		Nodes:[]ColumnLineageGraphNode{
			{ID:"new-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"new-leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"new-root",To:"new-leaf",SourceInputIndex:0}},
	}
	cache:=NewMemoryTableLineageResultCache()
	key,err:=TableLineageGraphNodeResultCacheKey(before,"old-leaf","source-snapshot-7")
	if err!=nil { t.Fatal(err) }
	cache.Set(key,"computed-leaf")
	lookups,err:=TableLineageGraphRevisionCacheLookups(before,after,"source-snapshot-7",cache)
	if err!=nil { t.Fatal(err) }
	if len(lookups)!=2 { t.Fatalf("lookups = %#v",lookups) }
	hits:=0
	for _,lookup:=range lookups {
		if lookup.Hit { hits++; if lookup.AfterNodeID!="new-leaf" || lookup.Value!="computed-leaf" { t.Fatalf("unexpected hit: %#v",lookup) } }
	}
	if hits!=1 { t.Fatalf("expected one leaf cache hit, got %d: %#v",hits,lookups) }
	stats:=cache.Stats()
	if stats.Hits!=1 || stats.Misses!=1 { t.Fatalf("unexpected lookup stats: %#v",stats) }
}

func TestTableLineageGraphRevisionCacheLookupsRejectMissingContextAndCache(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"p",Operation:"Source",Column:"out",Terminal:true}},
	}
	if _,err:=TableLineageGraphRevisionCacheLookups(graph,graph,"context",nil);err==nil { t.Fatal("expected nil cache error") }
	cache:=NewMemoryTableLineageResultCache()
	if _,err:=TableLineageGraphRevisionCacheLookups(graph,graph,"",cache);err==nil { t.Fatal("expected empty context error") }
	if _,err:=TableLineageGraphNodeResultCacheKey(graph,"missing","context");err==nil { t.Fatal("expected missing node error") }
}


func TestTableLineageGraphRevisionCacheLookupsRejectsTypedNilCache(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	var cache *MemoryTableLineageResultCache
	if _, err := TableLineageGraphRevisionCacheLookups(before, after, "ctx", cache); err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
}
