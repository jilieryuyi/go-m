package runtime

import "testing"

// P10-695: RightSemi is right-anchored even when either input is empty.
// Its schema must remain the right input schema and it must never synthesize
// null-extended rows for unmatched right records.
func TestStreamRightSemiEmptyInputsPreserveRightSchema(t *testing.T) {
	leftColumns := []TableColumn{{Name: "id"}, {Name: "shared"}}
	rightColumns := []TableColumn{{Name: "key"}, {Name: "shared"}}

	makeRow := func(key int64, shared string) Value {
		return joinTestNumberRow(t,
			RecordField{Name: "key", Value: NumberFromInt64(key)},
			RecordField{Name: "shared", Value: TextValue(shared)},
		)
	}
	makeLeftRow := func(id int64, shared string) Value {
		return joinTestNumberRow(t,
			RecordField{Name: "id", Value: NumberFromInt64(id)},
			RecordField{Name: "shared", Value: TextValue(shared)},
		)
	}

	tests := []struct {
		name  string
		left  []Value
		right []Value
	}{
		{
			name:  "empty left",
			left:  nil,
			right: []Value{makeRow(1, "right-1"), makeRow(2, "right-2")},
		},
		{
			name:  "empty right",
			left:  []Value{makeLeftRow(1, "left-1"), makeLeftRow(2, "left-2")},
			right: nil,
		},
		{
			name:  "no matching keys",
			left:  []Value{makeLeftRow(1, "left-1")},
			right: []Value{makeRow(2, "right-2"), makeRow(3, "right-3")},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			left := joinTestTable(t, leftColumns, test.left...)
			right := joinTestTable(t, rightColumns, test.right...)
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightSemi)
			if err != nil {
				t.Fatal(err)
			}
			if got := joined.ColumnNames(); len(got) != 2 || got[0] != "key" || got[1] != "shared" {
				t.Fatalf("RightSemi schema = %v; want [key shared]", got)
			}
			got, err := joined.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if got.RowCount() != 0 {
				t.Fatalf("RightSemi emitted %d rows; want 0", got.RowCount())
			}
		})
	}
}
