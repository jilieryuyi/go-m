package runtime

import (
	"math"
	"testing"
)

func TestAddIndexColumnIsLazyAndRepeatable(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "value", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "value", Value: TextValue("c")}),
	}
	opened := 0
	source, err := NewLazyTable([]TableColumn{{Name: "value", TypeName: "text"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }

	indexed, err := source.AddIndexColumn(nil, "row_id", 10, 5)
	if err != nil { t.Fatal(err) }
	if opened != 0 { t.Fatalf("source opened during construction: %d", opened) }
	if got := indexed.Columns(); len(got) != 2 || got[1].Name != "row_id" || got[1].TypeName != "number" {
		t.Fatalf("unexpected schema: %#v", got)
	}

	first, err := indexed.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	want := []int64{10, 15, 20}
	for i, row := range first.Rows() {
		value, found := row.Field("row_id")
		if !found { t.Fatalf("row %d missing index", i) }
		number, ok := value.Number()
		if !ok || !number.IsInt() || number.Num().Int64() != want[i] {
			t.Fatalf("row %d index = %v, want %d", i, value, want[i])
		}
	}
	second, err := indexed.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if len(second.Rows()) != 3 || opened != 2 {
		t.Fatalf("repeat traversal rows=%d opens=%d", len(second.Rows()), opened)
	}
}

func TestAddIndexColumnValidatesBeforeOpeningSource(t *testing.T) {
	opened := 0
	source, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	if _, err := source.AddIndexColumn(nil, "", 0, 1); err == nil { t.Fatal("expected empty-name error") }
	if _, err := source.AddIndexColumn(nil, "value", 0, 1); err == nil { t.Fatal("expected duplicate-name error") }
	if opened != 0 { t.Fatalf("invalid operation opened source %d times", opened) }
}

func TestAddIndexColumnDetectsOverflow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2)}),
	}
	source, err := NewTable([]TableColumn{{Name: "value"}}, rows)
	if err != nil { t.Fatal(err) }
	indexed, err := source.AddIndexColumn(nil, "idx", math.MaxInt64, 1)
	if err != nil { t.Fatal(err) }
	if _, err := indexed.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected index overflow")
	}
}

func TestAddIndexColumnExposesPassThroughLineageOnly(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("one")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.AddIndexColumn(nil, "row_number", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	plan := result.Plan()
	if plan.Operation != "AddIndexColumn" {
		t.Fatalf("plan operation = %q", plan.Operation)
	}
	if len(plan.Children) != 1 {
		t.Fatalf("plan children = %d, want 1", len(plan.Children))
	}
	if len(plan.ColumnLineage) != 2 {
		t.Fatalf("lineage = %#v, want only two pass-through mappings", plan.ColumnLineage)
	}
	for i, name := range []string{"id", "label"} {
		lineage := plan.ColumnLineage[i]
		if lineage.OutputName != name || lineage.SourceName != name {
			t.Errorf("lineage[%d] = %#v, want identity mapping for %q", i, lineage, name)
		}
	}
	for _, lineage := range plan.ColumnLineage {
		if lineage.OutputName == "row_number" {
			t.Fatal("generated row index must not claim an input-column source")
		}
	}
}
