package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestMatchingRowsRetainsComparerDecisionWhenCallbackCancels(t *testing.T) {
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "CancelAfterMatch",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			cancel()
			return LogicalValue(true), nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, comparer)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after successful comparer", ok, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after cancellation=%d, want 1", comparerCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement row", ok, err)
	}
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "9" {
		t.Fatalf("replacement id=%v found=%v err=%v, want 9", id, found, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after retry=%d, want exactly 1", comparerCalls)
	}
}

func TestMatchingRowsResumesUnaryKeySelectorBetweenArguments(t *testing.T) {
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	selectorCalls := 0
	selector := FunctionValue(&NativeFunction{
		Name: "CancelFirstKey",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			if selectorCalls == 1 { cancel() }
			value, found := args[0].Field("id")
			if !found { return Value{}, errors.New("id field missing") }
			return value, nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, selector)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after source key", ok, err)
	}
	if selectorCalls != 1 { t.Fatalf("selector calls after cancellation=%d, want 1", selectorCalls) }

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next=(ok=%v, err=%v), want replacement", ok, err) }
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "8" { t.Fatalf("replacement id=%v found=%v err=%v, want 8", id, found, err) }
	if selectorCalls != 2 { t.Fatalf("selector calls after retry=%d, want 2 (one per key)", selectorCalls) }
}
