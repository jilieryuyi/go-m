package runtime

import "testing"

func TestChainedProjectionResolvesAgainstImmediateProjectedSchema(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "a", Value: NumberFromInt64(1)},
			RecordField{Name: "b", Value: NumberFromInt64(2)},
			RecordField{Name: "c", Value: NumberFromInt64(3)},
			RecordField{Name: "d", Value: NumberFromInt64(4)},
		),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"a"},{Name:"b"},{Name:"c"},{Name:"d"}}, func() (TableRowIterator,error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	first, err := source.SelectColumnsLazy([]string{"c", "a", "b"})
	if err != nil { t.Fatal(err) }
	second, err := first.SelectColumnsLazy([]string{"b", "c"})
	if err != nil { t.Fatal(err) }
	if second.projectionSource != source {
		t.Fatal("adjacent projections were not collapsed to the original source")
	}
	if got := second.projectionNames; len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Fatalf("collapsed projection names = %v, want [b c]", got)
	}
	if opens != 0 { t.Fatal("projection construction opened source") }
	it, err := second.Iterate()
	if err != nil { t.Fatal(err) }
	defer it.Close()
	row, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("Next: ok=%v err=%v", ok, err) }
	fields, hasFields := row.Fields()
	if !hasFields || len(fields) != 2 || fields[0].Name != "b" || fields[1].Name != "c" {
		t.Fatalf("output fields = %#v, want [b c]", fields)
	}
	if opens != 1 { t.Fatalf("source opened %d times, want 1", opens) }
}

func TestChainedProjectionRejectsColumnRemovedByPriorProjection(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"a"},{Name:"b"}}, []Value{
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(1)}, RecordField{Name:"b",Value:NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	first, err := source.SelectColumnsLazy([]string{"a"})
	if err != nil { t.Fatal(err) }
	if _, err := first.SelectColumnsLazy([]string{"b"}); err == nil {
		t.Fatal("expected a column removed by the previous projection to be rejected")
	}
}
