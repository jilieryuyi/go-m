package runtime

import (
	"encoding/json"
	"strings"
	"testing"
)

func declaredCountAggregation() TableAggregation {
	return TableAggregation{
		Name: "total",
		InputColumns: []string{"amount", "tax"},
		Function: FunctionValue(&NativeFunction{
			Name: "DeclaredTotal",
			Parameters: []NativeParameter{{Name:"group"}},
			Implementation: func(args []Value) (Value, error) {
				return NumberFromInt64(1), nil
			},
		}),
	}
}

func TestGroupAggregationDeclaredDependenciesAppearInPlanAndTrace(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"region"}, {Name:"amount"}, {Name:"tax"}}, nil)
	if err != nil { t.Fatal(err) }
	aggregation := declaredCountAggregation()
	grouped, err := source.GroupLazy([]string{"region"}, []TableAggregation{aggregation}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	trace, err := grouped.TraceColumnLineage("total")
	if err != nil { t.Fatal(err) }
	if len(trace) != 1 || len(trace[0].SourceColumns) != 2 ||
		trace[0].SourceColumns[0] != "amount" || trace[0].SourceColumns[1] != "tax" {
		t.Fatalf("aggregate dependency trace = %#v", trace)
	}
	graph, graphErr := grouped.TraceTableLineageGraph()
	if graphErr != nil { t.Fatalf("aggregate graph: %v", graphErr) }
	if err := graph.Validate(); err != nil { t.Fatalf("aggregate graph invalid: %v", err) }
	var totalEdges int
	for _, edge := range graph.Edges {
		for _, node := range graph.Nodes {
			if node.ID == edge.From && node.Column == "total" { totalEdges++ }
		}
	}
	if totalEdges != 2 { t.Fatalf("aggregate graph has %d total dependencies, want 2: %#v", totalEdges, graph.Edges) }
	dependencies := graph.DependencyMatrix()
	foundTotal := false
	for _, dependency := range dependencies {
		if dependency.OutputName != "total" { continue }
		foundTotal = true
		if len(dependency.SourceColumns) != 2 ||
			dependency.SourceColumns[0] != "amount" || dependency.SourceColumns[1] != "tax" {
			t.Fatalf("aggregate dependency matrix = %#v", dependency)
		}
	}
	if !foundTotal { t.Fatalf("aggregate dependency matrix omitted total: %#v", dependencies) }
	if !strings.Contains(grouped.Explain(), "total<-[amount,tax]") {
		t.Fatalf("Explain omitted aggregate dependencies: %s", grouped.Explain())
	}
	encoded, err := grouped.ExplainAnalyzeJSON(nil)
	if err != nil { t.Fatal(err) }
	var report map[string]any
	if err := json.Unmarshal(encoded, &report); err != nil { t.Fatal(err) }
	if !strings.Contains(string(encoded), `"sourceColumns": [`) {
		t.Fatalf("ExplainAnalyzeJSON omitted source columns: %s", encoded)
	}
	plan := grouped.Plan()
	for i := range plan.ColumnLineage {
		if plan.ColumnLineage[i].OutputName == "total" {
			plan.ColumnLineage[i].SourceColumns[0] = "mutated"
		}
	}
	trace, err = grouped.TraceColumnLineage("total")
	if err != nil { t.Fatal(err) }
	if trace[0].SourceColumns[0] != "amount" {
		t.Fatalf("plan snapshot aliases aggregate dependencies: %#v", trace[0])
	}
}

func TestGroupAggregationRejectsInvalidDependencyDeclarations(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"key"}, {Name:"amount"}}, nil)
	if err != nil { t.Fatal(err) }
	for _, inputs := range [][]string{{"missing"}, {"amount", "amount"}, {""}} {
		aggregation := declaredCountAggregation()
		aggregation.InputColumns = inputs
		if _, err := source.GroupLazy([]string{"key"}, []TableAggregation{aggregation}, GroupKindGlobal); err == nil {
			t.Fatalf("GroupLazy accepted invalid dependencies %#v", inputs)
		}
		if _, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{aggregation}); err == nil {
			t.Fatalf("GroupLocalStreaming accepted invalid dependencies %#v", inputs)
		}
		if _, err := source.Group(NewEvaluationContext(), []string{"key"}, []TableAggregation{aggregation}, GroupKindGlobal); err == nil {
			t.Fatalf("Group accepted invalid dependencies %#v", inputs)
		}
	}
}

func TestGroupIncrementalDeclaredDependenciesAppearInPlan(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}, RecordField{Name:"amount", Value:NumberFromInt64(4)}),
	})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"total", InputColumns:[]string{"amount"},
		NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	trace, err := grouped.TraceColumnLineage("total")
	if err != nil { t.Fatal(err) }
	if len(trace) != 1 || len(trace[0].SourceColumns) != 1 || trace[0].SourceColumns[0] != "amount" {
		t.Fatalf("incremental aggregate dependencies = %#v", trace)
	}
	if grouped.Plan().Operation != "GroupIncremental" {
		t.Fatalf("incremental plan operation = %q", grouped.Plan().Operation)
	}
	if _, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"bad", InputColumns:[]string{"missing"},
		NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal); err == nil {
		t.Fatal("GroupIncremental accepted unknown dependency")
	}
}

func TestMaterializedAndLocalStreamingGroupRecordDeclaredDependencies(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"key"}, {Name:"amount"}, {Name:"tax"}}, nil)
	if err != nil { t.Fatal(err) }
	aggregation := declaredCountAggregation()
	materialized, err := source.Group(NewEvaluationContext(), []string{"key"}, []TableAggregation{aggregation}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	streaming, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{aggregation})
	if err != nil { t.Fatal(err) }
	for name, grouped := range map[string]*Table{"materialized":materialized, "local-streaming":streaming} {
		trace, traceErr := grouped.TraceColumnLineage("total")
		if traceErr != nil { t.Fatalf("%s trace: %v", name, traceErr) }
		if len(trace) != 1 || len(trace[0].SourceColumns) != 2 {
			t.Fatalf("%s dependencies = %#v", name, trace)
		}
	}
}
