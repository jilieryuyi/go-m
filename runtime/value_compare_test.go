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

func TestValueCompareOrderingLaws(t *testing.T) {
	values := []Value{
		NullValue(),
		LogicalValue(false),
		LogicalValue(true),
		NumberFromInt64(-2),
		NumberFromInt64(0),
		NumberFromInt64(7),
		TextValue("A"),
		TextValue("a"),
		TextValue("z"),
	}

	// Antisymmetry and equality consistency for every comparable pair.
	for i, left := range values {
		for j, right := range values {
			forward, err := left.Compare(right)
			if err != nil {
				continue // Different non-null kinds are intentionally incomparable.
			}
			reverse, err := right.Compare(left)
			if err != nil {
				t.Fatalf("reverse comparison (%d, %d) unexpectedly failed: %v", i, j, err)
			}
			if valueCompareSign(forward) != -valueCompareSign(reverse) {
				t.Fatalf("comparison is not antisymmetric for values %d and %d: %d vs %d", i, j, forward, reverse)
			}
			if (forward == 0) != (reverse == 0) {
				t.Fatalf("comparison equality is inconsistent for values %d and %d", i, j)
			}
		}
	}

	// Transitivity is checked only for triples whose pairwise comparisons are
	// all defined; mixed non-null scalar kinds are deliberately incomparable.
	for i, a := range values {
		for j, b := range values {
			ab, err := a.Compare(b)
			if err != nil || ab > 0 {
				continue
			}
			for k, c := range values {
				bc, err := b.Compare(c)
				if err != nil || bc > 0 {
					continue
				}
				ac, err := a.Compare(c)
				if err != nil {
					t.Fatalf("comparison transitivity domain is inconsistent for values %d, %d, %d: %v", i, j, k, err)
				}
				if ac > 0 {
					t.Fatalf("comparison is not transitive for values %d <= %d <= %d (got %d)", i, j, k, ac)
				}
			}
		}
	}
}

func valueCompareSign(value int) int {
	switch {
	case value < 0:
		return -1
	case value > 0:
		return 1
	default:
		return 0
	}
}
