package runtime

import (
	"testing"
)

func TestTableViewCompositionExplicitCloseReleasesOpenedSourceOnce(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(81)})
	if err != nil {
		t.Fatal(err)
	}
	inner := &tableViewSingleRowCloseIterator{row: row}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !ok {
		t.Fatalf("first Next ok=%v err=%v, want one row", ok, nextErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit close: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated close: %v", err)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("source Next=%d Close=%d, want 1/1", inner.nextCalls, inner.closeCalls)
	}
}

func TestTableViewTransformRowsCompositionClosesSourceAtEOF(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(82)})
	if err != nil {
		t.Fatal(err)
	}
	inner := &tableViewSingleRowCloseIterator{row: row}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedCleanupIdentity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			transformCalls++
			return args[0], nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(view), transform}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("first item: %v", err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); err == nil {
		t.Fatal("demand beyond the single row succeeded")
	}
	if _, err := result.ListItem(NewEvaluationContext(), 2); err == nil {
		t.Fatal("repeated demand beyond EOF succeeded")
	}
	if inner.nextCalls != 2 || inner.closeCalls != 1 || transformCalls != 1 {
		t.Fatalf("source Next=%d Close=%d transform=%d, want 2/1/1", inner.nextCalls, inner.closeCalls, transformCalls)
	}
}
