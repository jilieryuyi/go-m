package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-42: nested lazy records must preserve successfully forced fields when a
// later field fails transiently, and resume only the failed field.
func TestNestedLazyRecordResumesAfterTransientFieldFailure(t *testing.T) {
	firstCalls, secondCalls, outerCalls := 0, 0, 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 { return Value{}, context.Canceled }
			return NumberFromInt64(2), nil
		})},
	})
	outer := lazyRecordValue([]LazyRecordField{
		{Name: "nested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			outerCalls++
			return nested, nil
		})},
	})

	value, found, err := outer.FieldWithContext("nested", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("outer nested field: found=%v err=%v", found, err) }
	if outerCalls != 1 { t.Fatalf("outer thunk calls = %d, want 1", outerCalls) }

	if _, err := value.FieldsWithContext(NewEvaluationContext()); !errors.Is(err, context.Canceled) {
		t.Fatalf("first nested materialization error = %v, want context.Canceled", err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("calls after transient error = first:%d second:%d, want 1/1", firstCalls, secondCalls)
	}
	fields, err := value.FieldsWithContext(NewEvaluationContext())
	if err != nil { t.Fatalf("retry nested materialization: %v", err) }
	if len(fields) != 2 || fields[0].Value.String() != "1" || fields[1].Value.String() != "2" {
		t.Fatalf("nested fields = %#v, want [1,2]", fields)
	}
	if firstCalls != 1 || secondCalls != 2 || outerCalls != 1 {
		t.Fatalf("calls after retry = outer:%d first:%d second:%d, want 1/1/2", outerCalls, firstCalls, secondCalls)
	}
}

// P8-42: a nested dynamic list must memoize its completed prefix when a later
// generated item fails transiently.
func TestNestedLazyListResumesAfterTransientGeneratedItemFailure(t *testing.T) {
	firstCalls, secondCalls := 0, 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch index {
		case 0:
			firstCalls++
			return NumberFromInt64(10), true, nil
		case 1:
			secondCalls++
			if secondCalls == 1 { return Value{}, false, context.Canceled }
			return NumberFromInt64(20), true, nil
		default:
			return Value{}, false, nil
		}
	}
	nestedList := Value{kind: KindList, listGenerator: generator}
	outer := lazyRecordValue([]LazyRecordField{
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return nestedList, nil
		})},
	})
	items, found, err := outer.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("items field: found=%v err=%v", found, err) }

	if _, err := items.ListItem(NewEvaluationContext(), 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("first nested list demand error = %v, want context.Canceled", err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("generator calls after failure = first:%d second:%d, want 1/1", firstCalls, secondCalls)
	}
	first, err := items.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "10" { t.Fatalf("cached prefix = %v err=%v, want 10", first, err) }
	second, err := items.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "20" { t.Fatalf("retried nested item = %v err=%v, want 20", second, err) }
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("generator calls after retry = first:%d second:%d, want 1/2", firstCalls, secondCalls)
	}
}
