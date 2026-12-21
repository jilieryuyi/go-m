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
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
			Nodes: []ColumnLineageGraphNode{
				{ID: "out", PlanNodeID: "p2", Operation: "Project", Column: "result"},
				{ID: "source-" + planNode, PlanNodeID: planNode, Operation: operation, Column: "value", Terminal: true, SourcePath: path},
			},
			Edges: []ColumnLineageGraphEdge{{From: "out", To: "source-" + planNode, SourceInputIndex: 0}},
		}
		if unresolved {
			// A stopping node cannot carry outgoing dependencies, so an output
			// that only partly resolves keeps its resolved branch and records
			// the unresolved branch as its own leaf.
			graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
				ID: "unresolved-" + planNode, PlanNodeID: planNode + "-unresolved",
				Operation: operation, Column: "value", Unresolved: true,
			})
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: "out", To: "unresolved-" + planNode, SourceInputIndex: 1,
			})
		}
		return graph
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


func TestDiffTableLineageGraphsReportsStructurallyAffectedOutputs(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "first", NodeID: "first"},
			{OutputName: "second", NodeID: "second"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "first", PlanNodeID: "p1", Operation: "Project", Column: "first"},
			{ID: "second", PlanNodeID: "p2", Operation: "Project", Column: "second"},
			{ID: "shared", PlanNodeID: "p3", Operation: "Project", Column: "shared"},
			{ID: "source-a", PlanNodeID: "s1", Operation: "Source", Column: "a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "first", To: "shared", SourceInputIndex: 0},
			{From: "second", To: "shared", SourceInputIndex: 0},
			{From: "shared", To: "source-a", SourceInputIndex: 0},
		},
	}
	after := cloneTableLineageGraph(before)
	after.Nodes = append(after.Nodes[:3], ColumnLineageGraphNode{ID: "source-b", PlanNodeID: "s2", Operation: "Source", Column: "b", Terminal: true})
	after.Edges[2] = ColumnLineageGraphEdge{From: "shared", To: "source-b", SourceInputIndex: 1}
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(diff.AffectedOutputs, []string{"first", "second"}) {
		t.Fatalf("affected outputs = %#v, want [first second]", diff.AffectedOutputs)
	}
	if len(diff.OutputChanges) != 2 {
		t.Fatalf("dependency output changes = %#v, want both shared consumers", diff.OutputChanges)
	}
}

func TestDiffTableLineageGraphsDoesNotMarkDisconnectedOutputAffected(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "changed", NodeID: "changed"}, {OutputName: "stable", NodeID: "stable"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "changed", PlanNodeID: "p1", Operation: "Project", Column: "changed"},
			{ID: "stable", PlanNodeID: "p2", Operation: "Project", Column: "stable"},
			{ID: "source-a", PlanNodeID: "s1", Operation: "Source", Column: "a", Terminal: true},
			{ID: "source-b", PlanNodeID: "s2", Operation: "Source", Column: "b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "changed", To: "source-a", SourceInputIndex: 0},
			{From: "stable", To: "source-b", SourceInputIndex: 0},
		},
	}
	after := TableLineageGraph{
		Roots: before.Roots,
		Nodes: []ColumnLineageGraphNode{
			before.Nodes[0], before.Nodes[1], before.Nodes[3],
			{ID: "source-c", PlanNodeID: "s3", Operation: "Source", Column: "c", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "changed", To: "source-c", SourceInputIndex: 1},
			{From: "stable", To: "source-b", SourceInputIndex: 0},
		},
	}
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(diff.AffectedOutputs, []string{"changed"}) {
		t.Fatalf("affected outputs = %#v, want [changed]", diff.AffectedOutputs)
	}
}


func TestDiffTableLineageGraphsDoesNotLeakEdgeImpactThroughSharedTarget(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "first", NodeID: "first"}, {OutputName: "second", NodeID: "second"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "first", PlanNodeID: "p1", Operation: "Project", Column: "first"},
			{ID: "second", PlanNodeID: "p2", Operation: "Project", Column: "second"},
			{ID: "branch", PlanNodeID: "p3", Operation: "Project", Column: "branch"},
			{ID: "shared", PlanNodeID: "p4", Operation: "Project", Column: "shared"},
			{ID: "leaf-a", PlanNodeID: "s1", Operation: "Source", Column: "a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "first", To: "branch", SourceInputIndex: 0},
			{From: "branch", To: "shared", SourceInputIndex: 0},
			{From: "second", To: "shared", SourceInputIndex: 0},
			{From: "shared", To: "leaf-a", SourceInputIndex: 0},
		},
	}
	after := cloneTableLineageGraph(before)
	after.Nodes = append(after.Nodes, ColumnLineageGraphNode{ID: "leaf-b", PlanNodeID: "s2", Operation: "Source", Column: "b", Terminal: true})
	after.Edges[1] = ColumnLineageGraphEdge{From: "branch", To: "leaf-b", SourceInputIndex: 1}
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(diff.AffectedOutputs, []string{"first"}) {
		t.Fatalf("affected outputs = %#v, want only [first]", diff.AffectedOutputs)
	}
}
