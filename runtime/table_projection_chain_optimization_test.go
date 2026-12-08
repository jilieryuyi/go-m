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


func TestChainedRenamesExecuteFromOriginalSourceWithoutIntermediateIterators(t *testing.T) {
	sourceOpens, firstRenameOpens := 0, 0
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["id"]++
			return NumberFromInt64(5), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["payload"]++
			return TextValue("composed"), nil
		})},
		{Name: "unused", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["unused"]++
			return TextValue("ignored"), nil
		})},
	})
	source, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "unused"}},
		func() (TableRowIterator, error) {
			sourceOpens++
			return &sliceTableIterator{rows: []Value{row}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	first, err := source.RenameColumnsLazy([][2]string{{"payload", "body"}})
	if err != nil {
		t.Fatal(err)
	}
	// Wrap the first rename in a second lazy table so opening it is observable.
	intermediate, err := NewLazyTable(first.Columns(), func() (TableRowIterator, error) {
		firstRenameOpens++
		return first.Iterate()
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := intermediate.RenameColumnsLazy([][2]string{{"body", "content"}})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := second.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	ctx := NewEvaluationContext()
	out, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v), want row", ok, err)
	}
	if sourceOpens != 1 || firstRenameOpens != 0 {
		t.Fatalf("iterator opens source=%d intermediate=%d, want 1 and 0", sourceOpens, firstRenameOpens)
	}
	if calls["id"] != 0 || calls["payload"] != 0 || calls["unused"] != 0 {
		t.Fatalf("rename chain forced fields: %v", calls)
	}
	value, found, err := out.FieldWithContext("content", ctx)
	if err != nil || !found || value.String() != "\"composed\"" {
		t.Fatalf("content = (%v, %v, %v), want composed", value, found, err)
	}
	if calls["payload"] != 1 || calls["id"] != 0 || calls["unused"] != 0 {
		t.Fatalf("field calls after content read = %v, want only payload=1", calls)
	}
}
