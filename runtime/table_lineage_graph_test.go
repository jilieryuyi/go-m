package runtime

import (
	"reflect"
	"strings"
	"testing"
)

func lineageRenamePrefix(prefix string) Value {
	return FunctionValue(&NativeFunction{
		Name:"LineageRename",
		Parameters:[]NativeParameter{{Name:"name"}},
		Implementation:func(args []Value)(Value,error){
			name,_:=args[0].Text()
			return TextValue(prefix+name),nil
		},
	})
}

func TestTraceColumnLineageGraphExpandsAggregateAcrossJoinAndRename(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"left_id"},{Name:"region"},{Name:"amount"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"},{Name:"tax"}}, nil)
	if err != nil { t.Fatal(err) }
	leftValue, err := tableTransformColumnNames([]Value{TableValue(left),lineageRenamePrefix("l_")},NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rightValue, err := tableTransformColumnNames([]Value{TableValue(right),lineageRenamePrefix("r_")},NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	leftRenamed,_ := leftValue.Table()
	rightRenamed,_ := rightValue.Table()
	joined, err := leftRenamed.JoinLazy(rightRenamed,[]string{"l_left_id"},[]string{"r_right_id"},JoinKindInner)
	if err != nil { t.Fatal(err) }
	aggregation := declaredCountAggregation()
	aggregation.InputColumns = []string{"l_amount","r_tax"}
	grouped, err := joined.GroupLazy([]string{"l_region"},[]TableAggregation{aggregation},GroupKindGlobal)
	if err != nil { t.Fatal(err) }

	graph, err := grouped.TraceColumnLineageGraph("total")
	if err != nil { t.Fatal(err) }
	if len(graph.Nodes) != 7 {
		t.Fatalf("graph nodes = %d, want 7: %#v",len(graph.Nodes),graph.Nodes)
	}
	if len(graph.Edges) != 6 {
		t.Fatalf("graph edges = %d, want 6: %#v",len(graph.Edges),graph.Edges)
	}
	operations := make(map[string]int)
	columns := make(map[string]int)
	for _, node := range graph.Nodes { operations[node.Operation]++; columns[node.Column]++ }
	if operations["Group"] != 1 || operations["Join"] != 2 || operations["TransformColumnNames"] != 2 {
		t.Fatalf("graph did not recursively cross expected operators: %#v",operations)
	}
	if columns["amount"] != 1 || columns["tax"] != 1 {
		t.Fatalf("graph did not reach both physical source fields: %#v",columns)
	}
	if !strings.Contains(graph.String(),"n0::total->n0.0::l_amount") {
		t.Fatalf("unexpected deterministic graph string: %s",graph.String())
	}
}

func TestTraceColumnLineageGraphReportsNestedSourcePath(t *testing.T) {
	payload := mustRecord(t,RecordField{Name:"name",Value:TextValue("Ada")})
	source, err := NewTable([]TableColumn{{Name:"payload"}},[]Value{
		mustRecord(t,RecordField{Name:"payload",Value:payload}),
	})
	if err != nil { t.Fatal(err) }
	value, err := tableExpandRecordColumn([]Value{TableValue(source),TextValue("payload"),ListValue(TextValue("name")),ListValue(TextValue("display_name"))},NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded,_ := value.Table()
	graph, err := expanded.TraceColumnLineageGraph("display_name")
	if err != nil { t.Fatal(err) }
	if len(graph.Nodes)!=2 || len(graph.Edges)!=1 {
		t.Fatalf("nested graph shape = %#v",graph)
	}
	if len(graph.Nodes[0].SourcePath)!=1 || graph.Nodes[0].SourcePath[0]!="name" {
		t.Fatalf("nested path missing from graph node: %#v",graph.Nodes[0])
	}
}

func TestTraceColumnLineageGraphRejectsAmbiguousLegacyInput(t *testing.T) {
	left := &Table{columns:[]TableColumn{{Name:"id"}}}
	right := &Table{columns:[]TableColumn{{Name:"id"}}}
	joined := &Table{columns:[]TableColumn{{Name:"id"}},planOperation:"LegacyJoin",planSources:[]*Table{left,right}}
	if _,err:=joined.TraceColumnLineageGraph("id");err==nil || !strings.Contains(err.Error(),"ambiguous") {
		t.Fatalf("expected ambiguity error, got %v",err)
	}
}

func TestTraceTableLineageReturnsSchemaOrderedGraphs(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"},{Name:"label"}},nil)
	if err != nil { t.Fatal(err) }
	graphs, err := source.TraceTableLineage()
	if err != nil { t.Fatal(err) }
	if len(graphs)!=2 || graphs[0].OutputName!="id" || graphs[1].OutputName!="label" {
		t.Fatalf("whole-table lineage graphs = %#v",graphs)
	}
	if len(graphs[0].Nodes)!=1 || !graphs[0].Nodes[0].Terminal {
		t.Fatalf("source column should be a terminal node: %#v",graphs[0])
	}
}

func TestTraceTableLineageMarksSynthesizedColumnsUnresolved(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing"}, MissingField.UseNull)`)
	table, ok := value.Table()
	if !ok { t.Fatal("expected table") }
	graphs, err := table.TraceTableLineage()
	if err != nil { t.Fatal(err) }
	if len(graphs)!=1 || len(graphs[0].Nodes)!=1 {
		t.Fatalf("synthesized column graph = %#v",graphs)
	}
	if graphs[0].Nodes[0].Terminal || !graphs[0].Nodes[0].Unresolved {
		t.Fatalf("synthesized column must not be presented as a physical source: %#v",graphs[0].Nodes[0])
	}
}

func TestColumnLineageGraphPreservesMultiInputNestedSourcePaths(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"payload"}}, nil)
	if err != nil { t.Fatal(err) }
	output, err := NewTable([]TableColumn{{Name:"out"}}, nil)
	if err != nil { t.Fatal(err) }
	output.planOperation = "MultiInputProjection"
	output.planSources = []*Table{source}
	output.columnLineage = []ColumnLineage{{OutputName:"out", Sources:[]ColumnLineageSource{{
		InputIndex:0, ColumnName:"payload", Path:[]string{"nested", "value"},
	}}}}
	graph, err := output.TraceColumnLineageGraph("out")
	if err != nil { t.Fatalf("trace graph: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("graph invalid: %v", err) }
	if len(graph.Edges) != 1 || strings.Join(graph.Edges[0].SourcePath, ".") != "nested.value" {
		t.Fatalf("graph edges = %#v, want nested source path", graph.Edges)
	}
	tableGraph, err := output.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace table graph: %v", err) }
	var terminalID string
	for _, node := range tableGraph.Nodes { if node.Terminal && node.Column == "payload" { terminalID = node.PlanNodeID } }
	if terminalID == "" { t.Fatalf("terminal payload node missing: %#v", tableGraph.Nodes) }
	impacts, err := output.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID:terminalID, SourceName:"payload", InputPath:[]int{0},
		SourcePath:[]string{"nested","value"},
	})
	if err != nil { t.Fatalf("trace nested source path: %v", err) }
	if len(impacts) != 1 || strings.Join(impacts[0].SourcePath, ".") != "nested.value" {
		t.Fatalf("nested source impact paths = %#v", impacts)
	}
	plan := output.Plan()
	plan.ColumnLineage[0].Sources[0].Path[0] = "mutated"
	if got := output.Plan().ColumnLineage[0].Sources[0].Path[0]; got != "nested" {
		t.Fatalf("Plan did not deep-copy nested source path: got %q", got)
	}
}


func TestTableLineageImpactPathsPreserveParallelInputBranches(t *testing.T) {
 source, err := NewTable([]TableColumn{{Name:"value"}}, nil)
 if err != nil { t.Fatal(err) }
 output, err := NewTable([]TableColumn{{Name:"out"}}, nil)
 if err != nil { t.Fatal(err) }
 output.planOperation = "DuplicateInputProjection"
 output.planSources = []*Table{source, source}
 output.columnLineage = []ColumnLineage{{OutputName:"out", Sources:[]ColumnLineageSource{
  {InputIndex:0, ColumnName:"value"},
  {InputIndex:1, ColumnName:"value"},
 }}}
 graph, err := output.TraceTableLineageGraph()
 if err != nil { t.Fatalf("trace graph with shared input: %v", err) }
 if err := graph.Validate(); err != nil { t.Fatalf("parallel-edge graph invalid: %v", err) }
 // Each input branch produces its own terminal vertex, so every route has a
 // distinct exact source identity. The query selects one source, so both are
 // traced separately.
 var terminals []ColumnLineageGraphNode
 for _, node := range graph.Nodes {
  if node.Terminal && node.Column == "value" { terminals = append(terminals, node) }
 }
 if len(terminals) != 2 { t.Fatalf("terminal sources missing: %#v", graph.Nodes) }
 var impacts []TableColumnImpact
 for _, terminal := range terminals {
  routed, err := output.TraceColumnImpactPaths(TableColumnImpactQuery{PlanNodeID:terminal.PlanNodeID, SourceName:"value"})
  if err != nil { t.Fatalf("trace parallel input paths: %v", err) }
  if len(routed) != 1 { t.Fatalf("source %q routes=%#v, want one", terminal.PlanNodeID, routed) }
  impacts = append(impacts, routed...)
 }
 if len(impacts) != 2 { t.Fatalf("impact paths=%#v, want two paths", impacts) }
 if !reflect.DeepEqual(impacts[0].InputPath, []int{0}) || !reflect.DeepEqual(impacts[1].InputPath, []int{1}) {
  t.Fatalf("input paths=%#v, want [0] and [1]", impacts)
 }
}


func TestTableLineageImpactPathsRejectNegativeInputFilter(t *testing.T) {
 source, err := NewTable([]TableColumn{{Name:"value"}}, nil)
 if err != nil { t.Fatal(err) }
 _, err = source.TraceColumnImpactPaths(TableColumnImpactQuery{
  PlanNodeID:"source", SourceName:"value", InputPath:[]int{-1},
 })
 if err == nil || !strings.Contains(err.Error(), "negative input index") {
  t.Fatalf("expected negative input index error, got %v", err)
 }
}

func TestTraceColumnLineageGraphDoesNotCollapseDistinctNestedSelectors(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"nested"}}, nil)
	if err != nil { t.Fatal(err) }
	output, err := NewTable([]TableColumn{{Name:"joined"}}, nil)
	if err != nil { t.Fatal(err) }
	output.planOperation = "NestedProjection"
	output.planSources = []*Table{source}
	output.columnLineage = []ColumnLineage{{OutputName:"joined", Sources:[]ColumnLineageSource{
		{InputIndex:0, ColumnName:"nested", Path:[]string{"key"}},
		{InputIndex:0, ColumnName:"nested", Path:[]string{"payload", "value"}},
	}}}

	graph, err := output.TraceColumnLineageGraph("joined")
	if err != nil { t.Fatalf("trace graph: %v", err) }
	if len(graph.Nodes) != 2 || len(graph.Edges) != 2 {
		t.Fatalf("graph shape = %#v", graph)
	}
	if len(graph.Nodes[0].SourcePath) != 0 {
		t.Fatalf("node-level path must be empty when outgoing selectors differ: %#v", graph.Nodes[0])
	}
	want := [][]string{{"key"}, {"payload", "value"}}
	for i := range want {
		if !sameLineagePathSegments(graph.Edges[i].SourcePath, want[i]) {
			t.Fatalf("edge[%d] path = %#v, want %#v", i, graph.Edges[i].SourcePath, want[i])
		}
	}
}



func TestTraceColumnLineageGraphEnforcesDepthAndNodeLimits(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "left_value"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "right_value"}}, nil)
	if err != nil { t.Fatal(err) }
	output, err := NewTable([]TableColumn{{Name: "out"}}, nil)
	if err != nil { t.Fatal(err) }
	output.planOperation = "BoundedMultiInputProjection"
	output.planSources = []*Table{left, right}
	output.columnLineage = []ColumnLineage{{OutputName: "out", Sources: []ColumnLineageSource{
		{InputIndex: 0, ColumnName: "left_value"},
		{InputIndex: 1, ColumnName: "right_value"},
	}}}

	if _, err := output.TraceColumnLineageGraphWithOptions("out", LineageTraceOptions{MaxDepth: 1, MaxNodes: 3}); err == nil || !strings.Contains(err.Error(), "maximum depth") {
		t.Fatalf("depth-limited trace error = %v; want maximum depth error", err)
	}
	if _, err := output.TraceColumnLineageGraphWithOptions("out", LineageTraceOptions{MaxDepth: 2, MaxNodes: 2}); err == nil || !strings.Contains(err.Error(), "maximum node count") {
		t.Fatalf("node-limited trace error = %v; want maximum node count error", err)
	}
	graph, err := output.TraceColumnLineageGraphWithOptions("out", LineageTraceOptions{MaxDepth: 2, MaxNodes: 3})
	if err != nil { t.Fatalf("trace at exact limits: %v", err) }
	if len(graph.Nodes) != 3 || len(graph.Edges) != 2 {
		t.Fatalf("exact-limit graph nodes=%d edges=%d; want 3 and 2", len(graph.Nodes), len(graph.Edges))
	}
	if err := graph.Validate(); err != nil { t.Fatalf("exact-limit graph invalid: %v", err) }
}

func TestTraceColumnLineageGraphRejectsNonPositiveLimits(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil { t.Fatal(err) }
	for _, limits := range []LineageTraceOptions{
		{},
		{MaxDepth: 1},
		{MaxNodes: 1},
		{MaxDepth: -1, MaxNodes: 1},
		{MaxDepth: 1, MaxNodes: -1},
	} {
		if _, err := table.TraceColumnLineageGraphWithOptions("id", limits); err == nil || !strings.Contains(err.Error(), "limits must be positive") {
			t.Fatalf("limits %#v error = %v; want positive-limits error", limits, err)
		}
	}
}


func TestTraceColumnLineageGraphPreservesValidSourcesWhenOneBranchIsStale(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "left_value"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "right_value"}}, nil)
	if err != nil { t.Fatal(err) }

	// The left input carries the legacy source identity, while the right
	// mapping intentionally names a column that its input no longer exposes.
	left.columnLineage = []ColumnLineage{{
		OutputName: "left_value", SourceName: "legacy_source",
	}}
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

	graph, err := output.TraceColumnLineageGraph("out")
	if err != nil { t.Fatalf("trace partially stale multi-input mapping: %v", err) }
	if len(graph.Edges) != 1 || graph.Edges[0].SourceInputIndex != 0 || graph.Edges[0].To != "n0.0::left_value" {
		t.Fatalf("valid dependency was not preserved: %#v", graph.Edges)
	}
	if len(graph.Nodes) == 0 || !graph.Nodes[0].Unresolved {
		t.Fatalf("stale branch must mark output unresolved without discarding valid edges: %#v", graph.Nodes)
	}
	if err := graph.Validate(); err != nil { t.Fatalf("partially resolved graph invalid: %v", err) }
}
