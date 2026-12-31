package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestSelectColumnsPlanRecordsOnlyPhysicalFieldLineage(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "label"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableSelectColumns([]Value{TableValue(source), TextValue("label")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	selected, ok := value.Table()
	if !ok {
		t.Fatal("SelectColumns did not return a table")
	}
	plan := selected.Plan()
	if plan.Operation != "SelectColumns" || len(plan.ColumnLineage) != 1 {
		t.Fatalf("SelectColumns plan = %#v", plan)
	}
	want := ColumnLineage{OutputName: "label", SourceName: "label", SourceOperation: "Materialized"}
	if !reflect.DeepEqual(plan.ColumnLineage[0], want) {
		t.Fatalf("lineage = %#v, want %#v", plan.ColumnLineage[0], want)
	}
	trace, err := selected.TraceColumnLineage("label")
	if err != nil {
		t.Fatal(err)
	}
	if len(trace) != 1 || !reflect.DeepEqual(trace[0], want) {
		t.Fatalf("lineage trace = %#v, want %#v", trace, want)
	}
}

func TestTransformColumnNamesPlanRecordsRenameLineage(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "customer_id"}, {Name: "region"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	generator := FunctionValue(&NativeFunction{
		Name: "PrefixColumn",
		Parameters: []NativeParameter{{Name: "name"}},
		Implementation: func(args []Value) (Value, error) {
			name, _ := args[0].Text()
			return TextValue("src_" + name), nil
		},
	})
	value, err := tableTransformColumnNames([]Value{TableValue(source), generator}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	renamed, ok := value.Table()
	if !ok {
		t.Fatal("TransformColumnNames did not return a table")
	}
	plan := renamed.Plan()
	if plan.Operation != "TransformColumnNames" || len(plan.ColumnLineage) != 2 {
		t.Fatalf("TransformColumnNames plan = %#v", plan)
	}
	want := []ColumnLineage{
		{OutputName: "src_customer_id", SourceName: "customer_id", SourceOperation: "Materialized"},
		{OutputName: "src_region", SourceName: "region", SourceOperation: "Materialized"},
	}
	for i := range want {
		if !reflect.DeepEqual(plan.ColumnLineage[i], want[i]) {
			t.Fatalf("lineage[%d] = %#v, want %#v", i, plan.ColumnLineage[i], want[i])
		}
	}
	trace, err := renamed.TraceColumnLineage("src_customer_id")
	if err != nil {
		t.Fatal(err)
	}
	if len(trace) != 1 || !reflect.DeepEqual(trace[0], want[0]) {
		t.Fatalf("lineage trace = %#v, want %#v", trace, want[0])
	}
}


func TestReorderColumnsPlanRecordsPassThroughLineage(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ReorderColumns(Table.AddColumn(Table.FromRows({{6}}, {"id"}), "total", each [id] * 2), {"total", "id"})`)
	table, ok := value.Table()
	if !ok { t.Fatalf("ReorderColumns returned %v", value.Kind()) }
	plan := table.Plan()
	if plan.Operation != "ReorderColumns" || len(plan.ColumnLineage) != 2 {
		t.Fatalf("ReorderColumns plan = %#v", plan)
	}
	want := []ColumnLineage{
		{OutputName: "total", SourceName: "total", SourceOperation: "AddColumn"},
		{OutputName: "id", SourceName: "id", SourceOperation: "AddColumn"},
	}
	for i := range want {
		if !reflect.DeepEqual(plan.ColumnLineage[i], want[i]) {
			t.Fatalf("lineage[%d] = %#v, want %#v", i, plan.ColumnLineage[i], want[i])
		}
	}
	graph, err := table.TraceColumnLineageGraph("total")
	if err != nil { t.Fatal(err) }
	if len(graph.Nodes) != 3 || graph.Nodes[0].Column != "total" ||
		graph.Nodes[1].Column != "total" || graph.Nodes[2].Column != "id" {
		t.Fatalf("ReorderColumns lineage graph = %#v", graph.Nodes)
	}
}

func TestReorderColumnsDoesNotInventLineageForMissingFieldUseNull(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.UseNull)`)
	table, ok := value.Table()
	if !ok { t.Fatalf("ReorderColumns returned %v", value.Kind()) }
	plan := table.Plan()
	if len(plan.ColumnLineage) != 1 || plan.ColumnLineage[0].OutputName != "id" ||
		plan.ColumnLineage[0].SourceName != "id" {
		t.Fatalf("synthetic UseNull column received inferred lineage: %#v", plan.ColumnLineage)
	}
}


func TestStatefulAndValueReplacementOperatorsPreserveColumnLineage(t *testing.T) {
	cases := []struct {
		name string
		source string
		operation string
	}{
		{"ReplaceValue", `Table.ReplaceValue(Table.FromRows({{1, "a"}}, {"id", "name"}), "a", "b", Replacer.ReplaceValue, {"name"})`, "ReplaceValue"},
		{"FillDown", `Table.FillDown(Table.FromRows({{1, "a"}, {null, null}}, {"id", "name"}), {"id", "name"})`, "FillDown"},
		{"FillUp", `Table.FillUp(Table.FromRows({{null, "a"}, {1, null}}, {"id", "name"}), {"id", "name"})`, "FillUp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := evalWithStandardLibrary(t, tc.source)
			table, ok := value.Table()
			if !ok { t.Fatalf("%s returned %v", tc.name, value.Kind()) }
			plan := table.Plan()
			if plan.Operation != tc.operation || len(plan.ColumnLineage) != 2 {
				t.Fatalf("%s plan lineage = %#v", tc.name, plan)
			}
			for i, name := range []string{"id", "name"} {
				want := ColumnLineage{OutputName:name, SourceName:name, SourceOperation:"Materialized"}
				if !reflect.DeepEqual(plan.ColumnLineage[i], want) {
					t.Fatalf("%s lineage[%d] = %#v, want %#v", tc.name, i, plan.ColumnLineage[i], want)
				}
			}
			graph, err := table.TraceTableLineageGraph()
			if err != nil { t.Fatal(err) }
			if err := graph.Validate(); err != nil { t.Fatalf("%s graph invalid: %v", tc.name, err) }
			matrix := graph.DependencyMatrix()
			if len(matrix) != 2 || !reflect.DeepEqual(matrix[0].SourceColumns, []string{"id"}) ||
				!reflect.DeepEqual(matrix[1].SourceColumns, []string{"name"}) {
				t.Fatalf("%s dependency matrix = %#v", tc.name, matrix)
			}
		})
	}
}

func TestSplitColumnMapsGeneratedOutputsToOriginalSource(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"full_name"}}, nil)
	if err != nil { t.Fatal(err) }
	splitter := FunctionValue(&NativeFunction{
		Name:"SplitForLineage",
		Parameters:[]NativeParameter{{Name:"value"}},
		Implementation:func(args []Value) (Value, error) {
			return ListValue(TextValue("Ada"), TextValue("Lovelace")), nil
		},
	})
	value, err := tableSplitColumn([]Value{
		TableValue(source), TextValue("full_name"), splitter,
		ListValue(TextValue("first_name"), TextValue("last_name")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := value.Table()
	if !ok { t.Fatal("SplitColumn did not return a table") }
	want := []ColumnLineage{
		{OutputName:"id", SourceName:"id", SourceOperation:"Materialized"},
		{OutputName:"first_name", SourceName:"full_name", SourceOperation:"Materialized"},
		{OutputName:"last_name", SourceName:"full_name", SourceOperation:"Materialized"},
	}
	if !reflect.DeepEqual(table.Plan().ColumnLineage, want) {
		t.Fatalf("SplitColumn lineage = %#v, want %#v", table.Plan().ColumnLineage, want)
	}
	graph, err := table.TraceTableLineageGraph()
	if err != nil { t.Fatal(err) }
	if err := graph.Validate(); err != nil { t.Fatalf("SplitColumn graph invalid: %v", err) }
	matrix := graph.DependencyMatrix()
	if len(matrix) != 3 || !reflect.DeepEqual(matrix[1].SourceColumns, []string{"full_name"}) ||
		!reflect.DeepEqual(matrix[2].SourceColumns, []string{"full_name"}) {
		t.Fatalf("SplitColumn dependency matrix = %#v", matrix)
	}
}

func TestColumnLineageComposesAcrossRenameSelectReorderChain(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ReorderColumns(Table.RenameColumns(Table.SelectColumns(Table.RenameColumns(Table.FromRows({{7, "west"}}, {"id", "region"}), {{"id", "customer_id"}}), {"customer_id", "region"}), {{"customer_id", "account_id"}}), {"region", "account_id"})`)
	table, ok := value.Table()
	if !ok { t.Fatalf("column operation chain returned %v", value.Kind()) }
	want := []ColumnLineage{
		{OutputName: "region", SourceName: "region", SourceOperation: "Materialized"},
		{OutputName: "account_id", SourceName: "id", SourceOperation: "Materialized"},
	}
	if !reflect.DeepEqual(table.Plan().ColumnLineage, want) {
		t.Fatalf("composed column lineage = %#v, want %#v", table.Plan().ColumnLineage, want)
	}
	graph, err := table.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace composed lineage graph: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("validate composed lineage graph: %v", err) }
	matrix := graph.DependencyMatrix()
	if len(matrix) != 2 ||
		!reflect.DeepEqual(matrix[0].SourceColumns, []string{"region"}) ||
		!reflect.DeepEqual(matrix[1].SourceColumns, []string{"id"}) {
		t.Fatalf("composed dependency matrix = %#v", matrix)
	}
}


func TestSchemaProjectionClonesLineageOnceWithoutAliasing(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "first"}, {Name: "second"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	source.columnLineage = []ColumnLineage{
		{
			OutputName: "first",
			SourcePath: []string{"record", "first"},
			SourceColumns: []string{"source_first"},
			References: []ColumnDependencyReference{{Column: "source_first", AccessKind: "direct_row"}},
			Sources: []ColumnLineageSource{{InputIndex: 0, ColumnName: "source_first", Path: []string{"nested", "first"}}},
		},
		{
			OutputName: "second",
			SourcePath: []string{"record", "second"},
			SourceColumns: []string{"source_second"},
			References: []ColumnDependencyReference{{Column: "source_second", AccessKind: "row_alias"}},
			Sources: []ColumnLineageSource{{InputIndex: 1, ColumnName: "source_second", Path: []string{"nested", "second"}}},
		},
	}

	selected, err := source.SelectColumns([]string{"second", "first"})
	if err != nil {
		t.Fatal(err)
	}
	wantSelected := []ColumnLineage{source.columnLineage[1], source.columnLineage[0]}
	if !reflect.DeepEqual(selected.columnLineage, wantSelected) {
		t.Fatalf("selected lineage = %#v, want %#v", selected.columnLineage, wantSelected)
	}
	selected.columnLineage[0].SourcePath[0] = "changed"
	selected.columnLineage[0].SourceColumns[0] = "changed"
	selected.columnLineage[0].References[0].Column = "changed"
	selected.columnLineage[0].Sources[0].Path[0] = "changed"
	if source.columnLineage[1].SourcePath[0] != "record" ||
		source.columnLineage[1].SourceColumns[0] != "source_second" ||
		source.columnLineage[1].References[0].Column != "source_second" ||
		source.columnLineage[1].Sources[0].Path[0] != "nested" {
		t.Fatal("SelectColumns result aliases source lineage")
	}

	renamed, err := source.RenameColumns([][2]string{{"first", "renamed_first"}, {"second", "renamed_second"}})
	if err != nil {
		t.Fatal(err)
	}
	if renamed.columnLineage[0].OutputName != "renamed_first" ||
		renamed.columnLineage[1].OutputName != "renamed_second" {
		t.Fatalf("renamed lineage output names = %#v", renamed.columnLineage)
	}
	renamed.columnLineage[0].Sources[0].Path[0] = "changed"
	if source.columnLineage[0].Sources[0].Path[0] != "nested" {
		t.Fatal("RenameColumns result aliases source lineage")
	}

	lazySource, err := NewLazyTable([]TableColumn{{Name: "first"}, {Name: "second"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	lazySource.columnLineage = cloneColumnLineage(source.columnLineage)
	lazySelected, err := lazySource.SelectColumns([]string{"second", "first"})
	if err != nil {
		t.Fatal(err)
	}
	lazySelected.columnLineage[0].Sources[0].Path[0] = "lazy_changed"
	if lazySource.columnLineage[1].Sources[0].Path[0] != "nested" {
		t.Fatal("lazy SelectColumns result aliases source lineage")
	}
	lazyRenamed, err := lazySource.RenameColumns([][2]string{{"first", "renamed_first"}})
	if err != nil {
		t.Fatal(err)
	}
	lazyRenamed.columnLineage[0].SourcePath[0] = "lazy_changed"
	if lazySource.columnLineage[0].SourcePath[0] != "record" {
		t.Fatal("lazy RenameColumns result aliases source lineage")
	}
}

func BenchmarkSchemaProjectionLineageWide(b *testing.B) {
	const width = 128
	columns := make([]TableColumn, width)
	names := make([]string, width)
	renames := make([][2]string, width)
	for i := 0; i < width; i++ {
		name := fmt.Sprintf("column_%d", i)
		columns[i] = TableColumn{Name: name}
		names[i] = name
		renames[i] = [2]string{name, fmt.Sprintf("renamed_%d", i)}
	}
	source, err := NewTable(columns, nil)
	if err != nil {
		b.Fatal(err)
	}
	source.columnLineage = make([]ColumnLineage, width)
	for i := range source.columnLineage {
		name := names[i]
		source.columnLineage[i] = ColumnLineage{
			OutputName: name,
			SourcePath: []string{"record", name},
			SourceColumns: []string{"source_" + name},
			References: []ColumnDependencyReference{{Column: name, AccessKind: "direct_row"}},
			Sources: []ColumnLineageSource{{InputIndex: 0, ColumnName: name, Path: []string{"nested", name}}},
		}
	}

	b.Run("select", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			result, err := source.SelectColumns(names)
			if err != nil {
				b.Fatal(err)
			}
			if len(result.columnLineage) != width {
				b.Fatalf("lineage width = %d, want %d", len(result.columnLineage), width)
			}
		}
	})
	b.Run("rename", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			result, err := source.RenameColumns(renames)
			if err != nil {
				b.Fatal(err)
			}
			if len(result.columnLineage) != width {
				b.Fatalf("lineage width = %d, want %d", len(result.columnLineage), width)
			}
		}
	})
}
