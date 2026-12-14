package runtime

import (
	"context"
	"errors"
	"testing"
)

type groupRetryKeyIterator struct {
	row Value
	cancel context.CancelFunc
	delivered bool
	nextCalls int
	closeCalls int
	closeErr error
}

func (it *groupRetryKeyIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	if it.cancel != nil {
		it.cancel()
	}
	return it.row, true, nil
}

func (it *groupRetryKeyIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *groupRetryKeyIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingResumesNestedKeyEqualityAfterCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel}
	rightIterator := &groupRetryKeyIterator{row: nestedRow}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil { t.Fatal(err) }
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil { t.Fatal(err) }

	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }

	_, ok, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation", ok, firstErr)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found := row.Field("key")
	if !found || key.Kind() != KindTable {
		t.Fatalf("group key=%v found=%t, want nested table", key, found)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("nested iterator factories left=%d right=%d, want one each (comparison state must resume)", leftFactoryCalls, rightFactoryCalls)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 3 {
		t.Fatalf("nested iterator Next calls left=%d right=%d, want 2 each", leftIterator.nextCalls, rightIterator.nextCalls)
	}

	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly once", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("group iterator Close: %v", err)
	}
}

func TestGroupLocalStreamingClosePropagatesPendingKeyEqualityErrors(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftCloseErr := errors.New("left nested key close failed")
	rightCloseErr := errors.New("right nested key close failed")
	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel, closeErr: leftCloseErr}
	rightIterator := &groupRetryKeyIterator{row: nestedRow, closeErr: rightCloseErr}
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return leftIterator, nil })
	if err != nil { t.Fatal(err) }
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return rightIterator, nil })
	if err != nil { t.Fatal(err) }
	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	_, _, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if !errors.Is(firstErr, context.Canceled) { t.Fatalf("first Next error=%v, want cancellation", firstErr) }

	closeErr := iterator.Close()
	if !errors.Is(closeErr, leftCloseErr) || !errors.Is(closeErr, rightCloseErr) {
		t.Fatalf("Close error=%v, want both nested iterator close failures", closeErr)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly once", leftIterator.closeCalls, rightIterator.closeCalls)
	}
}
