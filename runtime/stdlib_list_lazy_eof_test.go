package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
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
	got := evaluateListExpressionWithSource(t, "List.SingleOrDefault(source, 99)", source)
	if got.String() != "99" {
		t.Fatalf("List.SingleOrDefault result = %s, want 99", got.String())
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
	program, diagnostics := parser.Parse("List.First(source, 99)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", source); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("List.First error = %v, want context.Canceled", err)
	}
}

func TestListLastUsesDefaultForEmptyDynamicList(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, _ int64) (Value, bool, error) {
			return Value{}, false, nil
		},
	}}
	got := evaluateListExpressionWithSource(t, "List.Last(source, 99)", source)
	if got.String() != "99" {
		t.Fatalf("List.Last result = %s, want 99", got.String())
	}
}

func TestListLastReturnsFinalDynamicItem(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			switch index {
			case 0:
				return NumberFromInt64(7), true, nil
			case 1:
				return NumberFromInt64(11), true, nil
			default:
				return Value{}, false, nil
			}
		},
	}}
	got := evaluateListExpressionWithSource(t, "List.Last(source, 99)", source)
	if got.String() != "11" {
		t.Fatalf("List.Last result = %s, want 11", got.String())
	}
}

func TestListLastDoesNotTreatCancellationAsEmpty(t *testing.T) {
	source := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, _ int64) (Value, bool, error) {
			return Value{}, false, context.Canceled
		},
	}}
	program, diagnostics := parser.Parse("List.Last(source, 99)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", source); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("List.Last error = %v, want context.Canceled", err)
	}
}

func TestListLastRejectsNonListInput(t *testing.T) {
	program, diagnostics := parser.Parse("List.Last(source, 99)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", NumberFromInt64(7)); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("List.Last error = %v, want ErrTypeMismatch", err)
	}
}
