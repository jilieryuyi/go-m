package runtime

import (
	"testing"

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
	return ListValue(items...).String()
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
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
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
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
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
