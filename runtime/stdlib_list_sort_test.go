package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryListSortOrders(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
	}{
		{name: "default ascending", source: `List.Sort({3, 1, 2})`, want: "{1, 2, 3}"},
		{name: "explicit ascending", source: `List.Sort({3, 1, 2}, Order.Ascending)`, want: "{1, 2, 3}"},
		{name: "descending", source: `List.Sort({3, 1, 2}, Order.Descending)`, want: "{3, 2, 1}"},
		{name: "stable ties with key selector", source: `List.Sort({[rank = 2, id = "first"], [rank = 1, id = "middle"], [rank = 2, id = "second"]}, {each [rank], Order.Ascending})`, want: "{[rank = 1, id = \"middle\"], [rank = 2, id = \"first\"], [rank = 2, id = \"second\"]}"},
		{name: "binary comparer", source: `List.Sort({3, 1, 2}, (left, right) => if left < right then -1 else if left > right then 1 else 0)`, want: "{1, 2, 3}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryListSortRejectsInvalidComparerResult(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Sort({2, 1}, (left, right) => "not a number")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected List.Sort to reject a non-numeric comparer result")
	}
}
