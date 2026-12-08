package runtime

import "testing"

func p10783FilterRows(t *testing.T, table *Table, predicate Value) []Value {
	t.Helper()
	filtered, err := table.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	var rows []Value
	for {
		row, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("Next: %v", nextErr)
		}
		if !ok {
			return rows
		}
		rows = append(rows, row)
	}
}

func p10783KeepNullRightKey() Value {
	return FunctionValue(&NativeFunction{
		Name: "KeepRowsWithoutRightMatch",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			key, found, err := args[0].FieldWithContext("key", context)
			if err != nil {
				return Value{}, err
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue(key.Kind() == KindNull), nil
		},
	})
}

func TestInnerJoinFilterRejectionDoesNotCreateRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	// Reject every actual match. Inner Join has no unmatched tail to emit.
	rejectAll := FunctionValue(&NativeFunction{
		Name: "RejectEveryJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return LogicalValue(false), nil
		},
	})
	rows := p10783FilterRows(t, joined, rejectAll)
	if len(rows) != 0 {
		t.Fatalf("Inner Join → Filter returned %d rows after rejecting its only match, want 0", len(rows))
	}
}

func TestLeftOuterJoinFilterRejectionKeepsOnlyUnmatchedProbeRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("matched-build-row")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindLeftOuter)
	if err != nil {
		t.Fatal(err)
	}
	// Keep only the unmatched left row (the synthesized right side has null key).
	rows := p10783FilterRows(t, joined, p10783KeepNullRightKey())
	if len(rows) != 1 {
		t.Fatalf("LeftOuter Join → Filter returned %d rows, want only the unmatched probe row", len(rows))
	}
	id, idFound := rows[0].Field("id")
	key, keyFound := rows[0].Field("key")
	if !idFound || id.String() != "2" || !keyFound || key.Kind() != KindNull {
		t.Fatalf("unexpected retained row: id=%v/%t key=%v/%t", id, idFound, key, keyFound)
	}
}
