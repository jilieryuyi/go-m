package runtime

import (
	"context"
	"errors"
	"testing"
)

type compositionCloseIterator struct {
	inner TableRowIterator
	onClose func()
}

func (it *compositionCloseIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.inner.Next(context)
}

func (it *compositionCloseIterator) Close() error {
	err := it.inner.Close()
	if it.onClose != nil {
		it.onClose()
		it.onClose = nil
	}
	return err
}

func (it *compositionCloseIterator) tableIteratorCleanupPending() bool { return false }


func TestStandardLibraryReverseRowsThenRemoveRowsComposition(t *testing.T) {
	source := `Table.ToRecords(Table.RemoveRows(Table.ReverseRows(Table.FromRecords({[id = 1], [id = 2], [id = 3], [id = 4], [id = 5]})), 1, 2))`
	want := `{[id = 5], [id = 2], [id = 1]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("ReverseRows then RemoveRows = %s, want %s", got, want)
	}
}

func TestStandardLibraryRemoveRowsThenReverseRowsComposition(t *testing.T) {
	source := `Table.ToRecords(Table.ReverseRows(Table.RemoveRows(Table.FromRecords({[id = 1], [id = 2], [id = 3], [id = 4], [id = 5]}), 1, 2)))`
	want := `{[id = 5], [id = 4], [id = 1]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("RemoveRows then ReverseRows = %s, want %s", got, want)
	}
}

func TestReverseRemoveLazyCompositionIsRepeatableAndClosesSources(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4), retryTestRow(5)}
	opens := 0
	closes := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &compositionCloseIterator{inner: &sliceTableIterator{rows: rows}, onClose: func() { closes++ }}, nil
	})
	if err != nil { t.Fatal(err) }

	reversed, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	result, err := reversed.RemoveRowsLazy(1, 2)
	if err != nil { t.Fatal(err) }
	if result.Plan().Operation != "RemoveRows" { t.Fatalf("plan operation = %q, want RemoveRows", result.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, err := result.Materialize(NewEvaluationContext(), 0)
		if err != nil { t.Fatalf("pass %d: %v", pass, err) }
		got := materialized.Rows()
		if len(got) != 3 { t.Fatalf("pass %d rows = %d, want 3", pass, len(got)) }
		for i, want := range []int64{5, 2, 1} {
			value, found := got[i].Field("id")
			if !found { t.Fatalf("pass %d row %d missing id", pass, i) }
			number, valid := value.Number()
			if !valid || number.Num().Int64() != want {
				t.Fatalf("pass %d row %d id = %v, want %d", pass, i, value, want)
			}
		}
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
	if closes != 2 { t.Fatalf("source closes = %d, want 2", closes) }
}

func TestReverseRemoveLazyCompositionResumesAfterTransientSourceError(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4), retryTestRow(5)}
	opens := 0
	var upstream *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		upstream = &retryOnceTableIterator{rows: rows}
		return upstream, nil
	})
	if err != nil { t.Fatal(err) }
	reversed, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	result, err := reversed.RemoveRowsLazy(1, 2)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first composed Next = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	for i, want := range []int64{5, 2, 1} {
		row := nextRetryTestRow(t, iterator)
		value, found := row.Field("id")
		if !found { t.Fatalf("row %d missing id", i) }
		number, valid := value.Number()
		if !valid || number.Num().Int64() != want {
			t.Fatalf("row %d id = %v, want %d", i, value, want)
		}
	}
	if opens != 1 { t.Fatalf("source opens = %d, want 1", opens) }
	if upstream == nil || !upstream.closed { t.Fatal("upstream iterator was not closed after successful retry") }
}
