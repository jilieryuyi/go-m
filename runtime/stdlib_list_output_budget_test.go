package runtime

import (
	"errors"
	"testing"
)

func TestEagerListFiltersChargeOnlyPublishedOutputSlots(t *testing.T) {
	tests := []struct {
		name string
		limit int64
		wantBytes int64
		run  func(*EvaluationContext) (Value, error)
	}{
		{
			name: "List.RemoveNulls", limit: 48, wantBytes: 48,
			run: func(ctx *EvaluationContext) (Value, error) {
				return listRemoveNullsValue(ListValue(NullValue(), NumberFromInt64(1), NumberFromInt64(2)), ctx)
			},
		},
		{
			name: "List.Distinct", limit: 113, wantBytes: 113,
			run: func(ctx *EvaluationContext) (Value, error) {
				return listDistinctValue(ListValue(NumberFromInt64(1), NumberFromInt64(1), NumberFromInt64(2)), ctx)
			},
		},
		{
			name: "List.Select", limit: 48, wantBytes: 48,
			run: func(ctx *EvaluationContext) (Value, error) {
				predicate := FunctionValue(&NativeFunction{
					Name: "KeepAll",
					Parameters: []NativeParameter{{Name: "value"}},
					Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
						return LogicalValue(true), nil
					},
				})
				return listSelectValue(ListValue(NumberFromInt64(1), NumberFromInt64(2)), predicate, ctx)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, test.limit)
			_, err := test.run(ctx)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("operation error = %v, want ErrEvaluationByteLimit", err)
			}
			if got := ctx.BytesConsumed(); got != test.wantBytes {
				t.Fatalf("charged bytes = %d, want %d", got, test.wantBytes)
			}
		})
	}
}

func TestEagerListFiltersDoNotChargeExcludedItems(t *testing.T) {
	tests := []struct {
		name string
		limit int64
		wantBytes int64
		run  func(*EvaluationContext) (Value, error)
		want string
	}{
		{
			name: "List.RemoveNulls", limit: 48, wantBytes: 48,
			run: func(ctx *EvaluationContext) (Value, error) {
				return listRemoveNullsValue(ListValue(NullValue(), NumberFromInt64(1), NullValue()), ctx)
			},
			want: "{1}",
		},
		{
			name: "List.Distinct", limit: 113, wantBytes: 113,
			run: func(ctx *EvaluationContext) (Value, error) {
				return listDistinctValue(ListValue(NumberFromInt64(1), NumberFromInt64(1)), ctx)
			},
			want: "{1}",
		},
		{
			name: "List.Select", limit: 48, wantBytes: 48,
			run: func(ctx *EvaluationContext) (Value, error) {
				predicate := FunctionValue(&NativeFunction{
					Name: "KeepOdd",
					Parameters: []NativeParameter{{Name: "value"}},
					Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
						number, _ := args[0].Number()
						return LogicalValue(number.Num().Int64()%2 == 1), nil
					},
				})
				return listSelectValue(ListValue(NumberFromInt64(1), NumberFromInt64(2)), predicate, ctx)
			},
			want: "{1}",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, test.limit)
			result, err := test.run(ctx)
			if err != nil {
				t.Fatalf("operation failed with budget for one output item: %v", err)
			}
			if got := result.String(); got != test.want {
				t.Fatalf("result = %s, want %s", got, test.want)
			}
			if got := ctx.BytesConsumed(); got != test.wantBytes {
				t.Fatalf("charged bytes = %d, want %d", got, test.wantBytes)
			}
		})
	}
}


func TestEagerListSetOperationsChargeRetainedIndexesAndOutputs(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		lists     Value
		limit     int64
		wantBytes int64
		want      string
	}{
		{
			name: "union deduplicates output and does not build unused membership indexes",
			operation: "union",
			lists: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(1)),
				ListValue(NumberFromInt64(1), NumberFromInt64(2)),
			),
			limit: 226, wantBytes: 226, want: "{1, 2}",
		},
		{
			name: "intersect charges unique membership and output entries",
			operation: "intersect",
			lists: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2)),
				ListValue(NumberFromInt64(2), NumberFromInt64(2)),
			),
			limit: 178, wantBytes: 178, want: "{2}",
		},
		{
			name: "difference charges unique membership and output entries",
			operation: "difference",
			lists: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2)),
				ListValue(NumberFromInt64(2), NumberFromInt64(2)),
			),
			limit: 178, wantBytes: 178, want: "{1}",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, test.limit)
			result, err := listSetOperation(test.lists, ctx, test.operation)
			if err != nil {
				t.Fatalf("set operation failed: %v", err)
			}
			if got := result.String(); got != test.want {
				t.Fatalf("result = %s, want %s", got, test.want)
			}
			if got := ctx.BytesConsumed(); got != test.wantBytes {
				t.Fatalf("charged bytes = %d, want %d", got, test.wantBytes)
			}
		})
	}
}

func TestEagerListSetOperationsFailBeforeRetainingOverBudgetEntry(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 64)
	_, err := listSetOperation(
		ListValue(ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(1))),
		ctx,
		"intersect",
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("set operation error = %v, want byte-limit error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("charged bytes after rejected first index entry = %d, want 0", got)
	}
}
