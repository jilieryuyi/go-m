package runtime

import (
	"strings"
	"testing"
)

func panickingTableComparer(name, message string) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { panic(message) },
	})
}

// panickingTableCallback covers single-argument table callbacks (row
// predicates, column generators and group aggregations).
func panickingTableCallback(name, message string) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { panic(message) },
	})
}

func TestNestedJoinComparerPanicReturnsEvaluationError(t *testing.T) {
	left, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	if err != nil { t.Fatalf("left table: %v", err) }
	right, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	if err != nil { t.Fatalf("right table: %v", err) }
	comparer := panickingTableComparer("P101906JoinComparer", "join callback failure")
	_, err = left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"id"}, "matches", JoinKindInner, []Value{comparer})
	if err == nil || !strings.Contains(err.Error(), "Table.NestedJoin key comparer panicked") {
		t.Fatalf("NestedJoin error = %v, want contained comparer panic", err)
	}
}

func TestSortComparerPanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatalf("source table: %v", err) }
	comparer := panickingTableComparer("P101906SortComparer", "sort callback failure")
	_, err = source.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "id"}}, comparer)
	if err == nil || !strings.Contains(err.Error(), "Table.Sort comparer panicked") {
		t.Fatalf("SortBy error = %v, want contained comparer panic", err)
	}
}
