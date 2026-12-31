package runtime

import "testing"

func TestLazyProjectionRemovalAndRenameCompose(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("one")}, RecordField{Name: "drop", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "name", Value: TextValue("two")}, RecordField{Name: "drop", Value: LogicalValue(false)}),
	}
	sourceOpens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}, {Name: "drop"}}, func() (TableRowIterator, error) {
		sourceOpens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.RemoveColumnsLazy([]string{"drop"})
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := projected.RenameColumnsLazy([][2]string{{"id", "key"}, {"name", "label"}})
	if err != nil {
		t.Fatal(err)
	}
	selected, err := renamed.SelectColumnsLazy([]string{"label", "key"})
	if err != nil {
		t.Fatal(err)
	}
	if sourceOpens != 0 {
		t.Fatal("lazy projection opened source before consumption")
	}
	it, err := selected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	first, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first row: ok=%v err=%v", ok, err)
	}
	label, _ := first.Field("label")
	key, _ := first.Field("key")
	if label.String() != `"one"` || key.String() != "1" {
		t.Fatalf("projected row=%v", first)
	}
	if sourceOpens != 1 {
		t.Fatalf("source opens=%d", sourceOpens)
	}
	if err := it.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLazyProjectionRejectsInvalidColumns(t *testing.T) {
	source, _ := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) { return &sliceTableIterator{}, nil })
	if _, err := source.SelectColumnsLazy([]string{"missing"}); err == nil {
		t.Fatal("expected unknown projection column error")
	}
	if _, err := source.SelectColumnsLazy([]string{"id", "id"}); err == nil {
		t.Fatal("expected duplicate projection column error")
	}
	if _, err := source.RemoveColumnsLazy([]string{"id", "name"}); err == nil {
		t.Fatal("expected all-columns removal error")
	}
	if _, err := source.RenameColumnsLazy([][2]string{{"id", "name"}}); err == nil {
		t.Fatal("expected rename collision error")
	}
}

func TestLazyProjectionThenFilterUsesCombinedPipeline(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "secret", Value: TextValue("hidden")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "secret", Value: TextValue("hidden")}),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "secret"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{Name: "OnlySecond", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		if _, found := args[0].Field("secret"); found {
			t.Fatal("predicate observed a column removed by projection")
		}
		id, _ := args[0].Field("id")
		return LogicalValue(id.String() == "2"), nil
	}})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	secondPredicate := FunctionValue(&NativeFunction{Name: "KeepAll", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		if _, found := args[0].Field("secret"); found {
			t.Fatal("second predicate observed a column removed by projection")
		}
		return LogicalValue(true), nil
	}})
	filtered, err = filtered.SelectRowsLazy(secondPredicate)
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 {
		t.Fatal("combined plan opened source eagerly")
	}
	it, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer it.Close()
	row, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next: ok=%v err=%v", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "2" {
		t.Fatalf("result id=%s", id)
	}
	if opens != 1 {
		t.Fatalf("source opens=%d, want 1", opens)
	}
}

func TestFilterThenProjectUsesFusedIterator(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(false)}, RecordField{Name: "label", Value: TextValue("skip")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "label", Value: TextValue("keep")}),
	}
	source, err := TableFromRecords(rows)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{Name: "KeepRows", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		value, ok := args[0].Field("keep")
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		return value, nil
	}})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "label"})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := projected.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next ok=%v err=%v", ok, err)
	}
	if _, found := row.Field("keep"); found {
		t.Fatal("projection retained filtered-away column")
	}
	if _, ok, err = iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF ok=%v err=%v", ok, err)
	}
	got := stats.Snapshot().Operators
	if got["Filter"].RowsIn != 2 || got["Filter"].RowsOut != 1 || got["Filter"].RowsRejected != 1 {
		t.Fatalf("filter stats=%#v", got["Filter"])
	}
	if got["Project"].RowsIn != 1 || got["Project"].RowsOut != 1 {
		t.Fatalf("project stats=%#v", got["Project"])
	}
}

func TestLazyRenamePreservesUnforcedFieldThunks(t *testing.T) {
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["id"]++
			return NumberFromInt64(41), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["payload"]++
			return TextValue("deferred"), nil
		})},
	})
	source, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "payload"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{row}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := source.RenameColumnsLazy([][2]string{{"payload", "body"}})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := renamed.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	ctx := NewEvaluationContext()
	projected, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v), want row", ok, err)
	}
	if calls["id"] != 0 || calls["payload"] != 0 {
		t.Fatalf("rename forced source fields: calls=%v, want no field evaluation", calls)
	}

	body, found, err := projected.FieldWithContext("body", ctx)
	if err != nil || !found || body.String() != "\"deferred\"" {
		t.Fatalf("renamed body = (%v, %v, %v), want deferred", body, found, err)
	}
	if calls["payload"] != 1 || calls["id"] != 0 {
		t.Fatalf("field calls after reading body = %v, want payload=1 id=0", calls)
	}

	id, found, err := projected.FieldWithContext("id", ctx)
	if err != nil || !found || id.String() != "41" {
		t.Fatalf("identity field = (%v, %v, %v), want 41", id, found, err)
	}
	if calls["id"] != 1 || calls["payload"] != 1 {
		t.Fatalf("final field calls = %v, want id=1 payload=1", calls)
	}
}

func TestLazyProjectionPreservesSelectedFieldThunks(t *testing.T) {
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["id"]++
			return NumberFromInt64(12), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["payload"]++
			return TextValue("projected"), nil
		})},
		{Name: "discarded", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls["discarded"]++
			return TextValue("must not run"), nil
		})},
	})
	source, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "discarded"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{row}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"payload"})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	ctx := NewEvaluationContext()
	out, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v), want row", ok, err)
	}
	if calls["id"] != 0 || calls["payload"] != 0 || calls["discarded"] != 0 {
		t.Fatalf("projection forced fields while constructing output: %v", calls)
	}
	if count, valid := out.RecordFieldCount(); !valid || count != 1 {
		t.Fatalf("projected field count = (%d, %v), want (1, true)", count, valid)
	}
	value, found, err := out.FieldWithContext("payload", ctx)
	if err != nil || !found || value.String() != "\"projected\"" {
		t.Fatalf("projected payload = (%v, %v, %v), want projected", value, found, err)
	}
	if calls["payload"] != 1 || calls["id"] != 0 || calls["discarded"] != 0 {
		t.Fatalf("field calls after reading projection = %v, want payload=1 only", calls)
	}
}

func TestTableOptionalFieldFlagsReflectSchema(t *testing.T) {
	columns := []TableColumn{
		{Name: "required"},
		{Name: "optional", Optional: true},
		{Name: "alsoRequired", Optional: false},
	}
	got := tableOptionalFieldFlags(columns)
	want := []bool{false, true, false}
	if len(got) != len(want) {
		t.Fatalf("optional flags length = %d, want %d", len(got), len(want))
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("optional flags = %v, want %v", got, want)
		}
	}
}
