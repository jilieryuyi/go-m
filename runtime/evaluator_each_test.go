package runtime

import (
 "testing"
 "github.com/jilieryuyi/go-m/ast"
)

func TestEvaluatorEachLowersToImplicitFunction(t *testing.T) {
	tests := []struct{ source, want string }{
		{"(each _ + 1)(2)", "3"},
		{"(each [A])([A = 7])", "7"},
		{"(each [A]?)([B = 8])", "null"},
		{"(each [[A]])([A = 9, B = 10])[A]", "9"},
		{"(each [[A], [Missing]]?)([A = 11])[Missing]", "null"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorEachPreservesRecordFieldLaziness(t *testing.T) {
	got, err := evaluateSource(t, "(each [Selected])([Selected = 42, Unused = missing])")
	if err != nil || got.String() != "42" {
		t.Fatalf("each forced an unrelated record field: %v, %v", got, err)
	}
}

func TestEvaluatorNestedEachShadowsImplicitRow(t *testing.T) {
	got, err := evaluateSource(t, "let outer = each [A] in let inner = each [B] in inner([B = 2]) in outer([A = 1])")
	if err != nil || got.String() != "1" {
		t.Fatalf("nested each result = %v, %v", got, err)
	}
}

func TestEvaluatorEachRequiresImplicitBinding(t *testing.T) {
	environment := NewEnvironment(nil)
	evaluator := NewEvaluator()
	_, err := evaluator.Evaluate(&ast.FieldAccessExpr{
		Field: &ast.Identifier{Name: "A"}, Implicit: true,
	}, environment)
	if err == nil { t.Fatal("implicit field access without '_' unexpectedly succeeded") }
}
