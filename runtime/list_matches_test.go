package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListMatchesMSource(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"all true", `List.MatchesAll({1, 2, 3}, each _ > 0)`, "true"},
		{"all false short-circuit", `List.MatchesAll({0, error "must not be evaluated"}, each _ > 0)`, "false"},
		{"any true short-circuit", `List.MatchesAny({1, error "must not be evaluated"}, each _ > 0)`, "true"},
		{"any false", `List.MatchesAny({-2, -1, 0}, each _ > 0)`, "false"},
		{"all empty", `List.MatchesAll({}, each _ > 0)`, "true"},
		{"any empty", `List.MatchesAny({}, each _ > 0)`, "false"},
		{"generated list", `List.MatchesAll(List.Generate(() => 1, each _ <= 4, each _ + 1), each _ <= 4)`, "true"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got := value.String(); got != test.want {
				t.Fatalf("result = %s, want %s", got, test.want)
			}
		})
	}
}

func TestListMatchesRejectsInvalidPredicateResultAndPreservesErrors(t *testing.T) {
	for _, source := range []string{
		`List.MatchesAll({1}, each 1)`,
		`List.MatchesAny(1, each true)`,
		`List.MatchesAll({1}, 1)`,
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
			t.Fatalf("expected validation error for %q", source)
		}
	}

	program, diagnostics := parser.Parse(`List.MatchesAny({1}, each error "predicate failed")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil || !strings.Contains(err.Error(), "predicate failed") {
		t.Fatalf("error = %v, want predicate error", err)
	}
}
