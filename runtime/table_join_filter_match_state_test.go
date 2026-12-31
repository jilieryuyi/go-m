package runtime

import "testing"

// A downstream Filter must not change the Join's match bookkeeping. In a
// FullOuter pipeline, a matched build row rejected by Filter must not be
// emitted again as an unmatched right-tail row.
func TestFullOuterJoinFilterRejectionDoesNotReemitMatchedBuildRow(t *testing.T) {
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

	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindFullOuter)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepOnlyUnmatchedRightTail",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			id, found, fieldErr := args[0].FieldWithContext("id", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			// Keep only synthesized right-tail rows, whose left id is null.
			return LogicalValue(id.Kind() == KindNull), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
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
			break
		}
		rows = append(rows, row)
	}
	if len(rows) != 1 {
		t.Fatalf("filtered FullOuter rows=%d, want only the unmatched right row; rows=%#v", len(rows), rows)
	}
	id, idFound := rows[0].Field("id")
	key, keyFound := rows[0].Field("key")
	label, labelFound := rows[0].Field("label")
	if !idFound || id.Kind() != KindNull || !keyFound || key.String() != "2" ||
		!labelFound || label.String() != `"unmatched-build-row"` {
		t.Fatalf("unexpected retained right-tail row: id=%v/%t key=%v/%t label=%v/%t",
			id, idFound, key, keyFound, label, labelFound)
	}
}
