package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListContainsAllAnyMSource(t *testing.T) {
	tests := []struct { name, source, want string }{
		{"contains all", `List.ContainsAll({1, 2, 3}, {1, 3})`, "true"},
		{"missing all", `List.ContainsAll({1, 2, 3}, {1, 4})`, "false"},
		{"contains any", `List.ContainsAny({1, 2, 3}, {4, 3})`, "true"},
		{"contains no requested values", `List.ContainsAny({1, 2, 3}, {4, 5})`, "false"},
		{"all empty values", `List.ContainsAll({1}, {})`, "true"},
		{"any empty values", `List.ContainsAny({1}, {})`, "false"},
		{"empty source and values", `List.ContainsAll({}, {})`, "true"},
		{"generated source", `List.ContainsAll(List.Generate(() => 1, each _ <= 4, each _ + 1), {1, 4})`, "true"},
		{"lazy values short circuit", `List.ContainsAny({1}, {1, error "must not run"})`, "true"},
		{"unary key selector", `List.ContainsAll({"A", "b"}, {"a", "B"}, (x) => Text.Lower(x))`, "true"},
		{"List.Contains built-in comparer", `List.Contains({"Pears", "Bananas", "Rhubarb", "Peaches"}, "rhubarb", Comparer.OrdinalIgnoreCase)`, "true"},
		{"List.Contains key selector", `List.Contains({"A", "b"}, "a", (x) => Text.Lower(x))`, "true"},
		{"List.Contains selector comparer pair", `List.Contains({"A", "b"}, "a", {(x) => Text.Lower(x), Comparer.Ordinal})`, "true"},
		{"built-in comparer", `List.ContainsAny({"A", "b"}, {"B"}, Comparer.OrdinalIgnoreCase)`, "true"},
		{"built-in comparer all", `List.ContainsAll({"A", "b"}, {"a", "B"}, Comparer.OrdinalIgnoreCase)`, "true"},
		{"selector and comparer pair", `List.ContainsAll({"A", "b"}, {"a", "B"}, {(x) => Text.Lower(x), Comparer.Ordinal})`, "true"},
		{"custom binary comparer", `List.ContainsAny({"A", "b"}, {"B"}, (x, y) => if Text.Lower(x) < Text.Lower(y) then -1 else if Text.Lower(x) > Text.Lower(y) then 1 else 0)`, "true"},
		{"comparer short circuit", `List.ContainsAny({"a"}, {"A", error "must not run"}, Comparer.OrdinalIgnoreCase)`, "true"},
		{"all short circuit", `List.ContainsAll({"a"}, {"missing", error "must not run"}, Comparer.OrdinalIgnoreCase)`, "false"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.source)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
			value, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil { t.Fatalf("evaluate: %v", err) }
			if got := value.String(); got != test.want { t.Fatalf("result = %s, want %s", got, test.want) }
		})
	}
}

func TestListContainsAllAnyRejectInvalidLists(t *testing.T) {
	for _, source := range []string{`List.ContainsAll(1, {})`, `List.ContainsAny({}, 1)`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil { t.Fatalf("expected error for %q", source) }
	}
}

func TestListContainsAllAnyRejectInvalidEquationCriteria(t *testing.T) {
	for _, source := range []string{
		`List.ContainsAny({1}, {1}, 42)`,
		`List.Contains({1}, 1, (x, y) => true)`,
		`List.ContainsAll({1}, {1}, (x, y, z) => true)`,
		`List.ContainsAny({1}, {1}, (x, y) => true)`,
		`List.ContainsAny({1}, {1}, (x, y) => 7)`,
		`List.ContainsAll({1}, {1}, {(x) => x})`,
		`List.ContainsAll({1}, {1}, (x) => error "selector failed")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("expected equationCriteria error for %q", source)
		}
	}
}
