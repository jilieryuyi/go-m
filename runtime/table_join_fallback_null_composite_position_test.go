package runtime

import "testing"

// Composite keys containing a non-hashable value use semantic equality
// fallback. NULL must remain positional: {NULL, {1}} is not equal to
// {{1}, NULL}, and duplicate right-side keys must retain multiplicity.
func TestStreamJoinFallbackPreservesNullCompositeKeyPositions(t *testing.T) {
	left := joinTestTable(t,
		[]TableColumn{{Name: "keyA"}, {Name: "keyB"}, {Name: "left_tag"}},
		joinTestNumberRow(t,
			RecordField{Name: "keyA", Value: NullValue()},
			RecordField{Name: "keyB", Value: ListValue(NumberFromInt64(1))},
			RecordField{Name: "left_tag", Value: TextValue("null-first")}),
		joinTestNumberRow(t,
			RecordField{Name: "keyA", Value: ListValue(NumberFromInt64(1))},
			RecordField{Name: "keyB", Value: NullValue()},
			RecordField{Name: "left_tag", Value: TextValue("null-second")}),
	)
	right := joinTestTable(t,
		[]TableColumn{{Name: "otherA"}, {Name: "otherB"}, {Name: "right_tag"}},
		joinTestNumberRow(t,
			RecordField{Name: "otherA", Value: NullValue()},
			RecordField{Name: "otherB", Value: ListValue(NumberFromInt64(1))},
			RecordField{Name: "right_tag", Value: TextValue("first-match")}),
		joinTestNumberRow(t,
			RecordField{Name: "otherA", Value: ListValue(NumberFromInt64(1))},
			RecordField{Name: "otherB", Value: NullValue()},
			RecordField{Name: "right_tag", Value: TextValue("second-match")}),
		joinTestNumberRow(t,
			RecordField{Name: "otherA", Value: NullValue()},
			RecordField{Name: "otherB", Value: ListValue(NumberFromInt64(1))},
			RecordField{Name: "right_tag", Value: TextValue("first-duplicate")}),
	)

	joined, err := left.JoinLazy(right, []string{"keyA", "keyB"}, []string{"otherA", "otherB"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	got, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.RowCount() != 3 {
		t.Fatalf("fallback join rows=%d, want 3", got.RowCount())
	}
	want := []struct{ left, right string }{
		{"null-first", "first-match"},
		{"null-first", "first-duplicate"},
		{"null-second", "second-match"},
	}
	for i, row := range got.rows {
		leftValue, found, err := row.FieldWithContext("left_tag", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("row %d left tag: found=%v err=%v", i, found, err) }
		rightValue, found, err := row.FieldWithContext("right_tag", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("row %d right tag: found=%v err=%v", i, found, err) }
		leftText, _ := leftValue.Text()
		rightText, _ := rightValue.Text()
		if leftText != want[i].left || rightText != want[i].right {
			t.Fatalf("row %d=(%q,%q), want (%q,%q)", i, leftText, rightText, want[i].left, want[i].right)
		}
	}
}
