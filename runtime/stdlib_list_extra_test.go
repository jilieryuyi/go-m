package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func materializedListString(t *testing.T, value Value) string {
	t.Helper()
	if value.Kind() != KindList {
		return value.String()
	}
	items, err := value.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("materialize list: %v", err)
	}
	// Value.String is deliberately non-forcing (docs/P7-348.md), so lazy
	// record items would render as placeholders; force them recursively.
	return materializedDiagnostic(t, ListValue(items...))
}

func TestStandardLibraryListRepeatAndZip(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.Repeat("x", 3)`, `{"x", "x", "x"}`},
		{`List.Repeat(null, 2)`, `{null, null}`},
		{`List.Repeat(1, 0)`, `{}`},
		{`List.Zip({{1, 2, 3}, {"a", "b"}})`, `{{1, "a"}, {2, "b"}}`},
		{`List.Zip({{1, 2}, {"a", "b"}, {true, false, true}})`, `{{1, "a", true}, {2, "b", false}}`},
		{`List.Zip({{}, {1, 2}})`, `{}`},
		{`List.Zip({})`, `{}`},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		got := value.String()
		if test.source == `List.Zip({{1, 2, 3}, {"a", "b"}})` || test.source == `List.Zip({{1, 2}, {"a", "b"}, {true, false, true}})` || test.source == `List.Zip({{}, {1, 2}})` {
			got = materializedListString(t, value)
		}
		if got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListRepeatAndZipRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.Repeat(1, -1)`,
		`List.Repeat(1, 1/2)`,
		`List.Repeat(1, 10000001)`,
		`List.Zip({{1}, 2})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		value, err := NewEvaluator().Evaluate(program.Expression, environment)
		if err == nil && value.Kind() == KindList {
			_, err = value.ListWithContext(NewEvaluationContext())
		}
		if err == nil { t.Errorf("%s: expected argument error", source) }
	}
}

func TestStandardListCountLimit(t *testing.T) {
	if _, err := standardListCount(NumberFromInt64(maxStandardListSize), "count"); err != nil {
		t.Fatalf("limit should be accepted: %v", err)
	}
	if _, err := standardListCount(NumberFromInt64(maxStandardListSize+1), "count"); err == nil {
		t.Fatal("expected allocation limit error")
	}
}

func TestStandardLibraryListCountAndNonNullCount(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Count({})`, "0"},
		{`List.Count({1, null, 3})`, "3"},
		{`List.NonNullCount({})`, "0"},
		{`List.NonNullCount({1, null, 3, null})`, "2"},
		{`List.NonNullCount({null, null})`, "0"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListCountAndNonNullCountRejectNonLists(t *testing.T) {
	for _, source := range []string{`List.Count(1)`, `List.NonNullCount("x")`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected list type error", source)
		}
	}
}

func TestListCountDoesNotForceKnownLengthElements(t *testing.T) {
	calls := 0
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(1), nil
	})
	list := Value{kind: KindList, lazyList: []*Thunk{thunk, thunk}}
	result, err := listCountValue(list, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if got := result.String(); got != "2" { t.Fatalf("count = %s, want 2", got) }
	if calls != 0 { t.Fatalf("forced %d list elements, want none", calls) }
}

func TestListNonNullCountConsumesGeneratedList(t *testing.T) {
	values := []Value{NullValue(), NumberFromInt64(1), NullValue(), TextValue("x")}
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= int64(len(values)) { return Value{}, false, nil }
		return values[index], true, nil
	}
	result, err := listNonNullCountValue(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if got := result.String(); got != "2" { t.Fatalf("non-null count = %s, want 2", got) }
}

func TestStandardLibraryListIsEmptyAndIsDistinct(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.IsEmpty({})`, "true"},
		{`List.IsEmpty({null})`, "false"},
		{`List.IsDistinct({})`, "true"},
		{`List.IsDistinct({1, 2, 3})`, "true"},
		{`List.IsDistinct({1, 2, 1})`, "false"},
		{`List.IsDistinct({null, 1, null})`, "false"},
		{`List.IsDistinct({{1, 2}, {1, 2}})`, "false"},
		{`List.IsDistinct({[a=1], [a=2]})`, "true"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListIsEmptyAndIsDistinctRejectNonLists(t *testing.T) {
	for _, source := range []string{`List.IsEmpty(1)`, `List.IsDistinct("x")`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected list type error", source)
		}
	}
}

func TestListIsEmptyDoesNotForceKnownLengthElements(t *testing.T) {
	calls := 0
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(1), nil
	})
	list := Value{kind: KindList, lazyList: []*Thunk{thunk}}
	result, err := listIsEmptyValue(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "false" {
		t.Fatalf("is empty = %s, want false", got)
	}
	if calls != 0 {
		t.Fatalf("forced %d list elements, want none", calls)
	}
}

func TestListIsDistinctShortCircuitsOnFirstDuplicate(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		switch index {
		case 0:
			return NumberFromInt64(7), true, nil
		case 1:
			return NumberFromInt64(7), true, nil
		default:
			return Value{}, false, nil
		}
	}
	result, err := listIsDistinctValue(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "false" {
		t.Fatalf("is distinct = %s, want false", got)
	}
	if calls != 2 {
		t.Fatalf("generated %d values, want short-circuit after 2", calls)
	}
}


func TestStandardLibraryListBuffer(t *testing.T) {
	for _, test := range []struct{ source, want string }{
		{`List.Buffer({})`, `{}`},
		{`List.Buffer({1, null, "x"})`, `{1, null, "x"}`},
	} {
		value := evalWithStandardLibrary(t, test.source)
		if got := materializedListString(t, value); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListBufferForcesOuterLazyItemsOnceAndReturnsRepeatableSnapshot(t *testing.T) {
	calls := 0
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(42), nil
	})
	source := Value{kind: KindList, lazyList: []*Thunk{thunk, thunk}}
	buffered, err := listBufferValue(source, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if calls != 1 { t.Fatalf("forced shared thunk %d times, want once", calls) }
	for pass := 0; pass < 2; pass++ {
		items, readErr := buffered.ListWithContext(NewEvaluationContext())
		if readErr != nil { t.Fatal(readErr) }
		if len(items) != 2 || items[0].String() != "42" || items[1].String() != "42" {
			t.Fatalf("buffered pass %d = %v, want two 42 values", pass, items)
		}
	}
	if calls != 1 { t.Fatalf("reading buffer forced source %d times, want once", calls) }
}

func TestListBufferConsumesGeneratedSourceExactlyOnce(t *testing.T) {
	values := []Value{NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)}
	generated := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index >= int64(len(values)) { return Value{}, false, nil }
		return values[index], true, nil
	}
	buffered, err := listBufferValue(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if generated != 4 { t.Fatalf("generator called %d times, want 4 including end detection", generated) }
	if got := materializedListString(t, buffered); got != `{1, 2, 3}` {
		t.Fatalf("buffered = %s, want {1, 2, 3}", got)
	}
	if generated != 4 { t.Fatalf("reading buffer re-entered source; calls = %d", generated) }
}

func TestListBufferPropagatesSourceErrorsWithIndex(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 { return NumberFromInt64(1), true, nil }
		return Value{}, false, fmt.Errorf("source failed")
	}
	_, err := listBufferValue(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err == nil || !strings.Contains(err.Error(), "item 1") || !strings.Contains(err.Error(), "source failed") {
		t.Fatalf("expected indexed source error, got %v", err)
	}
}

func TestListBufferRejectsNonList(t *testing.T) {
	if _, err := listBufferValue(NumberFromInt64(1), NewEvaluationContext()); err == nil {
		t.Fatal("expected non-list argument error")
	}
}


func TestStandardLibraryListSortCriteriaForms(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Sort({3, 1, 2})`, `{1, 2, 3}`},
		{`List.Sort({3, 1, 2}, Order.Descending)`, `{3, 2, 1}`},
		{`List.Sort({3, 1, 2}, each -_)`, `{3, 2, 1}`},
		{`List.Sort({[k=2, id="a"], [k=1, id="b"], [k=2, id="c"]}, {each _[k], Order.Descending})`, `{[k = 2, id = "a"], [k = 2, id = "c"], [k = 1, id = "b"]}`},
		{`List.Sort({3, 1, 2}, (x, y) => if x < y then -1 else if x > y then 1 else 0)`, `{1, 2, 3}`},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		if got := materializedListString(t, value); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListSortIsStableForEqualKeys(t *testing.T) {
	value := evalWithStandardLibrary(t, `List.Sort({[k=1, id="first"], [k=1, id="second"], [k=0, id="zero"]}, each _[k])`)
	want := `{[k = 0, id = "zero"], [k = 1, id = "first"], [k = 1, id = "second"]}`
	if got := materializedListString(t, value); got != want {
		t.Fatalf("stable sort = %s, want %s", got, want)
	}
}

func TestListSortRejectsInvalidCriteriaAndComparerResults(t *testing.T) {
	for _, source := range []string{
		`List.Sort({1, 2}, 2)`,
		`List.Sort({1, 2}, {each _, 2})`,
		`List.Sort({1, 2}, (x, y) => true)`,
		`List.Sort({1, 2}, (x, y) => 7)`,
		`List.MinN({1, 2})`,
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

func TestListSortPropagatesSelectorErrors(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Sort({1, 2}, each error "selector failed")`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected key selector error")
	}
}


func TestListSortAndExtremaShareNullAndLogicalOrdering(t *testing.T) {
	for _, test := range []struct{ source, want string }{
		{`List.Sort({true, false, true})`, `{false, true, true}`},
		{`List.Sort({1, null, 2})`, `{null, 1, 2}`},
		{`List.Min({true, false, true})`, `false`},
		{`List.Max({true, false, true})`, `true`},
		{`List.MinN({true, false, true}, 2)`, `{false, true}`},
	} {
		value := evalWithStandardLibrary(t, test.source)
		if got := value.String(); got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
}


func TestListBufferResumesAfterOutputBudgetFailure(t *testing.T) {
	generated := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: source}

	valueSize := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 4*valueSize)
	if _, err := listBufferValue(list, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited buffer error = %v, want byte limit", err)
	}
	if generated != 2 {
		t.Fatalf("source generated %d items before budget failure, want 2 (including pending item)", generated)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 10*valueSize)
	buffered, err := listBufferValue(list, retry)
	if err != nil {
		t.Fatalf("retry List.Buffer: %v", err)
	}
	if got := materializedListString(t, buffered); got != "{1, 2, 3}" {
		t.Fatalf("buffered retry = %s, want {1, 2, 3}", got)
	}
	if generated != 4 {
		t.Fatalf("source generator calls after retry = %d, want 4 (three values and EOF)", generated)
	}
	if length, known := buffered.ListLength(); !known || length != 3 {
		t.Fatalf("buffered length = %d, known=%t; want eager length 3", length, known)
	}
	if buffered.listGenerator != nil {
		t.Fatal("buffer result must not retain a generator")
	}
}


func TestListRepeatTransfersItsOwnedBufferWithinExactBudget(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Repeat(7, 3)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	context := NewEvaluationContextWithLimits(nil, 3, 3*24)
	result, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, context)
	if err != nil {
		t.Fatalf("evaluate with exact output budget: %v", err)
	}
	if got, want := result.String(), "{7, 7, 7}"; got != want {
		t.Fatalf("result = %s, want %s", got, want)
	}
	if got, want := context.BytesConsumed(), int64(3*24); got != want {
		t.Fatalf("charged bytes = %d, want %d", got, want)
	}
	if result.listGenerator != nil || len(result.list) != 3 {
		t.Fatalf("List.Repeat should return an eager three-item list")
	}
}


func TestListIsDistinctChargesRetainedIndexBeforeInsertion(t *testing.T) {
	list := ListValue(NumberFromInt64(1))
	ctx := NewEvaluationContextWithLimits(nil, 10, 65)
	result, err := listIsDistinctValue(list, ctx)
	if err != nil {
		t.Fatalf("List.IsDistinct with exact scalar-index budget: %v", err)
	}
	if got := result.String(); got != "true" {
		t.Fatalf("result = %s, want true", got)
	}
	if got, want := ctx.BytesConsumed(), int64(65); got != want {
		t.Fatalf("charged bytes = %d, want %d", got, want)
	}

	limited := NewEvaluationContextWithLimits(nil, 10, 64)
	_, err = listIsDistinctValue(list, limited)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short index budget error = %v, want byte-limit error", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("charged bytes after rejected index insertion = %d, want 0", got)
	}
}


func TestListDistinctDefersLazyElementsAndAdvancesIncrementally(t *testing.T) {
	calls := make([]int, 3)
	values := []int64{1, 1, 2}
	thunks := make([]*Thunk, len(values))
	for index := range values {
		index := index
		thunks[index] = NewThunk(func(*EvaluationContext) (Value, error) {
			calls[index]++
			return NumberFromInt64(values[index]), nil
		})
	}
	source := Value{kind: KindList, lazyList: thunks}
	result, err := listDistinctValue(source, NewEvaluationContext())
	if err != nil {
		t.Fatalf("List.Distinct: %v", err)
	}
	if result.listGenerator == nil {
		t.Fatal("List.Distinct should preserve deferred evaluation with a generated result")
	}
	if calls[0]+calls[1]+calls[2] != 0 {
		t.Fatalf("List.Distinct forced source elements during construction: calls=%v", calls)
	}

	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatalf("create result iterator: %v", err)
	}
	first, ok, err := iterator.NextWithContext(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first result: ok=%t err=%v", ok, err)
	}
	if got := first.String(); got != "1" {
		t.Fatalf("first distinct value = %s, want 1", got)
	}
	if calls[0] != 1 || calls[1] != 0 || calls[2] != 0 {
		t.Fatalf("first result forced unexpected source elements: calls=%v", calls)
	}

	second, ok, err := iterator.NextWithContext(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second result: ok=%t err=%v", ok, err)
	}
	if got := second.String(); got != "2" {
		t.Fatalf("second distinct value = %s, want 2", got)
	}
	if calls[0] != 1 || calls[1] != 1 || calls[2] != 1 {
		t.Fatalf("second result should skip one duplicate then force next value: calls=%v", calls)
	}

	if _, ok, err := iterator.NextWithContext(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if calls[0] != 1 || calls[1] != 1 || calls[2] != 1 {
		t.Fatalf("EOF repeated source evaluation: calls=%v", calls)
	}
}



func TestListDistinctDefersBudgetConsumptionUntilDemandAndCanRetry(t *testing.T) {
	source := ListValue(NumberFromInt64(1), NumberFromInt64(1), NumberFromInt64(2))
	constructionContext := NewEvaluationContextWithLimits(nil, 10, 0)
	result, err := listDistinctValue(source, constructionContext)
	if err != nil {
		t.Fatalf("construct List.Distinct with zero byte budget: %v", err)
	}
	if got := constructionContext.BytesConsumed(); got != 0 {
		t.Fatalf("construction consumed %d bytes, want 0 before output demand", got)
	}

	iterator, err := NewListIterator(result, constructionContext)
	if err != nil {
		t.Fatalf("create distinct iterator: %v", err)
	}
	if _, ok, err := iterator.Next(); !errors.Is(err, ErrEvaluationByteLimit) || ok {
		t.Fatalf("zero-budget first item = (ok=%t, err=%v), want byte-limit error", ok, err)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 1024)
	first, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || first.String() != "1" {
		t.Fatalf("retry first item = (%v, %t, %v), want (1, true, nil)", first, ok, err)
	}
	second, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || second.String() != "2" {
		t.Fatalf("retry second item = (%v, %t, %v), want (2, true, nil)", second, ok, err)
	}
	if _, ok, err := iterator.NextWithContext(retry); err != nil || ok {
		t.Fatalf("retry EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
}