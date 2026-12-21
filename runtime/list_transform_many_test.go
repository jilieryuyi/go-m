package runtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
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


func TestListTransformManyRequiresResultTransform(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.TransformMany({1}, each {_})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected missing resultTransform argument to be rejected")
	}
}


func TestListTransformManyThenTransformsShareDownstreamPipeline(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	collectionCalls, selectorCalls := 0, 0
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyPipelineCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			v := pipelineTestInt64(t, args[0])
			return ListValue(NumberFromInt64(v), NumberFromInt64(v+1)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyPipelineSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0])*10 + pipelineTestInt64(t, args[1])), nil
		},
	})
	first := FunctionValue(&NativeFunction{
		Name: "TransformManyPipelineFirst",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 100), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name: "TransformManyPipelineSecond",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return NumberFromInt64(pipelineTestInt64(t, args[0]) * 2), nil
		},
	})
	for name, value := range map[string]Value{
		"TransformManyPipelineCollection": collection,
		"TransformManyPipelineSelector": selector,
		"TransformManyPipelineFirst": first,
		"TransformManyPipelineSecond": second,
	} {
		if err := env.Define(name, value); err != nil {
			t.Fatal(err)
		}
	}

	source := `List.Transform(List.Transform(List.TransformMany({1, 2}, TransformManyPipelineCollection, TransformManyPipelineSelector), each TransformManyPipelineFirst(_)), each TransformManyPipelineSecond(_))`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if value.listGenerator == nil || value.listGenerator.pipeline == nil {
		t.Fatal("expected downstream transforms to form a pipeline")
	}
	if got := len(value.listGenerator.pipeline.transforms); got != 2 {
		t.Fatalf("downstream transform stages = %d, want 2", got)
	}
	if value.listGenerator.pipeline.source.listGenerator == nil {
		t.Fatal("expected pipeline source to remain the lazy TransformMany result")
	}
	if value.listGenerator.pipeline.source.listGenerator.pipeline != nil {
		t.Fatal("downstream pipeline unexpectedly crossed the TransformMany boundary")
	}
	if collectionCalls != 0 || selectorCalls != 0 {
		t.Fatalf("TransformMany callbacks ran eagerly: collection=%d selector=%d", collectionCalls, selectorCalls)
	}

	firstItem, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || firstItem.String() != "222" {
		t.Fatalf("first item = %v, %v; want 222", firstItem, err)
	}
	if collectionCalls != 1 || selectorCalls != 1 {
		t.Fatalf("first demand consumed too much source: collection=%d selector=%d; want 1 and 1", collectionCalls, selectorCalls)
	}
	repeated, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || repeated.String() != "222" {
		t.Fatalf("repeated first item = %v, %v; want 222", repeated, err)
	}
	if collectionCalls != 1 || selectorCalls != 1 {
		t.Fatalf("repeated demand reran callbacks: collection=%d selector=%d", collectionCalls, selectorCalls)
	}
	for index, want := range []string{"224", "244", "246"} {
		item, itemErr := value.ListItem(NewEvaluationContext(), int64(index+1))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index+1, item, itemErr, want)
		}
	}
	if collectionCalls != 2 || selectorCalls != 4 {
		t.Fatalf("TransformMany callback counts = collection:%d selector:%d; want 2 and 4", collectionCalls, selectorCalls)
	}
	if _, err := value.ListItem(NewEvaluationContext(), 4); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("end error = %v, want EOF", err)
	}
}


func TestListSelectTransformThenTransformManyPreservesStreamingBoundaries(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	selectCalls, transformCalls, collectionCalls, resultCalls := 0, 0, 0, 0
	predicate := FunctionValue(&NativeFunction{
		Name: "SelectTransformManyPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectCalls++
			return LogicalValue(pipelineTestInt64(t, args[0]) > 1), nil
		},
	})
	transform := FunctionValue(&NativeFunction{
		Name: "SelectTransformManyTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			transformCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + 10), nil
		},
	})
	collection := FunctionValue(&NativeFunction{
		Name: "SelectTransformManyCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			v := pipelineTestInt64(t, args[0])
			return ListValue(NumberFromInt64(v), NumberFromInt64(v+1)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "SelectTransformManySelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			resultCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + pipelineTestInt64(t, args[1])), nil
		},
	})
	for name, value := range map[string]Value{
		"SelectTransformManyPredicate": predicate,
		"SelectTransformManyTransform": transform,
		"SelectTransformManyCollection": collection,
		"SelectTransformManySelector": selector,
	} {
		if err := env.Define(name, value); err != nil {
			t.Fatal(err)
		}
	}

	source := `List.TransformMany(List.Transform(List.Select({1, 2, 3}, SelectTransformManyPredicate), SelectTransformManyTransform), SelectTransformManyCollection, SelectTransformManySelector)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if value.listGenerator == nil || value.listGenerator.pipeline != nil {
		t.Fatal("TransformMany output should remain a flattening generator, not a transform pipeline")
	}
	// Select currently materializes an eager input immediately. The later
	// Transform and TransformMany stages remain demand-driven.
	if selectCalls != 3 || transformCalls != 0 || collectionCalls != 0 || resultCalls != 0 {
		t.Fatalf("unexpected construction counts: select=%d transform=%d collection=%d result=%d; want 3/0/0/0", selectCalls, transformCalls, collectionCalls, resultCalls)
	}

	first, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "24" {
		t.Fatalf("first item = %v, %v; want 24", first, err)
	}
	if selectCalls != 3 || transformCalls != 1 || collectionCalls != 1 || resultCalls != 1 {
		t.Fatalf("first demand counts select=%d transform=%d collection=%d result=%d; want 3/1/1/1", selectCalls, transformCalls, collectionCalls, resultCalls)
	}
	for index, want := range []string{"25", "26", "27"} {
		item, itemErr := value.ListItem(NewEvaluationContext(), int64(index+1))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index+1, item, itemErr, want)
		}
	}
	if selectCalls != 3 || transformCalls != 2 || collectionCalls != 2 || resultCalls != 4 {
		t.Fatalf("complete counts select=%d transform=%d collection=%d result=%d; want 3/2/2/4", selectCalls, transformCalls, collectionCalls, resultCalls)
	}
	if _, err := value.ListItem(NewEvaluationContext(), 4); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("end error = %v, want EOF", err)
	}
}


func TestListTransformManyCollectionErrorUsesZeroBasedOuterIndex(t *testing.T) {
	failure := errors.New("inner source failed")
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, failure
	}
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyFailingCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return Value{kind: KindList, listGenerator: inner}, nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyIdentitySelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(10), NumberFromInt64(20)), collection, selector, nil)
	_, err := value.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(err, failure) {
		t.Fatalf("collection error = %v, want wrapped source failure", err)
	}
	if got := err.Error(); !strings.Contains(got, "collection item 0") {
		t.Fatalf("collection error = %q, want zero-based outer index 0", got)
	}
}

func TestListTransformManyResultErrorUsesZeroBasedOuterIndex(t *testing.T) {
	failure := errors.New("selector failed")
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManySingleItemCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return ListValue(NumberFromInt64(1)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyFailingSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return Value{}, failure
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(10), NumberFromInt64(20)), collection, selector, nil)
	_, err := value.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(err, failure) {
		t.Fatalf("result selector error = %v, want wrapped selector failure", err)
	}
	if got := err.Error(); !strings.Contains(got, "result item 0") {
		t.Fatalf("result selector error = %q, want zero-based outer index 0", got)
	}
}


func TestListTransformManyCollectionErrorReportsSecondOuterIndex(t *testing.T) {
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, errors.New("second inner source failed")
	}
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManySecondFailingCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			if pipelineTestInt64(t, args[0]) == 10 {
				return ListValue(NumberFromInt64(1)), nil
			}
			return Value{kind: KindList, listGenerator: inner}, nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManySecondIdentitySelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(10), NumberFromInt64(20)), collection, selector, nil)
	first, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first item = %v, %v; want 1", first, err)
	}
	_, err = value.ListItem(NewEvaluationContext(), 1)
	if err == nil || !strings.Contains(err.Error(), "collection item 1") {
		t.Fatalf("second outer collection error = %v, want outer index 1", err)
	}
}

func TestListTransformManyRetriesTransientCollectionTransformError(t *testing.T) {
	calls := 0
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyRetryCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationRowLimit
			}
			return ListValue(args[0]), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyRetryIdentity",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(42)), collection, selector, nil)
	if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first read error = %v, want transient row-limit error", err)
	}
	item, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "42" {
		t.Fatalf("retry item = %v, %v; want 42", item, err)
	}
	if calls != 2 {
		t.Fatalf("collection transform calls = %d, want 2", calls)
	}
}

func TestListTransformManyRetriesTransientResultSelectorError(t *testing.T) {
	calls := 0
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyRetryResultCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return ListValue(args[0]), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyRetryResultSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationRowLimit
			}
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(77)), collection, selector, nil)
	if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first read error = %v, want transient row-limit error", err)
	}
	item, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "77" {
		t.Fatalf("retry item = %v, %v; want 77", item, err)
	}
	if calls != 2 {
		t.Fatalf("result selector calls = %d, want 2", calls)
	}
}


func TestListTransformManyConcurrentReadsShareProducedItems(t *testing.T) {
	var collectionCalls atomic.Int64
	var selectorCalls atomic.Int64
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyConcurrentCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			collectionCalls.Add(1)
			return ListValue(NumberFromInt64(10), NumberFromInt64(20), NumberFromInt64(30), NumberFromInt64(40)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyConcurrentSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls.Add(1)
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(1)), collection, selector, nil)

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := value.ListItem(NewEvaluationContext(), 3)
			if err == nil && item.String() != "40" {
				err = errors.New("concurrent TransformMany read returned an unexpected value")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := collectionCalls.Load(); got != 1 {
		t.Fatalf("collection transform calls = %d, want 1", got)
	}
	if got := selectorCalls.Load(); got != 4 {
		t.Fatalf("result selector calls = %d, want 4 generated items", got)
	}
}


func TestListTransformManyRetriesCanceledInnerIterator(t *testing.T) {
	innerCalls := 0
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		innerCalls++
		if index > 0 {
			return Value{}, false, nil
		}
		if innerCalls == 1 {
			return Value{}, false, context.Canceled
		}
		return NumberFromInt64(91), true, nil
	}
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyCanceledInnerCollection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return Value{kind: KindList, listGenerator: inner}, nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyCanceledInnerSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(1)), collection, selector, nil)

	if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first read error = %v, want context.Canceled", err)
	}
	item, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "91" {
		t.Fatalf("retry item = %v, %v; want 91", item, err)
	}
	if innerCalls != 2 {
		t.Fatalf("inner producer calls = %d, want 2", innerCalls)
	}
}

func TestListTransformManySkipsConsecutiveEmptyCollections(t *testing.T) {
	collectionCalls, selectorCalls := 0, 0
	collection := FunctionValue(&NativeFunction{
		Name: "TransformManyEmptyCollections",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			outer := pipelineTestInt64(t, args[0])
			if outer < 3 {
				return ListValue(), nil
			}
			return ListValue(NumberFromInt64(outer), NumberFromInt64(outer+1)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "TransformManyEmptyCollectionsSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), collection, selector, nil)
	for index, want := range []string{"3", "4"} {
		item, err := value.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index, item, err, want)
		}
	}
	if _, err := value.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF = %v, want ErrListIndexOutOfRange", err)
	}
	if collectionCalls != 3 || selectorCalls != 2 {
		t.Fatalf("callbacks = collection:%d selector:%d, want 3 and 2", collectionCalls, selectorCalls)
	}
	if value.listGenerator.next != nil {
		t.Fatal("TransformMany producer closure retained after EOF")
	}
}


func TestListTransformManyRetriesCanceledCollectionTransformWithoutAdvancingOuter(t *testing.T) {
	var sourceCalls, collectionCalls, selectorCalls int
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if index >= 2 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	collection := FunctionValue(&NativeFunction{
		Name:       "TransformManyCanceledCollection",
		Parameters: []NativeParameter{{Name: "outer"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			if collectionCalls == 1 {
				return Value{}, context.Canceled
			}
			value := pipelineTestInt64(t, args[0])
			return ListValue(NumberFromInt64(value * 10)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name:       "TransformManyCanceledCollectionSelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			return NumberFromInt64(pipelineTestInt64(t, args[0]) + pipelineTestInt64(t, args[1])), nil
		},
	})
	result := listTransformManyValue(Value{kind: KindList, listGenerator: source}, collection, selector, NewEvaluationContext())

	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first collection attempt error = %v, want context.Canceled", err)
	}
	if sourceCalls != 1 || collectionCalls != 1 || selectorCalls != 0 {
		t.Fatalf("calls after failed collection transform: source=%d collection=%d selector=%d; want 1/1/0", sourceCalls, collectionCalls, selectorCalls)
	}

	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "11" {
		t.Fatalf("retried first output = %v, %v; want 11", first, err)
	}
	if sourceCalls != 1 || collectionCalls != 2 || selectorCalls != 1 {
		t.Fatalf("calls after collection retry: source=%d collection=%d selector=%d; want 1/2/1", sourceCalls, collectionCalls, selectorCalls)
	}

	second, err := result.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "22" {
		t.Fatalf("second output = %v, %v; want 22", second, err)
	}
	if sourceCalls != 2 || collectionCalls != 3 || selectorCalls != 2 {
		t.Fatalf("calls after second output: source=%d collection=%d selector=%d; want 2/3/2", sourceCalls, collectionCalls, selectorCalls)
	}
}

func TestListTransformManyRetriesCanceledResultSelectorWithoutAdvancingInner(t *testing.T) {
	var sourceCalls, collectionCalls, selectorCalls int
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if index >= 1 {
			return Value{}, false, nil
		}
		return NumberFromInt64(7), true, nil
	}
	collection := FunctionValue(&NativeFunction{
		Name:       "TransformManySelectorRetryCollection",
		Parameters: []NativeParameter{{Name: "outer"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			value := pipelineTestInt64(t, args[0])
			return ListValue(NumberFromInt64(value), NumberFromInt64(value+1)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name:       "TransformManySelectorRetrySelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			if selectorCalls == 1 {
				return Value{}, context.Canceled
			}
			return NumberFromInt64(pipelineTestInt64(t, args[0])*10 + pipelineTestInt64(t, args[1])), nil
		},
	})
	result := listTransformManyValue(Value{kind: KindList, listGenerator: source}, collection, selector, NewEvaluationContext())

	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first selector attempt error = %v, want context.Canceled", err)
	}
	if sourceCalls != 1 || collectionCalls != 1 || selectorCalls != 1 {
		t.Fatalf("calls after failed selector: source=%d collection=%d selector=%d; want 1/1/1", sourceCalls, collectionCalls, selectorCalls)
	}

	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "77" {
		t.Fatalf("retried first output = %v, %v; want 77", first, err)
	}
	if sourceCalls != 1 || collectionCalls != 1 || selectorCalls != 2 {
		t.Fatalf("calls after selector retry: source=%d collection=%d selector=%d; want 1/1/2", sourceCalls, collectionCalls, selectorCalls)
	}

	second, err := result.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "78" {
		t.Fatalf("second output = %v, %v; want 78", second, err)
	}
	if sourceCalls != 1 || collectionCalls != 1 || selectorCalls != 3 {
		t.Fatalf("calls after second output: source=%d collection=%d selector=%d; want 1/1/3", sourceCalls, collectionCalls, selectorCalls)
	}
}


func TestListTransformManyRetainsCompletedResultWhenSelectorCancels(t *testing.T) {
    host, cancel := context.WithCancel(context.Background())
    selectorCalls := 0
    collection := FunctionValue(&NativeFunction{
        Name: "TransformManyCancelResultCollection",
        Parameters: []NativeParameter{{Name: "value"}},
        Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
            return ListValue(args[0]), nil
        },
    })
    selector := FunctionValue(&NativeFunction{
        Name: "TransformManyCancelResultSelector",
        Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
        Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
            selectorCalls++
            cancel()
            return NumberFromInt64(pipelineTestInt64(t, args[0]) + pipelineTestInt64(t, args[1])), nil
        },
    })
    result := listTransformManyValue(ListValue(NumberFromInt64(7)), collection, selector, nil)
    if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
        t.Fatalf("cancelled first attempt error = %v, want context.Canceled", err)
    }
    item, err := result.ListItem(NewEvaluationContext(), 0)
    if err != nil || item.String() != "14" {
        t.Fatalf("retried item = %v, %v; want 14", item, err)
    }
    if selectorCalls != 1 {
        t.Fatalf("selector calls = %d, want 1 (completed result must be retained)", selectorCalls)
    }
}

func TestListTransformManyRetainsCollectionWhenCallbackCancels(t *testing.T) {
    host, cancel := context.WithCancel(context.Background())
    collectionCalls, selectorCalls := 0, 0
    collection := FunctionValue(&NativeFunction{
        Name: "TransformManyCancelCollection",
        Parameters: []NativeParameter{{Name: "value"}},
        Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
            collectionCalls++
            cancel()
            return ListValue(args[0]), nil
        },
    })
    selector := FunctionValue(&NativeFunction{
        Name: "TransformManyCancelCollectionSelector",
        Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
        Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
            selectorCalls++
            return NumberFromInt64(pipelineTestInt64(t, args[0]) * 10), nil
        },
    })
    result := listTransformManyValue(ListValue(NumberFromInt64(9)), collection, selector, nil)
    if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
        t.Fatalf("cancelled first attempt error = %v, want context.Canceled", err)
    }
    item, err := result.ListItem(NewEvaluationContext(), 0)
    if err != nil || item.String() != "90" {
        t.Fatalf("retried item = %v, %v; want 90", item, err)
    }
    if collectionCalls != 1 || selectorCalls != 1 {
        t.Fatalf("callback counts = collection:%d selector:%d, want 1/1", collectionCalls, selectorCalls)
    }
}


func TestListTransformManyPermanentCallbackErrorsReleaseProducer(t *testing.T) {
	for _, stage := range []string{"collection", "selector", "collection type"} {
		t.Run(stage, func(t *testing.T) {
			collectionCalls, selectorCalls := 0, 0
			collection := FunctionValue(stdlibFunction("terminal.collection", []string{"outer"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
				collectionCalls++
				switch stage {
				case "collection":
					return Value{}, ErrTypeMismatch
				case "collection type":
					return args[0], nil
				default:
					return ListValue(args[0]), nil
				}
			}))
			selector := FunctionValue(stdlibFunction("terminal.selector", []string{"outer", "inner"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
				selectorCalls++
				return Value{}, ErrTypeMismatch
			}))
			result := listTransformManyValue(ListValue(NumberFromInt64(4)), collection, selector, NewEvaluationContext())
			_, firstErr := result.ListItem(NewEvaluationContext(), 0)
			wantErr := ErrTypeMismatch
			if !errors.Is(firstErr, wantErr) {
				t.Fatalf("first item error = %v, want ErrTypeMismatch", firstErr)
			}
			generator := result.listGenerator
			generator.mu.Lock()
			if generator.next != nil {
				generator.mu.Unlock()
				t.Fatal("terminal TransformMany generator retained producer callback")
			}
			if !errors.Is(generator.err, wantErr) {
				gotErr := generator.err
				generator.mu.Unlock()
				t.Fatalf("terminal generator error = %v, want ErrTypeMismatch", gotErr)
			}
			generator.mu.Unlock()

			_, repeatedErr := result.ListItem(NewEvaluationContext(), 0)
			if !errors.Is(repeatedErr, wantErr) {
				t.Fatalf("repeated item error = %v, want ErrTypeMismatch", repeatedErr)
			}
			if collectionCalls != 1 {
				t.Fatalf("collection callback calls = %d, want 1", collectionCalls)
			}
			wantSelectorCalls := 0
			if stage == "selector" {
				wantSelectorCalls = 1
			}
			if selectorCalls != wantSelectorCalls {
				t.Fatalf("selector callback calls = %d, want %d", selectorCalls, wantSelectorCalls)
			}
		})
	}
}


func TestListGenerateTransformManyTransformFirstNPipelineEndToEnd(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	source := `List.FirstN(
		List.Transform(
			List.TransformMany(
				List.Generate(() => 0, each _ < 3, each _ + 1),
				each {_, _ + 10},
				(outer, inner) => outer + inner
			),
			each _ * 2
		),
		4
	)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate pipeline: %v", err)
	}
	if value.Kind() != KindList {
		t.Fatalf("pipeline result kind = %v, want list", value.Kind())
	}
	items, err := value.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("materialize FirstN result: %v", err)
	}
	want := []string{"0", "20", "4", "24"}
	if len(items) != len(want) {
		t.Fatalf("pipeline result length = %d, want %d", len(items), len(want))
	}
	for index, item := range items {
		if got := item.String(); got != want[index] {
			t.Errorf("pipeline result[%d] = %s, want %s", index, got, want[index])
		}
	}
}
