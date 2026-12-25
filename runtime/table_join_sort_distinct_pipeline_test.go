package runtime

import "testing"

func TestJoinSortDistinctPipelinePreservesStableOrderAndMultiplicity(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "departmentID", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("beta")}),
		mustRecord(t, RecordField{Name: "departmentID", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("alpha")}),
		mustRecord(t, RecordField{Name: "departmentID", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("beta")}),
		mustRecord(t, RecordField{Name: "departmentID", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("alpha")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.JoinLazy(right, []string{"departmentID"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	joinedRows, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("materialize join: %v", err) }
	if joinedRows.RowCount() != 4 { t.Fatalf("joined rows=%d, want 4", joinedRows.RowCount()) }

	sorted, err := joinedRows.SortBy(NewEvaluationContext(), []SortCriterion{
		{Column: "region"},
		{Column: "label"},
	}, Value{})
	if err != nil { t.Fatalf("SortBy: %v", err) }
	distinct, err := sorted.Distinct(NewEvaluationContext())
	if err != nil { t.Fatalf("Distinct: %v", err) }
	if distinct.RowCount() != 2 { t.Fatalf("distinct rows=%d, want 2", distinct.RowCount()) }

	got := make([]string, 0, distinct.RowCount())
	for _, row := range distinct.rows {
		region, ok := row.Field("region")
		if !ok { t.Fatal("row missing region") }
		label, ok := row.Field("label")
		if !ok { t.Fatal("row missing label") }
		regionText, regionOK := region.Text()\n\t\tlabelText, labelOK := label.Text()\n\t\tif !regionOK || !labelOK { t.Fatalf("unexpected non-text output: region=%v label=%v", region, label) }\n\t\tgot = append(got, regionText+"/"+labelText)
	}
	want := []string{"North/alpha", "South/beta"}
	if len(got) != len(want) { t.Fatalf("rows=%v, want %v", got, want) }
	for i := range want {
		if got[i] != want[i] { t.Fatalf("rows=%v, want %v", got, want) }
	}
}

func TestSortDistinctPipelineKeepsFirstRowAmongEqualSortKeys(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "rank", Value: NumberFromInt64(2)}, RecordField{Name: "id", Value: NumberFromInt64(10)}, RecordField{Name: "payload", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "rank", Value: NumberFromInt64(1)}, RecordField{Name: "id", Value: NumberFromInt64(20)}, RecordField{Name: "payload", Value: TextValue("other")}),
		mustRecord(t, RecordField{Name: "rank", Value: NumberFromInt64(2)}, RecordField{Name: "id", Value: NumberFromInt64(10)}, RecordField{Name: "payload", Value: TextValue("first")}),
	})
	if err != nil { t.Fatal(err) }
	sorted, err := source.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "rank"}}, Value{})
	if err != nil { t.Fatalf("SortBy: %v", err) }
	distinct, err := sorted.Distinct(NewEvaluationContext())
	if err != nil { t.Fatalf("Distinct: %v", err) }
	if distinct.RowCount() != 2 { t.Fatalf("rows=%d, want 2", distinct.RowCount()) }
	first, _ := distinct.rows[0].Field("id")
	second, _ := distinct.rows[1].Field("id")
	if first.String() != "20" || second.String() != "10" {
		t.Fatalf("stable sort/distinct order=%s,%s, want 20,10", first, second)
	}
}
