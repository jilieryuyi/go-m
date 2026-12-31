package runtime

import (
	"context"
	"reflect"
	"testing"
)

func TestTableLineageGraphIndexBatchSourceImpactQueries(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "sales", NodeID: "sales-out"},
			{OutputName: "margin", NodeID: "margin-out"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "sales-out", PlanNodeID: "p2", Operation: "Project", Column: "sales"},
			{ID: "margin-out", PlanNodeID: "p2", Operation: "Project", Column: "margin"},
			{ID: "left-amount", PlanNodeID: "left", Operation: "LeftSource", Column: "amount", Terminal: true},
			{ID: "right-amount", PlanNodeID: "right", Operation: "RightSource", Column: "amount", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "sales-out", To: "left-amount", SourceInputIndex: 0},
			{From: "margin-out", To: "left-amount", SourceInputIndex: 0},
			{From: "margin-out", To: "right-amount", SourceInputIndex: 1},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.OutputsDependingOnSources([]TableColumnDependencySource{
		{PlanNodeID: "right", ColumnName: "amount"},
		{PlanNodeID: "left", ColumnName: "amount"},
		{PlanNodeID: "missing", ColumnName: "amount"},
		{PlanNodeID: "right", ColumnName: "amount"},
	})
	if err != nil { t.Fatalf("batch query: %v", err) }
	if len(got) != 3 { t.Fatalf("batch results = %#v, want duplicate selector removed", got) }
	want := []TableLineageSourceImpact{
		{PlanNodeID: "right", ColumnName: "amount", OutputNames: []string{"margin"}},
		{PlanNodeID: "left", ColumnName: "amount", OutputNames: []string{"sales", "margin"}},
		{PlanNodeID: "missing", ColumnName: "amount", OutputNames: []string{}},
	}
	if !reflect.DeepEqual(got, want) { t.Fatalf("batch results = %#v, want %#v", got, want) }
}

func TestTableLineageGraphIndexBatchSourceImpactValidatesSelectors(t *testing.T) {
	index, err := NewTableLineageGraphIndex(TableLineageGraph{})
	if err != nil { t.Fatalf("create empty index: %v", err) }
	if got, err := index.OutputsDependingOnSources(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty selectors = %#v, %v", got, err)
	}
	if _, err := index.OutputsDependingOnSources([]TableColumnDependencySource{{ColumnName: "amount"}}); err == nil {
		t.Fatal("expected empty plan node ID to fail")
	}
	var nilIndex *TableLineageGraphIndex
	if _, err := nilIndex.OutputsDependingOnSources([]TableColumnDependencySource{{PlanNodeID: "p0", ColumnName: "amount"}}); err == nil {
		t.Fatal("expected nil index to fail")
	}
}


func TestTableLineageGraphIndexBatchSourceImpactHonorsContext(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p1", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	selectors := []TableColumnDependencySource{{PlanNodeID: "p0", ColumnName: "value"}}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.OutputsDependingOnSourcesWithContext(cancelled, selectors); err != context.Canceled {
		t.Fatalf("pre-cancelled batch query error = %v, want context.Canceled", err)
	}
	if _, err := index.OutputsDependingOnSourcesWithContext(nil, selectors); err == nil {
		t.Fatal("nil context should be rejected")
	}

	progressiveContext, cancelProgressive := context.WithCancel(context.Background())
	progressive := &cancelAfterErrContext{
		Context:  progressiveContext,
		cancel:   cancelProgressive,
		cancelAt: 5,
	}
	if _, err := index.OutputsDependingOnSourcesWithContext(progressive, selectors); err != context.Canceled {
		t.Fatalf("in-propagation cancellation error = %v, want context.Canceled", err)
	}

	got, err := index.OutputsDependingOnSourcesWithContext(context.Background(), selectors)
	if err != nil {
		t.Fatalf("live-context batch query: %v", err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0].OutputNames, []string{"out"}) {
		t.Fatalf("unexpected live-context batch result: %#v", got)
	}
}
