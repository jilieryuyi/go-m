package runtime

import "testing"

func TestTableNestedJoinCompositeKeys(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"region", Value:TextValue("east")}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"region", Value:TextValue("west")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}, RecordField{Name:"zone", Value:TextValue("west")}, RecordField{Name:"value", Value:TextValue("matched")}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id", "region"}, []string{"key", "zone"}, "nested", JoinKindInner)
	if err != nil { t.Fatal(err) }
	if joined.RowCount() != 1 { t.Fatalf("composite join rows = %d", joined.RowCount()) }
	leftRegion, _ := joined.rows[0].Field("region")
	if leftRegion.String() != "\"west\"" { t.Fatalf("composite key matched region = %s", leftRegion) }
}

func TestJoinKindModuleConstants(t *testing.T) {
	value, err := evalWithStandardLibrary(t, "JoinKind.FullOuter")
	if err != nil { t.Fatal(err) }
	if value.String() != "3" { t.Fatalf("JoinKind.FullOuter = %s", value) }
}
