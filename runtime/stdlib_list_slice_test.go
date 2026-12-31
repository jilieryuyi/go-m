package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluatorFirstClassTypeValues(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`type number`, "number"},
		{`type nullable text`, "text?"},
		{`type {number}`, "list<number>"},
		{`type [Name = text, optional Age = nullable number]`, "record{Name: text, optional Age: number?}"},
		{`type table [ID = number]`, "table<record{ID: number}>"},
	}
	for _, test := range tests {
		program, diagnostics := parser.Parse(test.source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", test.source, diagnostics) }
		value, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
		if err != nil { t.Fatalf("evaluate %q: %v", test.source, err) }
		info, ok := value.TypeInfo()
		if !ok { t.Fatalf("%q did not produce a type value", test.source) }
		if got := info.String(); got != test.want { t.Errorf("%q type = %q, want %q", test.source, got, test.want) }
	}
	if !semantic.IsAssignable(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}, semantic.Type{Kind: semantic.TypeAny}) {
		t.Fatal("sanity check: number should be assignable to any")
	}
}

func TestStandardLibraryListTakeSkipRange(t *testing.T) {
	tests := []struct { source, want string }{
		{`List.Take({1, 2, 3, 4}, 2)`, `{1, 2}`},
		{`List.Take({1, 2}, 9)`, `{1, 2}`},
		{`List.Take({1, 2}, 0)`, `{}`},
		{`List.Skip({1, 2, 3, 4}, 2)`, `{3, 4}`},
		{`List.Skip({1, 2}, 9)`, `{}`},
		{`List.Range({1, 2, 3, 4}, 1)`, `{2, 3, 4}`},
		{`List.Range({1, 2, 3, 4}, 1, 2)`, `{2, 3}`},
		{`List.Range({1, 2, 3, 4}, 4, 0)`, `{}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListTakeSkipRangeRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.Take({1, 2}, -1)`,
		`List.Skip({1, 2}, 1/2)`,
		`List.Range({1, 2}, 0, -1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestListLastNUsesCallerContextForDynamicLength(t *testing.T) {
	calls := 0
	newDynamic := func() Value {
		generator := &listGeneratorData{}
		generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
			calls++
			if index >= 3 { return Value{}, false, nil }
			if err := ctx.consumeBytes(64); err != nil { return Value{}, false, err }
			return NumberFromInt64(index + 1), true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}

	zeroProgram, diagnostics := parser.Parse(`List.LastN(dynamic, 0)`)
	if len(diagnostics) != 0 { t.Fatalf("parse zero count: %v", diagnostics) }
	zeroEnv := NewEnvironment(nil)
	if err := InstallStandardLibrary(zeroEnv); err != nil { t.Fatal(err) }
	if err := zeroEnv.Define("dynamic", newDynamic()); err != nil { t.Fatal(err) }
	zero, err := NewEvaluator().EvaluateWithContext(zeroProgram.Expression, zeroEnv, NewEvaluationContextWithLimits(nil, 10, 0))
	if err != nil || zero.String() != "{}" { t.Fatalf("zero-count LastN = %s, %v", zero.String(), err) }
	if calls != 0 { t.Fatalf("zero-count LastN forced dynamic source %d times", calls) }

	program, diagnostics := parser.Parse(`List.LastN(dynamic, 2)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("dynamic", newDynamic()); err != nil { t.Fatal(err) }

	limited := NewEvaluationContextWithLimits(nil, 10, 128)
	limitedResult, err := NewEvaluator().EvaluateWithContext(program.Expression, env, limited)
	if err != nil { t.Fatalf("construct lazy LastN result: %v", err) }
	if _, err := limitedResult.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("low-budget LastN first item error = %v, want byte limit", err)
	}

	// LastN is deliberately lazy: force its first output under the limited
	// consumer context, then retry the same result with a sufficient context.
	// The two successfully generated source-prefix items remain cached.
	unlimited := NewEvaluationContextWithLimits(nil, 10, 4096)
	first, err := limitedResult.ListItem(unlimited, 0)
	if err != nil { t.Fatalf("LastN first item with sufficient budget: %v", err) }
	second, err := limitedResult.ListItem(unlimited, 1)
	if err != nil { t.Fatalf("LastN second item with sufficient budget: %v", err) }
	if first.String() != "2" || second.String() != "3" {
		t.Fatalf("LastN items = {%s, %s}, want {2, 3}", first.String(), second.String())
	}
}

func TestLazyListAdaptersUseConsumerEvaluationContext(t *testing.T) {
	tests := []struct { expression string; want string }{
		{`List.Take(dynamic, 1)`, "1"},
		{`List.FirstN(dynamic, 1)`, "1"},
		{`List.Skip(dynamic, 1)`, "2"},
		{`List.Range(dynamic, 1, 1)`, "2"},
		{`List.Transform(dynamic, each _ + 10)`, "11"},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= 3 { return Value{}, false, nil }
				return NumberFromInt64(index + 1), true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("dynamic", Value{kind: KindList, listGenerator: generator}); err != nil { t.Fatal(err) }
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

			constructionContext := NewEvaluationContextWithLimits(nil, 10, 0)
			result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, constructionContext)
			if err != nil { t.Fatalf("construct lazy list: %v", err) }
			if calls != 0 { t.Fatalf("lazy construction forced source %d times", calls) }

			consumerContext := NewEvaluationContextWithLimits(nil, 10, 1024)
			first, err := result.ListItem(consumerContext, 0)
			if err != nil { t.Fatalf("consume lazy list: %v", err) }
			if first.String() != test.want { t.Fatalf("first item = %s, want %s", first.String(), test.want) }
			if consumerContext.BytesConsumed() == 0 {
				t.Fatal("lazy adapter did not charge the active consumer context")
			}
		})
	}
}


func TestDynamicListSkipAndRangeResumePartialOffsetAfterBudgetFailure(t *testing.T) {
	for _, expression := range []string{
		`List.Skip(dynamic, 3)`,
		`List.Range(dynamic, 3, 2)`,
	} {
		t.Run(expression, func(t *testing.T) {
			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= 5 { return Value{}, false, nil }
				if err := ctx.consumeBytes(64); err != nil { return Value{}, false, err }
				return NumberFromInt64(index + 1), true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("dynamic", Value{kind:KindList, listGenerator:generator}); err != nil { t.Fatal(err) }
			program, diagnostics := parser.Parse(expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil { t.Fatalf("construct lazy adapter: %v", err) }

			limited := NewEvaluationContextWithLimits(nil, 10, 64)
			if _, err := result.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first access error = %v, want byte budget failure", err)
			}
			if calls != 2 { t.Fatalf("source generator calls before retry = %d, want 2", calls) }

			retry := NewEvaluationContextWithLimits(nil, 10, 4096)
			first, err := result.ListItem(retry, 0)
			if err != nil { t.Fatalf("retry first item: %v", err) }
			if first.String() != "4" { t.Fatalf("first item after retry = %s, want 4", first.String()) }
			second, err := result.ListItem(retry, 1)
			if err != nil { t.Fatalf("retry second item: %v", err) }
			if second.String() != "5" {
				t.Fatalf("second range item = %s, want 5", second.String())
			}
		})
	}
}


func TestNestedDynamicListAdaptersResumeAfterPartialCancellation(t *testing.T) {
	for _, expression := range []string{
		`List.Transform(List.Skip(dynamic, 3), each _ + 100)`,
		`List.Transform(List.Range(dynamic, 3, 3), each _ * 10)`,
	} {
		t.Run(expression, func(t *testing.T) {
			program, diagnostics := parser.Parse(expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

			hostCtx, cancel := context.WithCancel(context.Background())
			cancelAfterFirst := true
			interruptingSource := &listGeneratorData{}
			interruptingSource.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index >= 6 { return Value{}, false, nil }
				if cancelAfterFirst {
					cancelAfterFirst = false
					cancel()
				}
				return NumberFromInt64(index + 1), true, nil
			}
			// Rebind the same source name before constructing a fresh pipeline;
			// this makes the interruption happen after one successful source item.
			cancelEnv := NewEnvironment(nil)
			if err := InstallStandardLibrary(cancelEnv); err != nil { t.Fatal(err) }
			if err := cancelEnv.Define("dynamic", Value{kind:KindList, listGenerator:interruptingSource}); err != nil { t.Fatal(err) }
			cancelResult, err := NewEvaluator().EvaluateWithContext(program.Expression, cancelEnv, NewEvaluationContext())
			if err != nil { t.Fatalf("construct cancellation pipeline: %v", err) }
			if _, err := cancelResult.ListItem(NewEvaluationContextWithLimits(hostCtx, 10, 1024), 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted first item error = %v, want context cancellation", err)
			}
			cancel()
			resume := NewEvaluationContextWithLimits(context.Background(), 10, 4096)
			first, err := cancelResult.ListItem(resume, 0)
			if err != nil { t.Fatalf("resume first item: %v", err) }
			second, err := cancelResult.ListItem(resume, 1)
			if err != nil { t.Fatalf("resume second item: %v", err) }
			wantFirst, wantSecond := "104", "105"
			if expression == `List.Transform(List.Range(dynamic, 3, 3), each _ * 10)` {
				wantFirst, wantSecond = "40", "50"
			}
			if first.String() != wantFirst || second.String() != wantSecond {
				t.Fatalf("resumed nested output = {%s, %s}, want {%s, %s}", first.String(), second.String(), wantFirst, wantSecond)
			}
		})
	}
}


func TestDynamicListConcurrentIndexedConsumersShareOrderedCache(t *testing.T) {
	const size = 64
	calls := 0
	var callsMu sync.Mutex
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		callsMu.Lock()
		calls++
		callsMu.Unlock()
		if index >= size { return Value{}, false, nil }
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	var wg sync.WaitGroup
	errs := make(chan error, size)
	for index := size - 1; index >= 0; index-- {
		wg.Add(1)
		go func(index int64) {
			defer wg.Done()
			value, err := list.ListItem(NewEvaluationContext(), index)
			if err != nil { errs <- err; return }
			number, ok := value.Number()
			if !ok || number.Num().Int64() != index+1 {
				errs <- fmt.Errorf("item %d = %s, want %d", index, value.String(), index+1)
			}
		}(int64(index))
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Error(err) }
	callsMu.Lock()
	defer callsMu.Unlock()
	if calls != size {
		t.Fatalf("generator calls = %d, want %d (one production per requested item)", calls, size)
	}
}

func TestListIteratorDocumentsSingleConsumerContract(t *testing.T) {
	// Separate iterators may safely read the same memoized dynamic list.
	// A single ListIterator cursor itself is intentionally single-consumer.
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 3 { return Value{}, false, nil }
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	left, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	right, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	for i := int64(1); i <= 3; i++ {
		for _, iterator := range []*ListIterator{left, right} {
			value, ok, nextErr := iterator.Next()
			if nextErr != nil || !ok || value.String() != fmt.Sprint(i) {
				t.Fatalf("iterator value = %s, ok=%v, err=%v; want %d", value.String(), ok, nextErr, i)
			}
		}
	}
}


func TestDynamicListCancellationIsIsolatedAcrossIterators(t *testing.T) {
	hostCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 3 { return Value{}, false, nil }
		if index == 0 { cancel() }
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	cancelledIterator, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	healthyIterator, err := NewListIterator(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	first, ok, err := cancelledIterator.NextWithContext(NewEvaluationContextWithLimits(hostCtx, 10, 1024))
	if !errors.Is(err, context.Canceled) || ok || first.IsValid() {
		t.Fatalf("first cancelled-consumer item = %s, ok=%v, err=%v; want canceled without publication", first.String(), ok, err)
	}
	if _, _, err := cancelledIterator.NextWithContext(NewEvaluationContextWithLimits(hostCtx, 10, 1024)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled consumer next error = %v, want context cancellation", err)
	}

	for want := int64(1); want <= 3; want++ {
		value, ok, nextErr := healthyIterator.NextWithContext(NewEvaluationContextWithLimits(context.Background(), 10, 1024))
		if nextErr != nil || !ok || value.String() != fmt.Sprint(want) {
			t.Fatalf("healthy iterator item = %s, ok=%v, err=%v; want %d", value.String(), ok, nextErr, want)
		}
	}
	if _, ok, err := healthyIterator.NextWithContext(NewEvaluationContextWithLimits(context.Background(), 10, 1024)); err != nil || ok {
		t.Fatalf("healthy iterator EOF = ok:%v err:%v", ok, err)
	}
}


func TestDynamicListBudgetFailureIsIsolatedAcrossIterators(t *testing.T) {
	var calls int
	source := &listGeneratorData{}
	source.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 3 { return Value{}, false, nil }
		if err := ctx.consumeRows(1); err != nil { return Value{}, false, err }
		calls++
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: source}
	limited, err := NewListIterator(list, NewEvaluationContextWithLimits(nil, 1, 1024))
	if err != nil { t.Fatal(err) }
	healthy, err := NewListIterator(list, NewEvaluationContextWithLimits(nil, 10, 1024))
	if err != nil { t.Fatal(err) }

	first, ok, err := limited.Next()
	if err != nil || !ok || first.String() != "1" {
		t.Fatalf("limited consumer first item = %s, ok=%v, err=%v", first.String(), ok, err)
	}
	if _, _, err := limited.Next(); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited consumer second read error = %v, want row-budget failure", err)
	}

	for want := int64(1); want <= 3; want++ {
		value, ok, nextErr := healthy.Next()
		if nextErr != nil || !ok || value.String() != fmt.Sprint(want) {
			t.Fatalf("healthy consumer item = %s, ok=%v, err=%v; want %d", value.String(), ok, nextErr, want)
		}
	}
	if _, ok, err := healthy.Next(); err != nil || ok {
		t.Fatalf("healthy consumer EOF = ok:%v err:%v", ok, err)
	}
	if calls != 3 {
		t.Fatalf("source production calls = %d, want 3 (cached prefix plus generated suffix)", calls)
	}
}


func TestListFirstNAndLastNConditionOverloads(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.FirstN({1, 2, 3, 1}, each _ < 3)`, `{1, 2}`},
		{`List.FirstN({1, 2, 3}, each true)`, `{1, 2, 3}`},
		{`List.FirstN({1, 2, 3}, each false)`, `{}`},
		{`List.LastN({1, 2, 3, 2}, each _ > 1)`, `{2, 3, 2}`},
		{`List.LastN({1, 2, 3}, each true)`, `{1, 2, 3}`},
		{`List.LastN({1, 2, 3}, each false)`, `{}`},
		{`List.FirstN({}, each true)`, `{}`},
		{`List.LastN({}, each true)`, `{}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListFirstNConditionIsLazyAndStopsAtFirstFalse(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 100 { return Value{}, false, nil }
		return NumberFromInt64(index+1), true, nil
	}
	result := evaluateListExpressionWithSource(t, "List.FirstN(source, each _ < 3)", Value{kind:KindList, listGenerator:generator})
	if calls != 0 { t.Fatalf("FirstN condition consumed source at construction: %d", calls) }
	for i,want:=int64(0),"1"; i<2; i++ {
		item,err:=result.ListItem(NewEvaluationContext(),i)
		if err!=nil || item.String()!=want { t.Fatalf("item %d = %s, %v; want %s",i,item.String(),err,want) }
		want="2"
	}
	if _,err:=result.ListItem(NewEvaluationContext(),2); err!=ErrListIndexOutOfRange { t.Fatalf("third item error = %v, want end of prefix",err) }
	if calls!=3 { t.Fatalf("source calls = %d, want exactly 3 including first rejected item",calls) }
}

func TestListFirstNConditionResumesAfterPredicateBudgetFailure(t *testing.T) {
	program,diagnostics:=parser.Parse("List.FirstN(source, each _ > 0)")
	if len(diagnostics)!=0 { t.Fatalf("parse: %v",diagnostics) }
	env:=NewEnvironment(nil)
	if err:=InstallStandardLibrary(env);err!=nil { t.Fatal(err) }
	if err:=env.Define("source",ListValue(NumberFromInt64(7),NumberFromInt64(8)));err!=nil { t.Fatal(err) }
	result,err:=NewEvaluator().EvaluateWithContext(program.Expression,env,NewEvaluationContext())
	if err!=nil { t.Fatal(err) }
	if _,err=result.ListItem(NewEvaluationContextWithLimits(nil,0,0),0); err==nil { t.Fatal("expected predicate evaluation budget failure") }
	item,err:=result.ListItem(NewEvaluationContextWithLimits(nil,100,1024),0)
	if err!=nil || item.String()!="7" { t.Fatalf("retry item = %s, %v; want 7",item.String(),err) }
}

func TestListLastNConditionValidatesPredicateResultAndPropagatesErrors(t *testing.T) {
	for _,source:=range []string{
		`List.FirstN({1, 2}, each 1)`,
		`List.LastN({1, 2}, each 1)`,
		`List.LastN({1, 2}, each error "predicate failed")`,
	} {
		program,diagnostics:=parser.Parse(source)
		if len(diagnostics)!=0 { t.Fatalf("parse %q: %v",source,diagnostics) }
		env:=NewEnvironment(nil)
		if err:=InstallStandardLibrary(env);err!=nil { t.Fatal(err) }
		if _,err:=NewEvaluator().Evaluate(program.Expression,env);err==nil { t.Errorf("%s: expected error",source) }
	}
}


func TestStandardLibraryListMaxNMinN(t *testing.T) {
	tests := []struct { source, want string }{
		{`List.MaxN({3, 1, 5, 2, 4}, 3)`, `{5, 4, 3}`},
		{`List.MinN({3, 1, 5, 2, 4}, 3)`, `{1, 2, 3}`},
		{`List.MaxN({3, 1, 5}, 0)`, `{}`},
		{`List.MinN({}, 4)`, `{}`},
		{`List.MaxN({null, 2, null, 1}, 3)`, `{2, 1, null}`},
		{`List.MaxN({"b", "a", "c"}, 2)`, `{"c", "b"}`},
		{`List.MinN({true, false, true}, 2)`, `{false, true}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListMaxNMinNRejectInvalidCountsAndComparisons(t *testing.T) {
	for _, source := range []string{
		`List.MaxN({1, 2}, -1)`,
		`List.MinN({1, 2}, 1.5)`,
		`List.MaxN({1, "x"}, 1)`,
		`List.MinN({1, 2}, 1, 42)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected an error", source)
		}
	}
}

func TestListMaxNMinNUseCustomComparisonCriteria(t *testing.T) {
	tests := []struct { source, want string }{
		{`List.MaxN({"a", "bb", "ccc"}, 2, each Text.Length(_))`, `{"ccc", "bb"}`},
		{`List.MinN({"a", "bb", "ccc"}, 2, each Text.Length(_))`, `{"a", "bb"}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListMaxNZeroCountDoesNotForceDynamicInput(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		return NumberFromInt64(index), true, nil
	}
	result, err := listTopNValue(Value{kind: KindList, listGenerator: generator}, NumberFromInt64(0), NullValue(), NullValue(), NewEvaluationContext(), true, "List.MaxN")
	if err != nil { t.Fatal(err) }
	if result.String() != "{}" || calls != 0 { t.Fatalf("result = %s, source calls = %d; want empty without forcing", result.String(), calls) }
}

func TestListTakeSkipRangeRejectNonListInput(t *testing.T) {
	for _, expression := range []string{
		`List.Take(source, 1)`,
		`List.Skip(source, 1)`,
		`List.Range(source, 0, 1)`,
	} {
		t.Run(expression, func(t *testing.T) {
			program, diagnostics := parser.Parse(expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", NumberFromInt64(42)); err != nil {
				t.Fatal(err)
			}
			_, err := NewEvaluator().Evaluate(program.Expression, env)
			if !errors.Is(err, ErrTypeMismatch) {
				t.Fatalf("evaluation error = %v, want ErrTypeMismatch", err)
			}
		})
	}
}

func TestDynamicListNoOpSlicesAvoidAdapterAllocationAndSourceDemand(t *testing.T) {
	tests := []struct {
		expression string
		wantEmpty  bool
		wantSource bool
	}{
		{expression: `List.FirstN(source, 0)`, wantEmpty: true},
		{expression: `List.Take(source, 0)`, wantEmpty: true},
		{expression: `List.Skip(source, 0)`, wantSource: true},
		{expression: `List.Range(source, 0)`, wantSource: true},
		{expression: `List.Range(source, 0, 0)`, wantEmpty: true},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= 2 {
					return Value{}, false, nil
				}
				return NumberFromInt64(index + 1), true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", Value{kind: KindList, listGenerator: generator}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if calls != 0 {
				t.Fatalf("source demanded during construction: %d calls", calls)
			}
			if test.wantSource && result.listGenerator != generator {
				t.Fatal("no-op slice should return the original dynamic list")
			}
			if test.wantEmpty {
				length, known := result.ListLength()
				if !known || length != 0 {
					t.Fatalf("empty slice length = %d, known=%t; want known zero", length, known)
				}
			}
		})
	}
}


func TestStandardLibraryListRemovalAndSkipOverloads(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.RemoveFirstN({1, 2, 3}, 2)`, `{3}`},
		{`List.RemoveFirstN({1, 2, 3})`, `{2, 3}`},
		{`List.RemoveFirstN({1, 2, 3}, null)`, `{2, 3}`},
		{`List.RemoveFirstN({1, 2, 3}, each _ < 3)`, `{3}`},
		{`List.RemoveFirstN({1, 2, 3}, 0)`, `{1, 2, 3}`},
		{`List.RemoveLastN({1, 2, 3}, 2)`, `{1}`},
		{`List.RemoveLastN({1, 2, 3})`, `{1, 2}`},
		{`List.RemoveLastN({1, 2, 3}, null)`, `{1, 2}`},
		{`List.RemoveLastN({1, 2, 3}, 0)`, `{1, 2, 3}`},
		{`List.RemoveLastN({5, 4, 2, 6, 4}, each _ > 3)`, `{5, 4, 2}`},
		{`List.RemoveLastN(List.Generate(() => 1, each _ < 6, each _ + 1), each _ > 3)`, `{1, 2, 3}`},
		{`List.Skip({1, 2, 3, 1}, each _ < 3)`, `{3, 1}`},
		{`List.Skip({1, 2, 3})`, `{2, 3}`},
		{`List.Skip({1, 2, 3}, null)`, `{2, 3}`},
		{`List.Skip({1, 2}, each true)`, `{}`},
		{`List.Skip({1, 2}, each false)`, `{1, 2}`},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryListRemovalAndSkipRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.RemoveFirstN(1, 2)`,
		`List.RemoveFirstN({1, 2}, -1)`,
		`List.RemoveLastN("text", 1)`,
		`List.RemoveLastN({1, 2}, 1/2)`,
		`List.RemoveLastN({1, 2}, each 1)`,
		`List.RemoveFirstN({1, 2}, each 1)`,
		`List.Skip(1, each true)`,
		`List.Skip({1, 2}, each 1)`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			value, err := NewEvaluator().Evaluate(program.Expression, env)
			if err == nil {
				_, err = value.ListWithContext(NewEvaluationContext())
			}
			if err == nil { t.Fatalf("%s: expected error", source) }
		})
	}
}

func TestLazyListRemoveAndSkipUseConsumerContext(t *testing.T) {
	tests := []struct{ expression, want string }{
		{`List.RemoveFirstN(dynamic, 2)`, "3"},
		{`List.RemoveFirstN(dynamic, each _ < 3)`, "3"},
		{`List.RemoveLastN(dynamic, 0)`, "1"},
		{`List.RemoveLastN(dynamic, 1)`, "1"},
		{`List.Skip(dynamic, each _ < 3)`, "3"},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= 4 { return Value{}, false, nil }
				return NumberFromInt64(index + 1), true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("dynamic", Value{kind: KindList, listGenerator: generator}); err != nil { t.Fatal(err) }
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContextWithLimits(nil, 10, 0))
			if err != nil { t.Fatalf("construct lazy result: %v", err) }
			if calls != 0 { t.Fatalf("construction forced source %d times", calls) }
			first, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 4096), 0)
			if err != nil { t.Fatalf("consume first result: %v", err) }
			if first.String() != test.want { t.Fatalf("first result = %s, want %s", first.String(), test.want) }
		})
	}
}

func TestDynamicListRemoveFirstNAndSkipRetryAfterBudgetFailure(t *testing.T) {
	for _, expression := range []string{
		`List.RemoveFirstN(dynamic, 2)`,
		`List.Skip(dynamic, each _ < 3)`,
	} {
		t.Run(expression, func(t *testing.T) {
			generator := &listGeneratorData{}
			generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
				if index >= 4 { return Value{}, false, nil }
				if err := ctx.consumeBytes(64); err != nil { return Value{}, false, err }
				return NumberFromInt64(index + 1), true, nil
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("dynamic", Value{kind: KindList, listGenerator: generator}); err != nil { t.Fatal(err) }
			program, diagnostics := parser.Parse(expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil { t.Fatalf("construct lazy result: %v", err) }
			if _, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 64), 0); !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("limited first read error = %v, want byte limit", err)
			}
			first, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 4096), 0)
			if err != nil { t.Fatalf("retry first result: %v", err) }
			if first.String() != "3" { t.Fatalf("first result after retry = %s, want 3", first.String()) }
		})
	}
}


func TestDynamicListRemoveLastNConditionRetriesAfterSuffixDiscoveryBudgetFailure(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 4 { return Value{}, false, nil }
		if err := ctx.consumeBytes(64); err != nil { return Value{}, false, err }
		return NumberFromInt64(index + 1), true, nil
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("dynamic", Value{kind: KindList, listGenerator: generator}); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`List.RemoveLastN(dynamic, each _ > 2)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatalf("construct lazy result: %v", err) }

	limited := NewEvaluationContextWithLimits(nil, 10, 64)
	if _, err := result.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited first read error = %v, want byte limit", err)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 4096)
	first, err := result.ListItem(retry, 0)
	if err != nil { t.Fatalf("retry first item: %v", err) }
	second, err := result.ListItem(retry, 1)
	if err != nil { t.Fatalf("retry second item: %v", err) }
	if first.String() != "1" || second.String() != "2" {
		t.Fatalf("retained prefix = {%s, %s}, want {1, 2}", first.String(), second.String())
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("third item error = %v, want end of list", err)
	}
}


func TestDynamicListRemoveLastNCountDefersAndRetriesSuffixDiscovery(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 4 { return Value{}, false, nil }
		if err := ctx.consumeBytes(64); err != nil { return Value{}, false, err }
		return NumberFromInt64(index + 1), true, nil
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("dynamic", Value{kind: KindList, listGenerator: generator}); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`List.RemoveLastN(dynamic, 1)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContextWithLimits(nil, 10, 0))
	if err != nil { t.Fatalf("construct lazy result: %v", err) }
	if calls != 0 { t.Fatalf("construction forced source %d times", calls) }

	if _, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 64), 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited first read error = %v, want byte limit", err)
	}
	first, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 1024), 0)
	if err != nil { t.Fatalf("retry first item: %v", err) }
	if first.String() != "1" { t.Fatalf("first retained item = %s, want 1", first.String()) }
	second, err := result.ListItem(NewEvaluationContextWithLimits(nil, 10, 1024), 1)
	if err != nil { t.Fatalf("retry second item: %v", err) }
	if second.String() != "2" { t.Fatalf("second retained item = %s, want 2", second.String()) }
}
