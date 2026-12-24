package runtime

import (
 "encoding/json"
 "reflect"
 "strings"
 "testing"
)

func TestTraceTableLineageGraphAndDependencyMatrix(t *testing.T) {
 source,err:=NewTable([]TableColumn{{Name:"id"},{Name:"amount"},{Name:"label"}},nil);if err!=nil{t.Fatal(err)}
 value,err:=tableSelectColumns([]Value{TableValue(source),ListValue(TextValue("amount"),TextValue("id"))},NewEvaluationContext());if err!=nil{t.Fatal(err)};projected,_:=value.Table()
 graph,err:=projected.TraceTableLineageGraph();if err!=nil{t.Fatal(err)};if err:=graph.Validate();err!=nil{t.Fatal(err)}
 if len(graph.Roots)!=2||graph.Roots[0].OutputName!="amount"||graph.Roots[1].OutputName!="id"{t.Fatalf("roots=%#v",graph.Roots)}
 if len(graph.Nodes)!=4{t.Fatalf("expected four de-duplicated nodes, got %d: %#v",len(graph.Nodes),graph.Nodes)}
 matrix:=graph.DependencyMatrix();if len(matrix)!=2||!reflect.DeepEqual(matrix[0].SourceColumns,[]string{"amount"})||!reflect.DeepEqual(matrix[1].SourceColumns,[]string{"id"}){t.Fatalf("matrix=%#v",matrix)}
}

func TestExplainWithLineageIncludesDependencyMatrix(t *testing.T) {
 source,err:=NewTable([]TableColumn{{Name:"value"}},nil);if err!=nil{t.Fatal(err)};explanation,err:=source.ExplainWithLineage();if err!=nil{t.Fatal(err)};if !strings.Contains(explanation,"Field lineage:")||!strings.Contains(explanation,"value <- value"){t.Fatalf("explanation=%s",explanation)}
}


func TestTableLineageGraphUsesSharedTraversalLimits(t *testing.T) {
 source, err := NewTable([]TableColumn{{Name:"a"},{Name:"b"}}, nil)
 if err != nil { t.Fatal(err) }
 projectedValue, err := tableSelectColumns([]Value{TableValue(source), ListValue(TextValue("a"),TextValue("b"))}, NewEvaluationContext())
 if err != nil { t.Fatal(err) }
 projected, _ := projectedValue.Table()
 graph, err := projected.TraceTableLineageGraphWithOptions(LineageTraceOptions{MaxDepth:2,MaxNodes:3})
 if err == nil || !strings.Contains(err.Error(),"maximum node count") { t.Fatalf("expected shared graph node limit, got %v",err) }
 graph, err = projected.TraceTableLineageGraphWithOptions(LineageTraceOptions{MaxDepth:2,MaxNodes:4})
 if err != nil { t.Fatal(err) }
 if len(graph.Nodes)!=4 { t.Fatalf("shared graph nodes=%d, want 4",len(graph.Nodes)) }
}

func TestTableColumnImpactReportReturnsConcreteSourcePaths(t *testing.T) {
 left, err := NewTable([]TableColumn{{Name:"id"},{Name:"amount"}},nil)
 if err != nil { t.Fatal(err) }
 right, err := NewTable([]TableColumn{{Name:"key"},{Name:"tax"}},nil)
 if err != nil { t.Fatal(err) }
 joined, err := left.JoinLazy(right,[]string{"id"},[]string{"key"},JoinKindInner)
 if err != nil { t.Fatal(err) }
 grouped, err := joined.GroupLazy([]string{"id"},[]TableAggregation{declaredCountAggregation()},GroupKindGlobal)
 if err != nil { t.Fatal(err) }
 projectedValue, err := tableSelectColumns([]Value{TableValue(grouped),ListValue(TextValue("total"))},NewEvaluationContext())
 if err != nil { t.Fatal(err) }
 projected, _ := projectedValue.Table()
 graph, err := projected.TraceTableLineageGraph()
 if err != nil { t.Fatal(err) }
 matrix := graph.DependencyMatrix()
 if len(matrix) != 1 { t.Fatalf("dependency matrix rows=%#v", matrix) }
 if !reflect.DeepEqual(matrix[0].SourceColumns, []string{"amount","tax"}) {
  t.Fatalf("dependency source order=%#v, want plan/schema discovery order [amount tax]", matrix[0].SourceColumns)
 }
 if len(matrix[0].SourceReferences) != 2 {
  t.Fatalf("qualified dependency sources=%#v, want amount and tax", matrix[0].SourceReferences)
 }
 for _, source := range matrix[0].SourceReferences {
  if source.NodeID == "" || source.PlanNodeID == "" || source.Operation == "" {
   t.Fatalf("dependency source lacks stable identity: %#v", source)
  }
 }
 impacts, err := projected.TraceColumnImpactReport([]string{"amount","tax","amount"})
 if err != nil { t.Fatal(err) }
 if len(impacts)!=2 { t.Fatalf("impacts=%#v",impacts) }
 if impacts[0].OutputName!="total" || impacts[0].SourceName!="amount" || impacts[1].SourceName!="tax" { t.Fatalf("impact ordering=%#v",impacts) }
 if impacts[0].SourcePlanNodeID == "" || impacts[1].SourcePlanNodeID == "" ||
  impacts[0].SourceOperation == "" || impacts[1].SourceOperation == "" {
  t.Fatalf("impact report omitted qualified source identity: %#v", impacts)
 }
 for _, impact := range impacts {
  if len(impact.Path)<3 || impact.Path[0].Column!="total" || !impact.Path[len(impact.Path)-1].Terminal { t.Fatalf("invalid impact path=%#v",impact.Path) }
 }
}


func TestTableLineageGraphValidateRejectsRootColumnMismatch(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "expected", NodeID: "n0::actual"}},
		Nodes: []ColumnLineageGraphNode{{ID: "n0::actual", PlanNodeID: "n0", Operation: "Source", Column: "actual", Terminal: true}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "points to column") {
		t.Fatalf("expected root/column mismatch error, got %v", err)
	}
}

func TestTableLineageGraphValidateRejectsUnreachableNodes(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "a", NodeID: "n0::a"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "n0::a", PlanNodeID: "n0", Operation: "Source", Column: "a", Terminal: true},
			{ID: "n1::orphan", PlanNodeID: "n1", Operation: "Source", Column: "orphan", Terminal: true},
		},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "unreachable node") {
		t.Fatalf("expected unreachable node error, got %v", err)
	}
}

func TestTableLineageGraphValidateRejectsNegativeInputIndex(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0::out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "n0::out", PlanNodeID: "n0", Operation: "Project", Column: "out"},
			{ID: "n1::in", PlanNodeID: "n1", Operation: "Source", Column: "in", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "n0::out", To: "n1::in", SourceInputIndex: -1}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "negative source input index") {
		t.Fatalf("expected negative input index error, got %v", err)
	}
}

func TestTableLineageGraphValidateRejectsDuplicateOutputRoots(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "a", NodeID: "n0::a"},
			{OutputName: "a", NodeID: "n0::a"},
		},
		Nodes: []ColumnLineageGraphNode{{ID: "n0::a", PlanNodeID: "n0", Operation: "Source", Column: "a", Terminal: true}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate output") {
		t.Fatalf("expected duplicate output error, got %v", err)
	}
}


func TestTableLineageGraphJSONRoundTripPreservesQualifiedPaths(t *testing.T) {
 source, err := NewTable([]TableColumn{{Name:"payload"}}, nil)
 if err != nil { t.Fatal(err) }
 output, err := NewTable([]TableColumn{{Name:"out"}}, nil)
 if err != nil { t.Fatal(err) }
 output.planOperation = "Projection"
 output.planSources = []*Table{source}
 output.columnLineage = []ColumnLineage{{OutputName:"out", Sources:[]ColumnLineageSource{{
  InputIndex:0, ColumnName:"payload", Path:[]string{"nested","value"},
 }}}}
 graph, err := output.TraceTableLineageGraph()
 if err != nil { t.Fatal(err) }
 encoded, err := json.Marshal(graph)
 if err != nil { t.Fatalf("marshal lineage graph: %v", err) }
 var decoded TableLineageGraph
 if err := json.Unmarshal(encoded, &decoded); err != nil { t.Fatalf("unmarshal lineage graph: %v", err) }
 if err := decoded.Validate(); err != nil { t.Fatalf("round-tripped graph invalid: %v", err) }
 if !reflect.DeepEqual(decoded, graph) {
  t.Fatalf("lineage graph changed after JSON round trip\n got: %#v\nwant: %#v", decoded, graph)
 }
}


func TestTableLineageGraphIndexIsReusableAndDetached(t *testing.T) {
 graph:=TableLineageGraph{
  Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"out-id"}},
  Nodes:[]ColumnLineageGraphNode{
   {ID:"out-id",PlanNodeID:"p2",Operation:"Select",Column:"out"},
   {ID:"mid-id",PlanNodeID:"p1",Operation:"Transform",Column:"mid"},
   {ID:"src-id",PlanNodeID:"p0",Operation:"Source",Column:"source",Terminal:true},
  },
  Edges:[]ColumnLineageGraphEdge{
   {From:"out-id",To:"mid-id",SourceInputIndex:0},
   {From:"mid-id",To:"src-id",SourceInputIndex:1,SourcePath:[]string{"nested","value"}},
  },
 }
 index,err:=NewTableLineageGraphIndex(graph)
 if err!=nil { t.Fatalf("create graph index: %v",err) }
 graph.Nodes[0].Operation="mutated"
 graph.Edges[1].SourcePath[0]="mutated"
 if node,ok:=index.Node("out-id"); !ok || node.Operation!="Select" { t.Fatalf("index changed with input graph: %#v, %v",node,ok) }
 upstream:=index.Upstream("out-id")
 if len(upstream)!=2 || upstream[0].ID!="mid-id" || upstream[1].ID!="src-id" { t.Fatalf("upstream=%#v",upstream) }
 downstream:=index.Downstream("src-id")
 if len(downstream)!=2 || downstream[0].ID!="out-id" || downstream[1].ID!="mid-id" { t.Fatalf("downstream=%#v",downstream) }
 path,ok:=index.FindPath("out-id","src-id")
 if !ok || len(path)!=3 { t.Fatalf("path=%#v, found=%v",path,ok) }
 if got:=index.OutputsDependingOnSource("p0","source"); !reflect.DeepEqual(got,[]string{"out"}) { t.Fatalf("dependent outputs=%#v",got) }
 snapshot:=index.Graph()
 snapshot.Nodes[0].Operation="mutated snapshot"
 if node,_:=index.Node("out-id"); node.Operation!="Select" { t.Fatalf("returned snapshot mutated index: %#v",node) }
}

func TestDiffTableLineageGraphsReportsStructuralChanges(t *testing.T) {
 before:=TableLineageGraph{
  Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"out"}},
  Nodes:[]ColumnLineageGraphNode{
   {ID:"out",PlanNodeID:"p1",Operation:"Select",Column:"out"},
   {ID:"old",PlanNodeID:"p0",Operation:"Source",Column:"old",Terminal:true},
  },
  Edges:[]ColumnLineageGraphEdge{{From:"out",To:"old",SourceInputIndex:0}},
 }
 after:=TableLineageGraph{
  Roots:[]TableLineageRoot{{OutputName:"out",NodeID:"out"}},
  Nodes:[]ColumnLineageGraphNode{
   {ID:"out",PlanNodeID:"p1",Operation:"Rename",Column:"out"},
   {ID:"new",PlanNodeID:"p0",Operation:"Source",Column:"new",Terminal:true},
  },
  Edges:[]ColumnLineageGraphEdge{{From:"out",To:"new",SourceInputIndex:1,SourcePath:[]string{"record","new"}}},
 }
 diff,err:=DiffTableLineageGraphs(before,after)
 if err!=nil { t.Fatalf("diff graphs: %v",err) }
 if len(diff.ChangedNodes)!=1 || diff.ChangedNodes[0].Before.Operation!="Select" || diff.ChangedNodes[0].After.Operation!="Rename" { t.Fatalf("changed nodes=%#v",diff.ChangedNodes) }
 if len(diff.AddedNodes)!=1 || diff.AddedNodes[0].ID!="new" { t.Fatalf("added nodes=%#v",diff.AddedNodes) }
 if len(diff.RemovedNodes)!=1 || diff.RemovedNodes[0].ID!="old" { t.Fatalf("removed nodes=%#v",diff.RemovedNodes) }
 if len(diff.AddedEdges)!=1 || diff.AddedEdges[0].To!="new" { t.Fatalf("added edges=%#v",diff.AddedEdges) }
 if len(diff.RemovedEdges)!=1 || diff.RemovedEdges[0].To!="old" { t.Fatalf("removed edges=%#v",diff.RemovedEdges) }
}


func TestTableColumnImpactReportPreservesDistinctRoutesToSharedSource(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"result", NodeID:"out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"out", PlanNodeID:"p2", Operation:"Join", Column:"result"},
			{ID:"left", PlanNodeID:"p1", Operation:"Project", Column:"left_value"},
			{ID:"right", PlanNodeID:"p1", Operation:"Project", Column:"right_value"},
			{ID:"source", PlanNodeID:"source-plan", Operation:"Source", Column:"value", Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From:"out", To:"left", SourceInputIndex:0, SourcePath:[]string{"left_record"}},
			{From:"out", To:"right", SourceInputIndex:1, SourcePath:[]string{"right_record"}},
			{From:"left", To:"source", SourceInputIndex:0, SourcePath:[]string{"value"}},
			{From:"right", To:"source", SourceInputIndex:0, SourcePath:[]string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	// Exercise the same reporting kernel used by the Table convenience APIs.
	got, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{PlanNodeID:"source-plan", SourceName:"value"})
	if err != nil { t.Fatal(err) }
	if len(got) != 2 { t.Fatalf("path-aware query returned %d routes, want 2", len(got)) }
	want := [][]string{{"left_record", "value"}, {"right_record", "value"}}
	for i := range want {
		if !reflect.DeepEqual(got[i].SourcePath, want[i]) {
			t.Fatalf("route %d source path = %#v, want %#v", i, got[i].SourcePath, want[i])
		}
	}
}


func TestTableColumnImpactReportIncludesSameNamedColumnsFromDifferentInputs(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"value"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"value"}}, nil)
	if err != nil { t.Fatal(err) }
	joined := &Table{
		columns: []TableColumn{{Name:"result"}},
		planOperation: "Join",
		planSources: []*Table{left, right},
		columnLineage: []ColumnLineage{{
			OutputName:"result",
			Sources: []ColumnLineageSource{
				{InputIndex:0, ColumnName:"value"},
				{InputIndex:1, ColumnName:"value"},
			},
		}},
	}
	impacts, err := joined.TraceColumnImpactReport([]string{"value"})
	if err != nil { t.Fatal(err) }
	if len(impacts) != 2 {
		t.Fatalf("got %d impacts for same-named fields from two inputs, want 2: %#v", len(impacts), impacts)
	}
	if impacts[0].SourcePlanNodeID == impacts[1].SourcePlanNodeID {
		t.Fatalf("same-named source fields lost their distinct plan identities: %#v", impacts)
	}
	qualified, err := joined.TraceColumnImpactReportBySource(impacts[1].SourcePlanNodeID, "value")
	if err != nil { t.Fatal(err) }
	if len(qualified) != 1 || qualified[0].SourcePlanNodeID != impacts[1].SourcePlanNodeID {
		t.Fatalf("qualified impact report = %#v", qualified)
	}
}


func TestTableLineageGraphValidateRejectsEmptyRootFields(t *testing.T) {
	for _, root := range []TableLineageRoot{
		{OutputName: "", NodeID: "n0"},
		{OutputName: "out", NodeID: ""},
	} {
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{root},
			Nodes: []ColumnLineageGraphNode{{
				ID: "n0", PlanNodeID: "p0", Operation: "Source",
				Column: "out", Terminal: true,
			}},
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "empty root") {
			t.Errorf("root %#v: expected empty-root error, got %v", root, err)
		}
	}
}

func TestTableLineageGraphValidateRejectsUnknownRootNode(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "missing"}},
		Nodes: []ColumnLineageGraphNode{{
			ID: "n0", PlanNodeID: "p0", Operation: "Source",
			Column: "out", Terminal: true,
		}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "unknown node") {
		t.Fatalf("expected unknown root node error, got %v", err)
	}
}


func TestTableLineageGraphValidateRejectsConflictingNodeStates(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{{
			ID: "out", PlanNodeID: "p0", Operation: "Source",
			Column: "out", Terminal: true, Unresolved: true,
		}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "both terminal and unresolved") {
		t.Fatalf("expected conflicting node-state error, got %v", err)
	}
}

func TestTableLineageGraphValidateRejectsTerminalOutgoingEdges(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Source", Column: "out", Terminal: true},
			{ID: "child", PlanNodeID: "p0", Operation: "Source", Column: "child", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "child", SourceInputIndex: 0}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "terminal node") {
		t.Fatalf("expected terminal outgoing-edge error, got %v", err)
	}
}

func TestTableLineageGraphValidateAllowsResolvedEdgesOnPartiallyUnresolvedNodes(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "out", Unresolved: true},
			{ID: "child", PlanNodeID: "p0", Operation: "Source", Column: "child", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "child", SourceInputIndex: 0}},
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("partially resolved graph with a valid dependency is valid: %v", err)
	}
	dependencies := graph.DependencyMatrix()
	if len(dependencies) != 1 || !dependencies[0].Unresolved ||
		len(dependencies[0].SourceReferences) != 1 ||
		dependencies[0].SourceReferences[0].ColumnName != "child" {
		t.Fatalf("partial dependency summary lost its resolved source or unresolved state: %#v", dependencies)
	}
}


func TestTableLineageGraphValidateRejectsEmptySourcePathSegment(t *testing.T) {
	baseGraph := func() TableLineageGraph {
		return TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
			Nodes: []ColumnLineageGraphNode{
				{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "out"},
				{ID: "child", PlanNodeID: "p0", Operation: "Source", Column: "child", Terminal: true},
			},
			Edges: []ColumnLineageGraphEdge{{From: "out", To: "child", SourceInputIndex: 0}},
		}
	}

	invalidPaths := []struct {
		name string
		path []string
	}{
		{name: "leading", path: []string{"", "nested"}},
		{name: "middle", path: []string{"outer", "", "inner"}},
		{name: "trailing", path: []string{"nested", ""}},
	}
	for _, testCase := range invalidPaths {
		t.Run("node path/"+testCase.name, func(t *testing.T) {
			graph := baseGraph()
			graph.Nodes[0].SourcePath = testCase.path
			if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "empty source-path segment") {
				t.Fatalf("expected empty node source-path segment error, got %v", err)
			}
		})
		t.Run("edge path/"+testCase.name, func(t *testing.T) {
			graph := baseGraph()
			graph.Edges[0].SourcePath = testCase.path
			if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "empty source-path segment") {
				t.Fatalf("expected empty edge source-path segment error, got %v", err)
			}
		})
	}

	t.Run("empty paths remain valid", func(t *testing.T) {
		for _, path := range [][]string{nil, {}} {
			graph := baseGraph()
			graph.Nodes[0].SourcePath = path
			graph.Edges[0].SourcePath = path
			if err := graph.Validate(); err != nil {
				t.Fatalf("empty source paths must remain valid: %v", err)
			}
		}
	})
}

// TestTraceTableLineageGraphPreservesValidSourcesWhenOneBranchIsStale
// keeps valid multi-input provenance while marking the output incomplete.
func TestTraceTableLineageGraphPreservesValidSourcesWhenOneBranchIsStale(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "left_value"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "right_value"}}, nil)
	if err != nil { t.Fatal(err) }
	left.columnLineage = []ColumnLineage{{OutputName: "left_value", SourceName: "legacy_source"}}

	output, err := NewTable([]TableColumn{{Name: "out"}}, nil)
	if err != nil { t.Fatal(err) }
	output.planOperation = "PartiallyStaleMultiInputProjection"
	output.planSources = []*Table{left, right}
	output.columnLineage = []ColumnLineage{{
		OutputName: "out",
		SourceName: "legacy_source",
		Sources: []ColumnLineageSource{
			{InputIndex: 0, ColumnName: "left_value"},
			{InputIndex: 1, ColumnName: "missing_right_value"},
		},
	}}

	graph, err := output.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace partially stale multi-input graph: %v", err) }
	if len(graph.Edges) != 1 || graph.Edges[0].SourceInputIndex != 0 ||
		graph.Edges[0].To != "n0.0::left_value" {
		t.Fatalf("valid dependency was discarded: %#v", graph.Edges)
	}
	if len(graph.Nodes) == 0 || !graph.Nodes[0].Unresolved {
		t.Fatalf("stale branch must mark the output unresolved: %#v", graph.Nodes)
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("partially resolved table graph is invalid: %v", err)
	}
}

