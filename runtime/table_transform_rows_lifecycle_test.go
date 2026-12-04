package runtime

import "testing"

func TestTableTransformRowsOpensSourceOnlyOnFirstDemand(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	opens := 0
	closes := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{
			rows: []Value{row},
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableTransformRows([]Value{
		TableValue(table),
		FunctionValue(&NativeFunction{
			Name: "Identity",
			Parameters: []NativeParameter{{Name: "row"}},
			Implementation: func(args []Value) (Value, error) { return args[0], nil },
		}),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 || closes != 0 {
		t.Fatalf("before demand: opens=%d closes=%d; want 0/0", opens, closes)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatal(err)
	}
	if opens != 1 {
		t.Fatalf("opens after first demand = %d, want 1", opens)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); err == nil {
		t.Fatal("read beyond end succeeded")
	}
	if closes != 1 {
		t.Fatalf("closes after exhaustion = %d, want 1", closes)
	}
}

type countingTransformRowsIterator struct {
	rows []Value
	index int
	onClose func()
}

func (it *countingTransformRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *countingTransformRowsIterator) Close() error {
	if it.onClose != nil {
		it.onClose()
	}
	return nil
}
