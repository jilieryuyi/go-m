package runtime

import (
	"strings"
	"testing"
)

func TestListSortInvalidComparerResultReportsOriginalSourceIndexes(t *testing.T) {
	comparer := FunctionValue(&NativeFunction{
		Name: "invalidComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		},
	})
	_, err := listSortValue(
		ListValue(NumberFromInt64(20), NumberFromInt64(10), NumberFromInt64(30)),
		comparer,
		NewEvaluationContext(),
	)
	if err == nil {
		t.Fatal("expected invalid comparer result error")
	}
	message := err.Error()
	if !strings.Contains(message, "List.Sort comparer items ") ||
		!strings.Contains(message, "and ") ||
		!strings.Contains(message, "got 7") {
		t.Fatalf("error = %q; want comparer error with original item indexes and invalid result", message)
	}
}
