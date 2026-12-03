package runtime

import "testing"

func TestDistinctSortCompositionDoesNotLeakTemporaryWorkingSet(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("duplicate")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 1000, 1<<20)
	distinct, err := source.Distinct(ctx)
	if err != nil { t.Fatalf("Distinct: %v", err) }
	if distinct.RowCount() != 3 { t.Fatalf("Distinct rows=%d, want 3", distinct.RowCount()) }

	beforeFirstSort := ctx.BytesConsumed()
	first, err := distinct.SortBy(ctx, []SortCriterion{{Column: "id"}}, Value{})
	if err != nil { t.Fatalf("first SortBy: %v", err) }
	firstDelta := ctx.BytesConsumed() - beforeFirstSort
	if firstDelta <= 0 { t.Fatalf("first SortBy retained output charge=%d, want positive", firstDelta) }

	beforeSecondSort := ctx.BytesConsumed()
	second, err := first.SortBy(ctx, []SortCriterion{{Column: "id"}}, Value{})
	if err != nil { t.Fatalf("second SortBy: %v", err) }
	secondDelta := ctx.BytesConsumed() - beforeSecondSort
	if secondDelta != firstDelta {
		t.Fatalf("repeated SortBy retained charge=%d, first=%d; temporary working set may have leaked", secondDelta, firstDelta)
	}
	if second.RowCount() != 3 { t.Fatalf("sorted rows=%d, want 3", second.RowCount()) }
	for i, want := range []string{"1", "2", "3"} {
		value, found := second.rows[i].Field("id")
		if !found || value.String() != want { t.Fatalf("row %d id=%v found=%v, want %s", i, value, found, want) }
	}
}
