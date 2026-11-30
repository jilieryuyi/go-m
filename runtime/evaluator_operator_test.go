package runtime

import (
	"errors"
	"testing"
)

func TestEvaluatorScalarOperators(t *testing.T) {
	tests := []struct { source, want string }{
		{"1 + 2 * 3", "7"},
		{"(1 + 2) * 3", "9"},
		{"7 / 2", "7/2"},
		{"-2 + +5", "3"},
		{"not false", "true"},
		{"1 < 2", "true"},
		{"2 >= 2", "true"},
		{"\"a\" & \"b\"", "\"ab\""},
		{"1 = 1.0", "true"},
		{"{1, 2} = {1, 2}", "true"},
		{"null ?? 9", "9"},
		{"4 ?? missing", "4"},
		{"if 2 > 1 then 10 else 20", "10"},
		{"if false then missing else 20", "20"},
		{"false and missing", "false"},
		{"true or missing", "true"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorOperatorErrors(t *testing.T) {
	for _, source := range []string{"1 / 0", "1 + true", "not 1", "if 1 then 2 else 3"} {
		_, err := evaluateSource(t, source)
		if err == nil { t.Errorf("Evaluate(%q) unexpectedly succeeded", source) }
	}
	_, err := evaluateSource(t, "1 / 0")
	if !errors.Is(err, ErrDivisionByZero) { t.Fatalf("division error = %v", err) }
}

func TestEvaluatorClosurePreservesThunkContext(t *testing.T) {
	_, err := evaluateSource(t, "let a = f(), f = () => a in a")
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("recursive function dependency = %v, want ErrCyclicThunk", err)
	}
}
