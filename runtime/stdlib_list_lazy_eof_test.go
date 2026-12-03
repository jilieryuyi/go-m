package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListFirstUsesDefaultForWrappedDynamicEOF(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, _ int64) (Value, bool, error) {
			return Value{}, false, nil
		},
	}}
	got := evaluateListExpressionWithSource(t, "List.First(source, 99)", source)
	if got.String() != "99" {
		t.Fatalf("List.First result = %s, want 99", got.String())
	}
}

func TestListSingleUsesDefaultForWrappedDynamicEOF(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, _ int64) (Value, bool, error) {
			return Value{}, false, nil
		},
	}}
	got := evaluateListExpressionWithSource(t, "List.Single(source, 99)", source)
	if got.String() != "99" {
		t.Fatalf("List.Single result = %s, want 99", got.String())
	}
}

func TestListSingleAcceptsOneDynamicItemAfterWrappedEOF(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 {
				return NumberFromInt64(7), true, nil
			}
			return Value{}, false, nil
		},
	}}
	got := evaluateListExpressionWithSource(t, "List.Single(source)", source)
	if got.String() != "7" {
		t.Fatalf("List.Single result = %s, want 7", got.String())
	}
}

func TestListFirstDoesNotTreatCancellationAsEmpty(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, _ int64) (Value, bool, error) {
			return Value{}, false, context.Canceled
		},
	}}
	got := evaluateListExpressionWithSource(t, "List.First(source, 99)", source)
	_, err := got.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("List.First error = %v, want context.Canceled", err)
	}
}
