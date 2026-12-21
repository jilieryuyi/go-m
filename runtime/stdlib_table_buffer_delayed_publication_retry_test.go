package runtime

import (
	"context"
	"errors"
	"testing"
)

type delayedBufferCancelAtEOFAfterRowsIterator struct {
	rows   []Value
	index  int
	cancel context.CancelFunc
	closed int
}

func (it *delayedBufferCancelAtEOFAfterRowsIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	it.cancel()
	return Value{}, false, nil
}

func (it *delayedBufferCancelAtEOFAfterRowsIterator) Close() error {
	it.closed++
	return nil
}

func (it *delayedBufferCancelAtEOFAfterRowsIterator) tableIteratorCleanupPending() bool { return false }

// A consumer can be canceled more than once after the shared snapshot has
// already been published. Neither cancellation may discard the snapshot or
// advance the consumer's snapshot cursor.
func TestTableBufferDelayedPublishedSnapshotSurvivesRepeatedConsumerCancellation(t *testing.T) {
	rows := []Value{retryTestRow(601), retryTestRow(602), retryTestRow(603)}
	firstHost, cancelFirst := context.WithCancel(context.Background())
	sourceIterator := &delayedBufferCancelAtEOFAfterRowsIterator{
		rows: rows, cancel: cancelFirst,
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(firstHost)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after snapshot publication", ok, nextErr)
	}
	if opens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("after publication opens=%d source closes=%d, want one each", opens, sourceIterator.closed)
	}

	secondHost, cancelSecond := context.WithCancel(context.Background())
	cancelSecond()
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(secondHost)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("second Next=(ok=%t, err=%v), want pre-canceled consumer context", ok, nextErr)
	}

	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("resumed Next: %v", nextErr)
		}
		if !ok {
			break
		}
		count++
	}
	if count != len(rows) {
		t.Fatalf("resumed rows=%d, want %d; cancellation advanced or discarded the snapshot cursor", count, len(rows))
	}
	if opens != 1 || sourceIterator.closed != 1 {
		t.Fatalf("resuming published snapshot reopened source: opens=%d closes=%d, want one each", opens, sourceIterator.closed)
	}

	independent, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	independentCount := 0
	for {
		_, ok, nextErr := independent.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("independent reader Next: %v", nextErr)
		}
		if !ok {
			break
		}
		independentCount++
	}
	if independentCount != len(rows) || opens != 1 {
		t.Fatalf("independent reader rows=%d opens=%d, want %d rows with one source open", independentCount, opens, len(rows))
	}
}


// A canceled reader waiting behind an active materializer must not consume
// the gate token or prevent a later reader from publishing the shared snapshot.
func TestTableBufferDelayedCanceledGateWaiterLeavesGateAvailable(t *testing.T) {
	rows := []Value{retryTestRow(801), retryTestRow(802)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &trackedBufferTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableBuffer([]Value{TableValue(source), delayedBufferOptions(t, 1)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	buffered, _ := value.Table()
	iterator, err := buffered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	delayed, ok := iterator.(*delayedBufferIterator)
	if !ok || delayed.state == nil {
		t.Fatalf("iterator type/state = %T/%v, want delayed buffer iterator with state", iterator, delayed)
	}

	// Simulate another reader currently owning the shared materialization gate.
	<-delayed.state.gate
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, rowOK, nextErr := iterator.Next(NewEvaluationContextWithContext(cancelled)); rowOK || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("canceled gate waiter Next=(ok=%t, err=%v), want context.Canceled", rowOK, nextErr)
	}
	// Restore the simulated owner's token and prove the canceled waiter did
	// not leave the gate unavailable or corrupt the shared publication state.
	delayed.state.gate <- struct{}{}
	if _, rowOK, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !rowOK {
		t.Fatalf("reader after canceled wait Next=(ok=%t, err=%v), want first row", rowOK, nextErr)
	}
	if opens != 1 || delayed.state.snapshot == nil {
		t.Fatalf("source opens=%d snapshot=%v, want one open and published snapshot", opens, delayed.state.snapshot != nil)
	}
}
