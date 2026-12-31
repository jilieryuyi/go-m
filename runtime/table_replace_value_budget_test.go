package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestTableReplaceValueBudgetsThreeCallbackArguments(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	replacer := FunctionValue(&NativeFunction{
		Name: "BudgetedReplacer",
		Parameters: []NativeParameter{{Name: "current"}, {Name: "old"}, {Name: "new"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[2], nil
		},
	})
	result, err := tableReplaceValue([]Value{
		TableValue(table), NumberFromInt64(1), NumberFromInt64(2),
		replacer, TextValue("id"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	transformed, ok := result.Table()
	if !ok {
		t.Fatalf("result kind = %v, want table", result.Kind())
	}
	iterator, err := transformed.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 3*valueBytes-1)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v), want callback argument budget failure", ok, err)
	}
	if calls != 0 {
		t.Fatalf("replacer calls = %d, want 0", calls)
	}
}
