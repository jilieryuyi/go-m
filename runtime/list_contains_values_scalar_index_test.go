package runtime

import (
	"errors"
	"testing"
)

func TestListContainsValuesScalarIndexPreservesResults(t *testing.T) {
	source := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	requested := ListValue(NumberFromInt64(3), NumberFromInt64(1))

	for _, all := range []bool{true, false} {
		result, err := listContainsValuesValue(source, requested, NullValue(), NewEvaluationContext(), all)
		if err != nil {
			t.Fatalf("all=%t: %v", all, err)
		}
		got, ok := result.Logical()
		if !ok || !got {
			t.Fatalf("all=%t result = %s, want true", all, result.String())
		}
	}
}

func TestListContainsValuesScalarIndexHonorsBudget(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 100, 64)
	_, err := listContainsValuesValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(1)),
		NullValue(),
		context,
		true,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("scalar source index error = %v, want byte-limit error", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("failed index reservation consumed %d bytes, want 0", got)
	}
}

func TestListContainsValuesEmptyRequestDoesNotBuildScalarIndex(t *testing.T) {
	for _, all := range []bool{true, false} {
		context := NewEvaluationContextWithLimits(nil, 100, 0)
		result, err := listContainsValuesValue(
			ListValue(NumberFromInt64(1), NumberFromInt64(2)),
			ListValue(),
			NullValue(),
			context,
			all,
		)
		if err != nil {
			t.Fatalf("all=%t empty request: %v", all, err)
		}
		got, ok := result.Logical()
		if !ok || got != all {
			t.Fatalf("all=%t empty request result = %s, want %t", all, result.String(), all)
		}
		if consumed := context.BytesConsumed(); consumed != 0 {
			t.Fatalf("all=%t empty request consumed %d bytes, want 0", all, consumed)
		}
	}
}

func TestListContainsValuesCompositeSourceUsesStructuralFallback(t *testing.T) {
	source := ListValue(ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(2)))
	requested := ListValue(ListValue(NumberFromInt64(2)))
	result, err := listContainsValuesValue(source, requested, NullValue(), NewEvaluationContext(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := result.Logical(); !ok || !got {
		t.Fatalf("composite ContainsAll = %s, want true", result.String())
	}
}
