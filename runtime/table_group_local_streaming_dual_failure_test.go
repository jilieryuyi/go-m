package runtime

import (
	"errors"
	"testing"
)

type p8207GroupDualFailureSource struct {
	nextErr error
	closeErr error
	nextCalls int
	closeCalls int
}

func (it *p8207GroupDualFailureSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *p8207GroupDualFailureSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8207GroupDualFailureSource) tableIteratorCleanupPending() bool { return false }

func TestLocalStreamingGroupPreservesReadAndCloseFailures(t *testing.T) {
	readFailure := errors.New("group source read failed")
	closeFailure := errors.New("group source close failed")
	source := &p8207GroupDualFailureSource{nextErr: readFailure, closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := table.GroupLocalStreaming([]string{"region"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, readFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("Next()=(ok=%t, err=%v), want both read and close failures", ok, firstErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, readFailure) || !errors.Is(retryErr, closeFailure) {
		t.Fatalf("repeated Next()=(ok=%t, err=%v), want both cached failures", ok, retryErr)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
		t.Fatalf("Close()=%v, want cached close failure", closeErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
}

func TestLocalStreamingGroupPublishesFinalRowBeforeDualCleanupFailures(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	const retainedBytes int64 = 64
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("reserve final group: %v", err)
	}
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject retained-byte ledger mismatch")
	}

	closeFailure := errors.New("final source close failed")
	source := &p8207GroupDualFailureSource{closeErr: closeFailure}
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "id", TypeName: "number"}},
		keys: []string{"id"},
		active: true,
		activeKeys: []Value{NumberFromInt64(7)},
		activeRows: []Value{row},
		sourceDone: true,
		retainedReservation: reservation,
		resourceContext: ctx,
	}

	result, ok, firstErr := iterator.Next(ctx)
	if firstErr != nil || !ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want the completed final row before cleanup diagnostics", ok, firstErr)
	}
	id, found := result.Field("id")
	if number, numeric := id.Number(); !found || !numeric || number.RatString() != "7" {
		t.Fatalf("final group row id=%v found=%t, want 7", id, found)
	}

	_, ok, cleanupErr := iterator.Next(ctx)
	if ok || !errors.Is(cleanupErr, closeFailure) || !errors.Is(cleanupErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want both source-close and reservation-refund failures", ok, cleanupErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
	if iterator.retainedReservation != reservation {
		t.Fatal("failed final reservation refund lost its retryable owner")
	}
}
