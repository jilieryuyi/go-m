package runtime

import (
	"errors"
	"testing"
)

type expandTableErrorIterator struct {
	readErr  error
	closeErr error
	closed   int
}

func (it *expandTableErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}

func (it *expandTableErrorIterator) Close() error {
	it.closed++
	return it.closeErr
}

func TestTableExpandTableColumnPreservesNestedReadAndCloseErrors(t *testing.T) {
	readErr := errors.New("nested source read failed")
	closeErr := errors.New("nested source close failed")
	iterator := &expandTableErrorIterator{readErr: readErr, closeErr: closeErr}
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewTable(
		[]TableColumn{{Name: "nested"}},
		[]Value{mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatal("expanded value is not a table")
	}
	_, err = expanded.Materialize(NewEvaluationContext(), 0)
	if !errors.Is(err, readErr) {
		t.Fatalf("materialization error %v does not preserve nested read error", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("materialization error %v does not preserve nested close error", err)
	}
	if iterator.closed != 1 {
		t.Fatalf("nested iterator closed %d times, want exactly once", iterator.closed)
	}
}
