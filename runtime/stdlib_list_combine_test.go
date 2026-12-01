package runtime

import (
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
