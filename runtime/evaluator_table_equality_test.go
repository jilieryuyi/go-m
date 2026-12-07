package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableEqualityResumesAfterIteratorFactoryFailure(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}

	factoryErr := errors.New("temporary iterator initialization failure")
	factoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	context := NewEvaluationContext()

	equal, err := state.Next(context)
	if !errors.Is(err, factoryErr) {
		t.Fatalf("first equality attempt error = %v, want %v", err, factoryErr)
	}
	if equal {
		t.Fatal("failed equality attempt unexpectedly returned equal")
	}

	equal, err = state.Next(context)
	if err != nil {
		t.Fatalf("resumed equality attempt: %v", err)
	}
	if !equal {
		t.Fatal("resumed equality attempt = false, want true")
	}
	if factoryCalls != 2 {
		t.Fatalf("left iterator factory calls = %d, want 2", factoryCalls)
	}
}

type equalityCloseTrackingIterator struct {
	rows []Value
	index int
	closed bool
}

func (it *equalityCloseTrackingIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *equalityCloseTrackingIterator) Close() error {
	it.closed = true
	it.rows = nil
	return nil
}

func TestTableEqualityClosesFirstIteratorWhenSecondFactoryFails(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}

	var firstAttempt *equalityCloseTrackingIterator
	leftCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftCalls++
		iterator := &equalityCloseTrackingIterator{rows: []Value{row}}
		if leftCalls == 1 {
			firstAttempt = iterator
		}
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	factoryErr := errors.New("temporary right iterator initialization failure")
	rightCalls := 0
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightCalls++
		if rightCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	context := NewEvaluationContext()
	if _, err := state.Next(context); !errors.Is(err, factoryErr) {
		t.Fatalf("first equality attempt error = %v, want %v", err, factoryErr)
	}
	if firstAttempt == nil || !firstAttempt.closed {
		t.Fatal("left iterator was not closed after right iterator initialization failed")
	}

	equal, err := state.Next(context)
	if err != nil {
		t.Fatalf("resumed equality attempt: %v", err)
	}
	if !equal {
		t.Fatal("resumed equality attempt = false, want true")
	}
	if leftCalls != 2 || rightCalls != 2 {
		t.Fatalf("iterator factory calls = left %d, right %d; want 2 each", leftCalls, rightCalls)
	}
}


type equalityCancelOnReadIterator struct {
	row Value
	cancel context.CancelFunc
	delivered bool
	closed bool
}

func (it *equalityCancelOnReadIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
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

func (it *equalityCancelOnReadIterator) Close() error {
	it.closed = true
	return nil
}

func TestValuesEqualWithContextClosesTableIteratorsAfterCancellation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftIterator := &equalityCancelOnReadIterator{row: row, cancel: cancel}
	rightIterator := &equalityCancelOnReadIterator{row: row}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithContext(host)
	if equal, err := valuesEqualWithContext(TableValue(left), TableValue(right), ctx); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("equality = (%t, %v), want cancellation", equal, err)
	}
	if !leftIterator.closed || !rightIterator.closed {
		t.Fatalf("iterator close state: left=%t right=%t, want both closed", leftIterator.closed, rightIterator.closed)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after one-shot equality cancellation = %d, want 0", got)
	}
}

func TestTableEqualityReleasesTemporarySchemaIndexBudget(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	left, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContext()
	equal, err := valuesEqualWithContext(TableValue(left), TableValue(right), ctx)
	if err != nil || !equal {
		t.Fatalf("equality = (%t, %v), want equal", equal, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after table equality = %d, want 0", got)
	}
}
