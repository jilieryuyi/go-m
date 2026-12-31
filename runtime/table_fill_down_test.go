package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStandardLibraryTableFillDown(t *testing.T) {
	source := `Table.ToRows(Table.FillDown(Table.FromRows({{1, "A"}, {null, null}, {2, null}, {null, "B"}}, {"id", "name"}), {"id", "name"}))`
	got := evalToString(t, source)
	want := `{{1, "A"}, {1, "A"}, {2, "A"}, {2, "B"}}`
	if got != want {
		t.Fatalf("Table.FillDown = %s, want %s", got, want)
	}
}

func TestTableFillDownIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	rows := []Value{}
	for _, pair := range []struct{ id Value; name Value }{
		{NumberFromInt64(1), TextValue("one")},
		{NullValue(), NullValue()},
		{NumberFromInt64(3), NullValue()},
	} {
		row, err := RecordValue(RecordField{Name: "id", Value: pair.id}, RecordField{Name: "name", Value: pair.name})
		if err != nil { t.Fatal(err) }
		rows = append(rows, row)
	}
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"name", TypeName:"text", Optional:true}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableFillDown([]Value{TableValue(source), ListValue(TextValue("id"), TextValue("name"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatal("result is not a table") }
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "FillDown" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if materialized.RowCount() != 3 { t.Fatalf("pass %d row count = %d", pass, materialized.RowCount()) }
		got := materialized.Rows()[1].String()
		if got != `[id = 1, name = "one"]` { t.Fatalf("pass %d filled row = %s", pass, got) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableFillDownRejectsInvalidColumns(t *testing.T) {
	for _, columns := range []Value{
		ListValue(),
		ListValue(TextValue("missing")),
		ListValue(TextValue("id"), TextValue("id")),
		ListValue(TextValue("")),
	} {
		table, err := NewTable([]TableColumn{{Name:"id", TypeName:"number"}}, nil)
		if err != nil { t.Fatal(err) }
		if _, err := tableFillDown([]Value{TableValue(table), columns}, NewEvaluationContext()); err == nil {
			t.Errorf("columns %s: expected validation error", columns.String())
		}
	}
}

type cancelAfterFirstFillDownRowIterator struct {
	rows []Value
	index int
	cancel context.CancelFunc
}

func (it *cancelAfterFirstFillDownRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	if it.index == 1 && it.cancel != nil { it.cancel() }
	return row, true, nil
}
func (it *cancelAfterFirstFillDownRowIterator) Close() error { return nil }

func (it *cancelAfterFirstFillDownRowIterator) tableIteratorCleanupPending() bool { return false }

func TestTableFillDownResumesSourceRowAfterCancellation(t *testing.T) {
	first, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(29)})
	if err != nil { t.Fatal(err) }
	second, err := RecordValue(RecordField{Name: "id", Value: NullValue()})
	if err != nil { t.Fatal(err) }
	host, cancel := context.WithCancel(context.Background())
	sourceIterator := &cancelAfterFirstFillDownRowIterator{rows: []Value{first, second}, cancel: cancel}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number", Optional: true}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	value, err := tableFillDown([]Value{TableValue(source), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation after source acquisition", ok, err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry first row = (ok=%v, err=%v), want cached row", ok, err) }
	id, found := got.Field("id")
	if !found || id.String() != "29" { t.Fatalf("first retry id = %v found=%v, want 29", id, found) }

	got, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second row = (ok=%v, err=%v), want filled row", ok, err) }
	id, found = got.Field("id")
	if !found || id.String() != "29" { t.Fatalf("second row id = %v found=%v, want carried value 29", id, found) }
	if sourceIterator.index != 2 { t.Fatalf("source rows consumed = %d, want 2", sourceIterator.index) }
}
