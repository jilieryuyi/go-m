package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8210CancelBuildIterator struct {
	row Value
	cancel context.CancelFunc
	nextCalls int
	closeCalls int
	closeErr error
}

func (it *p8210CancelBuildIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8210CancelBuildIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func TestStreamJoinRetriesBuildAfterCancellationAndCloseFailure(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	readRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	closeFailure := errors.New("canceled build iterator close failed")
	firstSource := &p8210CancelBuildIterator{
		row: readRow,
		cancel: cancel,
		closeErr: closeFailure,
	}
	factoryCalls := 0
	right, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return firstSource, nil
		}
		return &sliceTableIterator{rows: []Value{readRow}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	firstCtx := NewEvaluationContextWithContext(host)
	_, ok, firstErr := iterator.Next(firstCtx)
	if ok || !errors.Is(firstErr, context.Canceled) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("canceled build Next = (ok=%t, err=%v), want cancellation and source Close failure", ok, firstErr)
	}
	if iterator.closed {
		t.Fatal("Join became terminal after transient cancellation plus cleanup failure")
	}
	if firstSource.nextCalls != 1 || firstSource.closeCalls != 1 {
		t.Fatalf("first build source calls Next=%d Close=%d, want 1/1", firstSource.nextCalls, firstSource.closeCalls)
	}
	if firstCtx.BytesConsumed() != 0 {
		t.Fatalf("canceled build retained %d bytes, want reservation rollback", firstCtx.BytesConsumed())
	}

	retryCtx := NewEvaluationContext()
	row, ok, retryErr := iterator.Next(retryCtx)
	if retryErr != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", ok, retryErr)
	}
	id, found, err := row.FieldWithContext("id", retryCtx)
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 7", id, found, err)
	}
	if factoryCalls != 2 {
		t.Fatalf("build iterator factory calls = %d, want retry to reopen source exactly once", factoryCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after successful retry: %v", err)
	}
	if retryCtx.BytesConsumed() != 0 {
		t.Fatalf("retry context retained %d bytes after Close, want 0", retryCtx.BytesConsumed())
	}
}

type p8211CancelProbeIterator struct {
	row Value
	cancel context.CancelFunc
	nextCalls int
	closeCalls int
}

func (it *p8211CancelProbeIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8211CancelProbeIterator) Close() error {
	it.closeCalls++
	return nil
}

func TestStreamJoinRetriesProbeRowAfterCancellationWithoutRefetch(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	probeRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	buildRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(11)})
	probeSource := &p8211CancelProbeIterator{row: probeRow, cancel: cancel}
	probeFactoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		probeFactoryCalls++
		return probeSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{buildRow})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	firstCtx := NewEvaluationContextWithContext(host)
	_, ok, firstErr := iterator.Next(firstCtx)
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first probe Next = (ok=%t, err=%v), want cancellation", ok, firstErr)
	}
	if iterator.closed {
		t.Fatal("Join became terminal after transient probe cancellation")
	}
	if probeSource.nextCalls != 1 || probeSource.closeCalls != 0 {
		t.Fatalf("probe calls after cancellation: Next=%d Close=%d, want 1/0",
			probeSource.nextCalls, probeSource.closeCalls)
	}

	retryCtx := NewEvaluationContext()
	row, ok, retryErr := iterator.Next(retryCtx)
	if retryErr != nil || !ok {
		t.Fatalf("probe retry = (ok=%t, err=%v), want joined row", ok, retryErr)
	}
	id, found, err := row.FieldWithContext("id", retryCtx)
	if err != nil || !found || id.String() != "11" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 11", id, found, err)
	}
	if probeSource.nextCalls != 1 || probeSource.closeCalls != 0 || probeFactoryCalls != 1 {
		t.Fatalf("probe source was refetched/reopened: Next=%d Close=%d factory=%d, want 1/0/1",
			probeSource.nextCalls, probeSource.closeCalls, probeFactoryCalls)
	}

	_, ok, eofErr := iterator.Next(retryCtx)
	if ok || eofErr != nil {
		t.Fatalf("terminal probe Next = (ok=%t, err=%v), want clean EOF", ok, eofErr)
	}
	if probeSource.nextCalls != 2 || probeSource.closeCalls != 1 {
		t.Fatalf("probe source terminal calls: Next=%d Close=%d, want 2/1",
			probeSource.nextCalls, probeSource.closeCalls)
	}
}
