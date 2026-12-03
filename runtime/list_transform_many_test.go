package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListTransformManyFlattensLazilyWithResultTransform(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	collectionCalls := 0
	resultCalls := 0
	collection := FunctionValue(&NativeFunction{
		Name:       "TransformManyCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			value := pipelineTestInt64(t, arguments[0])
			return ListValue(NumberFromInt64(value), NumberFromInt64(value+10)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name:       "TransformManySelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			resultCalls++
			return NumberFromInt64(pipelineTestInt64(t, arguments[0])*100 + pipelineTestInt64(t, arguments[1])), nil
		},
	})
	if err := env.Define("TransformManyCollection", collection); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("TransformManySelector", selector); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.TransformMany({1, 2}, TransformManyCollection, TransformManySelector)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if value.Kind() != KindList || value.listGenerator == nil {
		t.Fatal("expected a lazy generator-backed result")
	}
	if collectionCalls != 0 || resultCalls != 0 {
		t.Fatalf("callbacks ran before demand: collection=%d selector=%d", collectionCalls, resultCalls)
	}

	for index, want := range []string{"101", "111", "202", "212"} {
		item, itemErr := value.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index, item, itemErr, want)
		}
	}
	if collectionCalls != 2 || resultCalls != 4 {
		t.Fatalf("callback counts = collection:%d selector:%d; want 2 and 4", collectionCalls, resultCalls)
	}
	if _, err := value.ListItem(NewEvaluationContext(), 4); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("end error = %v, want EOF", err)
	}
}

func TestListTransformManyWithoutResultTransformReturnsFlattenedItems(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.TransformMany({1, 2}, each {_, _ + 10})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	for index, want := range []string{"1", "11", "2", "12"} {
		item, itemErr := value.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index, item, itemErr, want)
		}
	}
	if _, err := value.ListItem(NewEvaluationContext(), 4); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("end error = %v, want EOF", err)
	}
}

func TestListTransformManyRejectsNonListCollectionResult(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.TransformMany({1}, each _, each _)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate should remain lazy, got %v", err)
	}
	if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("item error = %v, want type mismatch", err)
	}
}
