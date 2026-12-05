package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-173: a comparer may successfully decide a duplicate and cancel the
// consumer before Distinct commits that decision. The next call must commit
// the cached decision without invoking user code again, then continue with
// the next source row.
func TestDistinctComparerDecisionSurvivesCancellationBeforeCommit(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "SameID",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK { return Value{}, ErrTypeMismatch }
			equal := left.String() == right.String()
			if comparerCalls == 1 { cancel() }
			return LogicalValue(equal), nil
		},
	})
	distinct, err := source.DistinctLazyWithComparer(comparer)
	if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next: ok=%t err=%v", ok, err) }
	id, found := first.Field("id")
	if !found || id.String() != "1" { t.Fatalf("first row id=%v found=%t, want 1", id, found) }

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled comparer Next: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if comparerCalls != 1 { t.Fatalf("comparer calls after cancellation=%d, want 1", comparerCalls) }

	last, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next: ok=%t err=%v, want next unique row", ok, err) }
	id, found = last.Field("id")
	if !found || id.String() != "2" { t.Fatalf("retry row id=%v found=%t, want 2", id, found) }
	if comparerCalls != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 (cached duplicate decision must not be replayed)", comparerCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}
