package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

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

	limited := NewEvaluationContextWithLimits(nil, 1, 2048)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first attempt error = %v, want row budget error", err)
	}
	healthy := NewEvaluationContextWithLimits(nil, 10, 2048)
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
		transforms := make([]Value, depth)
		for stage := range transforms {
			transforms[stage] = identity
		}
		b.Run(fmt.Sprintf("fused/stages_%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				source := benchmarkGeneratedList(64)
				list := listTransformPipelineValue(source, transforms)
				if _, err := list.ListItem(NewEvaluationContext(), 63); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("nested_legacy/stages_%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				list := benchmarkGeneratedList(64)
				for _, transform := range transforms {
					iterator, err := NewListIterator(list, nil)
					if err != nil {
						b.Fatal(err)
					}
					generator := &listGeneratorData{}
					var pending Value
					var hasPending bool
					generator.next = func(context *EvaluationContext, _ int64) (Value, bool, error) {
						if !hasPending {
							item, ok, nextErr := iterator.NextWithContext(context)
							if nextErr != nil || !ok {
								return Value{}, ok, nextErr
							}
							pending, hasPending = item, true
						}
						result, callErr := invokeHostFunction(transform, []Value{pending}, context)
						if callErr != nil {
							return Value{}, false, callErr
						}
						pending, hasPending = Value{}, false
						return result, true, nil
					}
					list = Value{kind: KindList, listGenerator: generator}
				}
				if _, err := list.ListItem(NewEvaluationContext(), 63); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func benchmarkGeneratedList(length int64) Value {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= length {
			return Value{}, false, nil
		}
		return NumberFromInt64(index), true, nil
	}
	return Value{kind: KindList, listGenerator: generator}
}

func pipelineTestInt64(t *testing.T, value Value) int64 {
	t.Helper()
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		t.Fatalf("value %v is not an int64 number", value)
	}
	return number.Num().Int64()
}


func TestListTransformPipelinePermanentErrorReleasesMetadata(t *testing.T) {
	source := benchmarkGeneratedList(1)
	failure := errors.New("permanent transform failure")
	transform := FunctionValue(&NativeFunction{
		Name:       "PipelinePermanentFailure",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return Value{}, failure
		},
	})
	value := listTransformPipelineValue(source, []Value{transform})
	if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, failure) {
		t.Fatalf("transform error = %v, want wrapped permanent error", err)
	}
	if value.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("failed generator retained transform pipeline metadata")
	}
}


func TestListTransformPipelineDoesNotFuseAcrossSelect(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.Transform(List.Select(List.Transform(List.Generate(() => 1, each _ <= 3, each _ + 1), each _ + 1), each _ > 2), each _ * 10)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if value.listGenerator == nil || value.listGenerator.pipeline == nil {
		t.Fatal("expected the final dynamic transform to have its own pipeline")
	}
	if got := len(value.listGenerator.pipeline.transforms); got != 1 {
		t.Fatalf("outer pipeline stages = %d, want 1; Select must be a fusion boundary", got)
	}

	filtered := value.listGenerator.pipeline.source
	if filtered.listGenerator == nil {
		t.Fatal("expected Select result to remain a dynamic list")
	}
	if filtered.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("transform pipeline crossed the intervening Select operator")
	}

	for index, want := range []string{"30", "40"} {
		item, itemErr := value.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index, item, itemErr, want)
		}
	}
	if _, err := value.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("end error = %v, want EOF", err)
	}
}


func TestListTransformDynamicPipelineMatchesEagerListSemantics(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	expressions := []string{
		`List.Transform(List.Transform({1, 2, 3}, each _ + 1), each _ * 2)`,
		`List.Transform(List.Transform(List.Generate(() => 1, each _ <= 3, each _ + 1), each _ + 1), each _ * 2)`,
	}
	results := make([][]Value, len(expressions))
	for index, source := range expressions {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse expression %d: %v", index, diagnostics)
		}
		value, err := NewEvaluator().Evaluate(program.Expression, env)
		if err != nil {
			t.Fatalf("evaluate expression %d: %v", index, err)
		}
		if index == 1 {
			if value.listGenerator == nil || value.listGenerator.transformPipelineSnapshot() == nil {
				t.Fatal("dynamic expression did not produce a fused transform pipeline")
			}
			if got := len(value.listGenerator.transformPipelineSnapshot().transforms); got != 2 {
				t.Fatalf("dynamic pipeline stages = %d, want 2", got)
			}
		}
		results[index], err = value.ListWithContext(NewEvaluationContext())
		if err != nil {
			t.Fatalf("materialize expression %d: %v", index, err)
		}
	}

	if len(results[0]) != len(results[1]) {
		t.Fatalf("result lengths differ: eager=%d dynamic=%d", len(results[0]), len(results[1]))
	}
	for index := range results[0] {
		if results[0][index].String() != results[1][index].String() {
			t.Fatalf("result %d differs: eager=%s dynamic=%s", index, results[0][index], results[1][index])
		}
		if got, want := results[1][index].String(), []string{"4", "6", "8"}[index]; got != want {
			t.Fatalf("dynamic result %d = %s, want %s", index, got, want)
		}
	}
}


func TestListTransformPipelineRetriesCanceledStageWithoutRepeatingEarlierStages(t *testing.T) {
	var sourceCalls, firstCalls, secondCalls int
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if index >= 1 {
			return Value{}, false, nil
		}
		return NumberFromInt64(8), true, nil
	}
	first := FunctionValue(&NativeFunction{
		Name:       "PipelineCanceledFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 2), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name:       "PipelineCanceledSecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				return Value{}, context.Canceled
			}
			return NumberFromInt64(pipelineTestInt64(t, args[0]) * 3), nil
		},
	})
	result := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, []Value{first, second})

	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first pipeline attempt error = %v, want context.Canceled", err)
	}
	if sourceCalls != 1 || firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("calls after cancellation: source=%d first=%d second=%d; want 1/1/1", sourceCalls, firstCalls, secondCalls)
	}

	item, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "30" {
		t.Fatalf("retried pipeline item = %v, %v; want 30", item, err)
	}
	if sourceCalls != 1 || firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("calls after retry: source=%d first=%d second=%d; want 1/1/2", sourceCalls, firstCalls, secondCalls)
	}
}


func TestListTransformPipelineRetainsSuccessfulOutputWhenCallbackCancels(t *testing.T) {
    host, cancel := context.WithCancel(context.Background())
    calls := 0
    transform := FunctionValue(&NativeFunction{
        Name: "PipelineCancelAfterSuccess",
        Parameters: []NativeParameter{{Name: "value"}},
        Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
            calls++
            cancel()
            return NumberFromInt64(pipelineTestInt64(t, args[0]) + 10), nil
        },
    })
    result := listTransformPipelineValue(ListValue(NumberFromInt64(5)), []Value{transform})
    cancelled := NewEvaluationContextWithContext(host)
    if _, err := result.ListItem(cancelled, 0); !errors.Is(err, context.Canceled) {
        t.Fatalf("cancelled first attempt error = %v, want context.Canceled", err)
    }
    retry := NewEvaluationContext()
    item, err := result.ListItem(retry, 0)
    if err != nil || item.String() != "15" {
        t.Fatalf("retried item = %v, %v; want 15", item, err)
    }
    if calls != 1 {
        t.Fatalf("transform calls = %d, want 1 (completed output must be memoized across cancellation)", calls)
    }
}


// TestConcurrentReadersShareFusedTransformOutput verifies that a fused
// transform chain is evaluated once when independent consumers request the
// same output index concurrently.
func TestConcurrentReadersShareFusedTransformOutput(t *testing.T) {
	var firstCalls atomic.Int32
	var secondCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	first := FunctionValue(&NativeFunction{
		Name: "ConcurrentPipelineFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			if firstCalls.Add(1) == 1 {
				close(started)
				<-release
			}
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 1), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name: "ConcurrentPipelineSecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			secondCalls.Add(1)
			return NumberFromInt64(pipelineTestInt64(t, args[0]) * 10), nil
		},
	})
	list := listTransformPipelineValue(ListValue(NumberFromInt64(4)), []Value{first, second})

	type result struct {
		value Value
		err error
	}
	results := []chan result{make(chan result, 1), make(chan result, 1)}
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		results[0] <- result{value: value, err: err}
	}()
	<-started
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		results[1] <- result{value: value, err: err}
	}()

	generator := list.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("second consumer did not join the in-flight transform")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)

	for i, ch := range results {
		got := <-ch
		if got.err != nil || got.value.String() != "50" {
			t.Fatalf("consumer %d = (%v, %v), want (50, nil)", i, got.value, got.err)
		}
	}
	if got := firstCalls.Load(); got != 1 {
		t.Fatalf("first-stage calls = %d, want one shared execution", got)
	}
	if got := secondCalls.Load(); got != 1 {
		t.Fatalf("second-stage calls = %d, want one shared execution", got)
	}

	// A subsequent index request (which is EOF for this finite source) must
	// complete the pipeline and release its retained fusion metadata.
	if _, err := list.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("next item error = %v, want EOF", err)
	}
	if list.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("completed pipeline retained fusion metadata")
	}
}


// TestListTransformPipelineBudgetFailureDoesNotPoisonAnotherConsumer verifies
// that a producer's exhausted evaluation budget is transient and that a
// waiting consumer can resume the pending transform stage with its own budget.
func TestListTransformPipelineBudgetFailureDoesNotPoisonAnotherConsumer(t *testing.T) {
	var sourceCalls atomic.Int32
	var transformCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls.Add(1)
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(6), true, nil
	}
	transform := FunctionValue(&NativeFunction{
		Name: "PipelineConsumerBudgetIsolation",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			if transformCalls.Add(1) == 1 {
				close(started)
				<-release
			}
			if got := context.RowsConsumed(); got != 1 {
				t.Errorf("pipeline output row charge before callback = %d, want 1", got)
			}
			if err := context.consumeRows(1); err != nil {
				return Value{}, err
			}
			return NumberFromInt64(pipelineTestInt64(t, args[0]) * 7), nil
		},
	})
	list := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, []Value{transform})

	type result struct {
		value Value
		err error
	}
	limitedResult := make(chan result, 1)
	healthyResult := make(chan result, 1)
	limited := NewEvaluationContextWithLimits(nil, 1, 1024)
	go func() {
		value, err := list.ListItem(limited, 0)
		limitedResult <- result{value: value, err: err}
	}()
	<-started

	go func() {
		value, err := list.ListItem(NewEvaluationContextWithLimits(nil, 10, 1024), 0)
		healthyResult <- result{value: value, err: err}
	}()

	generator := list.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("healthy consumer did not join the in-flight pipeline")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)

	limitedGot := <-limitedResult
	if !errors.Is(limitedGot.err, ErrEvaluationRowLimit) {
		t.Fatalf("limited consumer error = %v, want row budget error", limitedGot.err)
	}
	healthyGot := <-healthyResult
	if healthyGot.err != nil || healthyGot.value.String() != "42" {
		t.Fatalf("healthy consumer = (%v, %v), want (42, nil)", healthyGot.value, healthyGot.err)
	}
	if got := sourceCalls.Load(); got != 1 {
		t.Fatalf("source calls = %d, want one source item shared across consumers", got)
	}
	if got := transformCalls.Load(); got != 2 {
		t.Fatalf("transform calls = %d, want failed limited attempt plus healthy retry", got)
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if generator.err != nil || len(generator.items) != 1 || generator.items[0].String() != "42" {
		t.Fatalf("generator terminal/cache state: err=%v items=%v; want retryable success [42]", generator.err, generator.items)
	}
}


// TestListTransformPipelineRetriesOnlyTheFailingDeepStage verifies that
// successful earlier stages in a multi-stage fused chain are not replayed
// when a later stage returns a transient evaluation error.
func TestListTransformPipelineRetriesOnlyTheFailingDeepStage(t *testing.T) {
	var sourceCalls atomic.Int32
	var firstCalls atomic.Int32
	var secondCalls atomic.Int32
	var thirdCalls atomic.Int32
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls.Add(1)
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(3), true, nil
	}
	first := FunctionValue(&NativeFunction{
		Name: "PipelineDeepRetryFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			firstCalls.Add(1)
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 4), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name: "PipelineDeepRetrySecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			secondCalls.Add(1)
			return NumberFromInt64(pipelineTestInt64(t, args[0]) * 2), nil
		},
	})
	third := FunctionValue(&NativeFunction{
		Name: "PipelineDeepRetryThird",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			if thirdCalls.Add(1) == 1 {
				return Value{}, ErrEvaluationRowLimit
			}
			return NumberFromInt64(pipelineTestInt64(t, args[0]) - 1), nil
		},
	})
	list := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, []Value{first, second, third})

	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first attempt error = %v, want row budget error", err)
	}
	if sourceCalls.Load() != 1 || firstCalls.Load() != 1 || secondCalls.Load() != 1 || thirdCalls.Load() != 1 {
		t.Fatalf("first attempt calls source/first/second/third = %d/%d/%d/%d, want 1/1/1/1",
			sourceCalls.Load(), firstCalls.Load(), secondCalls.Load(), thirdCalls.Load())
	}

	item, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "13" {
		t.Fatalf("retry result = %v, %v; want 13", item, err)
	}
	if sourceCalls.Load() != 1 || firstCalls.Load() != 1 || secondCalls.Load() != 1 || thirdCalls.Load() != 2 {
		t.Fatalf("retry calls source/first/second/third = %d/%d/%d/%d, want 1/1/1/2",
			sourceCalls.Load(), firstCalls.Load(), secondCalls.Load(), thirdCalls.Load())
	}
}


func TestListTransformPipelinePermanentDeepStageFailureIsMemoized(t *testing.T) {
	source := benchmarkGeneratedList(1)
	var firstCalls, secondCalls, thirdCalls int
	failure := errors.New("permanent deep-stage failure")
	first := FunctionValue(&NativeFunction{
		Name:       "PipelinePermanentDeepFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 1), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name:       "PipelinePermanentDeepSecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			secondCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0]) * 2), nil
		},
	})
	third := FunctionValue(&NativeFunction{
		Name:       "PipelinePermanentDeepThird",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			thirdCalls++
			return Value{}, failure
		},
	})
	value := listTransformPipelineValue(source, []Value{first, second, third})

	for attempt := 0; attempt < 2; attempt++ {
		if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, failure) {
			t.Fatalf("attempt %d error = %v, want permanent deep-stage failure", attempt+1, err)
		}
	}
	if firstCalls != 1 || secondCalls != 1 || thirdCalls != 1 {
		t.Fatalf("stage calls = %d/%d/%d, want 1/1/1; terminal failure must be memoized",
			firstCalls, secondCalls, thirdCalls)
	}
	if value.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("permanently failed generator retained transform pipeline metadata")
	}
}


// TestConcurrentReadersObserveSamePermanentTransformFailure verifies that a
// terminal error from a fused transform is published once and observed by
// every consumer waiting on the same output index.
func TestConcurrentReadersObserveSamePermanentTransformFailure(t *testing.T) {
	var sourceCalls atomic.Int32
	var transformCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	failure := errors.New("shared permanent transform failure")
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls.Add(1)
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(11), true, nil
	}
	transform := FunctionValue(&NativeFunction{
		Name: "ConcurrentPermanentPipelineFailure",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			if transformCalls.Add(1) == 1 {
				close(started)
				<-release
			}
			return Value{}, failure
		},
	})
	list := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, []Value{transform})

	type result struct {
		err error
	}
	results := []chan result{make(chan result, 1), make(chan result, 1)}
	for i := range results {
		go func(ch chan result) {
			_, err := list.ListItem(NewEvaluationContext(), 0)
			ch <- result{err: err}
		}(results[i])
	}
	<-started

	generator := list.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("second consumer did not join the in-flight failing transform")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)

	for i, ch := range results {
		got := <-ch
		if !errors.Is(got.err, failure) {
			t.Fatalf("consumer %d error = %v, want shared permanent failure", i, got.err)
		}
	}
	if sourceCalls.Load() != 1 || transformCalls.Load() != 1 {
		t.Fatalf("source/transform calls = %d/%d, want 1/1", sourceCalls.Load(), transformCalls.Load())
	}
	if list.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("terminal concurrent failure retained transform-pipeline metadata")
	}

	// A later reader must observe the same terminal failure without starting
	// the source or callback again.
	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, failure) {
		t.Fatalf("post-terminal read error = %v, want shared permanent failure", err)
	}
	if sourceCalls.Load() != 1 || transformCalls.Load() != 1 {
		t.Fatalf("post-terminal source/transform calls = %d/%d, want 1/1", sourceCalls.Load(), transformCalls.Load())
	}
}


// TestConcurrentReadersShareTransformPipelineEOF verifies that concurrent
// requests beyond the final transformed item share one EOF transition and
// observe the same exhaustion result.
func TestConcurrentReadersShareTransformPipelineEOF(t *testing.T) {
	var sourceCalls atomic.Int32
	var transformCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls.Add(1)
		if index == 0 {
			return NumberFromInt64(9), true, nil
		}
		if index == 1 {
			close(started)
			<-release
		}
		return Value{}, false, nil
	}
	transform := FunctionValue(&NativeFunction{
		Name: "ConcurrentPipelineEOFTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			transformCalls.Add(1)
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 5), nil
		},
	})
	list := listTransformPipelineValue(Value{kind: KindList, listGenerator: source}, []Value{transform})

	item, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "14" {
		t.Fatalf("first transformed item = %v, %v; want 14", item, err)
	}

	type result struct {
		err error
	}
	results := []chan result{make(chan result, 1), make(chan result, 1)}
	for i := range results {
		go func(ch chan result) {
			_, err := list.ListItem(NewEvaluationContext(), 1)
			ch <- result{err: err}
		}(results[i])
	}
	<-started

	generator := list.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("second consumer did not join the in-flight EOF transition")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)

	for i, ch := range results {
		got := <-ch
		if !errors.Is(got.err, ErrListIndexOutOfRange) {
			t.Fatalf("consumer %d error = %v, want ErrListIndexOutOfRange", i, got.err)
		}
	}
	if sourceCalls.Load() != 2 {
		t.Fatalf("source calls = %d, want two (one item and one shared EOF probe)", sourceCalls.Load())
	}
	if transformCalls.Load() != 1 {
		t.Fatalf("transform calls = %d, want one", transformCalls.Load())
	}
	if list.listGenerator.transformPipelineSnapshot() != nil {
		t.Fatal("exhausted pipeline retained transform metadata")
	}

	// Repeated reads after exhaustion must not re-enter the source.
	if _, err := list.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("post-EOF read error = %v, want ErrListIndexOutOfRange", err)
	}
	if sourceCalls.Load() != 2 || transformCalls.Load() != 1 {
		t.Fatalf("post-EOF source/transform calls = %d/%d, want 2/1", sourceCalls.Load(), transformCalls.Load())
	}
}


// TestListGeneratorPermanentFailurePreservesPublishedPrefix verifies the
// generator's publication order: values published before a later permanent
// failure remain readable, while the failing index and every later index
// observe the memoized terminal error.
func TestListGeneratorPermanentFailurePreservesPublishedPrefix(t *testing.T) {
	var sourceCalls atomic.Int32
	failure := errors.New("failure after published prefix")
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls.Add(1)
		if index == 0 {
			return NumberFromInt64(27), true, nil
		}
		return Value{}, false, failure
	}
	list := Value{kind: KindList, listGenerator: source}

	first, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "27" {
		t.Fatalf("first item = %v, %v; want 27", first, err)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 1); !errors.Is(err, failure) {
		t.Fatalf("failing index error = %v, want permanent source failure", err)
	}

	// Terminal failure must not invalidate an already published prefix.
	cached, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || cached.String() != "27" {
		t.Fatalf("cached prefix item = %v, %v; want 27 after terminal failure", cached, err)
	}
	for _, index := range []int64{1, 2, 9} {
		if _, gotErr := list.ListItem(NewEvaluationContext(), index); !errors.Is(gotErr, failure) {
			t.Fatalf("index %d error = %v, want memoized permanent failure", index, gotErr)
		}
	}
	if sourceCalls.Load() != 2 {
		t.Fatalf("source calls = %d, want exactly two before terminal failure", sourceCalls.Load())
	}

	source.mu.Lock()
	defer source.mu.Unlock()
	if len(source.items) != 1 || source.items[0].String() != "27" {
		t.Fatalf("published prefix = %v, want [27]", source.items)
	}
	if !errors.Is(source.err, failure) {
		t.Fatalf("memoized terminal error = %v, want original failure", source.err)
	}
	if source.next != nil {
		t.Fatal("permanently failed generator retained its producer closure")
	}
}
