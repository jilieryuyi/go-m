package runtime

import (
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
