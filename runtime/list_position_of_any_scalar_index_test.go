package runtime

import (
	"errors"
	"testing"
	"unsafe"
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
		name   string
		source Value
		target Value
		mode   Value
		want   string
	}{
		{name: "no match", source: ListValue(NumberFromInt64(3), NumberFromInt64(1)), target: ListValue(NumberFromInt64(9)), mode: NullValue(), want: "-1"},
		{name: "all", source: ListValue(NumberFromInt64(3), NumberFromInt64(1), NumberFromInt64(3)), target: ListValue(NumberFromInt64(3)), mode: NumberFromInt64(2), want: "{0, 2}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := listPositionOfAnyValue(
				test.source,
				test.target,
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


func TestListPositionOfAnyRequestedKeyStorageHonorsByteBudget(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 100, 0)
	_, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(1)),
		NullValue(),
		NullValue(),
		context,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("PositionOfAny with no key-slice budget = %v, want byte-limit error", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("failed key-slice reservation consumed %d bytes, want 0", got)
	}
}

func TestListPositionOfAnyRequestedKeyStorageChargesReplacementArrays(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(9), NumberFromInt64(2)),
		ListValue(NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4)),
		NullValue(),
		NullValue(),
		context,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "1" {
		t.Fatalf("PositionOfAny = %s, want 1", got)
	}
	wantKeyStorage := int64(1+2+4) * int64(unsafe.Sizeof(Value{}))
	if got := context.BytesConsumed(); got < wantKeyStorage {
		t.Fatalf("consumed bytes = %d, want at least key backing arrays %d", got, wantKeyStorage)
	}
}


func TestListPositionOfAnyAllResultsChargeBackingArrayGrowth(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		NumberFromInt64(2),
		NullValue(),
		context,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := materializedListString(t, result); got != "{0, 1, 2}" {
		t.Fatalf("PositionOfAny All = %s, want {0, 1, 2}", got)
	}
	wantGrowth := int64(1+2+4) * int64(unsafe.Sizeof(Value{}))
	if got := context.BytesConsumed(); got < wantGrowth {
		t.Fatalf("charged bytes = %d, want at least %d for replacement arrays", got, wantGrowth)
	}
}

func TestListPositionOfAnyAllResultsRejectUnbudgetedBackingArrayGrowth(t *testing.T) {
	valueSize := int64(unsafe.Sizeof(Value{}))
	// Two logical output slots can be reserved, but the second replacement
	// array cannot fit. The operation must fail before allocating that array.
	limit := int64(24) + valueSize + int64(24) + 2*valueSize - 1
	context := NewEvaluationContextWithLimits(nil, 100, limit)
	_, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		NumberFromInt64(2),
		NullValue(),
		context,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("PositionOfAny All error = %v, want byte-limit error", err)
	}
	if got := context.BytesConsumed(); got != int64(48)+valueSize {
		t.Fatalf("charged bytes before rejected growth = %d, want %d", got, int64(48)+valueSize)
	}
}
