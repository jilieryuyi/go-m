package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-1892 composes two streaming Group operators. Cancellation occurs in the
// outer aggregation after the inner grouping has advanced to its lookahead
// group. Retrying must publish the completed outer result without replaying
// either inner aggregation or the completed outer callback.
func TestNestedGroupPipelineRetainsInnerAndOuterAggregationCheckpoints(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("B")}),
	}
	source, err := NewTable([]TableColumn{{Name: "department", TypeName: "text"}}, rows)
	if err != nil {
		t.Fatal(err)
	}

	innerAggregationCalls := 0
	inner, err := source.GroupLocalStreaming([]string{"department"}, []TableAggregation{{
		Name: "inner_count",
		Function: FunctionValue(&NativeFunction{
			Name: "InnerGroupCount",
			Parameters: []NativeParameter{{Name: "group"}},
			Implementation: func([]Value) (Value, error) {
				innerAggregationCalls++
				return NumberFromInt64(int64(innerAggregationCalls)), nil
			},
		}),
	}})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	outerAggregationCalls := 0
	outer, err := inner.GroupLocalStreaming([]string{"department"}, []TableAggregation{{
		Name: "outer_value",
		Function: FunctionValue(&NativeFunction{
			Name: "OuterGroupCancelOnce",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				outerAggregationCalls++
				if outerAggregationCalls == 1 {
					cancel()
				}
				return NumberFromInt64(99), nil
			},
			}),
		},
	}})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := outer.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, hasRow, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); hasRow ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next=(%t,%v), want cancellation in outer aggregation", hasRow, nextErr)
	}
	if innerAggregationCalls != 2 || outerAggregationCalls != 1 {
		t.Fatalf("calls after cancellation inner/outer=%d/%d, want 2/1",
			innerAggregationCalls, outerAggregationCalls)
	}

	first, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !hasRow {
		t.Fatalf("retry first group=(%t,%v), want completed first group", hasRow, nextErr)
	}
	for name, want := range map[string]string{"department": "\"A\"", "outer_value": "99"} {
		value, found := first.Field(name)
		if !found || value.String() != want {
			t.Fatalf("first group %s=%v found=%t, want %s", name, value, found, want)
		}
	}
	if innerAggregationCalls != 2 || outerAggregationCalls != 1 {
		t.Fatalf("calls after first retry inner/outer=%d/%d, want 2/1", innerAggregationCalls, outerAggregationCalls)
	}

	second, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !hasRow {
		t.Fatalf("second group=(%t,%v), want retained lookahead group", hasRow, nextErr)
	}
	if department, found := second.Field("department"); !found || department.String() != "\"B\"" {
		t.Fatalf("second department=%v found=%t, want B", department, found)
	}
	if value, found := second.Field("outer_value"); !found || value.String() != "99" {
		t.Fatalf("second outer_value=%v found=%t, want 99", value, found)
	}
	if innerAggregationCalls != 2 || outerAggregationCalls != 2 {
		t.Fatalf("final calls inner/outer=%d/%d, want 2/2", innerAggregationCalls, outerAggregationCalls)
	}
	if _, hasRow, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || hasRow {
		t.Fatalf("EOF Next=(%t,%v), want clean EOF", hasRow, nextErr)
	}
}


// P10-1893 cancels once inside the inner Group and again while the outer
// Group is finalizing its first key. Each recovery uses a fresh evaluation
// context; neither layer may replay an aggregation that already returned.
func TestNestedGroupPipelineRecoversAcrossTwoIndependentCancellations(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("B")}),
	}
	source, err := NewTable([]TableColumn{{Name: "department", TypeName: "text"}}, rows)
	if err != nil {
		t.Fatal(err)
	}

	innerHost, cancelInner := context.WithCancel(context.Background())
	outerHost, cancelOuter := context.WithCancel(context.Background())
	innerCalls, outerCalls := 0, 0
	inner, err := source.GroupLocalStreaming([]string{"department"}, []TableAggregation{{
		Name: "inner_value",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelFirstInnerGroup",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				innerCalls++
				if innerCalls == 1 {
					cancelInner()
				}
				return NumberFromInt64(int64(innerCalls)), nil
			},
		}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := inner.GroupLocalStreaming([]string{"department"}, []TableAggregation{{
		Name: "outer_value",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelFirstOuterGroup",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				outerCalls++
				if outerCalls == 1 {
					cancelOuter()
				}
				return NumberFromInt64(int64(outerCalls * 10)), nil
			},
		}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := outer.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(innerHost)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("inner cancellation Next=(%t,%v), want context.Canceled", ok, nextErr)
	}
	if innerCalls != 1 || outerCalls != 0 {
		t.Fatalf("after inner cancellation calls inner/outer=%d/%d, want 1/0", innerCalls, outerCalls)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(outerHost)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("outer cancellation Next=(%t,%v), want context.Canceled", ok, nextErr)
	}
	if innerCalls != 2 || outerCalls != 1 {
		t.Fatalf("after outer cancellation calls inner/outer=%d/%d, want 2/1", innerCalls, outerCalls)
	}

	first, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("first recovery Next=(%t,%v), want first group", ok, nextErr)
	}
	if key, found := first.Field("department"); !found || key.String() != "\"A\"" {
		t.Fatalf("first department=%v found=%t, want A", key, found)
	}
	if value, found := first.Field("outer_value"); !found || value.String() != "10" {
		t.Fatalf("first outer_value=%v found=%t, want 10", value, found)
	}
	if innerCalls != 2 || outerCalls != 1 {
		t.Fatalf("after first recovery calls inner/outer=%d/%d, want 2/1", innerCalls, outerCalls)
	}

	second, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("second group Next=(%t,%v), want B", ok, nextErr)
	}
	if key, found := second.Field("department"); !found || key.String() != "\"B\"" {
		t.Fatalf("second department=%v found=%t, want B", key, found)
	}
	if value, found := second.Field("outer_value"); !found || value.String() != "20" {
		t.Fatalf("second outer_value=%v found=%t, want 20", value, found)
	}
	if innerCalls != 2 || outerCalls != 2 {
		t.Fatalf("final calls inner/outer=%d/%d, want 2/2", innerCalls, outerCalls)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("EOF Next=(%t,%v), want clean EOF", ok, nextErr)
	}
}
