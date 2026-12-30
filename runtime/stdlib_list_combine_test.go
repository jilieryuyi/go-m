package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListCombineKnownLengthsAvoidForcingSkippedItems(t *testing.T) {
	forced := 0
	firstSegment := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return Value{}, errors.New("discarded item must not be forced")
		}),
		NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		}),
	})
	source := ListValue(firstSegment, ListValue(NumberFromInt64(3)))

	combined := evaluateListExpressionWithSource(t, "List.Combine(source)", source)
	if length, known := combined.ListLength(); !known || length != 3 {
		t.Fatalf("combined length = %d, known=%v; want known length 3", length, known)
	}
	if forced != 0 {
		t.Fatalf("Combine forced segment values during construction: %d", forced)
	}

	skipped := evaluateListExpressionWithSource(t, "List.Skip(List.Combine(source), 1)", source)
	first, err := skipped.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first item after skip = %s, err=%v; want 2", first.String(), err)
	}
	if forced != 0 {
		t.Fatalf("List.Skip forced a discarded item: %d", forced)
	}
}

func TestListCountKnownLengthCombineDoesNotEnumerateSegments(t *testing.T) {
	forced := 0
	segment := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return NumberFromInt64(1), nil
		}),
		NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return NumberFromInt64(2), nil
		}),
	})
	source := ListValue(segment, ListValue(NumberFromInt64(3), NumberFromInt64(4)))

	count := evaluateListExpressionWithSource(t, "List.Count(List.Combine(source))", source)
	if count.String() != "4" {
		t.Fatalf("List.Count = %s, want 4", count.String())
	}
	if forced != 0 {
		t.Fatalf("List.Count forced %d segment values, want 0", forced)
	}
}

func TestListCombineKeepsStreamingPathForUnknownSegmentLength(t *testing.T) {
	generated := &listGeneratorData{}
	generated.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(7), true, nil
		}
		return Value{}, false, nil
	}
	combined := evaluateListExpressionWithSource(t, "List.Combine(source)", ListValue(Value{kind: KindList, listGenerator: generated}))
	if _, known := combined.ListLength(); known {
		t.Fatal("Combine reported a known length for an unknown-length generated segment")
	}
	item, err := combined.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "7" {
		t.Fatalf("generated Combine item = %s, err=%v; want 7", item.String(), err)
	}
}

func TestListCombineResumesInnerIteratorAfterRowBudgetFailure(t *testing.T) {
	innerCalls := 0
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		if index >= 2 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 11), true, nil
	}
	combined := evaluateListExpressionWithSource(t, "List.Combine(source)", ListValue(Value{kind: KindList, listGenerator: inner}))
	iterator, err := NewListIterator(combined, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 1, 1024)
	if _, _, err := iterator.NextWithContext(limited); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first Combine read = %v; want row budget error", err)
	}
	healthy := NewEvaluationContextWithLimits(nil, 10, 1024)
	first, ok, err := iterator.NextWithContext(healthy)
	if err != nil || !ok || first.String() != "11" {
		t.Fatalf("retried Combine first item = %v, ok:%t err:%v; want 11", first, ok, err)
	}
	second, ok, err := iterator.NextWithContext(healthy)
	if err != nil || !ok || second.String() != "12" {
		t.Fatalf("Combine second item = %v, ok:%t err:%v; want 12", second, ok, err)
	}
	// The callback count below includes the inner generator's EOF probe.
	// Request it explicitly: reading the last value does not also request EOF.
	if _, ok, err = iterator.NextWithContext(healthy); err != nil || ok {
		t.Fatalf("Combine EOF read = ok:%t err:%v; want exhausted without error", ok, err)
	}
	if innerCalls != 3 {
		t.Fatalf("inner generator calls = %d; want 3 (two items and explicit EOF)", innerCalls)
	}
}

func TestListCombineCanceledConsumerDoesNotAffectIndependentConsumer(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	segment := &listGeneratorData{}
	segment.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			cancel()
			return NumberFromInt64(42), true, nil
		}
		return Value{}, false, nil
	}
	combined := evaluateListExpressionWithSource(t, "List.Combine(source)", ListValue(Value{kind: KindList, listGenerator: segment}))
	canceledIterator, err := NewListIterator(combined, NewEvaluationContextWithContext(host))
	if err != nil {
		t.Fatal(err)
	}
	defer canceledIterator.Close()
	if _, _, err := canceledIterator.Next(); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Combine consumer read = %v; want context cancellation", err)
	}

	healthyIterator, err := NewListIterator(combined, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	defer healthyIterator.Close()
	item, ok, err := healthyIterator.Next()
	if err != nil || !ok || item.String() != "42" {
		t.Fatalf("healthy Combine consumer read = %v, ok:%t err:%v; want 42", item, ok, err)
	}
}
