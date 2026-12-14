package runtime

import "testing"

func TestTableCombinePreservesPerInputCellMetadataAcrossHeterogeneousSchemas(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.FromRows({
			{Value.ReplaceMetadata("left", [Source = "left"]), 1}
		}, {"Shared", "LeftOnly"}),
		right = Table.FromRows({
			{Value.ReplaceMetadata("right", [Source = "right"]), true}
		}, {"Shared", "RightOnly"}),
		combined = Table.Combine({left, right}),
		firstPass = Table.ToRecords(combined),
		secondPass = Table.ToRecords(combined)
	in {
		Value.Metadata(firstPass{0}[Shared]),
		Value.Metadata(firstPass{1}[Shared]),
		Value.Metadata(secondPass{0}[Shared]),
		Value.Metadata(secondPass{1}[Shared])
	}`)

	want := `{[Source = "left"], [Source = "right"], [Source = "left"], [Source = "right"]}`
	if got := materializedDiagnostic(t, value); got != want {
		t.Fatalf("combined cell metadata = %s, want %s", got, want)
	}
}

func TestTableCombineDoesNotBorrowMetadataFromSameNamedColumns(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.FromRows({
			{Value.ReplaceMetadata(10, [Owner = "left"])}
		}, {"Value"}),
		right = Table.FromRows({
			{Value.ReplaceMetadata(20, [Owner = "right"])}
		}, {"Value"}),
		combined = Table.Combine({left, right}),
		rows = Table.ToRecords(combined)
	in {
		Value.Metadata(rows{0}[Value]),
		Value.Metadata(rows{1}[Value]),
		rows{0}[Value],
		rows{1}[Value]
	}`)

	want := `{[Owner = "left"], [Owner = "right"], 10, 20}`
	if got := materializedDiagnostic(t, value); got != want {
		t.Fatalf("same-name source metadata = %s, want %s", got, want)
	}
}

func TestTableCombineComposesSameOutputColumnAcrossRenamedInputs(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.RenameColumns(Table.FromRows({{1}}, {"left_id"}), {{"left_id", "key"}}),
		right = Table.RenameColumns(Table.FromRows({{2}}, {"right_id"}), {{"right_id", "key"}}),
		combined = Table.Combine({left, right})
	in combined`)
	table, ok := value.Table()
	if !ok { t.Fatalf("Table.Combine returned %v", value.Kind()) }
	graph, err := table.TraceColumnLineageGraph("key")
	if err != nil { t.Fatalf("trace combined key: %v", err) }
	if len(graph.Nodes) != 5 || len(graph.Edges) != 4 {
		t.Fatalf("combined key graph nodes=%#v edges=%#v", graph.Nodes, graph.Edges)
	}
	wantLeaves := map[string]bool{"left_id": false, "right_id": false}
	for _, node := range graph.Nodes {
		if node.Terminal {
			if _, exists := wantLeaves[node.Column]; exists { wantLeaves[node.Column] = true }
		}
	}
	for name, found := range wantLeaves {
		if !found { t.Fatalf("combined lineage did not reach original input column %q: %#v", name, graph.Nodes) }
	}
	rootID := graph.Nodes[0].ID
	combineInputs := map[int]bool{}
	for _, edge := range graph.Edges {
		if edge.From == rootID { combineInputs[edge.SourceInputIndex] = true }
	}
	if !combineInputs[0] || !combineInputs[1] {
		t.Fatalf("Combine did not retain both explicit input indexes: %#v", graph.Edges)
	}
	if err := graph.Validate(); err != nil { t.Fatalf("combined lineage graph invalid: %v", err) }
	asTableGraph := TableLineageGraph{Roots: []TableLineageRoot{{OutputName: graph.OutputName, NodeID: rootID}}, Nodes: graph.Nodes, Edges: graph.Edges}
	matrix := asTableGraph.DependencyMatrix()
	if len(matrix) != 1 || len(matrix[0].SourceReferences) != 2 {
		t.Fatalf("combined dependency matrix = %#v", matrix)
	}
	gotSources := map[string]bool{}
	for _, reference := range matrix[0].SourceReferences { gotSources[reference.ColumnName] = true }
	if !gotSources["left_id"] || !gotSources["right_id"] {
		t.Fatalf("combined source references = %#v", matrix[0].SourceReferences)
	}
}
