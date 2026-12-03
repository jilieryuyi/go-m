package runtime

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListTransformDynamicPipelineFusesAndStaysLazy(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	firstCalls, secondCalls := 0, 0
	first := &NativeFunction{
		Name:       "PipelineFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(pipelineTestInt64(t, arguments[0]) + 1), nil
		},
	}
	second := &NativeFunction{
		Name:       "PipelineSecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			secondCalls++
			return NumberFromInt64(pipelineTestInt64(t, arguments[0]) * 10), nil
		},
	}
	if err := env.Define("PipelineFirst", FunctionValue(first)); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("PipelineSecond", FunctionValue(second)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.Transform(List.Transform(List.Generate(() => 1, each _ <= 3, each _ + 1), each PipelineFirst(_)), each PipelineSecond(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if value.listGenerator == nil || value.listGenerator.pipeline == nil {
		t.Fatal("expected fused dynamic transform pipeline")
	}
	if got := len(value.listGenerator.pipeline.transforms); got != 2 {
		t.Fatalf("pipeline stages = %d, want 2", got)
	}
	if firstCalls != 0 || secondCalls != 0 {
		t.Fatalf("callbacks ran during construction: first=%d second=%d", firstCalls, secondCalls)
	}

	for index, want := range []string{"20", "30", "40"} {
		item, itemErr := value.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index, item, itemErr, want)
		}
	}
	if firstCalls != 3 || secondCalls != 3 {
		t.Fatalf("callback counts = %d/%d, want 3/3", firstCalls, secondCalls)
	}
	if _, err := value.ListItem(NewEvaluationContext(), 3); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("end error = %v, want EOF", err)
	}
	if value.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("completed generator retained transform pipeline metadata")
	}
}

func TestListTransformPipelineRetriesOnlyFailedStage(t *testing.T) {
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 1 {
			return Value{}, false, nil
		}
		return NumberFromInt64(5), true, nil
	}
	var firstCalls, secondCalls int
	first := FunctionValue(&NativeFunction{
		Name:       "PipelineRetryFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(pipelineTestInt64(t, arguments[0]) + 2), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name:       "PipelineRetrySecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, context *EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				if err := context.consumeRows(2); err != nil {
					return Value{}, err
				}
			}
			return arguments[0], nil
		},
	})
	value := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, []Value{first, second})

	limited := NewEvaluationContextWithLimits(nil, 1, 1024)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first attempt error = %v, want row budget error", err)
	}
	healthy := NewEvaluationContextWithLimits(nil, 10, 1024)
	item, err := value.ListItem(healthy, 0)
	if err != nil || item.String() != "7" {
		t.Fatalf("retried item = %v, %v; want 7", item, err)
	}
	if firstCalls != 1 {
		t.Fatalf("first stage calls = %d, want 1 (successful stage must not repeat)", firstCalls)
	}
	if secondCalls != 2 {
		t.Fatalf("second stage calls = %d, want 2 (one failure and one retry)", secondCalls)
	}
}

func BenchmarkListTransformPipelineDepth(b *testing.B) {
	identity := FunctionValue(&NativeFunction{
		Name:       "BenchmarkIdentity",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			return arguments[0], nil
		},
	})
	for _, depth := range []int{1, 2, 4, 8, 16} {
		b.Run(fmt.Sprintf("stages_%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				source := &listGeneratorData{}
				source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
					if index >= 64 {
						return Value{}, false, nil
					}
					return NumberFromInt64(index), true, nil
				}
				transforms := make([]Value, depth)
				for stage := range transforms {
					transforms[stage] = identity
				}
				list := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, transforms)
				if _, err := list.ListItem(NewEvaluationContext(), 63); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func pipelineTestInt64(t *testing.T, value Value) int64 {
	t.Helper()
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		t.Fatalf("value %v is not an int64 number", value)
	}
	return number.Num().Int64()
}
