package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphRevisionExecutionPlanUsesCacheHits(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out",NodeID:"old-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"old-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"old-leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"old-root",To:"old-leaf",SourceInputIndex:0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out",NodeID:"new-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"new-root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"new-leaf",PlanNodeID:"source",Operation:"Source",Column:"value",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"new-root",To:"new-leaf",SourceInputIndex:0}},
	}
	cache := NewMemoryTableLineageResultCache()
	key,err := TableLineageGraphNodeResultCacheKey(before,"old-leaf","snapshot-v1")
	if err != nil { t.Fatal(err) }
	cache.Set(key,"cached-leaf")
	plan,err := BuildTableLineageGraphRevisionExecutionPlan(before,after,"snapshot-v1",cache)
	if err != nil { t.Fatal(err) }
	if len(plan.Reusable)!=1 || plan.Reusable[0].AfterNodeID!="new-leaf" || plan.Reusable[0].Value!="cached-leaf" {
		t.Fatalf("unexpected reusable nodes: %#v",plan.Reusable)
	}
	if len(plan.Recompute)!=1 || plan.Recompute[0].NodeID!="new-root" || plan.Recompute[0].Reason!="cache_miss" {
		t.Fatalf("unexpected recompute decisions: %#v",plan.Recompute)
	}
	if len(plan.RemovedNodeIDs)!=0 { t.Fatalf("unexpected removed nodes: %v",plan.RemovedNodeIDs) }
}

func TestBuildTableLineageGraphRevisionExecutionPlanMarksNewAndRemovedNodes(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"old-source",PlanNodeID:"source-old",Operation:"Source",Column:"old",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"root",To:"old-source",SourceInputIndex:0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"project",Operation:"Project",Column:"out"},
			{ID:"new-source",PlanNodeID:"source-new",Operation:"Source",Column:"new",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"root",To:"new-source",SourceInputIndex:0}},
	}
	plan,err := BuildTableLineageGraphRevisionExecutionPlan(before,after,"snapshot-v2",NewMemoryTableLineageResultCache())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan.RemovedNodeIDs,[]string{"old-source"}) {
		t.Fatalf("removed nodes = %v",plan.RemovedNodeIDs)
	}
	if len(plan.Recompute)!=2 || plan.Recompute[0].Reason!="new_or_changed_node" || plan.Recompute[1].Reason!="new_or_changed_node" {
		t.Fatalf("unexpected recompute plan: %#v",plan.Recompute)
	}
	if len(plan.Reusable)!=0 { t.Fatalf("unexpected reusable nodes: %#v",plan.Reusable) }
}

func TestBuildTableLineageGraphRevisionExecutionPlanRejectsInvalidInputs(t *testing.T) {
	graph:=TableLineageGraph{
		Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes:[]ColumnLineageGraphNode{{ID:"root",PlanNodeID:"p",Operation:"Source",Column:"out",Terminal:true}},
	}
	cache:=NewMemoryTableLineageResultCache()
	if _,err:=BuildTableLineageGraphRevisionExecutionPlan(graph,graph,"",cache);err==nil { t.Fatal("expected empty context error") }
	if _,err:=BuildTableLineageGraphRevisionExecutionPlan(graph,graph,"ctx",nil);err==nil { t.Fatal("expected nil cache error") }
}


func TestBuildTableLineageGraphRevisionExecutionPlanDoesNotRemoveSurvivingChangedNode(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "old-leaf", PlanNodeID: "old-source", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "old-leaf", SourceInputIndex: 0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project-v2", Operation: "Project", Column: "out"},
			{ID: "new-leaf", PlanNodeID: "new-source", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "new-leaf", SourceInputIndex: 0}},
	}
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", NewMemoryTableLineageResultCache())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan.RemovedNodeIDs, []string{"old-leaf"}) {
		t.Fatalf("removed IDs must exclude nodes still present in final graph: %v", plan.RemovedNodeIDs)
	}
	if len(plan.Recompute) != 2 || plan.Recompute[0].NodeID != "new-leaf" || plan.Recompute[1].NodeID != "root" {
		t.Fatalf("expected changed root and new leaf to recompute: %#v", plan.Recompute)
	}
}


func TestBuildTableLineageGraphRevisionExecutionPlanInvalidationOverridesCacheHit(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "old-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "old-root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "old-leaf", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "old-root", To: "old-leaf", SourceInputIndex: 0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "new-root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "new-root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "new-leaf", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "new-root", To: "new-leaf", SourceInputIndex: 0}},
	}
	cache := NewMemoryTableLineageResultCache()
	for _, id := range []string{"old-root", "old-leaf"} {
		key, err := TableLineageGraphNodeResultCacheKey(before, id, "ctx")
		if err != nil { t.Fatal(err) }
		cache.Set(key, "cached:"+id)
	}
	plan, err := BuildTableLineageGraphRevisionExecutionPlanWithInvalidation(before, after, "ctx", cache, []string{"new-root"})
	if err != nil { t.Fatal(err) }
	if len(plan.Recompute) != 1 || plan.Recompute[0].NodeID != "new-root" || plan.Recompute[0].Reason != "invalidated" {
		t.Fatalf("invalidated cache hit must recompute: %#v", plan.Recompute)
	}
	if plan.Recompute[0].CacheKey == "" { t.Fatal("invalidated semantic candidate should retain cache key for diagnostics") }
	if len(plan.Reusable) != 1 || plan.Reusable[0].AfterNodeID != "new-leaf" || plan.Reusable[0].Value != "cached:old-leaf" {
		t.Fatalf("unaffected cached dependency should remain reusable: %#v", plan.Reusable)
	}
	if err := ValidateTableLineageGraphRevisionExecutionPlan(after, plan); err != nil { t.Fatalf("invalidated plan is not a complete partition: %v", err) }
	schedule, err := BuildTableLineageGraphRevisionExecutionSchedule(after, plan)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(schedule.StagesNodes(), []string{"new-root"}) {
		t.Fatalf("schedule should contain only invalidated root: %v", schedule.StagesNodes())
	}
}

func TestBuildTableLineageGraphRevisionExecutionPlanRejectsStaleInvalidation(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}},
	}
	_, err := BuildTableLineageGraphRevisionExecutionPlanWithInvalidation(graph, graph, "ctx", NewMemoryTableLineageResultCache(), []string{"removed-node"})
	if err == nil { t.Fatal("expected stale invalidation ID to be rejected") }
}


func TestBuildTableLineageGraphRevisionExecutionPlanFromImpactConnectsInvalidationAndCache(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "stable", PlanNodeID: "source-stable", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "stable", SourceInputIndex: 0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "stable", PlanNodeID: "source-stable", Operation: "Source", Column: "value", Terminal: true},
			{ID: "added", PlanNodeID: "source-added", Operation: "Source", Column: "other", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "stable", SourceInputIndex: 0},
			{From: "root", To: "added", SourceInputIndex: 1},
		},
	}
	beforeIndex, err := NewTableLineageGraphIndex(before)
	if err != nil { t.Fatal(err) }
	afterIndex, err := NewTableLineageGraphIndex(after)
	if err != nil { t.Fatal(err) }
	impact, err := BuildTableLineageGraphRevisionImpact([]*TableLineageGraphIndex{beforeIndex, afterIndex})
	if err != nil { t.Fatal(err) }

	cache := NewMemoryTableLineageResultCache()
	for _, id := range []string{"root", "stable"} {
		key, err := TableLineageGraphNodeResultCacheKey(before, id, "ctx")
		if err != nil { t.Fatal(err) }
		cache.Set(key, "cached:"+id)
	}
	plan, incremental, err := BuildTableLineageGraphRevisionExecutionPlanFromImpact(impact, "ctx", cache)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(incremental.RecomputeNodeIDs, []string{"added", "root"}) {
		t.Fatalf("incremental invalidation IDs = %v", incremental.RecomputeNodeIDs)
	}
	if len(plan.Recompute) != 2 || plan.Recompute[0].NodeID != "added" || plan.Recompute[1].NodeID != "root" {
		t.Fatalf("expected added path and shared root to recompute: %#v", plan.Recompute)
	}
	for _, decision := range plan.Recompute {
		if decision.NodeID == "root" && decision.Reason != "invalidated" {
			t.Fatalf("shared ancestor should be explicitly invalidated, got %#v", decision)
		}
	}
	if len(plan.Reusable) != 1 || plan.Reusable[0].AfterNodeID != "stable" || plan.Reusable[0].Value != "cached:stable" {
		t.Fatalf("unchanged sibling route should retain cache reuse: %#v", plan.Reusable)
	}
	if err := ValidateTableLineageGraphRevisionExecutionPlan(impact.After, plan); err != nil {
		t.Fatalf("adapter produced invalid execution plan: %v", err)
	}
	schedule, err := BuildTableLineageGraphRevisionExecutionSchedule(impact.After, plan)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(schedule.StagesNodes(), []string{"added", "root"}) {
		t.Fatalf("unexpected recompute schedule: %v", schedule.StagesNodes())
	}
}


func TestBuildTableLineageGraphRevisionExecutionPlanRejectsTypedNilCache(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "source", Operation: "Source", Column: "out", Terminal: true}},
	}
	var cache *MemoryTableLineageResultCache
	if _, err := BuildTableLineageGraphRevisionExecutionPlan(graph, graph, "ctx", cache); err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
}
