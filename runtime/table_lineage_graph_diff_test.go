package runtime

import (
	"reflect"
	"testing"
)

func TestDiffTableLineageGraphsIncludesOutputDependencyChanges(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "sales", NodeID: "sales-out"},
			{OutputName: "retired", NodeID: "retired"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "sales-out", PlanNodeID: "p2", Operation: "Project", Column: "sales"},
			{ID: "source-a", PlanNodeID: "p0", Operation: "SourceA", Column: "amount", Terminal: true},
			{ID: "retired", PlanNodeID: "p0", Operation: "SourceA", Column: "retired", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "sales-out", To: "source-a", SourceInputIndex: 0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "sales", NodeID: "sales-out"},
			{OutputName: "new_metric", NodeID: "new_metric"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "sales-out", PlanNodeID: "p2", Operation: "Project", Column: "sales"},
			{ID: "source-b", PlanNodeID: "p1", Operation: "SourceB", Column: "amount", Terminal: true},
			{ID: "new_metric", PlanNodeID: "p3", Operation: "Source", Column: "new_metric", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "sales-out", To: "source-b", SourceInputIndex: 1}},
	}
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil { t.Fatal(err) }
	if len(diff.OutputChanges) != 3 {
		t.Fatalf("output changes = %#v, want changed sales, added new_metric, removed retired", diff.OutputChanges)
	}
	sales, added, removed := diff.OutputChanges[0], diff.OutputChanges[1], diff.OutputChanges[2]
	if sales.OutputName != "sales" || sales.ChangeKind != "changed" ||
		len(sales.AddedSources) != 1 || sales.AddedSources[0].PlanNodeID != "p1" ||
		len(sales.RemovedSources) != 1 || sales.RemovedSources[0].PlanNodeID != "p0" {
		t.Fatalf("sales dependency change = %#v", sales)
	}
	if added.OutputName != "new_metric" || added.ChangeKind != "added" {
		t.Fatalf("added output summary = %#v", added)
	}
	if removed.OutputName != "retired" || removed.ChangeKind != "removed" {
		t.Fatalf("removed output summary = %#v", removed)
	}
}

func TestDiffTableLineageGraphsOutputChangesPreserveQualifiedIdentityAndPaths(t *testing.T) {
	makeGraph := func(planNode, operation string, path []string, unresolved bool) TableLineageGraph {
		return TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
			Nodes: []ColumnLineageGraphNode{
				{ID: "out", PlanNodeID: "p2", Operation: "Project", Column: "result", Unresolved: unresolved},
				{ID: "source", PlanNodeID: planNode, Operation: operation, Column: "value", Terminal: true, SourcePath: path},
			},
			Edges: []ColumnLineageGraphEdge{{From: "out", To: "source", SourceInputIndex: 0}},
		}
	}
	before := makeGraph("left", "LeftSource", []string{"record", "old"}, false)
	after := makeGraph("right", "RightSource", []string{"record", "new"}, true)
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil { t.Fatal(err) }
	if len(diff.OutputChanges) != 1 { t.Fatalf("output changes = %#v", diff.OutputChanges) }
	change := diff.OutputChanges[0]
	if change.ChangeKind != "changed" || change.BeforeUnresolved || !change.AfterUnresolved {
		t.Fatalf("unexpected unresolved transition: %#v", change)
	}
	if len(change.AddedSources) != 1 || len(change.RemovedSources) != 1 {
		t.Fatalf("qualified path changes = %#v", change)
	}
	if !reflect.DeepEqual(change.AddedSources[0].Path, []string{"record", "new"}) ||
		!reflect.DeepEqual(change.RemovedSources[0].Path, []string{"record", "old"}) {
		t.Fatalf("nested source paths lost: %#v", change)
	}
}

func TestDiffTableLineageGraphsOmitsUnchangedOutputs(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "value", NodeID: "source"}},
		Nodes: []ColumnLineageGraphNode{{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true}},
	}
	diff, err := DiffTableLineageGraphs(graph, graph)
	if err != nil { t.Fatal(err) }
	if len(diff.OutputChanges) != 0 {
		t.Fatalf("unchanged graph produced output changes: %#v", diff.OutputChanges)
	}
}
