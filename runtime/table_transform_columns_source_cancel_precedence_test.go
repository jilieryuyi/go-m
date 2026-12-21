package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-887: source iterator failures obey the same cancellation precedence as
// transform callbacks. A racing cancellation must not terminally close the
// TransformColumns pipeline.
func TestTransformColumnsSourceErrorConcurrentWithCancellationRemainsRetryable(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(887)})
	host, cancel := context.WithCancel(context.Background())
	sourceErr := errors.New("source failed while canceling")
	source := &p10887CancelingSourceIterator{row: row, cancel: cancel, sourceErr: sourceErr}
	iterator := &transformColumnsTableIterator{inner: source}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after cancellation: Next=%d Close=%d, want 1/0", source.nextCalls, source.closeCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "887" {
		t.Fatalf("retry row id=%v found=%t, want 887", id, found)
	}
	if source.nextCalls != 2 || source.closeCalls != 0 {
		t.Fatalf("after retry: Next=%d Close=%d, want 2/0", source.nextCalls, source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

type p10887CancelingSourceIterator struct {
	row Value
	cancel context.CancelFunc
	sourceErr error
	nextCalls int
	closeCalls int
}

func (it *p10887CancelingSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return Value{}, false, it.sourceErr
	}
	if it.nextCalls == 2 { return it.row, true, nil }
	return Value{}, false, nil
}

func (it *p10887CancelingSourceIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p10887CancelingSourceIterator) tableIteratorCleanupPending() bool { return false }
