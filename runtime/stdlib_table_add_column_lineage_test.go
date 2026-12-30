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
	if len(plan.ColumnLineage) != 3 {
		t.Fatalf("column lineage = %#v, want two pass-through mappings and one generated mapping", plan.ColumnLineage)
	}
	for i, name := range []string{"id", "label"} {
		mapping := plan.ColumnLineage[i]
		if mapping.OutputName != name || mapping.SourceName != name || mapping.SourceInputIndex != 0 {
			t.Errorf("lineage[%d] = %#v, want identity mapping for %q from input 0", i, mapping, name)
		}
	}

	generatedMapping := plan.ColumnLineage[2]
	if generatedMapping.OutputName != "double" || len(generatedMapping.SourceColumns) != 1 || generatedMapping.SourceColumns[0] != "id" {
		t.Fatalf("generated lineage = %#v, want dependency on id", generatedMapping)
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
	if derived.OutputName != "double" || len(derived.SourceColumns) != 1 || derived.SourceColumns[0] != "id" || derived.Unresolved {
		t.Fatalf("derived dependency = %#v, want resolved dependency on id", derived)
	}

	derivedGraph, err := result.TraceColumnLineageGraph("double")
	if err != nil {
		t.Fatal(err)
	}
	if len(derivedGraph.Edges) != 1 || len(derivedGraph.Nodes) != 2 || derivedGraph.Nodes[0].Unresolved {
		t.Fatalf("derived graph = %#v, want one proven dependency edge", derivedGraph)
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
	if len(dependencies) != 3 {
		t.Fatalf("second operation lineage = %#v", dependencies)
	}
	if dependencies[0].OutputName != "id" || dependencies[0].SourceName != "id" {
		t.Fatalf("first pass-through lineage = %#v", dependencies[0])
	}
	if dependencies[1].OutputName != "a" || dependencies[1].SourceName != "a" {
		t.Fatalf("second pass-through lineage = %#v", dependencies[1])
	}
	if dependencies[2].OutputName != "b" || len(dependencies[2].SourceColumns) != 1 || dependencies[2].SourceColumns[0] != "id" {
		t.Fatalf("second generated lineage = %#v, want dependency on id", dependencies[2])
	}
	graph, err := second.TraceColumnLineageGraph("id")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 3 || len(graph.Edges) != 2 {
		t.Fatalf("chained id graph nodes=%d edges=%d; want 3 and 2", len(graph.Nodes), len(graph.Edges))
	}
}

func TestStandardLibraryAddColumnTracksMultipleRowFields(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each [id] + [quantity])`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 3 { t.Fatalf("lineage = %#v", lineage) }
	generated := lineage[2]
	if generated.OutputName != "total" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want id and quantity in schema order", generated)
	}
	graph, err := result.TraceTableLineageGraph()
	if err != nil {
		t.Fatal(err)
	}
	dependencies := graph.DependencyMatrix()
	if len(dependencies) != 3 || dependencies[2].Unresolved ||
		len(dependencies[2].SourceColumns) != 2 {
		t.Fatalf("dependency matrix = %#v", dependencies)
	}
}

func TestStandardLibraryAddColumnLeavesDynamicFieldAccessUnresolved(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t, `Table.AddColumn(source, "selected", each _[if [id] > 0 then "quantity" else "id"])`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 2 {
		t.Fatalf("lineage = %#v, want only pass-through mappings for dynamic selection", lineage)
	}
	dependency, err := result.TraceColumnLineageGraph("selected")
	if err != nil { t.Fatal(err) }
	if len(dependency.Edges) != 0 || len(dependency.Nodes) != 1 || !dependency.Nodes[0].Unresolved {
		t.Fatalf("dynamic field dependency graph = %#v, want unresolved", dependency)
	}
}

func TestStandardLibraryAddColumnResolvesLetBoundFieldDependencies(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
		{Name: "unused", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
			RecordField{Name: "unused", Value: NumberFromInt64(99)},
		),
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each let base = [id], factor = [quantity], unusedValue = [unused] in base * factor)`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 4 { t.Fatalf("lineage = %#v", lineage) }
	generated := lineage[3]
	if generated.OutputName != "total" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want only id and quantity", generated)
	}
	graph, err := result.TraceTableLineageGraph()
	if err != nil { t.Fatal(err) }
	dependencies := graph.DependencyMatrix()
	if dependencies[3].Unresolved || len(dependencies[3].SourceColumns) != 2 {
		t.Fatalf("dependency = %#v, want resolved two-field dependency", dependencies[3])
	}
}

func TestStandardLibraryAddColumnResolvesChainedLetBindings(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each let base = [id], scaled = base * [quantity] in scaled + base)`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 3 { t.Fatalf("lineage = %#v", lineage) }
	generated := lineage[2]
	if generated.OutputName != "total" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want id and quantity", generated)
	}
}


func TestStandardLibraryAddColumnResolvesLetBoundRowAliases(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each let row = _, alias = row in alias[id] + row[quantity])`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "total" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want id and quantity through row aliases", generated)
	}
}

func TestStandardLibraryAddColumnHonorsLetShadowingOfEachParameter(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "copied", each let _ = [quantity] in _ + 1)`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "copied" || len(generated.SourceColumns) != 1 ||
		generated.SourceColumns[0] != "quantity" {
		t.Fatalf("generated lineage = %#v, want only quantity after lexical shadowing", generated)
	}
}


func TestStandardLibraryAddColumnResolvesLiteralItemAccessThroughRowAlias(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each let row = _ in row["id"] + row["quantity"])`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "total" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want literal id and quantity dependencies", generated)
	}
}

func TestStandardLibraryAddColumnKeepsDynamicItemAccessThroughRowAliasUnresolved(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "selected", each let row = _ in row[if [id] > 0 then "quantity" else "id"])`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 2 {
		t.Fatalf("lineage = %#v, want unresolved generated dependency", lineage)
	}
}


func TestStandardLibraryAddColumnResolvesParenthesizedRowAliases(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each let row = (_), alias = (row) in (alias)[id] + (row)["quantity"])`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "total" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want id and quantity through parenthesized aliases", generated)
	}
}


func TestStandardLibraryAddColumnTracksNestedRecordAndListDependencies(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
		{Name: "unused", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
			RecordField{Name: "unused", Value: NumberFromInt64(99)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "snapshot", each [nested = [key = [id]], values = {[quantity], [id]}])`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "snapshot" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "quantity" {
		t.Fatalf("generated lineage = %#v, want nested id and quantity dependencies", generated)
	}
}


func TestStandardLibraryAddColumnTracksCapturedDependenciesInNestedFunction(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "factory", each let row = _ in (x) => row[id] + x[quantity])`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "factory" || len(generated.SourceColumns) != 1 ||
		generated.SourceColumns[0] != "id" {
		t.Fatalf("generated lineage = %#v, want only captured id dependency", generated)
	}
}

func TestStandardLibraryAddColumnNestedFunctionParameterShadowsOuterRow(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "factory", each let row = _ in (_) => row[id] + _[quantity])`, source)
	lineage := result.Plan().ColumnLineage
	generated := lineage[len(lineage)-1]
	if generated.OutputName != "factory" || len(generated.SourceColumns) != 1 ||
		generated.SourceColumns[0] != "id" {
		t.Fatalf("generated lineage = %#v, want captured id only; nested _ must shadow outer row", generated)
	}
}


func TestStandardLibraryAddColumnNestedFunctionParameterShadowsCapturedAlias(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "factory", each let row = _ in (row) => row[quantity])`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 2 {
		t.Fatalf("lineage = %#v, want unresolved generated dependency because row is shadowed", lineage)
	}
	graph, err := result.TraceColumnLineageGraph("factory")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 0 || len(graph.Nodes) != 1 || !graph.Nodes[0].Unresolved {
		t.Fatalf("factory dependency graph = %#v, want conservative unresolved result", graph)
	}
}


func TestStandardLibraryAddColumnCatchParameterShadowsCapturedRowAlias(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "factory", each let row = _ in try error "failure" catch (row) => row[quantity])`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 2 {
		t.Fatalf("lineage = %#v, want unresolved generated dependency because catch parameter shadows row alias", lineage)
	}
	graph, err := result.TraceColumnLineageGraph("factory")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 0 || len(graph.Nodes) != 1 || !graph.Nodes[0].Unresolved {
		t.Fatalf("factory dependency graph = %#v, want conservative unresolved result", graph)
	}
}

func TestAnalyzeColumnDependenciesReturnsDetachedStructuredResult(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	generator := evalWithStandardLibrary(t, `each [quantity] + [id]`)
	analysis := AnalyzeColumnDependencies(generator, source)
	if !analysis.Complete || analysis.Reason != "" {
		t.Fatalf("analysis = %#v, want complete dependency result", analysis)
	}
	if len(analysis.Columns) != 2 || analysis.Columns[0] != "id" || analysis.Columns[1] != "quantity" {
		t.Fatalf("analysis columns = %#v, want schema order [id quantity]", analysis.Columns)
	}
	analysis.Columns[0] = "mutated"
	again := AnalyzeColumnDependencies(generator, source)
	if !again.Complete || again.Columns[0] != "id" {
		t.Fatalf("subsequent analysis was affected by caller mutation: %#v", again)
	}
}

func TestAnalyzeColumnDependenciesExplainsIncompleteAnalysis(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(5)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	generator := evalWithStandardLibrary(t, `each 42`)
	analysis := AnalyzeColumnDependencies(generator, source)
	if analysis.Complete || analysis.Reason != "no_row_field_dependencies" || len(analysis.Columns) != 0 {
		t.Fatalf("analysis = %#v, want explicit unresolved result", analysis)
	}
}

func TestAnalyzeColumnDependenciesRejectsNilInputTable(t *testing.T) {
	generator := evalWithStandardLibrary(t, `each [id]`)
	analysis := AnalyzeColumnDependencies(generator, nil)
	if analysis.Complete || analysis.Reason != "input_table_nil" || len(analysis.Columns) != 0 {
		t.Fatalf("analysis = %#v, want explicit nil-input diagnostic", analysis)
	}
}

func TestAnalyzeColumnDependenciesReportsDynamicAccessDiagnostic(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "quantity", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	generator := evalWithStandardLibrary(t, `each _[if [id] > 0 then "quantity" else "id"]`)
	analysis := AnalyzeColumnDependencies(generator, source)
	if analysis.Complete || analysis.Reason != "dynamic_item_access" || len(analysis.Diagnostics) != 1 {
		t.Fatalf("analysis = %#v, want dynamic_item_access diagnostic", analysis)
	}
	if analysis.Diagnostics[0].Code != "dynamic_item_access" || analysis.Diagnostics[0].Span.Start.Line == 0 {
		t.Fatalf("diagnostic = %#v, want source span", analysis.Diagnostics[0])
	}
	analysis.Diagnostics[0].Code = "mutated"
	again := AnalyzeColumnDependencies(generator, source)
	if again.Diagnostics[0].Code != "dynamic_item_access" {
		t.Fatalf("diagnostic result was not detached: %#v", again.Diagnostics)
	}
}

func TestAnalyzeColumnDependenciesDistinguishesNonFunctionGenerator(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	analysis := AnalyzeColumnDependencies(NumberFromInt64(1), source)
	if analysis.Complete || analysis.Reason != "generator_not_function" {
		t.Fatalf("analysis = %#v, want generator_not_function", analysis)
	}
}

func TestAnalyzeColumnDependenciesRetainsReferenceOriginsAndSpans(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "quantity", Value: NumberFromInt64(2)},
		),
	})
	if err != nil { t.Fatal(err) }

	generator := evalWithStandardLibrary(t, `each [id] + _[quantity] + (let row = _ in row[id]) + (_)[quantity]`)
	analysis := AnalyzeColumnDependencies(generator, source)
	if !analysis.Complete || len(analysis.References) != 4 {
		t.Fatalf("analysis = %#v, want four proven references", analysis)
	}
	want := []struct{ column, kind string }{
		{"id", "implicit_row"},
		{"quantity", "direct_row"},
		{"id", "row_alias"},
		{"quantity", "direct_row"},
	}
	for i, expected := range want {
		got := analysis.References[i]
		if got.Column != expected.column || got.AccessKind != expected.kind || got.Span.Start.Line == 0 {
			t.Errorf("reference[%d] = %#v, want column=%q kind=%q and source span", i, got, expected.column, expected.kind)
		}
	}
	analysis.References[0].Column = "changed"
	again := AnalyzeColumnDependencies(generator, source)
	if again.References[0].Column != "id" {
		t.Fatalf("reference slice was not detached: %#v", again.References)
	}
}

func TestStandardLibraryAddColumnCarriesReferenceProvenanceIntoLineageGraph(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "quantity", Value: NumberFromInt64(3)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "total", each [id] + _[quantity] + (let row = _ in row[id]))`, source)
	plan := result.Plan()
	generated := plan.ColumnLineage[len(plan.ColumnLineage)-1]
	if len(generated.References) != 3 {
		t.Fatalf("plan references = %#v, want three expression references", generated.References)
	}
	graph, err := result.TraceColumnLineageGraph("total")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 2 {
		t.Fatalf("lineage edges = %#v, want one edge per source column", graph.Edges)
	}
	referencesByColumn := map[string][]ColumnDependencyReference{}
	for _, edge := range graph.Edges {
		target := ""
		for _, node := range graph.Nodes {
			if node.ID == edge.To {
				target = node.Column
				break
			}
		}
		referencesByColumn[target] = edge.References
	}
	if len(referencesByColumn["id"]) != 2 || len(referencesByColumn["quantity"]) != 1 {
		t.Fatalf("edge reference provenance = %#v, want id:2 quantity:1", referencesByColumn)
	}
	if referencesByColumn["id"][0].Span.Start.Line == 0 ||
		referencesByColumn["id"][0].AccessKind != "implicit_row" ||
		referencesByColumn["id"][1].AccessKind != "row_alias" ||
		referencesByColumn["quantity"][0].AccessKind != "direct_row" {
		t.Fatalf("unexpected reference metadata: %#v", referencesByColumn)
	}
	tableGraph, err := result.TraceTableLineageGraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := tableGraph.Validate(); err != nil {
		t.Fatalf("table lineage graph validation: %v", err)
	}
	wholeGraphReferences := map[string]int{}
	for _, edge := range tableGraph.Edges {
		for _, node := range tableGraph.Nodes {
			if node.ID == edge.To {
				wholeGraphReferences[node.Column] += len(edge.References)
				break
			}
		}
	}
	if wholeGraphReferences["id"] != 2 || wholeGraphReferences["quantity"] != 1 {
		t.Fatalf("whole-table graph reference provenance = %#v, want id:2 quantity:1", wholeGraphReferences)
	}
	// Graphs are detached snapshots: caller mutation must not change the plan.
	graph.Edges[0].References[0].Column = "mutated"
	again, err := result.TraceColumnLineageGraph("total")
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range again.Edges {
		for _, reference := range edge.References {
			if reference.Column == "mutated" {
				t.Fatal("lineage graph reference metadata aliases caller-owned memory")
			}
		}
	}
}

func TestColumnLineageSurvivesRenameAfterGeneratedColumn(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(6)}),
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t, `Table.RenameColumns(Table.AddColumn(source, "total", each [id] * 2), {{"total", "renamed"}})`, source)
	graph, err := result.TraceColumnLineageGraph("renamed")
	if err != nil { t.Fatal(err) }
	if len(graph.Nodes) != 3 || len(graph.Edges) != 2 {
		t.Fatalf("renamed lineage graph = %#v, want rename -> AddColumn -> source", graph)
	}
	if graph.Nodes[0].Column != "renamed" || graph.Nodes[1].Column != "total" || graph.Nodes[2].Column != "id" {
		t.Fatalf("renamed lineage path = %#v", graph.Nodes)
	}
	if len(graph.Edges[1].References) != 1 || graph.Edges[1].References[0].Column != "id" {
		t.Fatalf("generated reference provenance was lost across rename: %#v", graph.Edges)
	}
}

func TestColumnLineageSurvivesDuplicateColumn(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(6)}),
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t, `Table.DuplicateColumn(Table.AddColumn(source, "total", each [id] * 2), "total", "copy")`, source)
	graph, err := result.TraceColumnLineageGraph("copy")
	if err != nil { t.Fatal(err) }
	if len(graph.Nodes) != 3 || graph.Nodes[0].Column != "copy" || graph.Nodes[1].Column != "total" || graph.Nodes[2].Column != "id" {
		t.Fatalf("duplicated lineage path = %#v", graph.Nodes)
	}
	if len(graph.Edges[1].References) != 1 || graph.Edges[1].References[0].Column != "id" {
		t.Fatalf("duplicate-column lineage lost generated references: %#v", graph.Edges)
	}
}

func TestColumnLineageSurvivesRemoveColumnsAfterGeneratedColumn(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "quantity", TypeName: "number"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(6)},
			RecordField{Name: "quantity", Value: NumberFromInt64(3)},
		),
	})
	if err != nil { t.Fatal(err) }

	result := evaluateTableExpression(t,
		`Table.RemoveColumns(Table.AddColumn(source, "total", each [id] * [quantity]), {"quantity"})`,
		source,
	)
	graph, err := result.TraceColumnLineageGraph("total")
	if err != nil { t.Fatal(err) }
	if len(graph.Nodes) != 4 || graph.Nodes[0].Column != "total" ||
		graph.Nodes[1].Column != "total" || graph.Nodes[2].Column != "id" ||
		graph.Nodes[3].Column != "quantity" {
		t.Fatalf("removed-column lineage graph = %#v, want RemoveColumns -> AddColumn -> id and quantity", graph.Nodes)
	}
	referenceCounts := map[string]int{}
	for _, edge := range graph.Edges {
		for _, reference := range edge.References {
			referenceCounts[reference.Column]++
		}
	}
	if len(graph.Edges) != 3 || referenceCounts["id"] != 1 || referenceCounts["quantity"] != 1 {
		t.Fatalf("generated expression references were lost after RemoveColumns: edges=%#v counts=%#v", graph.Edges, referenceCounts)
	}

	tableGraph, err := result.TraceTableLineageGraph()
	if err != nil { t.Fatal(err) }
	if err := tableGraph.Validate(); err != nil { t.Fatalf("table lineage graph validation: %v", err) }
	columns := result.Columns()
	if len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "total" {
		t.Fatalf("RemoveColumns output schema = %#v, want [id total]", columns)
	}
}


func TestStandardLibraryAddColumnTracksWholeRowReturn(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "label", Value: TextValue("seven")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "snapshot", each _)`, source)
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 3 {
		t.Fatalf("lineage = %#v; want two pass-through and one whole-row mapping", lineage)
	}
	generated := lineage[2]
	if generated.OutputName != "snapshot" || len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "label" {
		t.Fatalf("whole-row lineage = %#v; want id and label", generated)
	}
	if len(generated.References) != 2 {
		t.Fatalf("whole-row references = %#v; want one reference per source field", generated.References)
	}
	for _, reference := range generated.References {
		if reference.AccessKind != "whole_row" {
			t.Errorf("reference access kind = %q; want whole_row", reference.AccessKind)
		}
	}
	graph, err := result.TraceColumnLineageGraph("snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 2 {
		t.Fatalf("whole-row graph edges = %d; want 2", len(graph.Edges))
	}
}

func TestStandardLibraryAddColumnTracksWholeRowThroughLetAlias(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "label", Value: TextValue("seven")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	result := evaluateTableExpression(t, `Table.AddColumn(source, "snapshot", each let row = _ in row)`, source)
	generated := result.Plan().ColumnLineage[len(result.Plan().ColumnLineage)-1]
	if len(generated.SourceColumns) != 2 ||
		generated.SourceColumns[0] != "id" || generated.SourceColumns[1] != "label" {
		t.Fatalf("whole-row alias lineage = %#v; want id and label", generated)
	}
}
