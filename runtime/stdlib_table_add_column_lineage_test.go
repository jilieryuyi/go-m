package runtime

import "testing"

func TestStandardLibraryAddColumnExposesPassThroughAndUnresolvedLineage(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(4)},
			RecordField{Name: "label", Value: TextValue("four")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "double", each [id] * 2)`, source)
	plan := result.Plan()
	if plan.Operation != "AddColumn" {
		t.Fatalf("plan operation = %q, want AddColumn", plan.Operation)
	}
	if len(plan.Children) != 1 {
		t.Fatalf("plan children = %d, want 1", len(plan.Children))
	}
	if len(plan.ColumnLineage) != 2 {
		t.Fatalf("pass-through lineage = %#v, want two existing columns", plan.ColumnLineage)
	}
	for i, name := range []string{"id", "label"} {
		mapping := plan.ColumnLineage[i]
		if mapping.OutputName != name || mapping.SourceName != name || mapping.SourceInputIndex != 0 {
			t.Errorf("lineage[%d] = %#v, want identity mapping for %q from input 0", i, mapping, name)
		}
	}

	graph, err := result.TraceTableLineageGraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("lineage graph validation: %v", err)
	}
	dependencies := graph.DependencyMatrix()
	if len(dependencies) != 3 {
		t.Fatalf("dependency matrix = %#v", dependencies)
	}
	for i, name := range []string{"id", "label"} {
		if dependencies[i].OutputName != name || len(dependencies[i].SourceColumns) != 1 ||
			dependencies[i].SourceColumns[0] != name || dependencies[i].Unresolved {
			t.Errorf("dependency[%d] = %#v, want direct source %q", i, dependencies[i], name)
		}
	}
	derived := dependencies[2]
	if derived.OutputName != "double" || len(derived.SourceColumns) != 0 || !derived.Unresolved {
		t.Fatalf("derived dependency = %#v, want unresolved expression dependency", derived)
	}

	derivedGraph, err := result.TraceColumnLineageGraph("double")
	if err != nil {
		t.Fatal(err)
	}
	if len(derivedGraph.Edges) != 0 || len(derivedGraph.Nodes) != 1 || !derivedGraph.Nodes[0].Unresolved {
		t.Fatalf("derived graph = %#v, want one unresolved node without guessed field edges", derivedGraph)
	}

	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	value, found := materialized.Rows()[0].Field("double")
	number, numberOK := value.Number()
	if !found || !numberOK || number.Num().Int64() != 8 {
		t.Fatalf("generated value = %v, want 8", value)
	}
}

func TestStandardLibraryAddColumnPreservesLineageAcrossChainedOperations(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	first := evaluateTableExpression(t, `Table.AddColumn(source, "a", each [id] + 1)`, source)
	second := evaluateTableExpression(t, `Table.AddColumn(source, "b", each [id] + 2)`, first)
	dependencies := second.Plan().ColumnLineage
	if len(dependencies) != 2 {
		t.Fatalf("second operation lineage = %#v", dependencies)
	}
	if dependencies[0].OutputName != "id" || dependencies[0].SourceName != "id" {
		t.Fatalf("first pass-through lineage = %#v", dependencies[0])
	}
	if dependencies[1].OutputName != "a" || dependencies[1].SourceName != "a" {
		t.Fatalf("second pass-through lineage = %#v", dependencies[1])
	}
	graph, err := second.TraceColumnLineageGraph("id")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 3 || len(graph.Edges) != 2 {
		t.Fatalf("chained id graph nodes=%d edges=%d; want 3 and 2", len(graph.Nodes), len(graph.Edges))
	}
}
