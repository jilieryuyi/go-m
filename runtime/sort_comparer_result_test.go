package runtime

import (
	"math/big"
	"testing"
)

func TestComparisonResultSignRequiresExactThreeWayValues(t *testing.T) {
	tests := []struct {
		name string
		value Value
		want int
		wantErr bool
	}{
		{name: "negative one", value: NumberFromInt64(-1), want: -1},
		{name: "zero", value: NumberFromInt64(0), want: 0},
		{name: "positive one", value: NumberFromInt64(1), want: 1},
		{name: "larger integer", value: NumberFromInt64(2), wantErr: true},
		{name: "smaller integer", value: NumberFromInt64(-2), wantErr: true},
		{name: "fraction", value: NumberValue(big.NewRat(1, 2)), wantErr: true},
		{name: "text", value: TextValue("1"), wantErr: true},
		{name: "null", value: NullValue(), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := comparisonResultSign(test.value, "test")
			if test.wantErr {
				if err == nil { t.Fatal("expected invalid comparer result error") }
				return
			}
			if err != nil { t.Fatalf("unexpected error: %v", err) }
			if got != test.want { t.Fatalf("sign = %d, want %d", got, test.want) }
		})
	}
}

func TestTableSortByRejectsOutOfRangeComparerResult(t *testing.T) {
	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	comparer := FunctionValue(&NativeFunction{
		Name: "invalidComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { return NumberFromInt64(2), nil },
	})
	_, err = table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, comparer)
	if err == nil { t.Fatal("expected Table.SortBy to reject comparer result 2") }
}

func TestTableSortByRejectsFractionalComparerResult(t *testing.T) {
	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	comparer := FunctionValue(&NativeFunction{
		Name: "fractionalComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { return NumberValue(big.NewRat(1, 2)), nil },
	})
	_, err = table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, comparer)
	if err == nil { t.Fatal("expected Table.SortBy to reject fractional comparer result") }
}
