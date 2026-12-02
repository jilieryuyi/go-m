package runtime

import "testing"

func TestTableSortByUsesOrderedCriteriaAndPreservesTies(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "group", Value: TextValue("b")}, RecordField{Name: "rank", Value: NumberFromInt64(1)}, RecordField{Name: "id", Value: TextValue("first-b")}),
		mustRecord(t, RecordField{Name: "group", Value: TextValue("a")}, RecordField{Name: "rank", Value: NumberFromInt64(2)}, RecordField{Name: "id", Value: TextValue("a-2-first")}),
		mustRecord(t, RecordField{Name: "group", Value: TextValue("a")}, RecordField{Name: "rank", Value: NumberFromInt64(2)}, RecordField{Name: "id", Value: TextValue("a-2-second")}),
		mustRecord(t, RecordField{Name: "group", Value: TextValue("a")}, RecordField{Name: "rank", Value: NumberFromInt64(1)}, RecordField{Name: "id", Value: TextValue("a-1")}),
	}
	table, err := NewTable([]TableColumn{{Name: "group"}, {Name: "rank"}, {Name: "id"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	sorted, err := table.SortBy(NewEvaluationContext(), []SortCriterion{
		{Column: "group"},
		{Column: "rank", Descending: true},
	}, Value{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a-2-first", "a-2-second", "a-1", "first-b"}
	for i, row := range sorted.Rows() {
		id, found := row.Field("id")
		if !found || id.text != want[i] {
			t.Fatalf("sorted row %d id=%v, want %q", i, id, want[i])
		}
	}
}

func TestTableSortByCustomComparerReceivesCachedColumnValues(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(2)}),
	}
	table, err := NewTable([]TableColumn{{Name: "value"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "ReverseNumericComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			left, leftOK := args[0].Number()
			right, rightOK := args[1].Number()
			if !leftOK || !rightOK {
				return Value{}, ErrTypeMismatch
			}
			// A comparer may return any number; only its sign is significant.
			return NumberFromInt64(int64(right.Cmp(left)) * 7), nil
		},
	})
	sorted, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "value"}}, comparer)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"3", "2", "1"}
	for i, row := range sorted.Rows() {
		value, _ := row.Field("value")
		if value.String() != want[i] {
			t.Fatalf("sorted row %d value=%s, want %s", i, value, want[i])
		}
	}
	if comparerCalls == 0 {
		t.Fatal("custom comparer was not invoked")
	}
}
