package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestEagerListFiltersChargeOnlyPublishedOutputSlots(t *testing.T) {
	callbackBytes := int64(unsafe.Sizeof(Value{}))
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
			name: "List.Select", limit: 2*callbackBytes + 48, wantBytes: 2*callbackBytes + 48,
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
	callbackBytes := int64(unsafe.Sizeof(Value{}))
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
			name: "List.Select", limit: 2*callbackBytes + 48, wantBytes: 2*callbackBytes + 48,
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
			if got := materializedDiagnostic(t, result); got != test.want {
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

func TestListSplitBudgetsAllPublishedPageAndOuterSlots(t *testing.T) {
	valueSize := int64(unsafe.Sizeof(Value{}))
	var function *NativeFunction
	for _, candidate := range standardListFunctions() {
		if candidate.Name == "List.Split" {
			function = candidate
			break
		}
	}
	if function == nil {
		t.Fatal("standard function List.Split not found")
	}

	t.Run("exact output budget", func(t *testing.T) {
		ctx := NewEvaluationContextWithLimits(nil, 100, valueSize*5)
		result, err := function.Invoke([]Value{
			ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
			NumberFromInt64(2),
		}, ctx)
		if err != nil {
			t.Fatalf("List.Split: %v", err)
		}
		pages, ok := result.List()
		if !ok || len(pages) != 2 {
			t.Fatalf("pages = %v, want two pages", result)
		}
		first, ok := pages[0].List()
		if !ok || len(first) != 2 || first[0].String() != "1" || first[1].String() != "2" {
			t.Fatalf("first page = %v, want {1, 2}", pages[0])
		}
		second, ok := pages[1].List()
		if !ok || len(second) != 1 || second[0].String() != "3" {
			t.Fatalf("second page = %v, want {3}", pages[1])
		}
		if got := ctx.BytesConsumed(); got != valueSize*5 {
			t.Fatalf("charged bytes = %d, want %d (three page slots plus two outer slots)", got, valueSize*5)
		}
	})

	t.Run("reject before publishing page buffers", func(t *testing.T) {
		ctx := NewEvaluationContextWithLimits(nil, 100, valueSize*5-1)
		_, err := function.Invoke([]Value{
			ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
			NumberFromInt64(2),
		}, ctx)
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("List.Split error = %v, want byte-limit error", err)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("charged bytes after rejected output reservation = %d, want 0", got)
		}
	})
}

func TestListRangeOperationsBudgetPublishedOutputSlots(t *testing.T) {
	tests := []struct {
		name string
		function string
		args []Value
		want string
		outputSlots int64
	}{
		{
			name: "InsertRange", function: "List.InsertRange",
			args: []Value{ListValue(NumberFromInt64(1), NumberFromInt64(3)), NumberFromInt64(1), ListValue(NumberFromInt64(2))},
			want: "{1, 2, 3}", outputSlots: 3,
		},
		{
			name: "RemoveRange", function: "List.RemoveRange",
			args: []Value{ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), NumberFromInt64(1), NumberFromInt64(1)},
			want: "{1, 3}", outputSlots: 2,
		},
		{
			name: "ReplaceRange", function: "List.ReplaceRange",
			args: []Value{ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), NumberFromInt64(1), NumberFromInt64(1), ListValue(NumberFromInt64(8), NumberFromInt64(9))},
			want: "{1, 8, 9, 3}", outputSlots: 4,
		},
	}
	functions := standardListFunctions()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var function *NativeFunction
			for _, candidate := range functions {
				if candidate.Name == test.function {
					function = candidate
					break
				}
			}
			if function == nil {
				t.Fatalf("standard function %q not found", test.function)
			}
			exactBytes := test.outputSlots * 24
			t.Run("exact budget", func(t *testing.T) {
				ctx := NewEvaluationContextWithLimits(nil, 100, exactBytes)
				result, err := function.Invoke(test.args, ctx)
				if err != nil {
					t.Fatalf("%s: %v", test.function, err)
				}
				if got := result.String(); got != test.want {
					t.Fatalf("result = %s, want %s", got, test.want)
				}
				if got := ctx.BytesConsumed(); got != exactBytes {
					t.Fatalf("charged bytes = %d, want %d", got, exactBytes)
				}
			})
			t.Run("one byte under budget", func(t *testing.T) {
				ctx := NewEvaluationContextWithLimits(nil, 100, exactBytes-1)
				_, err := function.Invoke(test.args, ctx)
				if !errors.Is(err, ErrEvaluationByteLimit) {
					t.Fatalf("%s error = %v, want byte-limit error", test.function, err)
				}
				if got := ctx.BytesConsumed(); got != 0 {
					t.Fatalf("charged bytes after rejected output reservation = %d, want 0", got)
				}
			})
		})
	}
}
