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
