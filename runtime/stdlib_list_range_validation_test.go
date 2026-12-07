package runtime

import (
	"strings"
	"testing"
)

func TestListRangeOperationsValidateScalarArgumentsBeforeForcingItems(t *testing.T) {
	tests := []struct {
		name string
		fnName string
		args []Value
	}{
		{
			name: "insert range index",
			fnName: "List.InsertRange",
			args: []Value{Value{kind: KindList, listGenerator: &listGeneratorData{next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index == 0 { return NumberFromInt64(1), true, nil }; return Value{}, false, nil
			}}}, TextValue("bad"), ListValue()},
		},
		{
			name: "remove range count",
			fnName: "List.RemoveRange",
			args: []Value{Value{kind: KindList, listGenerator: &listGeneratorData{next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index == 0 { return NumberFromInt64(1), true, nil }; return Value{}, false, nil
			}}}, NumberFromInt64(0), TextValue("bad")},
		},
		{
			name: "replace range count",
			fnName: "List.ReplaceRange",
			args: []Value{Value{kind: KindList, listGenerator: &listGeneratorData{next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index == 0 { return NumberFromInt64(1), true, nil }; return Value{}, false, nil
			}}}, NumberFromInt64(0), TextValue("bad"), ListValue()},
		},
	}

	functions := standardListFunctions()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var function *NativeFunction
			for _, candidate := range functions {
				if candidate.Name == test.fnName {
					function = candidate
					break
				}
			}
			if function == nil {
				t.Fatalf("standard function %q not found", test.fnName)
			}
			calls := 0
			test.args[0] = Value{kind: KindList, listGenerator: &listGeneratorData{next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index == 0 { return NumberFromInt64(1), true, nil }; return Value{}, false, nil
			}}}
			_, err := function.Invoke(test.args, NewEvaluationContext())
			if err == nil || !strings.Contains(err.Error(), "must be a non-negative integer") && !strings.Contains(err.Error(), "requires an integer") {
				t.Fatalf("error = %v, want scalar argument validation error", err)
			}
			if calls != 0 {
				t.Fatalf("source generator calls = %d, want 0 before scalar validation", calls)
			}
		})
	}
}
