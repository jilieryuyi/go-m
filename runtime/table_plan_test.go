package runtime

import (
	"testing"
)

func TestTablePlanDescribesProjectionAndFusedFilters(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "name", Value: TextValue("one")},
	)
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{Name: "Keep", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		return LogicalValue(true), nil
	}})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err = filtered.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}

	plan := filtered.Plan()
	if plan.Operation != "Filter" || plan.Details != "predicates=2" {
		t.Fatalf("filter plan = %#v", plan)
	}
	if len(plan.Children) != 1 || plan.Children[0].Operation != "Project" {
		t.Fatalf("filter child = %#v", plan.Children)
	}
	projectNode := plan.Children[0]
	if projectNode.Details != "columns=id" {
		t.Fatalf("projection details = %q", projectNode.Details)
	}
	if len(projectNode.OutputColumns) != 1 || projectNode.OutputColumns[0] != "id" {
		t.Fatalf("projection output schema = %#v", projectNode.OutputColumns)
	}
	if len(projectNode.Children) != 1 || projectNode.Children[0].Operation != "LazySource" {
		t.Fatalf("source child = %#v", projectNode.Children)
	}
	// The source node describes the source's own schema. It is expected to
	// retain "name"; only the Project node describes the narrowed row shape.
	sourceNode := projectNode.Children[0]
	if len(sourceNode.OutputColumns) != 2 || sourceNode.OutputColumns[0] != "id" || sourceNode.OutputColumns[1] != "name" {
		t.Fatalf("source schema = %#v", sourceNode.OutputColumns)
	}
	if got := filtered.Explain(); got != "Filter (predicates=2) [id]\n  Project (columns=id) [id]\n    LazySource (repeatable iterator factory) [id, name]" {
		t.Fatalf("unexpected Explain output:\n%s", got)
	}
}

func TestTablePlanIsDetachedAndHandlesMaterializedTables(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "x"}}, []Value{mustRecord(t, RecordField{Name: "x", Value: NumberFromInt64(7)})})
	if err != nil {
		t.Fatal(err)
	}
	plan := table.Plan()
	if plan.Operation != "Materialized" || plan.Details != "rows=1" {
		t.Fatalf("plan=%#v", plan)
	}
	plan.OutputColumns[0] = "mutated"
	if table.Plan().OutputColumns[0] != "x" {
		t.Fatal("Plan returned aliased column storage")
	}
	if got := table.Explain(); got != "Materialized (rows=1) [x]" {
		t.Fatalf("Explain=%q", got)
	}
}
