package runtime

import (
	"testing"
)

type stopFoldingTestIterator struct {
	rows []Value
	index int
	closed int
}

func (it *stopFoldingTestIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx != nil {
		if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
	}
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *stopFoldingTestIterator) Close() error { it.closed++; return nil }

func TestTableStopFoldingPreservesLazyRowsAndMarksPlan(t *testing.T) {
	row1, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	row2, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(2)})
	if err != nil { t.Fatal(err) }
	opens := 0
	var last *stopFoldingTestIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		last = &stopFoldingTestIterator{rows: []Value{row1, row2}}
		return last, nil
	})
	if err != nil { t.Fatal(err) }

	result, err := tableStopFolding([]Value{TableValue(source)}, NewEvaluationContext())
	if err != nil { t.Fatalf("Table.StopFolding: %v", err) }
	stopped, ok := result.Table()
	if !ok || stopped == nil { t.Fatal("Table.StopFolding did not return a table") }
	if opens != 0 { t.Fatalf("source opened during construction %d times, want zero", opens) }
	plan := stopped.Plan()
	if plan.Operation != "StopFolding" || plan.Details != "query-folding barrier" {
		t.Fatalf("plan=%+v, want StopFolding boundary", plan)
	}
	if len(plan.Children) != 1 || plan.Children[0].Operation != "LazySource" {
		t.Fatalf("plan children=%+v, want original lazy source", plan.Children)
	}
	count, err := stopped.CountRows(NewEvaluationContext())
	if err != nil || count != 2 { t.Fatalf("row count=%d err=%v, want 2", count, err) }
	if opens != 1 { t.Fatalf("source opens=%d, want 1", opens) }
	if last == nil || last.closed != 1 { t.Fatalf("source iterator close=%v, want exactly once", last) }
}

func TestTableStopFoldingRejectsNonTable(t *testing.T) {
	if _, err := tableStopFolding([]Value{NumberFromInt64(1)}, NewEvaluationContext()); err == nil {
		t.Fatal("Table.StopFolding accepted a non-table value")
	}
}

func TestTableStopFoldingAvailableThroughMStandardLibrary(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.RowCount(Table.StopFolding(Table.FromRecords({[id = 1], [id = 2]})))`)
	if value.String() != "2" { t.Fatalf("Table.StopFolding row count=%s, want 2", value.String()) }
}

func TestTableStopFoldingIsRegisteredAsUnaryFunction(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	tableModule, ok := library["Table"]
	if !ok { t.Fatal("Table module is missing") }
	value, found := tableModule.Field("StopFolding")
	if !found || value.Kind() != KindFunction {
		t.Fatalf("Table.StopFolding=%v found=%t, want function", value, found)
	}
}
