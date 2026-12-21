package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// groupEqualityBoundaryContext becomes canceled only after the right nested
// iterator reports EOF. valueEqualityState can then finish and cache equality;
// the outer Group cancellation check observes cancellation immediately after
// the completed comparison returns.
type groupEqualityBoundaryContext struct {
	done <-chan struct{}
	cancelAtEOF *bool
	cancelOnce *sync.Once
	cancel func()
}

func newGroupEqualityBoundaryContext(cancelAtEOF *bool) *groupEqualityBoundaryContext {
	done := make(chan struct{})
	var once sync.Once
	return &groupEqualityBoundaryContext{
		done: done,
		cancelAtEOF: cancelAtEOF,
		cancelOnce: &once,
		cancel: func() { once.Do(func() { close(done) }) },
	}
}

func (ctx *groupEqualityBoundaryContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (ctx *groupEqualityBoundaryContext) Done() <-chan struct{} { return ctx.done }
func (ctx *groupEqualityBoundaryContext) Value(any) any { return nil }
func (ctx *groupEqualityBoundaryContext) Err() error {
	if ctx.cancelAtEOF != nil && *ctx.cancelAtEOF {
		ctx.cancel()
	}
	select {
	case <-ctx.done:
		return context.Canceled
	default:
		return nil
	}
}

type groupEqualityBoundaryIterator struct {
	row Value
	index int
	cancelAtEOF *bool
	closeCalls int
}

func (it *groupEqualityBoundaryIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index == 0 {
		it.index++
		return it.row, true, nil
	}
	if it.cancelAtEOF != nil {
		*it.cancelAtEOF = true
	}
	return Value{}, false, nil
}

func (it *groupEqualityBoundaryIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *groupEqualityBoundaryIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingRetainsCompletedNestedEqualityAtCancellationBoundary(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	cancelAtEOF := false
	host := newGroupEqualityBoundaryContext(&cancelAtEOF)

	leftIterator := &groupEqualityBoundaryIterator{row: nestedRow}
	rightIterator := &groupEqualityBoundaryIterator{row: nestedRow, cancelAtEOF: &cancelAtEOF}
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
	groupIterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer groupIterator.Close()
	iterator, ok := groupIterator.(*localGroupStreamingIterator)
	if !ok { t.Fatalf("GroupLocalStreaming iterator = %T", groupIterator) }

	firstContext := NewEvaluationContextWithContext(host)
	_, ok, err = iterator.Next(firstContext)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after completed equality", ok, err)
	}
	if iterator.closed {
		t.Fatal("GroupLocalStreaming closed after a context-scoped cancellation")
	}
	if iterator.candidateEquality == nil || !iterator.candidateEquality.done || !iterator.candidateEquality.equal {
		t.Fatal("completed nested equality checkpoint was not retained across cancellation")
	}
	reservation := iterator.retainedReservation
	if reservation == nil || reservation.Context() != firstContext || reservation.Bytes() != 24 {
		t.Fatalf("retained reservation=%#v, want 24 bytes owned by canceled context", reservation)
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 23)
	if _, ok, retryErr := iterator.Next(tooSmall); ok || !errors.Is(retryErr, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer retry=(ok=%t, err=%v), want byte-limit error", ok, retryErr)
	}
	if iterator.candidateEquality == nil || !iterator.candidateEquality.done || reservation.Context() != firstContext ||
		reservation.Bytes() != 24 || firstContext.BytesConsumed() != 24 || tooSmall.BytesConsumed() != 0 {
		t.Fatal("failed transfer changed completed equality checkpoint or reservation ownership")
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want one grouped row", ok, err)
	}
	key, found := result.Field("key")
	if !found || key.Kind() != KindTable {
		t.Fatalf("group key=%v found=%t, want nested table", key, found)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("nested iterator factories left=%d right=%d, want exactly one each", leftFactoryCalls, rightFactoryCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly one each", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
}
