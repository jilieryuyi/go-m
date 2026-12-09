package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryListElementAccessors(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `List.First({10, 20, 30})`, want: "10"},
		{source: `List.First({})`, want: "null"},
		{source: `List.First({}, 99)`, want: "99"},
		{source: `List.First({}, null)`, want: "null"},
		{source: `List.First({null, 20}, 99)`, want: "null"},
		{source: `List.Last({10, 20, 30})`, want: "30"},
		{source: `List.Last({})`, want: "null"},
		{source: `List.Last({}, 99)`, want: "99"},
		{source: `List.Last({}, null)`, want: "null"},
		{source: `List.Item({10, 20, 30}, 1)`, want: "20"},
		{source: `List.Item(List.Generate(() => 4, each _ < 8, each _ + 1), 2)`, want: "6"},
		{source: `List.Last(List.Generate(() => 4, each _ < 8, each _ + 1))`, want: "7"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if got.String() != test.want {
				t.Fatalf("result = %s, want %s", got.String(), test.want)
			}
		})
	}
}

func TestStandardLibraryListElementAccessorsRejectInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`List.First(1)`,
		`List.Last("text")`,
		`List.Item(1, 0)`,
		`List.Item({1, 2}, -1)`,
		`List.Item({1, 2}, 1/2)`,
		`List.Item({1, 2}, 2)`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", source, diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
				t.Fatalf("expected error for %s", source)
			}
		})
	}
}

func TestListFirstDoesNotForceGeneratedTail(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 {
			return NumberFromInt64(17), true, nil
		}
		return Value{}, false, errors.New("tail must remain unevaluated")
	}
	value, err := listElementFunctions()[0].Invoke([]Value{Value{kind: KindList, listGenerator: generator}}, NewEvaluationContext())
	if err != nil || value.String() != "17" {
		t.Fatalf("List.First = %s, err=%v; want 17", value.String(), err)
	}
	if calls != 1 {
		t.Fatalf("generator calls = %d, want 1", calls)
	}
}


func TestStandardLibraryListSingle(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Single({42})`, "42"},
		{`List.Single({null})`, "null"},
		{`List.SingleOrDefault({})`, "null"},
		{`List.SingleOrDefault({}, 99)`, "99"},
		{`List.SingleOrDefault({}, null)`, "null"},
		{`List.SingleOrDefault({null})`, "null"},
		{`List.SingleOrDefault({1}, error "unused default")`, "1"},
		{`List.Single(List.Generate(() => 7, each _ < 8, each _ + 1))`, "7"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryListSingleRejectsNonSingletonWithoutDefault(t *testing.T) {
	for _, source := range []string{
		`List.Single({})`,
		`List.Single({}, 99)`,
		`List.Single({1, 2})`,
		`List.SingleOrDefault({1, 2})`,
		`List.Single(List.Generate(() => 1, each _ < 3, each _ + 1))`,
		`List.Single("text")`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
				t.Fatalf("%s: expected error", source)
			}
		})
	}
}


func TestListElementImplementationsRejectMissingArgumentsWithoutPanic(t *testing.T) {
	functions := listElementFunctions()
	tests := []struct {
		name string
		fn   *NativeFunction
	}{
		{name: "List.First", fn: functions[0]},
		{name: "List.Last", fn: functions[1]},
		{name: "List.Item", fn: functions[2]},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.fn.Contextual == nil {
				t.Fatal("expected contextual implementation")
			}
			if _, err := test.fn.Contextual(nil, NewEvaluationContext()); err == nil {
				t.Fatal("missing arguments returned nil error")
			}
		})
	}
}
