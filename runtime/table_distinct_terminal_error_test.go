package runtime

import (
	"errors"
	"testing"
)

type distinctTerminalSource struct {
	row Value
	err error
	nextCalls int
	closeCalls int
}

func (it *distinctTerminalSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 { return it.row, true, nil }
	if it.err != nil { return Value{}, false, it.err }
	return Value{}, false, nil
}
func (it *distinctTerminalSource) Close() error {
	it.closeCalls++
	return errors.New("distinct source close failed")
}

func TestDistinctPermanentKeyErrorClosesSourceAndCachesTerminalResult(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	sourceErr := errors.New("source read failed")
	source := &distinctTerminalSource{row: row, err: sourceErr}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"missing"}}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("first Next = (ok=%t, err=%v), want permanent missing-key error", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, ErrTypeMismatch) {
		t.Fatalf("Next after terminal error = (ok=%t, err=%v), want cached terminal error", ok, retryErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls after terminal retry: Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
}
