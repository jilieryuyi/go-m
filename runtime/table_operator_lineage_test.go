package runtime

import (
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
