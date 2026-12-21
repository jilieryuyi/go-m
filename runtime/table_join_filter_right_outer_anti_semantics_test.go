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


func TestSemiJoinFilterPreservesSelectedSideAndMultiplicity(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "left_tag", Value: TextValue("L0")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "left_tag", Value: TextValue("L1")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "right_tag", Value: TextValue("R0")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "right_tag", Value: TextValue("R1")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		kind       JoinKind
		field      string
		wantValues []string
		otherField string
	}{
		{name: "left semi", kind: JoinKindLeftSemi, field: "left_tag", wantValues: []string{"L0", "L1"}, otherField: "right_tag"},
		{name: "right semi", kind: JoinKindRightSemi, field: "right_tag", wantValues: []string{"R0", "R1"}, otherField: "left_tag"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil {
				t.Fatal(err)
			}
			keepSelectedSide := FunctionValue(&NativeFunction{
				Name:       "KeepSelectedSemiSide",
				Parameters: []NativeParameter{{Name: "row"}},
				Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
					value, found, fieldErr := args[0].FieldWithContext(test.field, context)
					if fieldErr != nil {
						return Value{}, fieldErr
					}
					if !found {
						return Value{}, ErrTypeMismatch
					}
					_, hasOtherSide, fieldErr := args[0].FieldWithContext(test.otherField, context)
					if fieldErr != nil {
						return Value{}, fieldErr
					}
					if hasOtherSide {
						return Value{}, ErrTypeMismatch
					}
					return LogicalValue(value.Kind() == KindText), nil
				},
			})
			rows := p10784FilterRows(t, joined, keepSelectedSide)
			if len(rows) != len(test.wantValues) {
				t.Fatalf("%s Join → Filter returned %d rows, want %d",
					test.name, len(rows), len(test.wantValues))
			}
			for i, row := range rows {
				value, found := row.Field(test.field)
				if !found {
					t.Fatalf("row %d is missing selected-side field %q", i, test.field)
				}
				got, ok := value.Text()
				if !ok || got != test.wantValues[i] {
					t.Fatalf("row %d %s = %q, want %q", i, test.field, got, test.wantValues[i])
				}
			}
		})
	}
}


func TestFullOuterJoinFilterMultiMatchDoesNotReemitRejectedMatches(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("matched-keep")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("matched-reject")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(2)},
			RecordField{Name: "label", Value: TextValue("unmatched-tail")},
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
		Name:       "KeepOneMatchAndUnmatchedTail",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			id, found, fieldErr := args[0].FieldWithContext("id", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			label, found, fieldErr := args[0].FieldWithContext("label", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			text, ok := label.Text()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue((id.Kind() != KindNull && text == "matched-keep") ||
				(id.Kind() == KindNull && text == "unmatched-tail")), nil
		},
	})
	rows := p10784FilterRows(t, joined, predicate)
	if len(rows) != 2 {
		t.Fatalf("FullOuter Join → Filter returned %d rows, want retained match and unmatched tail only", len(rows))
	}

	wantLabels := []string{"matched-keep", "unmatched-tail"}
	for i, row := range rows {
		label, found := row.Field("label")
		if !found {
			t.Fatalf("row %d is missing label", i)
		}
		got, ok := label.Text()
		if !ok || got != wantLabels[i] {
			t.Fatalf("row %d label = %q, want %q", i, got, wantLabels[i])
		}
	}
	id, found := rows[1].Field("id")
	if !found || id.Kind() != KindNull {
		t.Fatalf("second row must be the unmatched build-side tail, id=%v found=%t", id, found)
	}
}


func TestRightOuterJoinFilterMultiMatchDoesNotReemitMatchedBuildRow(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("probe-keep")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("probe-reject")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(1)},
			RecordField{Name: "detail", Value: TextValue("matched-build-row")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepFirstProbeOrUnmatchedBuild",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			id, found, fieldErr := args[0].FieldWithContext("id", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			label, found, fieldErr := args[0].FieldWithContext("label", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			text, ok := label.Text()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue(id.Kind() == KindNull || text == "probe-keep"), nil
		},
	})
	rows := p10784FilterRows(t, joined, predicate)
	if len(rows) != 1 {
		t.Fatalf("RightOuter Join → Filter returned %d rows, want only the retained matched row", len(rows))
	}
	label, found := rows[0].Field("label")
	if !found {
		t.Fatal("retained row is missing probe label")
	}
	if got, ok := label.Text(); !ok || got != "probe-keep" {
		t.Fatalf("retained label = %q, want probe-keep", got)
	}
	detail, found := rows[0].Field("detail")
	if !found {
		t.Fatal("retained row is missing build-side detail")
	}
	if got, ok := detail.Text(); !ok || got != "matched-build-row" {
		t.Fatalf("retained detail = %q, want matched-build-row", got)
	}
}
