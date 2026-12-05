package runtime

import (
	"errors"
	"testing"
)

func TestValueCompareDefaultScalarOrdering(t *testing.T) {
	tests := []struct {
		name string
		left, right Value
		want int
	}{
		{name: "null before number", left: NullValue(), right: NumberFromInt64(1), want: -1},
		{name: "number before null", left: NumberFromInt64(1), right: NullValue(), want: 1},
		{name: "null equal null", left: NullValue(), right: NullValue(), want: 0},
		{name: "false before true", left: LogicalValue(false), right: LogicalValue(true), want: -1},
		{name: "true after false", left: LogicalValue(true), right: LogicalValue(false), want: 1},
		{name: "equal exact numbers", left: NumberFromInt64(2), right: NumberFromInt64(2), want: 0},
		{name: "exact numeric ordering", left: NumberFromInt64(10), right: NumberFromInt64(2), want: 1},
		{name: "ordinal text ordering", left: TextValue("Apple"), right: TextValue("apple"), want: -1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := test.left.Compare(test.right)
			if err != nil {
				t.Fatalf("Compare returned error: %v", err)
			}
			if got != test.want {
				t.Fatalf("Compare = %d, want %d", got, test.want)
			}
		})
	}
}

func TestValueCompareRejectsMixedAndUnsupportedKinds(t *testing.T) {
	tests := []struct {
		name string
		left, right Value
	}{
		{name: "number and text", left: NumberFromInt64(1), right: TextValue("1")},
		{name: "logical and number", left: LogicalValue(false), right: NumberFromInt64(0)},
		{name: "list values", left: ListValue(NumberFromInt64(1)), right: ListValue(NumberFromInt64(2))},
		{name: "record values", left: mustRecord(t, RecordField{Name: "a", Value: NumberFromInt64(1)}), right: mustRecord(t, RecordField{Name: "a", Value: NumberFromInt64(2)})},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := test.left.Compare(test.right); !errors.Is(err, ErrTypeMismatch) {
				t.Fatalf("Compare error = %v, want ErrTypeMismatch", err)
			}
		})
	}
}
