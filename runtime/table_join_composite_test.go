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
	value := evalWithStandardLibrary(t, "JoinKind.FullOuter")
	if value.String() != "3" { t.Fatalf("JoinKind.FullOuter = %s", value) }
}


func TestTableNestedJoinMixedScalarAndCompositeKeysKeepHashIndex(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key",Value:NumberFromInt64(1)},RecordField{Name:"tag",Value:TextValue("scalar")}),
		mustRecord(t, RecordField{Name:"key",Value:ListValue(NumberFromInt64(1))},RecordField{Name:"tag",Value:TextValue("composite")}),
		mustRecord(t, RecordField{Name:"key",Value:NumberFromInt64(2)},RecordField{Name:"tag",Value:TextValue("scalar-2")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"other",Value:NumberFromInt64(1)},RecordField{Name:"value",Value:TextValue("one")}),
		mustRecord(t, RecordField{Name:"other",Value:ListValue(NumberFromInt64(1))},RecordField{Name:"value",Value:TextValue("list-one")}),
		mustRecord(t, RecordField{Name:"other",Value:NumberFromInt64(2)},RecordField{Name:"value",Value:TextValue("two")}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.NestedJoin(NewEvaluationContext(),right,[]string{"key"},[]string{"other"},"nested",JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }
	if joined.RowCount()!=3 { t.Fatalf("joined rows=%d want 3",joined.RowCount()) }
	want:=[]string{"one","list-one","two"}
	for i,expected:=range want {
		nestedValue,found:=joined.rows[i].Field("nested")
		if !found { t.Fatalf("row %d missing nested table",i) }
		nested,ok:=nestedValue.Table()
		if !ok { t.Fatalf("row %d nested value is not a table",i) }
		if nested.RowCount()!=1 { t.Fatalf("row %d nested rows=%d want 1",i,nested.RowCount()) }
		value,_:=nested.rows[0].Field("value")
		got,_:=value.Text()
		if got!=expected { t.Fatalf("row %d nested value=%q want %q",i,got,expected) }
	}
}
