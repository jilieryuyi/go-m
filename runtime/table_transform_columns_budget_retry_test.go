package runtime

import (
	"errors"
	"testing"
)

// P8-41: a transient working-set budget failure must keep the pending row
// and allow a later EvaluationContext with a larger budget to resume.
func TestTransformColumnsResumesPendingRowAfterWorkingSetBudgetFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(41)})
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{rows: []Value{row}, onClose: func() { closes++ }}, nil
	})
	if err != nil { t.Fatal(err) }

	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "BudgetRetryCell",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			n, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(n.Num().Int64() + 1), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column: "amount", Function: transform}}, Value{})
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 32)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v), want byte-limit failure", ok, err)
	}
	if calls != 0 { t.Fatalf("callback ran before working-set reservation: %d calls", calls) }
	if opens != 1 || closes != 0 { t.Fatalf("source lifecycle after budget failure = %d/%d, want 1/0", opens, closes) }

	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 1024))
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err) }
	value, found, err := got.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || value.String() != "42" { t.Fatalf("value = %v found=%v err=%v, want 42", value, found, err) }
	if calls != 1 { t.Fatalf("callback calls after retry = %d, want 1", calls) }
	if opens != 1 { t.Fatalf("source reopened = %d, want 1", opens) }
	if closes != 0 { t.Fatalf("source closed before EOF = %d, want 0", closes) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok { t.Fatalf("EOF = (ok=%v, err=%v), want clean exhaustion", ok, err) }
	if closes != 1 { t.Fatalf("source close count = %d, want 1", closes) }
}
