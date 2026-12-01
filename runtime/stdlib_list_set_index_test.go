package runtime

import (
	"errors"
	"testing"
)

func TestListValueSetScalarKeysPreserveMEquality(t *testing.T) {
	set := &listValueSet{}
	oneDecimal, err := NumberFromString("1.00")
	if err != nil { t.Fatal(err) }
	set.add(oneDecimal)
	set.add(TextValue("1"))
	set.add(LogicalValue(true))
	set.add(NullValue())
	set.add(Value{})

	for _, value := range []Value{NumberFromInt64(1), TextValue("1"), LogicalValue(true), NullValue(), Value{}} {
		cursor := 0
		found, err := set.contains(value, NewEvaluationContext(), &cursor)
		if err != nil || !found {
			t.Fatalf("contains %s = %v, err=%v; want true", value.String(), found, err)
		}
	}
	for _, value := range []Value{NumberFromInt64(2), TextValue("true"), LogicalValue(false)} {
		cursor := 0
		found, err := set.contains(value, NewEvaluationContext(), &cursor)
		if err != nil || found {
			t.Fatalf("contains %s = %v, err=%v; want false", value.String(), found, err)
		}
	}
}

func TestListValueSetUsesStructuralFallback(t *testing.T) {
	set := &listValueSet{}
	existing, err := RecordValue(
		RecordField{Name: "items", Value: ListValue(NumberFromInt64(1), TextValue("x"))},
	)
	if err != nil { t.Fatal(err) }
	set.add(existing)
	candidate, err := RecordValue(
		RecordField{Name: "items", Value: ListValue(NumberFromInt64(1), TextValue("x"))},
	)
	if err != nil { t.Fatal(err) }
	cursor := 0
	found, err := set.contains(candidate, NewEvaluationContext(), &cursor)
	if err != nil || !found {
		t.Fatalf("structural contains = %v, err=%v; want true", found, err)
	}
	if cursor != 1 {
		t.Fatalf("structural comparison cursor = %d, want 1", cursor)
	}
}

func TestListValueSetRetainsStructuralCursorAfterTransientFailure(t *testing.T) {
	failed := false
	nested := &listGeneratorData{}
	nested.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 && !failed {
			failed = true
			return Value{}, false, ErrEvaluationRowLimit
		}
		if index == 0 { return NumberFromInt64(9), true, nil }
		return Value{}, false, nil
	}
	set := &listValueSet{}
	set.add(ListValue(Value{kind: KindList, listGenerator: nested}))
	candidate := ListValue(ListValue(NumberFromInt64(9)))
	cursor := 0
	if found, err := set.contains(candidate, NewEvaluationContext(), &cursor); !errors.Is(err, ErrEvaluationRowLimit) || found {
		t.Fatalf("first structural comparison = %v, err=%v; want retryable row-limit error", found, err)
	}
	if cursor != 0 {
		t.Fatalf("cursor advanced on failed comparison: %d, want 0", cursor)
	}
	found, err := set.contains(candidate, NewEvaluationContext(), &cursor)
	if err != nil || !found {
		t.Fatalf("retried structural comparison = %v, err=%v; want true", found, err)
	}
	if cursor != 1 {
		t.Fatalf("cursor after successful comparison = %d, want 1", cursor)
	}
}

func BenchmarkListValueSetScalarLookup10K(b *testing.B) {
	const size = 10000
	set := &listValueSet{}
	for i := 0; i < size; i++ {
		set.add(NumberFromInt64(int64(i)))
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for i := 0; i < size; i++ {
			cursor := 0
			found, err := set.contains(NumberFromInt64(int64(i)), nil, &cursor)
			if err != nil || !found {
				b.Fatalf("lookup %d = %v, err=%v", i, found, err)
			}
		}
	}
}
