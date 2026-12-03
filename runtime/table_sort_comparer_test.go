package runtime

import (
	"errors"
	"testing"
)

func TestTableSortComparerErrorIsPreserved(t *testing.T) {
	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("comparer failed")
	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "failingComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return Value{}, wantErr
		},
	})
	_, err = table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, comparer)
	if !errors.Is(err, wantErr) { t.Fatalf("SortBy error = %v, want wrapped comparer error", err) }
	if calls == 0 { t.Fatal("custom comparer was not invoked") }
}

func TestTableSortComparerRejectsNonNumericResult(t *testing.T) {
	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	comparer := FunctionValue(&NativeFunction{
		Name: "invalidComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { return TextValue("less"), nil },
	})
	if _, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, comparer); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("SortBy error = %v, want type mismatch", err)
	}
}
