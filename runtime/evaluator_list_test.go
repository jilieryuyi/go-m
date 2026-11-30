package runtime

import (
	"errors"
	"testing"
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
