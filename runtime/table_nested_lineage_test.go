package runtime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExpandRecordColumnTracksNestedFieldLineage(t *testing.T) {
	payload := mustRecord(t, RecordField{Name:"name", Value:TextValue("Ada")})
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"payload"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"payload", Value:payload}),
	})
	if err != nil { t.Fatal(err) }
	value, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"), ListValue(TextValue("name")), ListValue(TextValue("display_name")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := value.Table()
	trace, err := expanded.TraceColumnLineage("display_name")
	if err != nil { t.Fatal(err) }
	if len(trace) != 1 || trace[0].SourceName != "payload" ||
		len(trace[0].SourcePath) != 1 || trace[0].SourcePath[0] != "name" {
		t.Fatalf("record expansion lineage = %#v", trace)
	}
	if !strings.Contains(expanded.Explain(), "display_name<-payload.name") {
		t.Fatalf("Explain omitted nested source path: %s", expanded.Explain())
	}
	if _, err := expanded.TraceColumnLineage("id"); err != nil { t.Fatalf("pass-through lineage: %v", err) }
	planJSON, err := json.Marshal(expanded.Plan())
	if err != nil { t.Fatal(err) }
	if !json.Valid(planJSON) || !strings.Contains(string(planJSON), `"sourcePath":["name"]`) {
		t.Fatalf("plan JSON omitted nested source path: %s", planJSON)
	}
	plan := expanded.Plan()
	// Lineage is ordered like the output columns, so locate the expanded entry
	// by name instead of assuming it is first.
	expandedIndex := -1
	for i, entry := range plan.ColumnLineage {
		if entry.OutputName == "display_name" { expandedIndex = i; break }
	}
	if expandedIndex < 0 { t.Fatalf("plan lineage omitted display_name: %#v", plan.ColumnLineage) }
	plan.ColumnLineage[expandedIndex].SourcePath[0] = "mutated"
	if got := expanded.Plan().ColumnLineage[expandedIndex].SourcePath[0]; got != "name" {
		t.Fatalf("plan snapshot aliases nested source path: %q", got)
	}
}

func TestExpandTableColumnTracksNestedFieldLineage(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name:"label"}}, []Value{
		mustRecord(t, RecordField{Name:"label", Value:TextValue("nested")}),
	})
	if err != nil { t.Fatal(err) }
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"items"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"items", Value:TableValue(nested)}),
	})
	if err != nil { t.Fatal(err) }
	value, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("items"), ListValue(TextValue("label")), ListValue(TextValue("item_label")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := value.Table()
	trace, err := expanded.TraceColumnLineage("item_label")
	if err != nil { t.Fatal(err) }
	if len(trace) != 1 || trace[0].SourceName != "items" ||
		len(trace[0].SourcePath) != 1 || trace[0].SourcePath[0] != "label" {
		t.Fatalf("table expansion lineage = %#v", trace)
	}
}

func TestGroupLazyTracksKeysButDoesNotInventAggregationDependencies(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"region"}, {Name:"amount"}}, nil)
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLazy([]string{"region"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	trace, err := grouped.TraceColumnLineage("region")
	if err != nil { t.Fatal(err) }
	if len(trace) != 1 || trace[0].SourceName != "region" {
		t.Fatalf("group key lineage = %#v", trace)
	}
	if _, err := grouped.TraceColumnLineage("amount"); err == nil {
		t.Fatal("grouped output should not expose an unselected input column")
	}
}



func TestNestedRecordExpansionLineageCrossesGeneratedColumnAndBothExpansions(t *testing.T) {
	input, err := NewTable([]TableColumn{{Name:"id"}, {Name:"name"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"name", Value:TextValue("Ada")}),
	})
	if err != nil { t.Fatal(err) }
	generated := evaluateTableExpression(t, `Table.AddColumn(source, "profile", each [person=[name=[name]]])`, input)

	firstValue, err := tableExpandRecordColumn([]Value{
		TableValue(generated), TextValue("profile"),
		ListValue(TextValue("person")), ListValue(TextValue("person")),
	}, NewEvaluationContext())
	if err != nil { t.Fatalf("first ExpandRecordColumn: %v", err) }
	first, _ := firstValue.Table()

	secondValue, err := tableExpandRecordColumn([]Value{
		TableValue(first), TextValue("person"),
		ListValue(TextValue("name")), ListValue(TextValue("display_name")),
	}, NewEvaluationContext())
	if err != nil { t.Fatalf("second ExpandRecordColumn: %v", err) }
	result, _ := secondValue.Table()

	graph, err := result.TraceColumnLineageGraph("display_name")
	if err != nil { t.Fatalf("trace generated nested field: %v", err) }
	if len(graph.Nodes) != 4 || len(graph.Edges) != 3 {
		t.Fatalf("cross-operation graph shape nodes=%#v edges=%#v", graph.Nodes, graph.Edges)
	}
	wantOperations := []string{"ExpandRecordColumn", "ExpandRecordColumn", "AddColumn"}
	for i, want := range wantOperations {
		if graph.Nodes[i].Operation != want {
			t.Fatalf("node %d operation=%q, want %q; graph=%#v", i, graph.Nodes[i].Operation, want, graph.Nodes)
		}
	}
	if graph.Nodes[len(graph.Nodes)-1].Column != "name" || !graph.Nodes[len(graph.Nodes)-1].Terminal {
		t.Fatalf("lineage did not reach physical source field: %#v", graph.Nodes[len(graph.Nodes)-1])
	}
	if got := graph.Edges[0].SourcePath; len(got) != 1 || got[0] != "name" {
		t.Fatalf("outer expansion path=%#v, want [name]", got)
	}
	if got := graph.Edges[1].SourcePath; len(got) != 1 || got[0] != "person" {
		t.Fatalf("inner expansion path=%#v, want [person]", got)
	}
	if len(graph.Edges[2].References) != 1 ||
		graph.Edges[2].References[0].Column != "name" ||
		graph.Edges[2].References[0].AccessKind != "implicit_row" {
		t.Fatalf("generated-column source reference was not retained: %#v", graph.Edges[2].References)
	}
	if err := graph.Validate(); err != nil { t.Fatalf("validate cross-operation graph: %v", err) }

	tableGraph, err := result.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace table graph: %v", err) }
	matrix := tableGraph.DependencyMatrix()
	var display *TableColumnDependency
	for i := range matrix {
		if matrix[i].OutputName == "display_name" { display = &matrix[i]; break }
	}
	if display == nil || len(display.SourceReferences) != 1 {
		t.Fatalf("display_name dependency matrix entry=%#v", display)
	}
	if got := strings.Join(display.SourceReferences[0].Path, "."); got != "name.person" {
		t.Fatalf("output-to-source selector path=%q, want name.person", got)
	}
}

func TestNestedJoinExpandLineageSelectsOnlyExpandedRightField(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.FromRecords({[id = 1, category = "west"]}),
		right = Table.FromRecords({[key = 1, label = "Ada", internal_note = "private"]}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches"),
		expanded = Table.ExpandTableColumn(joined, "matches", {"label", "internal_note"}, {"right_label", "right_note"}),
		renamed = Table.RenameColumns(expanded, {{"right_label", "display_label"}})
	in renamed`)
	table, ok := value.Table()
	if !ok { t.Fatalf("nested join expansion returned %v", value.Kind()) }
	graph, err := table.TraceColumnLineageGraph("display_label")
	if err != nil { t.Fatalf("trace expanded label: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("validate expanded lineage: %v", err) }
	var terminal []string
	for _, node := range graph.Nodes { if node.Terminal { terminal = append(terminal, node.Column) } }
	if len(terminal) != 1 || terminal[0] != "label" {
		t.Fatalf("expanded label terminal sources = %#v, want only [label]; graph=%#v", terminal, graph)
	}
	if len(graph.Edges) != 3 {
		t.Fatalf("expanded label graph edges = %#v, want rename, expand, nested-join source edges", graph.Edges)
	}
	var nestedJoinEdge *ColumnLineageGraphEdge
	for i := range graph.Edges { if graph.Edges[i].From == graph.Nodes[2].ID { nestedJoinEdge = &graph.Edges[i]; break } }
	if nestedJoinEdge == nil || nestedJoinEdge.SourceInputIndex != 1 || len(nestedJoinEdge.SourcePath) != 1 || nestedJoinEdge.SourcePath[0] != "label" {
		t.Fatalf("nested join source edge = %#v, want right input field label", nestedJoinEdge)
	}
	noteGraph, err := table.TraceColumnLineageGraph("right_note")
	if err != nil { t.Fatalf("trace second expanded field: %v", err) }
	var noteSources []string
	for _, node := range noteGraph.Nodes { if node.Terminal { noteSources = append(noteSources, node.Column) } }
	if len(noteSources) != 1 || noteSources[0] != "internal_note" {
		t.Fatalf("second expanded field sources = %#v, want only [internal_note]", noteSources)
	}
	fullGraph, err := table.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace full table lineage: %v", err) }
	matrix := fullGraph.DependencyMatrix()
	wantSources := map[string]string{"display_label":"label", "right_note":"internal_note"}
	for output, source := range wantSources {
		found := false
		for _, dependency := range matrix {
			if dependency.OutputName != output { continue }
			found = true
			if len(dependency.SourceReferences) != 1 || dependency.SourceReferences[0].ColumnName != source {
				t.Fatalf("%s dependencies = %#v; want only right.%s", output, dependency.SourceReferences, source)
			}
		}
		if !found { t.Fatalf("dependency matrix omitted %s", output) }
	}
}
func TestNestedJoinComposesMultiLevelExpandedFieldPath(t *testing.T) {
	value := evalWithStandardLibrary(t, `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({[key = 1, payload = [profile = [name = "Ada"]]]}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches"),
		tableExpanded = Table.ExpandTableColumn(joined, "matches", {"payload"}, {"payload"}),
		profileExpanded = Table.ExpandRecordColumn(tableExpanded, "payload", {"profile"}, {"profile"}),
		nameExpanded = Table.ExpandRecordColumn(profileExpanded, "profile", {"name"}, {"display_name"})
	in nameExpanded`)
	table, ok := value.Table()
	if !ok { t.Fatalf("nested expansion returned %v", value.Kind()) }
	graph, err := table.TraceColumnLineageGraph("display_name")
	if err != nil { t.Fatalf("trace multi-level nested field: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("validate multi-level nested graph: %v", err) }
	var terminal []ColumnLineageGraphNode
	for _, node := range graph.Nodes { if node.Terminal { terminal = append(terminal, node) } }
	if len(terminal) != 1 || terminal[0].Column != "payload" {
		t.Fatalf("multi-level nested terminal sources = %#v, want right.payload", terminal)
	}
	var rightSource bool
	for _, edge := range graph.Edges {
		if edge.SourceInputIndex == 1 && len(edge.SourcePath) == 1 && edge.SourcePath[0] == "payload" { rightSource = true }
	}
	if !rightSource { t.Fatalf("multi-level graph lost NestedJoin right.payload selector: %#v", graph.Edges) }
}