package runtime

import (
	"errors"
	"testing"
)

func TestListPositionOfAnyScalarIndexPreservesMScalarEquality(t *testing.T) {
	decimal, err := NumberFromString("1.00")
	if err != nil {
		t.Fatal(err)
	}
	result, err := listPositionOfAnyValue(
		ListValue(decimal, TextValue("1"), LogicalValue(true), NullValue()),
		ListValue(NumberFromInt64(1), LogicalValue(true), NullValue()),
		NullValue(),
		NullValue(),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "0" {
		t.Fatalf("PositionOfAny scalar lookup = %s, want 0", got)
	}
}

func TestListPositionOfAnyScalarIndexHonorsByteBudget(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 64)
	_, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(1)),
		NullValue(),
		NullValue(),
		context,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("PositionOfAny with 64-byte index budget = %v, want byte-limit error", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("failed scalar index reservation consumed %d bytes, want 0", got)
	}
}

func TestListPositionOfAnyScalarIndexKeepsNoMatchAndAllResults(t *testing.T) {
	for _, test := range []struct {
		name string
		mode Value
		want string
	}{
		{name: "no match", mode: NullValue(), want: "-1"},
		{name: "all", mode: NumberFromInt64(2), want: "{0, 2}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := listPositionOfAnyValue(
				ListValue(NumberFromInt64(3), NumberFromInt64(1), NumberFromInt64(3)),
				ListValue(NumberFromInt64(3)),
				test.mode,
				NullValue(),
				NewEvaluationContext(),
			)
			if err != nil {
				t.Fatal(err)
			}
			got := result.String()
			if result.Kind() == KindList {
				got = materializedListString(t, result)
			}
			if got != test.want {
				t.Fatalf("PositionOfAny = %s, want %s", got, test.want)
			}
		})
	}
}
