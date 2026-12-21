package runtime

import (
	"context"
	"errors"
	"testing"
)

func tableViewForComposition(t *testing.T, source *Table, rows *Table) *Table {
	t.Helper()
	getRows := FunctionValue(&NativeFunction{
		Name: "test.composedGetRows",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return TableValue(rows), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	value, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	view, ok := value.Table()
	if !ok {
		t.Fatalf("Table.View returned %v, want table", value.Kind())
	}
	return view
}

func TestTableViewTransformRowsCompositionRetriesTransientSourceFailure(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(31)})
	if err != nil {
		t.Fatal(err)
	}
	inner := &tableViewRetryIterator{row: row}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)

	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedIdentity",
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

	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first demand error = %v, want cancellation", err)
	}
	value, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("retry demand: %v", err)
	}
	got, found, err := value.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || got.String() != "31" {
		t.Fatalf("retried row id=%v found=%v err=%v, want 31", got, found, err)
	}
	if inner.nextCalls != 2 || transformCalls != 1 {
		t.Fatalf("source Next=%d transform=%d, want 2/1", inner.nextCalls, transformCalls)
	}
}

func TestTableViewTransformRowsCompositionReplaysPermanentSourceFailure(t *testing.T) {
	source := tableViewTestSource(t)
	permanentErr := errors.New("composed source failure")
	inner := &tableViewPermanentErrorIterator{err: permanentErr}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedIdentity",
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

	for attempt := 0; attempt < 2; attempt++ {
		_, demandErr := result.ListItem(NewEvaluationContext(), 0)
		if !errors.Is(demandErr, permanentErr) {
			t.Fatalf("demand %d error=%v, want permanent source error", attempt+1, demandErr)
		}
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 || transformCalls != 0 {
		t.Fatalf("source Next=%d Close=%d transform=%d, want 1/1/0", inner.nextCalls, inner.closeCalls, transformCalls)
	}
}

func TestTableViewTransformRowsCompositionPublishesCompletedCallbackAfterCancellation(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(72)})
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

	host, cancel := context.WithCancel(context.Background())
	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedCancelAfterTransform",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			transformCalls++
			value, found, fieldErr := args[0].FieldWithContext("id", NewEvaluationContext())
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, errors.New("id field missing")
			}
			cancel()
			return value, nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(view), transform}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first demand error=%v, want cancellation", err)
	}
	got, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "72" {
		t.Fatalf("retry item=%v err=%v, want 72", got, err)
	}
	if transformCalls != 1 || inner.nextCalls != 1 {
		t.Fatalf("transform calls=%d source Next=%d, want 1/1", transformCalls, inner.nextCalls)
	}
}
