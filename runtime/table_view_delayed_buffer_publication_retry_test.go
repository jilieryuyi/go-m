package runtime

import (
	"context"
	"errors"
	"testing"
)

type delayedBufferViewCancelAtEOFIterator struct {
	rows   []Value
	index  int
	cancel context.CancelFunc
	closed int
}

func (it *delayedBufferViewCancelAtEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	it.cancel()
	return Value{}, false, nil
}

func (it *delayedBufferViewCancelAtEOFIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferViewCancelAtEOFIterator) tableIteratorCleanupPending() bool { return false }

// Table.View must preserve a completed Table.Buffer delayed snapshot when the
// consumer is canceled at the publication boundary. Retrying the view must
// continue against the published snapshot rather than rematerializing source.
func TestTableViewOverDelayedBufferRetriesAfterSnapshotPublicationCancellation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(845)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	sourceIterator := &delayedBufferViewCancelAtEOFIterator{
		rows: []Value{row},
		cancel: cancel,
	}
	sourceOpens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		sourceOpens++
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	bufferedValue, err := tableBuffer([]Value{
		TableValue(source),
		delayedBufferOptions(t, 1),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Buffer delayed: %v", err)
	}
	buffered, ok := bufferedValue.Table()
	if !ok {
		t.Fatal("Table.Buffer did not return a table")
	}

	getRows := FunctionValue(&NativeFunction{
		Name: "test.delayedBufferViewGetRows",
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return TableValue(buffered), nil
		},
	})
	handlers := tableViewHandlersValue(t, RecordField{Name: "GetRows", Value: getRows})
	viewValue, err := tableView([]Value{TableValue(source), handlers}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.View: %v", err)
	}
	view, ok := viewValue.Table()
	if !ok {
		t.Fatal("Table.View did not return a table")
	}
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first view Next=(ok=%t, err=%v), want cancellation after delayed snapshot publication", ok, nextErr)
	}
	if sourceOpens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("after cancellation source opens=%d closes=%d, want exactly one each", sourceOpens, sourceIterator.closed)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry view Next=(row=%v, ok=%t, err=%v)", got, ok, err)
	}
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "845" {
		t.Fatalf("retry row id=%v found=%t err=%v, want 845", id, found, err)
	}
	if sourceOpens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("retry rematerialized source: opens=%d closes=%d, want 1/1", sourceOpens, sourceIterator.closed)
	}

	// A fresh Table.View iterator must also see the same retained snapshot.
	independent, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer independent.Close()
	independentRow, independentOK, independentErr := independent.Next(NewEvaluationContext())
	if independentErr != nil || !independentOK {
		t.Fatalf("independent view Next=(row=%v, ok=%t, err=%v)", independentRow, independentOK, independentErr)
	}
	independentID, found, fieldErr := independentRow.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || independentID.String() != "845" {
		t.Fatalf("independent row id=%v found=%t err=%v, want 845", independentID, found, fieldErr)
	}
	if sourceOpens != 1 {
		t.Fatalf("independent view reopened delayed source %d times, want once", sourceOpens)
	}
}
