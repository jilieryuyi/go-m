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
