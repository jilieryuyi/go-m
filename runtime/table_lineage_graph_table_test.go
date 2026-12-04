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
