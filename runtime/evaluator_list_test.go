package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestEvaluatorLazyListAndItemAccess(t *testing.T) {
	tests := []struct{ source, want string }{
		{"{1, 2, 3}{0}", "1"},
		{"{1, 2, 3}{2}", "3"},
		{"let xs = {missing, 2} in xs{1}", "2"},
		{"{1, 2, 3}{9}?", "null"},
		{"{1, 2, 3}{-1}?", "null"},
		{"{1..4}{2}", "3"},
		{"{1..1}{0}", "1"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorTableItemAccessReturnsRowRecord(t *testing.T) {
	tests := []struct{ name, source, want string }{
		{"materialized", `let t = Table.FromRecords({[id = 1], [id = 2]}) in t{1}`, "[id = 2]"},
		{"lazy", `let t = Table.SelectRows(Table.FromRecords({[id = 1], [id = 2]}), each [id] > 0) in t{1}`, "[id = 2]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("Evaluate(%q) = %s; want %s", test.source, got, test.want)
			}
		})
	}
}

func TestEvaluatorTableItemAccessRespectsBoundsAndOptionality(t *testing.T) {
	program, diagnostics := parser.Parse(`let t = Table.FromRecords({[id = 1]}) in t{1}`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, environment); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("out-of-range table item error = %v", err)
	}
	if got := evalToString(t, `let t = Table.FromRecords({[id = 1]}) in t{5}?`); got != "null" {
		t.Fatalf("optional out-of-range table item = %s; want null", got)
	}
}

func TestEvaluatorListDoesNotForceUnselectedItems(t *testing.T) {
	got, err := evaluateSource(t, "let xs = {missing, 7, alsoMissing} in xs{1}")
	if err != nil || got.String() != "7" {
		t.Fatalf("selecting one list item forced another: %v, %v", got, err)
	}
}

func TestEvaluatorListIndexAndRangeErrors(t *testing.T) {
	for _, source := range []string{"{1, 2}{2}", "{1, 2}{-1}", "{1, 2}{0.5}", "{1.5..3}{0}", "{3..1}{0}"} {
		_, err := evaluateSource(t, source)
		if err == nil { t.Errorf("Evaluate(%q) unexpectedly succeeded", source) }
	}
	_, err := evaluateSource(t, "{1, 2}{2}")
	if !errors.Is(err, ErrListIndexOutOfRange) { t.Fatalf("index error = %v", err) }
}

func TestLazyListMaterializationAndLength(t *testing.T) {
	value, err := evaluateSource(t, "{1, 2, 3}")
	if err != nil { t.Fatal(err) }
	if length, ok := value.ListLength(); !ok || length != 3 { t.Fatalf("length = %d, %v", length, ok) }
	items, err := value.ListWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if len(items) != 3 || items[0].String() != "1" || items[2].String() != "3" {
		t.Fatalf("materialized list = %#v", items)
	}
}

func TestListRangeIsLazyAndFinite(t *testing.T) {
	value, err := evaluateSource(t, "{10..12}")
	if err != nil { t.Fatal(err) }
	if length, ok := value.ListLength(); !ok || length != 3 { t.Fatalf("range length = %d, %v", length, ok) }
	item, err := value.ListItem(NewEvaluationContext(), 1)
	if err != nil || item.String() != "11" { t.Fatalf("range item = %v, %v", item, err) }
}
