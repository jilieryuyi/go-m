package runtime

import "testing"

func p10784FilterRows(t *testing.T, table *Table, predicate Value) []Value {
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

func p10784KeepNullLeftKey() Value {
	return FunctionValue(&NativeFunction{
		Name:       "KeepRowsWithoutLeftMatch",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			key, found, err := args[0].FieldWithContext("id", context)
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

func TestRightOuterJoinFilterRejectionKeepsOnlyUnmatchedBuildRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("matched-build-row")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(2)},
			RecordField{Name: "label", Value: TextValue("unmatched-build-row")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil {
		t.Fatal(err)
	}
	// Reject the matched row and retain only the synthesized right-side row.
	rows := p10784FilterRows(t, joined, p10784KeepNullLeftKey())
	if len(rows) != 1 {
		t.Fatalf("RightOuter Join → Filter returned %d rows, want only the unmatched build row", len(rows))
	}
	id, idFound := rows[0].Field("id")
	key, keyFound := rows[0].Field("key")
	label, labelFound := rows[0].Field("label")
	if !idFound || id.Kind() != KindNull || !keyFound || key.String() != "2" ||
		!labelFound || label.String() != `"unmatched-build-row"` {
		t.Fatalf("unexpected retained row: id=%v/%t key=%v/%t label=%v/%t",
			id, idFound, key, keyFound, label, labelFound)
	}
}

func TestAntiJoinFilterRejectionDoesNotSynthesizeRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	rejectAll := FunctionValue(&NativeFunction{
		Name:       "RejectEveryAntiJoinRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return LogicalValue(false), nil
		},
	})

	for _, test := range []struct {
		name string
		kind JoinKind
	}{
		{name: "left anti", kind: JoinKindLeftAnti},
		{name: "right anti", kind: JoinKindRightAnti},
	} {
		t.Run(test.name, func(t *testing.T) {
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil {
				t.Fatal(err)
			}
			rows := p10784FilterRows(t, joined, rejectAll)
			if len(rows) != 0 {
				t.Fatalf("%s Join → Filter returned %d rows after rejecting every anti row, want 0",
					test.name, len(rows))
			}
		})
	}
}
