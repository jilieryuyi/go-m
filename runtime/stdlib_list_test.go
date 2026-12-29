package runtime

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryListSearchAndSetOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Contains({1, 2, 3}, 2)`, "true"},
		{`List.Contains({[a = 1]}, [a = 1])`, "true"},
		{`List.Contains({1, 2, 3}, 9)`, "false"},
		{`List.PositionOf({4, 7, 7, 9}, 7)`, "1"},
		{`List.PositionOf({4, 7, 9}, 8)`, "-1"},
		{`List.Distinct({1, 2, 1, 3, 2})`, "{1, 2, 3}"},
		{`List.Distinct({[a = 1], [a = 1], [a = 2]})`, "{[a = 1], [a = 2]}"},
		{`List.RemoveNulls({null, 1, null, 2})`, "{1, 2}"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListNumericAggregates(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Sum({1, 2, 3})`, "6"},
		{`List.Sum({1/2, null, 1/4})`, "3/4"},
		{`List.Sum({})`, "0"},
		{`List.Average({1, 2, 3})`, "2"},
		{`List.Average({1/2, null, 1})`, "3/4"},
		{`List.Average({null, null})`, "null"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListNumericAggregatesRejectNonNumbers(t *testing.T) {
	for _, source := range []string{`List.Sum({1, "x"})`, `List.Average({true})`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected type error", source)
		}
	}
}


func TestStandardLibraryListRangeOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.FirstN({1, 2, 3, 4}, 2)`, "{1, 2}"},
		{`List.FirstN({1, 2}, 8)`, "{1, 2}"},
		{`List.LastN({1, 2, 3, 4}, 2)`, "{3, 4}"},
		{`List.LastN({1, 2}, 0)`, "{}"},
		{`List.InsertRange({1, 2, 4}, 2, {3, 3})`, "{1, 2, 3, 3, 4}"},
		{`List.InsertRange({1, 2}, 2, {})`, "{1, 2}"},
		{`List.RemoveRange({1, 2, 3, 4}, 1, 2)`, "{1, 4}"},
		{`List.RemoveRange({1, 2}, 2, 0)`, "{1, 2}"},
		{`List.ReplaceRange({1, 2, 3, 4}, 1, 2, {8, 9, 10})`, "{1, 8, 9, 10, 4}"},
		{`List.ReplaceRange({1, 2}, 2, 0, {3})`, "{1, 2, 3}"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListRangeOperationsRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.FirstN({1}, -1)`,
		`List.LastN({1}, 1/2)`,
		`List.InsertRange({1}, 2, {3})`,
		`List.RemoveRange({1, 2}, 1, 2)`,
		`List.ReplaceRange({1, 2}, 0, 3, {})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected range/argument error", source)
		}
	}
}

func TestStandardLibraryListSetOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Union({{1, 2, 1}, {2, 3}, {3, 4}})`, "{1, 2, 3, 4}"},
		{`List.Intersect({{1, 2, 2, 3}, {2, 3, 4}, {0, 3, 2}})`, "{2, 3}"},
		{`List.Difference({{1, 2, 2, 3, 4}, {2, 4}, {4}})`, "{1, 3}"},
		{`List.Union({{[a = 1]}, {[a = 1], [a = 2]}})`, "{[a = 1], [a = 2]}"},
		{`List.Intersect({{1, 2}, {3, 4}})`, "{}"},
		{`List.Difference({{1, 2}, {1, 2}})`, "{}"},
		{`List.Split({1, 2, 3, 4, 5}, 2)`, "{{1, 2}, {3, 4}, {5}}"},
		{`List.Split({}, 3)`, "{}"},
		{`List.Split({1}, 9223372036854775807)`, "{{1}}"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListSetAndSplitRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.Union({1, 2})`,
		`List.Intersect({{1}, 2})`,
		`List.Split({1, 2}, 0)`,
		`List.Split({1, 2}, 1/2)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected argument error", source)
		}
	}
}

func mustListItems(t *testing.T, value Value) []Value {
	t.Helper()
	items, err := value.ListWithContext(NewEvaluationContext())
	if err != nil { t.Fatalf("materialize list: %v", err) }
	return items
}

func TestListCombineAndZipAcceptDynamicOuterAndInnerLists(t *testing.T) {
	dynamic := func(values ...Value) Value {
		generator := &listGeneratorData{}
		generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index >= int64(len(values)) { return Value{}, false, nil }
			return values[index], true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}
	tests := []struct {
		name string
		source Value
		expression string
		want string
	}{
		{
			name: "Combine dynamic outer and inner",
			source: dynamic(ListValue(NumberFromInt64(1), NumberFromInt64(2)), dynamic(NumberFromInt64(3), NumberFromInt64(4))),
			expression: `List.Combine(source)`,
			want: "{1, 2, 3, 4}",
		},
		{
			name: "Zip dynamic outer and inner",
			source: dynamic(dynamic(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), dynamic(NumberFromInt64(4), NumberFromInt64(5))),
			expression: `List.Zip(source)`,
			want: "{{1, 4}, {2, 5}}",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("source", test.source); err != nil { t.Fatal(err) }
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil { t.Fatal(err) }
			if got.Kind() == KindList {
				got = ListValue(mustListItems(t, got)...)
			}
			if got.String() != test.want { t.Fatalf("result = %s, want %s", got, test.want) }
		})
	}
}


func TestListSearchStopsBeforeForcingTheTail(t *testing.T) {
	for _, test := range []struct {
		name string
		expression string
		want string
	}{
		{name: "Contains", expression: `List.Contains(source, 1)`, want: "true"},
		{name: "PositionOf", expression: `List.PositionOf(source, 1)`, want: "0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index == 0 {
					return NumberFromInt64(1), true, nil
				}
				return Value{}, false, ErrEvaluationRowLimit
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
			if calls != 1 {
				t.Fatalf("source generator calls = %d, want 1 (search must stop at first match)", calls)
			}
		})
	}
}

func TestListSearchPropagatesDeferredTailErrorsWhenNoMatchExists(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(1), true, nil
		}
		return Value{}, false, ErrEvaluationRowLimit
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", Value{kind: KindList, listGenerator: generator}); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Contains(source, 9)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("search error = %v, want deferred tail error", err)
	}
}


func TestListNumericAggregatesConsumeGeneratedListsIncrementally(t *testing.T) {
	for _, test := range []struct {
		name string
		expression string
		want string
	}{
		{name: "Sum", expression: `List.Sum(source)`, want: "3/4"},
		{name: "Average", expression: `List.Average(source)`, want: "3/8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := []Value{
				NumberValue(new(big.Rat).SetFrac64(1, 2)),
				NullValue(),
				NumberValue(new(big.Rat).SetFrac64(1, 4)),
			}
			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index >= int64(len(values)) {
					return Value{}, false, nil
				}
				return values[index], true, nil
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
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
			if calls != len(values)+1 {
				t.Fatalf("generator calls = %d, want %d including EOF probe", calls, len(values)+1)
			}
		})
	}
}


func TestListCombineDoesNotMaterializeGeneratedSegmentsAndResumesAfterTransientError(t *testing.T) {
	calls := 0
	first := &listGeneratorData{}
	first.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		switch index {
		case 0:
			return NumberFromInt64(1), true, nil
		case 1:
			if calls == 2 {
				return Value{}, false, ErrEvaluationRowLimit
			}
			return NumberFromInt64(2), true, nil
		default:
			return Value{}, false, nil
		}
	}
	source := ListValue(
		Value{kind: KindList, listGenerator: first},
		ListValue(NumberFromInt64(3)),
	)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", source); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Combine(source)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	combined, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if calls != 0 {
		t.Fatalf("inner generator calls at construction = %d, want 0", calls)
	}
	firstItem, err := combined.ListItem(NewEvaluationContext(), 0)
	if err != nil || firstItem.String() != "1" {
		t.Fatalf("first item = %s, err=%v; want 1", firstItem.String(), err)
	}
	if _, err := combined.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second item error = %v, want transient row-budget error", err)
	}
	secondItem, err := combined.ListItem(NewEvaluationContext(), 1)
	if err != nil || secondItem.String() != "2" {
		t.Fatalf("retried second item = %s, err=%v; want 2", secondItem.String(), err)
	}
	thirdItem, err := combined.ListItem(NewEvaluationContext(), 2)
	if err != nil || thirdItem.String() != "3" {
		t.Fatalf("third item = %s, err=%v; want 3", thirdItem.String(), err)
	}
}

func TestListZipReadsInputsOnDemandAndStopsAtShortest(t *testing.T) {
	calls := []int{0, 0}
	makeSource := func(sourceIndex int, values ...int64) Value {
		generator := &listGeneratorData{}
		generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			calls[sourceIndex]++
			if index >= int64(len(values)) {
				return Value{}, false, nil
			}
			return NumberFromInt64(values[index]), true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}
	source := ListValue(makeSource(0, 1, 2), makeSource(1, 10, 20, 30))
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", source); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Zip(source)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	zipped, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if calls[0] != 0 || calls[1] != 0 {
		t.Fatalf("input generator calls at construction = %v, want [0 0]", calls)
	}
	for index, want := range []string{"{1, 10}", "{2, 20}"} {
		item, itemErr := zipped.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("zipped item %d = %s, err=%v; want %s", index, item.String(), itemErr, want)
		}
	}
	if _, err := zipped.ListItem(NewEvaluationContext(), 2); err != ErrListIndexOutOfRange {
		t.Fatalf("item after shortest input = %v, want end of list", err)
	}
	if calls[0] != 3 || calls[1] != 2 {
		t.Fatalf("input generator calls after shortest termination = %v, want [3 2]", calls)
	}
}

func TestListZipEmptyOuterListReturnsEmptyList(t *testing.T) {
	got := evalWithStandardLibrary(t, `List.Zip({})`)
	if got.String() != "{}" {
		t.Fatalf("List.Zip({}) = %s, want {}", got.String())
	}
}


func TestStandardLibraryListBooleanAggregates(t *testing.T) {
	tests := []struct{ source, want string }{
		{ `List.AllTrue({})`, "true" },
		{ `List.AllTrue({true, true, true})`, "true" },
		{ `List.AllTrue({true, false, true})`, "false" },
		{ `List.AnyTrue({})`, "false" },
		{ `List.AnyTrue({false, false})`, "false" },
		{ `List.AnyTrue({false, true, false})`, "true" },
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListBooleanAggregatesShortCircuitGeneratedLists(t *testing.T) {
	for _, test := range []struct { expression, want string }{
		{ `List.AllTrue(source)`, "false" },
		{ `List.AnyTrue(source)`, "true" },
	} {
		calls := 0
		generator := &listGeneratorData{}
		generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			calls++
			if index == 0 { return LogicalValue(test.want == "true"), true, nil }
			return Value{}, false, ErrEvaluationRowLimit
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if err := env.Define("source", Value{kind: KindList, listGenerator: generator}); err != nil { t.Fatal(err) }
		program, diagnostics := parser.Parse(test.expression)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", test.expression, diagnostics) }
		got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
		if err != nil { t.Fatalf("%s: %v", test.expression, err) }
		if got.String() != test.want { t.Errorf("%s = %s, want %s", test.expression, got, test.want) }
		if calls != 1 { t.Errorf("%s generator calls = %d, want 1", test.expression, calls) }
	}
}

func TestStandardLibraryListBooleanAggregatesRejectNonLogicalItems(t *testing.T) {
	for _, source := range []string{ `List.AllTrue({true, 1})`, `List.AnyTrue({false, null})` } {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected type error", source)
		}
	}
}

func TestListRangeMutationFunctionsRejectNonListInputs(t *testing.T) {
	for _, expression := range []string{
		`List.InsertRange(source, 0, {})`,
		`List.InsertRange({}, 0, source)`,
		`List.RemoveRange(source, 0, 1)`,
		`List.ReplaceRange(source, 0, 1, {})`,
		`List.ReplaceRange({}, 0, 0, source)`,
		`List.Split(source, 1)`,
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
			if err := env.Define("source", NumberFromInt64(9)); err != nil {
				t.Fatal(err)
			}
			_, err := NewEvaluator().Evaluate(program.Expression, env)
			if !errors.Is(err, ErrTypeMismatch) {
				t.Fatalf("evaluation error = %v, want ErrTypeMismatch", err)
			}
		})
	}
}


func TestListRangeOperationsReserveOnlyTheirOwnedOutputBuffer(t *testing.T) {
	tests := []struct {
		name       string
		expression string
		limit      int64
	}{
		{name: "InsertRange", expression: `List.InsertRange({1, 2}, 1, {9})`, limit: 72},
		{name: "RemoveRange", expression: `List.RemoveRange({1, 2, 3}, 1, 1)`, limit: 48},
		{name: "ReplaceRange", expression: `List.ReplaceRange({1, 2, 3}, 1, 1, {9})`, limit: 72},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			ctx := NewEvaluationContextWithLimits(nil, 100, test.limit)
			result, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, ctx)
			if err != nil {
				t.Fatalf("evaluate with exact output budget: %v", err)
			}
			if result.Kind() != KindList {
				t.Fatalf("result kind = %v, want list", result.Kind())
			}
			if got := ctx.BytesConsumed(); got != test.limit {
				t.Fatalf("charged bytes = %d, want %d", got, test.limit)
			}
		})
	}
}


func TestListSplitReservesOnlyOwnedPageAndOuterBuffers(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Split({1, 2, 3, 4, 5}, 2)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	// Five page elements plus three outer page references: eight Value
	// slots. List.Split allocates real []Value backing arrays, so use the
	// actual Value size rather than the 24-byte logical budget slot used by
	// other list helpers.
	wantBytes := int64(8) * int64(unsafe.Sizeof(Value{}))
	limitedContext := NewEvaluationContextWithLimits(nil, 100, wantBytes-1)
	if _, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, limitedContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-below output budget error = %v, want byte budget error", err)
	}
	if got := limitedContext.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected output = %d, want 0", got)
	}

	context := NewEvaluationContextWithLimits(nil, 100, wantBytes)
	result, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, context)
	if err != nil {
		t.Fatalf("evaluate with exact output budget: %v", err)
	}
	if got, want := result.String(), "{{1, 2}, {3, 4}, {5}}"; got != want {
		t.Fatalf("result = %s, want %s", got, want)
	}
	if got := context.BytesConsumed(); got != wantBytes {
		t.Fatalf("charged bytes = %d, want %d", got, wantBytes)
	}
}


func TestStandardLibraryListCardinalityAndEmptiness(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.Count({1, null, 3})`, "3"},
		{`List.Count({})`, "0"},
		{`List.IsEmpty({})`, "true"},
		{`List.IsEmpty({null})`, "false"},
		{`List.Count(List.Generate(() => 0, each _ < 4, each _ + 1))`, "4"},
		{`List.IsEmpty(List.Generate(() => 0, each true, each _ + 1))`, "false"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryListNonNullCountAndBuffer(t *testing.T) {
	tests := []struct{ source, want string }{
		{"List.NonNullCount({1, null, 3, null})", "2"},
		{"List.NonNullCount({null, null})", "0"},
		{"List.NonNullCount({})", "0"},
		{"List.NonNullCount(List.Generate(() => 0, each _ < 5, each _ + 1))", "5"},
		{"List.Buffer({1, null, 3})", "{1, null, 3}"},
		{"List.Buffer(List.Generate(() => 1, each _ < 4, each _ + 1))", "{1, 2, 3}"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}


func TestListBufferHonorsAllocationBudget(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Buffer({1, 2, 3})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}

	// Backing-array growth is charged at each capacity transition while
	// logical output slots are charged separately: 1 + 2 + 4 backing slots,
	// plus three retained logical slots, for ten Value slots total.
	valueSize := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 10*valueSize-1)
	if _, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, limited); err == nil {
		t.Fatal("expected List.Buffer to fail when its output allocation exceeds the byte budget")
	}
	if got, want := limited.BytesConsumed(), 9*valueSize; got != want {
		t.Fatalf("bytes consumed before rejected third logical slot = %d, want %d", got, want)
	}

	exact := NewEvaluationContextWithLimits(nil, 10, 10*valueSize)
	result, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, exact)
	if err != nil {
		t.Fatalf("evaluate with exact allocation budget: %v", err)
	}
	if got, want := result.String(), "{1, 2, 3}"; got != want {
		t.Fatalf("buffer result = %s, want %s", got, want)
	}
	if got, want := exact.BytesConsumed(), 10*valueSize; got != want {
		t.Fatalf("bytes consumed = %d, want %d", got, want)
	}
}

func TestListBufferAndNonNullCountRespectCancellation(t *testing.T) {
	for _, source := range []string{
		`List.Buffer({1, 2, 3})`,
		`List.NonNullCount({1, null, 3})`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
			hostContext, cancel := context.WithCancel(context.Background())
			cancel()
			evaluationContext := NewEvaluationContextWithLimits(hostContext, 10, 1024)
			_, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, evaluationContext)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("evaluation error = %v, want context.Canceled", err)
			}
		})
	}
}


// TestListPositionOfEquationCriteria verifies occurrence and equality semantics.
func TestListPositionOfEquationCriteria(t *testing.T) {
	tests := []struct { source, want string }{
		{`List.PositionOf({"A", "b", "C"}, "B", Occurrence.First, Comparer.OrdinalIgnoreCase)`, "1"},
		{`List.PositionOf({"A", "b", "C"}, "c", Occurrence.First, (x) => Text.Lower(x))`, "2"},
		{`List.PositionOf({"A", "b", "C"}, "c", Occurrence.First, {(x) => Text.Lower(x), Comparer.Ordinal})`, "2"},
		{`List.PositionOf({"A", "b", "C"}, "B", Occurrence.First, (x, y) => if Text.Lower(x) < Text.Lower(y) then -1 else if Text.Lower(x) > Text.Lower(y) then 1 else 0)`, "1"},
		{`List.PositionOf({10, 15, 20, 25, 30}, 28, Occurrence.First, (x, y) => Number.Abs(x - y) <= 2)`, "4"},
		{`List.PositionOf({"A", "b", "A"}, "A", Occurrence.Last)`, "2"},
		{`List.PositionOf({"A", "b", "A"}, "A", Occurrence.All)`, "{0, 2}"},
		{`List.PositionOf({"A", "b", "C"}, "missing", Occurrence.All, Comparer.OrdinalIgnoreCase)`, "-1"},
		{`List.PositionOf({1, 2, 3}, 2)`, "1"},
		{`List.PositionOf({"a", "A"}, "A", null, Comparer.OrdinalIgnoreCase)`, "0"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListPositionOfRejectsInvalidOccurrenceAndEquationCriteria(t *testing.T) {
	for _, source := range []string{
		`List.PositionOf({1}, 1, 42)`,
		`List.PositionOf({1}, 1, -1)`,
		`List.PositionOf({1}, 1, Occurrence.First, 42)`,
		`List.PositionOf({1}, 1, Occurrence.First, (a, b, c) => true)`,
		`List.PositionOf({1}, 1, Occurrence.First, (a, b) => "not a comparer result")`,
		`List.PositionOf({1}, 1, Occurrence.First, {(x) => x})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected occurrence/equation criteria error", source)
		}
	}
}

func TestListPositionOfAnyOccurrenceAndEquationCriteria(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.PositionOfAny({"a", "b", "c"}, {"B", "C"})`, "-1"},
		{`List.PositionOfAny({"a", "b", "c"}, {"b", "c"})`, "1"},
		{`List.PositionOfAny({"a", "b", "c", "b"}, {"b", "c"}, Occurrence.Last)`, "3"},
		{`List.PositionOfAny({"a", "b", "c", "b"}, {"b", "c"}, Occurrence.All)`, "{1, 2, 3}"},
		{`List.PositionOfAny({"a", "B", "c"}, {"b"}, Occurrence.First, Comparer.OrdinalIgnoreCase)`, "1"},
		{`List.PositionOfAny({"ALPHA", "beta"}, {"Beta"}, Occurrence.First, (x) => Text.Lower(x))`, "1"},
		{`List.PositionOfAny({10, 20, 30}, {18, 28}, Occurrence.First, (x, y) => Number.Abs(x - y) <= 2)`, "1"},
		{`List.PositionOfAny({10, 20, 30}, {18, 28}, Occurrence.First, (x, y) => Number.Abs(x - y) <= 2)`, "1"},
		{`List.PositionOfAny({1, 2, 3}, {})`, "-1"},
		{`List.PositionOfAny({1, 2, 3}, {9}, Occurrence.All)`, "-1"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListPositionOfAnyRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.PositionOfAny(1, {})`,
		`List.PositionOfAny({}, 1)`,
		`List.PositionOfAny({}, {}, 9)`,
		`List.PositionOfAny({}, {}, Occurrence.First, 42)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected argument error", source)
		}
	}
}

func TestListPositionOfAnyLogicalComparerAndSelectorComparerPair(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.PositionOfAny({10, 15, 20, 25, 30}, {28}, Occurrence.First, (x, y) => Number.Abs(x - y) <= 2)`, "4"},
		{`List.PositionOfAny({"ALPHA", "beta"}, {"Beta"}, Occurrence.First, {(x) => Text.Lower(x), Comparer.Ordinal})`, "1"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListPositionOfAnyPrecomputesEquationKeys(t *testing.T) {
	calls := 0
	selector := FunctionValue(&NativeFunction{
		Name: "countingSelector",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	ctx := NewEvaluationContext()
	got, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		ListValue(NumberFromInt64(3), NumberFromInt64(4)),
		NumberFromInt64(2), selector, ctx,
	)
	if err != nil { t.Fatal(err) }
	if got.String() != "{2}" { t.Fatalf("result = %s, want {2}", got.String()) }
	if calls != 5 { t.Fatalf("selector calls = %d, want 5 (two targets plus three source items)", calls) }
}

func TestListPositionOfAnyPrecomputesKeysEvenWhenTargetListEmpty(t *testing.T) {
	got, err := listPositionOfAnyValue(
		ListValue(NumberFromInt64(1)),
		ListValue(),
		NullValue(), NullValue(), NewEvaluationContext(),
	)
	if err != nil { t.Fatal(err) }
	if got.String() != "-1" { t.Fatalf("result = %s, want -1", got.String()) }
}

func TestListPositionOfAnyEmptyTargetsDoNotForceLazySource(t *testing.T) {
	calls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls++
		return Value{}, false, ErrEvaluationRowLimit
	}
	got, err := listPositionOfAnyValue(
		Value{kind: KindList, listGenerator: source},
		ListValue(),
		NullValue(), NullValue(), NewEvaluationContext(),
	)
	if err != nil { t.Fatal(err) }
	if got.String() != "-1" { t.Fatalf("result = %s, want -1", got.String()) }
	if calls != 0 { t.Fatalf("source generator calls = %d, want 0", calls) }
}

func TestListPositionSharedOccurrenceScanner(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{source: `List.PositionOf({1, 2, 1, 3}, 1, Occurrence.First)`, want: "0"},
		{source: `List.PositionOf({1, 2, 1, 3}, 1, Occurrence.Last)`, want: "2"},
		{source: `List.PositionOf({1, 2, 1, 3}, 1, Occurrence.All)`, want: "{0, 2}"},
		{source: `List.PositionOf({1, 2}, 9, Occurrence.All)`, want: "-1"},
		{source: `List.PositionOfAny({1, 2, 1, 3}, {1, 3}, Occurrence.First)`, want: "0"},
		{source: `List.PositionOfAny({1, 2, 1, 3}, {1, 3}, Occurrence.Last)`, want: "3"},
		{source: `List.PositionOfAny({1, 2, 1, 3}, {1, 3}, Occurrence.All)`, want: "{0, 2, 3}"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListPositionAllHonorsOutputBudget(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 24)
	_, err := listPositionOfValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(1)),
		NumberFromInt64(1), NumberFromInt64(2), NullValue(), ctx,
	)
	if err == nil { t.Fatal("expected output budget error") }
	if got := ctx.BytesConsumed(); got != 24 {
		t.Fatalf("charged bytes = %d, want 24", got)
	}
}


func TestListRangeLazyPositiveOffsetAndCount(t *testing.T) {
	calls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 4 {
			return Value{}, false, ErrEvaluationRowLimit
		}
		return NumberFromInt64(index + 1), true, nil
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Range(source, 1, 2)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("source calls at construction = %d, want 0", calls)
	}
	for index, want := range []string{"2", "3"} {
		item, itemErr := result.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("range item %d = %s, err=%v; want %s", index, item.String(), itemErr, want)
		}
	}
	if calls != 3 {
		t.Fatalf("source calls after two range items = %d, want 3 (one skipped plus two emitted)", calls)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 2); err != ErrListIndexOutOfRange {
		t.Fatalf("item after bounded range = %v, want end of list", err)
	}
	if calls != 3 {
		t.Fatalf("source calls after bounded range = %d, want 3 (tail must remain untouched)", calls)
	}
}

func TestListRangeZeroCountDoesNotDemandSource(t *testing.T) {
	calls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls++
		return Value{}, false, ErrEvaluationRowLimit
	}
	result, err := listRangeValue(Value{kind: KindList, listGenerator: source}, NumberFromInt64(5), NumberFromInt64(0), true, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if result.String() != "{}" {
		t.Fatalf("zero-count range = %s, want {}", result.String())
	}
	if calls != 0 {
		t.Fatalf("source calls = %d, want 0", calls)
	}
}

func TestListRangeNegativeOffsetUsesEndRelativePosition(t *testing.T) {
	result, err := listRangeValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4)),
		NumberFromInt64(-2), NumberFromInt64(1), true, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "{3}" {
		t.Fatalf("negative-offset range = %s, want {3}", got)
	}
}

func TestListRangePreservesPendingItemAcrossOutputBudgetRetry(t *testing.T) {
	calls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index > 0 {
			return Value{}, false, nil
		}
		return NumberFromInt64(42), true, nil
	}
	result, err := listRangeValue(Value{kind: KindList, listGenerator: source}, NumberFromInt64(0), NumberFromInt64(1), true, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 0)
	if _, err := result.ListItem(tooSmall, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first read error = %v, want byte-limit error", err)
	}
	retry := NewEvaluationContextWithLimits(nil, 100, 24)
	item, err := result.ListItem(retry, 0)
	if err != nil || item.String() != "42" {
		t.Fatalf("retried item = %s, err=%v; want 42", item.String(), err)
	}
	if calls != 1 {
		t.Fatalf("source calls = %d, want 1 (pending item must not be consumed twice)", calls)
	}
}

func TestListRangeArgumentValidationDoesNotDemandSource(t *testing.T) {
	tests := []struct {
		name   string
		offset Value
		count  Value
		hasCount bool
	}{
		{name: "fractional offset", offset: NumberValue(big.NewRat(3, 2))},
		{name: "text offset", offset: TextValue("1")},
		{name: "negative count", offset: NumberFromInt64(0), count: NumberFromInt64(-1), hasCount: true},
		{name: "fractional count", offset: NumberFromInt64(0), count: NumberValue(big.NewRat(3, 2)), hasCount: true},
		{name: "text count", offset: NumberFromInt64(0), count: TextValue("2"), hasCount: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				calls++
				return Value{}, false, nil
			}
			_, err := listRangeValue(Value{kind: KindList, listGenerator: source}, test.offset, test.count, test.hasCount, NewEvaluationContext())
			if !errors.Is(err, ErrTypeMismatch) {
				t.Fatalf("error = %v, want ErrTypeMismatch", err)
			}
			if calls != 0 {
				t.Fatalf("source calls = %d, want 0 for invalid arguments", calls)
			}
		})
	}
}

func TestListRangeBoundaryAndOptionalCountSemantics(t *testing.T) {
	tests := []struct {
		name string
		offset int64
		count Value
		hasCount bool
		want string
	}{
		{name: "offset beyond end", offset: 99, want: "{}"},
		{name: "negative offset beyond start", offset: -99, want: "{1, 2, 3}"},
		{name: "negative offset without count", offset: -2, want: "{2, 3}"},
		{name: "null count means remainder", offset: 1, count: NullValue(), hasCount: true, want: "{2, 3}"},
		{name: "zero offset omitted count", offset: 0, want: "{1, 2, 3}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := listRangeValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				NumberFromInt64(test.offset), test.count, test.hasCount, NewEvaluationContext(),
			)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
		})
	}
}

func TestListRangeNegativeOffsetHonorsOutputBudgetBeforePublishing(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 24)
	_, err := listRangeValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		NumberFromInt64(-2), NumberFromInt64(2), true, ctx,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want ErrEvaluationByteLimit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("charged bytes = %d, want 0 after rejected reservation", got)
	}
}

func TestListAllTrueAndAnyTrueShortCircuitLazySources(t *testing.T) {
	tests := []struct {
		name       string
		expression string
		first      Value
		want       string
	}{
		{name: "AllTrue stops at false", expression: "List.AllTrue(source)", first: LogicalValue(false), want: "false"},
		{name: "AnyTrue stops at true", expression: "List.AnyTrue(source)", first: LogicalValue(true), want: "true"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index == 0 {
					return test.first, true, nil
				}
				return Value{}, false, ErrEvaluationRowLimit
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			if err := environment.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			got, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
			if calls != 1 {
				t.Fatalf("source calls = %d, want 1", calls)
			}
		})
	}
}

## 2026-12-30 — Correct the List.Split owned-buffer boundary fixture

- The latest full-suite log reports `TestListSplitReservesOnlyOwnedPageAndOuterBuffers` failing with a 192-byte limit while the implementation requests 3,072 bytes. Inspection confirms the test incorrectly modeled eight actual `[]Value` slots as eight 24-byte logical slots. `List.Split` uses `unsafe.Sizeof(Value{})` because it owns and allocates the outer page slice and each page backing slice; the 24-byte logical slot convention applies to other helpers, not this allocation.
- Updated the test to derive the exact eight-slot charge from `unsafe.Sizeof(Value{})`, assert a one-byte-below `ErrEvaluationByteLimit` with full rollback, and assert exact-budget success with the expected retained charge. Production behavior is unchanged.
- This is a separate stale test fixture from `TestListRangeAndSplitChargeOutputStorage`, which already passed in the user's latest log. The new focused test is pending user execution; the previous full-suite failure is not treated as validation of this correction.
- No assistant-run Go tests or static checks; container Go 1.23.2 is below the module's Go 1.26 requirement. No coverage, race, fuzz, or benchmark evidence.

**Next focused command (planned, not executed):**
```bash
git pull
go test ./runtime -run '^(TestListSplitReservesOnlyOwnedPageAndOuterBuffers|TestListRangeAndSplitChargeOutputStorage)$' -count=1 -v -timeout=60s
```
