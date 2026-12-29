package runtime

import "testing"

// P10-698: RightSemi must deduplicate matches across probe rows while keeping
// build-side order when every key requires semantic (non-hash) comparison.
func TestStreamRightSemiSemanticFallbackDeduplicatesAndPreservesBuildOrder(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "other"}, {Name: "tag"}},
		joinTestNumberRow(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(2))}, RecordField{Name: "tag", Value: TextValue("R0")}),
		joinTestNumberRow(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(1))}, RecordField{Name: "tag", Value: TextValue("R1")}),
		joinTestNumberRow(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(2))}, RecordField{Name: "tag", Value: TextValue("R2")}),
		joinTestNumberRow(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(9))}, RecordField{Name: "tag", Value: TextValue("R3")}),
	)

	joined, err := left.JoinLazy(right, []string{"key"}, []string{"other"}, JoinKindRightSemi)
	if err != nil {
		t.Fatal(err)
	}
	got, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"R0", "R1", "R2"}
	if got.RowCount() != len(want) {
		t.Fatalf("RightSemi rows = %d, want %d", got.RowCount(), len(want))
	}
	for i, row := range got.rows {
		tag, found, fieldErr := row.FieldWithContext("tag", NewEvaluationContext())
		if fieldErr != nil || !found {
			t.Fatalf("row %d tag: found=%t err=%v", i, found, fieldErr)
		}
		value, _ := tag.Text()
		if value != want[i] {
			t.Fatalf("row %d tag = %q, want %q (build-side order)", i, value, want[i])
		}
	}
}
