package runtime

import (
	"errors"
	"testing"
)

var errDistinctTerminalClose = errors.New("distinct source close failed")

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
	return errDistinctTerminalClose
}

func (it *distinctTerminalSource) tableIteratorCleanupPending() bool { return false }

func TestDistinctPermanentKeyErrorClosesSourceAndCachesTerminalResult(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	sourceErr := errors.New("source read failed")
	source := &distinctTerminalSource{row: row, err: sourceErr}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"missing"}}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil || !errors.Is(err, ErrTypeMismatch) || !errors.Is(err, errDistinctTerminalClose) {
		t.Fatalf("first Next = (ok=%t, err=%v), want permanent key error joined with close failure", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || retryErr == nil || retryErr.Error() != err.Error() {
		t.Fatalf("Next after terminal error = (ok=%t, err=%v), want cached terminal error", ok, retryErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls after terminal retry: Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
}
