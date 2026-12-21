package runtime

import (
	"context"
	"errors"
	"testing"
)

var errFilterTerminalClose = errors.New("filter source close failed")
var errFilterPermanentPredicate = errors.New("filter predicate permanently failed")

type filterTerminalSource struct {
	row Value
	nextCalls int
	closeCalls int
}
func (it *filterTerminalSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 { return it.row, true, nil }
	return Value{}, false, nil
}
func (it *filterTerminalSource) Close() error {
	it.closeCalls++
	return errFilterTerminalClose
}

func (it *filterTerminalSource) tableIteratorCleanupPending() bool { return false }

func TestFilterPermanentPredicateFailureClosesAndCachesTerminalError(t *testing.T) {
	source := &filterTerminalSource{row: retryTestRow(1)}
	predicate := retryTestFunction("permanent", func([]Value) (Value, error) {
		return Value{}, errFilterPermanentPredicate
	})
	iterator := &filterTableIterator{inner: source, predicate: predicate}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, errFilterPermanentPredicate) || !errors.Is(err, errFilterTerminalClose) {
		t.Fatalf("Next = (ok=%t, err=%v), want predicate and close errors", ok, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
	_, ok, replay := iterator.Next(NewEvaluationContext())
	if ok || replay == nil || replay.Error() != err.Error() {
		t.Fatalf("terminal replay = (ok=%t, err=%v), want original terminal result %v", ok, replay, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls after replay Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
}

func TestFilterTransientPredicateFailureRetainsPendingRow(t *testing.T) {
	source := &filterTerminalSource{row: retryTestRow(7)}
	calls := 0
	predicate := retryTestFunction("retry", func([]Value) (Value, error) {
		calls++
		if calls == 1 { return Value{}, context.Canceled }
		return LogicalValue(true), nil
	})
	iterator := &filterTableIterator{inner: source, predicate: predicate}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient cancellation", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%t, err=%v), want row", ok, err) }
	id, _ := row.Field("id")
	if id.String() != "7" { t.Fatalf("retry row id=%s, want 7", id) }
	if source.nextCalls != 1 || calls != 2 {
		t.Fatalf("source Next=%d predicate calls=%d, want 1 and 2", source.nextCalls, calls)
	}
}

func TestFusedFilterPermanentPredicateFailureClosesAndCachesTerminalError(t *testing.T) {
	source := &filterTerminalSource{row: retryTestRow(9)}
	predicate := retryTestFunction("fused-permanent", func([]Value) (Value, error) {
		return Value{}, errFilterPermanentPredicate
	})
	iterator := &fusedFilterTableIterator{
		inner: source,
		predicates: []Value{predicate},
		indexes: []int{0},
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, errFilterPermanentPredicate) || !errors.Is(err, errFilterTerminalClose) {
		t.Fatalf("fused Next = (ok=%t, err=%v), want predicate and close errors", ok, err)
	}
	_, ok, replay := iterator.Next(NewEvaluationContext())
	if ok || replay == nil || replay.Error() != err.Error() {
		t.Fatalf("fused terminal replay = (ok=%t, err=%v), want %v", ok, replay, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("fused source calls Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
}

func TestProjectionTransformPermanentFailureClosesAndCachesTerminalError(t *testing.T) {
	source := &filterTerminalSource{row: retryTestRow(12)}
	iterator := &transformTableIterator{
		inner: source,
		label: "Table.SelectColumns",
		transform: func(Value, *EvaluationContext) (Value, error) {
			return Value{}, errFilterPermanentPredicate
		},
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, errFilterPermanentPredicate) || !errors.Is(err, errFilterTerminalClose) {
		t.Fatalf("projection Next = (ok=%t, err=%v), want transform and close errors", ok, err)
	}
	_, ok, replay := iterator.Next(NewEvaluationContext())
	if ok || replay == nil || replay.Error() != err.Error() {
		t.Fatalf("projection terminal replay = (ok=%t, err=%v), want %v", ok, replay, err)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("projection source calls Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
}
