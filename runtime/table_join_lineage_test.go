package runtime

import (
	"reflect"
	"testing"
)

func TestJoinPlanRecordsExplicitLeftAndRightColumnLineage(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}, {Name: "left_value"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}, {Name: "right_value"}}, nil)
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		want []ColumnLineage
	}{
		{"inner", JoinKindInner, []ColumnLineage{
			{OutputName:"id", SourceName:"id", SourceOperation:"Materialized", Sources:[]ColumnLineageSource{{InputIndex:0, ColumnName:"id", Operation:"Materialized"}}},
			{OutputName:"left_value", SourceName:"left_value", SourceOperation:"Materialized", Sources:[]ColumnLineageSource{{InputIndex:0, ColumnName:"left_value", Operation:"Materialized"}}},
			{OutputName:"key", SourceName:"key", SourceOperation:"Materialized", SourceInputIndex:1, Sources:[]ColumnLineageSource{{InputIndex:1, ColumnName:"key", Operation:"Materialized"}}},
			{OutputName:"right_value", SourceName:"right_value", SourceOperation:"Materialized", SourceInputIndex:1, Sources:[]ColumnLineageSource{{InputIndex:1, ColumnName:"right_value", Operation:"Materialized"}}},
		}},
		{"left anti", JoinKindLeftAnti, []ColumnLineage{
			{OutputName:"id", SourceName:"id", SourceOperation:"Materialized", Sources:[]ColumnLineageSource{{InputIndex:0, ColumnName:"id", Operation:"Materialized"}}},
			{OutputName:"left_value", SourceName:"left_value", SourceOperation:"Materialized", Sources:[]ColumnLineageSource{{InputIndex:0, ColumnName:"left_value", Operation:"Materialized"}}},
		}},
		{"right anti", JoinKindRightAnti, []ColumnLineage{
			{OutputName:"key", SourceName:"key", SourceOperation:"Materialized", SourceInputIndex:1, Sources:[]ColumnLineageSource{{InputIndex:1, ColumnName:"key", Operation:"Materialized"}}},
			{OutputName:"right_value", SourceName:"right_value", SourceOperation:"Materialized", SourceInputIndex:1, Sources:[]ColumnLineageSource{{InputIndex:1, ColumnName:"right_value", Operation:"Materialized"}}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"id"}, []string{"key"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			plan := joined.Plan()
			if len(plan.ColumnLineage) != len(tc.want) {
				t.Fatalf("lineage = %#v, want %#v", plan.ColumnLineage, tc.want)
			}
			for i, want := range tc.want {
				if !reflect.DeepEqual(plan.ColumnLineage[i], want) {
					t.Fatalf("lineage[%d] = %#v, want %#v", i, plan.ColumnLineage[i], want)
				}
				trace, traceErr := joined.TraceColumnLineage(want.OutputName)
				if traceErr != nil { t.Fatalf("trace %q: %v", want.OutputName, traceErr) }
				if len(trace) != 1 || !reflect.DeepEqual(trace[0], want) {
					t.Fatalf("trace %q = %#v, want %#v", want.OutputName, trace, want)
				}
			}
		})
	}
}

func TestJoinLineageSelectsRightInputWhenNamesOverlapInInputs(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"left_id"}, {Name:"shared"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"}, {Name:"shared"}}, nil)
	if err != nil { t.Fatal(err) }

	// Join's public flat schema currently rejects duplicate output names. Rename
	// the right-side field first; lineage must still follow the correct child.
	generator := FunctionValue(&NativeFunction{
		Name: "RenameRightField",
		Parameters: []NativeParameter{{Name:"name"}},
		Implementation: func(args []Value) (Value, error) {
			name, _ := args[0].Text()
			if name == "shared" { return TextValue("right_shared"), nil }
			return TextValue(name), nil
		},
	})
	renameValue, err := tableTransformColumnNames([]Value{TableValue(right), generator}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	renamed, ok := renameValue.Table()
	if !ok { t.Fatal("rename did not return table") }
	joined, err := left.JoinLazy(renamed, []string{"left_id"}, []string{"right_id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	trace, err := joined.TraceColumnLineage("right_shared")
	if err != nil { t.Fatal(err) }
	if len(trace) != 2 || trace[0].SourceInputIndex != 1 || trace[1].OutputName != "shared" {
		t.Fatalf("right-side lineage trace = %#v", trace)
	}
}

func TestJoinLineageComposesThroughRenamedLeftAndRightInputs(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Join(
		Table.RenameColumns(Table.FromRows({{1, "left"}}, {"left_id", "left_value"}), {{"left_id", "id"}}),
		"id",
		Table.RenameColumns(Table.FromRows({{1, "right"}}, {"right_id", "right_value"}), {{"right_id", "key"}}),
		"key",
		JoinKind.Inner
	) `)
	table, ok := value.Table()
	if !ok { t.Fatalf("Table.Join returned %v", value.Kind()) }
	graph, err := table.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace joined lineage: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("validate joined lineage: %v", err) }
	want := map[string]string{
		"id": "left_id",
		"left_value": "left_value",
		"key": "right_id",
		"right_value": "right_value",
	}
	for output, source := range want {
		columnGraph, traceErr := table.TraceColumnLineageGraph(output)
		if traceErr != nil { t.Fatalf("trace %q: %v", output, traceErr) }
		var terminal []string
		for _, node := range columnGraph.Nodes { if node.Terminal { terminal = append(terminal, node.Column) } }
		if len(terminal) != 1 || terminal[0] != source {
			t.Fatalf("%s terminal sources = %#v, want [%s]", output, terminal, source)
		}
		if len(columnGraph.Edges) == 0 { t.Fatalf("%s has no lineage edges", output) }
		wantInput := 0
		if output == "key" || output == "right_value" { wantInput = 1 }
		if columnGraph.Edges[0].SourceInputIndex != wantInput {
			t.Fatalf("%s source input = %d, want %d; edges=%#v", output, columnGraph.Edges[0].SourceInputIndex, wantInput, columnGraph.Edges)
		}
	}
	matrix := graph.DependencyMatrix()
	if len(matrix) != 4 { t.Fatalf("join dependency matrix = %#v", matrix) }
	for _, row := range matrix {
		if len(row.SourceReferences) != 1 { t.Fatalf("%s source references = %#v", row.OutputName, row.SourceReferences) }
	}
}