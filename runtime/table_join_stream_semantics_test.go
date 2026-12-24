package runtime

import "testing"

func joinTestTable(t *testing.T, columns []TableColumn, rows ...Value) *Table {
	t.Helper()
	table, err := NewTable(columns, rows)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func joinTestNumberRow(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	row, err := RecordValue(fields...)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestStreamJoinAllKindsPreserveMultiplicityAndOrder(t *testing.T) {
	left := joinTestTable(t,
		[]TableColumn{{Name: "id"}, {Name: "left_tag"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "left_tag", Value: TextValue("L0")}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "left_tag", Value: TextValue("L1")}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "left_tag", Value: TextValue("L2")}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "left_tag", Value: TextValue("L3")}),
	)
	right := joinTestTable(t,
		[]TableColumn{{Name: "key"}, {Name: "right_tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "right_tag", Value: TextValue("R0")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "right_tag", Value: TextValue("R1")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "right_tag", Value: TextValue("R2")}),
	)

	tests := []struct {
		name string
		kind JoinKind
		wantRows int
		wantLeftTags []string
		wantRightTags []string
	}{
		{"inner", JoinKindInner, 4, []string{"L0", "L0", "L2", "L2"}, []string{"R0", "R2", "R0", "R2"}},
		{"left outer", JoinKindLeftOuter, 6, []string{"L0", "L0", "L1", "L2", "L2", "L3"}, []string{"R0", "R2", "", "R0", "R2", ""}},
		{"right outer", JoinKindRightOuter, 5, []string{"L0", "L0", "L2", "L2", ""}, []string{"R0", "R2", "R0", "R2", "R1"}},
		{"full outer", JoinKindFullOuter, 7, []string{"L0", "L0", "L1", "L2", "L2", "L3", ""}, []string{"R0", "R2", "", "R0", "R2", "", "R1"}},
		{"left anti", JoinKindLeftAnti, 2, []string{"L1", "L3"}, []string{"", ""}},
		{"right anti", JoinKindRightAnti, 1, []string{""}, []string{"R1"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil {
				t.Fatal(err)
			}
			got, err := joined.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if got.RowCount() != test.wantRows {
				t.Fatalf("rows = %d; want %d", got.RowCount(), test.wantRows)
			}
			for i, row := range got.rows {
				gotLeft, gotRight := "", ""
				if test.kind != JoinKindRightAnti {
					leftTag, found, fieldErr := row.FieldWithContext("left_tag", NewEvaluationContext())
					if fieldErr != nil || !found {
						t.Fatalf("row %d left_tag: found=%v err=%v", i, found, fieldErr)
					}
					if leftTag.Kind() != KindNull {
						gotLeft, _ = leftTag.Text()
					}
				} else if _, found, fieldErr := row.FieldWithContext("left_tag", NewEvaluationContext()); fieldErr != nil || found {
					t.Fatalf("right anti row %d unexpectedly exposes left_tag: found=%v err=%v", i, found, fieldErr)
				}
				if test.kind != JoinKindLeftAnti {
					rightTag, found, fieldErr := row.FieldWithContext("right_tag", NewEvaluationContext())
					if fieldErr != nil || !found {
						t.Fatalf("row %d right_tag: found=%v err=%v", i, found, fieldErr)
					}
					if rightTag.Kind() != KindNull {
						gotRight, _ = rightTag.Text()
					}
				} else if _, found, fieldErr := row.FieldWithContext("right_tag", NewEvaluationContext()); fieldErr != nil || found {
					t.Fatalf("left anti row %d unexpectedly exposes right_tag: found=%v err=%v", i, found, fieldErr)
				}
				if gotLeft != test.wantLeftTags[i] || gotRight != test.wantRightTags[i] {
					t.Fatalf("row %d = (%q, %q); want (%q, %q)", i, gotLeft, gotRight, test.wantLeftTags[i], test.wantRightTags[i])
				}
			}
		})
	}
}

func TestStreamLeftSemiJoinStopsAtFirstMatchingCandidate(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "tag"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "tag", Value: TextValue("left")}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}, RecordField{Name: "tag", Value: TextValue("R0")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}, RecordField{Name: "tag", Value: TextValue("R1")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}, RecordField{Name: "tag", Value: TextValue("R2")}),
	)
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindLeftSemi)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := joined.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next = (ok=%v, err=%v), want one row", ok, err) }
	value, found, err := row.FieldWithContext("tag", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("left tag: found=%v err=%v", found, err) }
	if got, _ := value.Text(); got != "left" { t.Fatalf("left tag = %q, want left", got) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("second Next = (ok=%v, err=%v), want exhaustion", ok, err)
	}
	got := stats.Snapshot().Operators["Join"]
	if got.CandidatePairs != 1 || got.Matches != 1 {
		t.Fatalf("candidate/match counters = %d/%d, want 1/1; stats=%#v", got.CandidatePairs, got.Matches, got)
	}
}

func TestStreamJoinComplexKeysUseSemanticFallback(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "left_tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}, RecordField{Name: "left_tag", Value: TextValue("match")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(9))}, RecordField{Name: "left_tag", Value: TextValue("miss")}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "other_key"}, {Name: "right_tag"}},
		joinTestNumberRow(t, RecordField{Name: "other_key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}, RecordField{Name: "right_tag", Value: TextValue("same")}),
		joinTestNumberRow(t, RecordField{Name: "other_key", Value: ListValue(NumberFromInt64(3))}, RecordField{Name: "right_tag", Value: TextValue("different")}),
	)

	joined, err := left.JoinLazy(right, []string{"key"}, []string{"other_key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	got, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.RowCount() != 1 {
		t.Fatalf("rows = %d; want 1", got.RowCount())
	}
	tag, _ := got.rows[0].Field("right_tag")
	if value, _ := tag.Text(); value != "same" {
		t.Fatalf("right_tag = %q; want same", value)
	}
}


func TestStreamJoinPlanOwnsKeyColumnSlices(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "left_tag"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "left_tag", Value: TextValue("left")}))
	right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "right_tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}, RecordField{Name: "right_tag", Value: TextValue("right")}))

	leftKeys := []string{"id"}
	rightKeys := []string{"key"}
	joined, err := left.JoinLazy(right, leftKeys, rightKeys, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	// JoinLazy returns a deferred plan. Mutating caller-owned slices before
	// iterator construction must not change the columns used by that plan.
	leftKeys[0] = "left_tag"
	rightKeys[0] = "right_tag"
	if want := "kind=inner, leftKeys=[id], rightKeys=[key]"; joined.planDetails != want {
		t.Fatalf("join plan details = %q; want immutable key snapshot %q", joined.planDetails, want)
	}

	got, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.RowCount() != 1 {
		t.Fatalf("rows = %d; want 1", got.RowCount())
	}
	leftTag, found, err := got.rows[0].FieldWithContext("left_tag", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("left_tag: found=%v err=%v", found, err)
	}
	rightTag, found, err := got.rows[0].FieldWithContext("right_tag", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("right_tag: found=%v err=%v", found, err)
	}
	if value, _ := leftTag.Text(); value != "left" {
		t.Fatalf("left_tag = %q; want left", value)
	}
	if value, _ := rightTag.Text(); value != "right" {
		t.Fatalf("right_tag = %q; want right", value)
	}
}


func TestStreamJoinSemiKindsEmitEachMatchingSideOnce(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "left_tag"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "left_tag", Value: TextValue("L0")}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "left_tag", Value: TextValue("L1")}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "left_tag", Value: TextValue("L2")}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "right_tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "right_tag", Value: TextValue("R0")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "right_tag", Value: TextValue("R1")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "right_tag", Value: TextValue("R2")}),
	)

	for _, test := range []struct {
		name string
		kind JoinKind
		wantColumns []string
		wantValues []string
	}{
		{name: "left semi", kind: JoinKindLeftSemi, wantColumns: []string{"id", "left_tag"}, wantValues: []string{"L0", "L2"}},
		{name: "right semi", kind: JoinKindRightSemi, wantColumns: []string{"key", "right_tag"}, wantValues: []string{"R0", "R2"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil { t.Fatal(err) }
			if got := joined.ColumnNames(); len(got) != len(test.wantColumns) || got[0] != test.wantColumns[0] || got[1] != test.wantColumns[1] {
				t.Fatalf("columns = %v; want %v", got, test.wantColumns)
			}
			got, err := joined.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			if got.RowCount() != len(test.wantValues) { t.Fatalf("rows = %d; want %d", got.RowCount(), len(test.wantValues)) }
			column := "left_tag"
			if test.kind == JoinKindRightSemi { column = "right_tag" }
			for i, row := range got.rows {
				value, found, fieldErr := row.FieldWithContext(column, NewEvaluationContext())
				if fieldErr != nil || !found { t.Fatalf("row %d field %q: found=%v err=%v", i, column, found, fieldErr) }
				textValue, _ := value.Text()
				if textValue != test.wantValues[i] { t.Fatalf("row %d %s=%q; want %q", i, column, textValue, test.wantValues[i]) }
			}
		})
	}
}

func TestStreamJoinSemiKindsAllowOverlappingInputColumnNames(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "shared"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "shared", Value: TextValue("left")}))
	right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "shared"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "shared", Value: TextValue("right")}))

	for _, kind := range []JoinKind{JoinKindLeftSemi, JoinKindRightSemi} {
		if _, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, kind); err != nil {
			t.Fatalf("kind %v rejected irrelevant overlapping column: %v", kind, err)
		}
	}
}


func TestStreamJoinHashBucketSkipsRedundantSemanticComparison(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "tag"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(5)}, RecordField{Name: "tag", Value: TextValue("left")}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "right_tag"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(5)}, RecordField{Name: "right_tag", Value: TextValue("R0")}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(5)}, RecordField{Name: "right_tag", Value: TextValue("R1")}),
	)
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	stream, ok := unwrapValidatingTableIterator(iterator).(*streamJoinIterator)
	if !ok { t.Fatalf("iterator type=%T, want *streamJoinIterator", iterator) }
	ctx := NewEvaluationContext()
	first, ok, err := stream.Next(ctx)
	if err != nil || !ok { t.Fatalf("first Next=(ok=%t, err=%v)", ok, err) }
	if !stream.candidatesHashable { t.Fatal("hash bucket was not marked as exact scalar candidates") }
	second, ok, err := stream.Next(ctx)
	if err != nil || !ok { t.Fatalf("second Next=(ok=%t, err=%v)", ok, err) }
	for i, row := range []Value{first, second} {
		value, found, fieldErr := row.FieldWithContext("right_tag", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("row %d right_tag: found=%t err=%v", i, found, fieldErr) }
		got, _ := value.Text()
		want := []string{"R0", "R1"}[i]
		if got != want { t.Fatalf("row %d right tag=%q want %q", i, got, want) }
	}
	if _, ok, err := stream.Next(ctx); err != nil || ok { t.Fatalf("EOF=(ok=%t, err=%v)", ok, err) }
	if err := stream.Close(); err != nil { t.Fatal(err) }
}
