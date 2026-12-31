package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableSelectColumnsMissingFieldModes(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{`Table.ColumnNames(Table.SelectColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {"name", "id"}))`, `{"name", "id"}`},
		{`Table.ColumnNames(Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.Ignore))`, `{"id"}`},
		{`Table.ToRows(Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.UseNull))`, `{{null, 1}}`},
		{`Table.ColumnNames(Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing"}, MissingField.UseNull))`, `{"missing"}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableSelectColumnsMissingFieldIsLazyAndRepeatable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.SelectColumns(Table.FromRows({{1}, {2}}, {"id"}), {"missing", "id"}, MissingField.UseNull)`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("expected table, got %v", value.Kind())
	}
	if got := table.Plan().Operation; got != "SelectColumns" {
		t.Fatalf("plan operation = %q", got)
	}
	columns := table.Columns()
	if len(columns) != 2 || columns[0].Name != "missing" || columns[0].Type == nil || columns[0].Type.Kind != semantic.TypeAny || columns[0].TypeName != "any" || !columns[0].Optional {
		t.Fatalf("synthesized SelectColumns schema = %#v; want Optional any", columns)
	}
	for pass := 0; pass < 2; pass++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("pass %d rows = %d, want 2", pass, len(rows))
		}
		first, found := rows[0].Field("missing")
		if !found || first.Kind() != KindNull {
			t.Fatalf("pass %d synthesized value = %v, found=%v", pass, first, found)
		}
	}
}

func TestStandardLibraryTableSelectColumnsRejectsInvalidRequests(t *testing.T) {
	for _, source := range []string{
		`Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing"})`,
		`Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"id", "id"})`,
		`Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"id"}, 99)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestTableSelectAndRenamePreserveNestedNullableOptionalSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nestedRecord := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
		{Name: "rank", Type: number, Optional: true},
	}}
	nullableRecord := semantic.NullableType(nestedRecord)
	columns := []TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "profile", TypeName: nullableRecord.String(), Type: &nullableRecord, Optional: true},
	}
	row, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "profile", Value: NullValue()},
	)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable(columns, []Value{row})
	if err != nil {
		t.Fatalf("construct source table: %v", err)
	}

	selectedValue, err := tableSelectColumns([]Value{
		TableValue(source), ListValue(TextValue("profile"), TextValue("id")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("select columns: %v", err)
	}
	selected, ok := selectedValue.Table()
	if !ok {
		t.Fatalf("selected value kind = %v", selectedValue.Kind())
	}
	assertColumn := func(columns []TableColumn, index int, name, typeName string, optional bool) {
		t.Helper()
		if index >= len(columns) {
			t.Fatalf("missing schema column %d in %#v", index, columns)
		}
		column := columns[index]
		if column.Name != name || column.TypeName != typeName || column.Type == nil || column.Type.String() != typeName || column.Optional != optional {
			t.Fatalf("column %d = %#v; want name=%q type=%q optional=%t", index, column, name, typeName, optional)
		}
	}
	if got := selected.Columns(); len(got) != 2 {
		t.Fatalf("selected schema = %#v", got)
	} else {
		assertColumn(got, 0, "profile", nullableRecord.String(), true)
		assertColumn(got, 1, "id", "number", false)
	}

	renamedValue, err := tableRenameColumns([]Value{
		selectedValue,
		ListValue(ListValue(TextValue("profile"), TextValue("details"))),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("rename selected column: %v", err)
	}
	renamed, ok := renamedValue.Table()
	if !ok {
		t.Fatalf("renamed value kind = %v", renamedValue.Kind())
	}
	if got := renamed.Columns(); len(got) != 2 {
		t.Fatalf("renamed schema = %#v", got)
	} else {
		assertColumn(got, 0, "details", nullableRecord.String(), true)
		assertColumn(got, 1, "id", "number", false)
	}

	materialized, err := renamed.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize renamed projection: %v", err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("materialized row count = %d, want 1", materialized.RowCount())
	}
	value, found, err := materialized.rows[0].FieldWithContext("details", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("renamed nullable value = %v found=%t err=%v", value, found, err)
	}
}


func TestSelectColumnsRetriesPendingRowAcrossEvaluationContexts(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "label", Value: TextValue("seven")},
	)
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "label"}}, []Value{row})
	if err != nil { t.Fatal(err) }

	// SelectColumns reserves 48 bytes per output column at construction.
	// The first context can pay that schema charge and the iterator's 64-byte
	// working set, but not the 72-byte two-field output record reservation.
	first := NewEvaluationContextWithLimits(nil, 10, 96+64+71)
	selectedValue, err := tableSelectColumns([]Value{
		TableValue(source), ListValue(TextValue("id"), TextValue("label")),
	}, first)
	if err != nil { t.Fatalf("construct SelectColumns: %v", err) }
	selected, ok := selectedValue.Table()
	if !ok { t.Fatalf("result kind = %v, want table", selectedValue.Kind()) }

	iterator, err := selected.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient byte-limit failure", ok, err)
	}
	if got := first.BytesConsumed(); got != 96 {
		t.Fatalf("first context retained %d bytes after failed row; want schema-only 96 (working set must be released)", got)
	}
	retry := NewEvaluationContextWithLimits(nil, 10, 4096)
	got, ok, err := iterator.Next(retry)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%t, err=%v), want the pending row", ok, err) }
	for name, want := range map[string]string{"id": "7", "label": "\"seven\""} {
		value, found, fieldErr := got.FieldWithContext(name, retry)
	if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("retried field %q = %v found=%t err=%v; want %s", name, value, found, fieldErr, want)
		}
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("post-retry Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
}

func TestSelectRenameTransformCombinePreservesNullableOptionalSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nested := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
		{Name: "rank", Type: number, Optional: true},
	}}
	nullableNested := semantic.NullableType(nested)
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "profile", TypeName: nullableNested.String(), Type: &nullableNested, Optional: true},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "profile", Value: NullValue()}),
	})
	if err != nil { t.Fatal(err) }

	selectedValue, err := tableSelectColumns([]Value{TableValue(source), ListValue(TextValue("profile"), TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	renamedValue, err := tableRenameColumns([]Value{selectedValue, ListValue(ListValue(TextValue("profile"), TextValue("details")))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	renamed, _ := renamedValue.Table()
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) { return args[0], nil },
	})
	transformed, err := renamed.TransformColumnsLazy([]TableColumnTransform{
		{Column: "details", Function: identity, Type: &nullableNested},
	}, Value{})
	if err != nil { t.Fatal(err) }

	other, err := NewTable([]TableColumn{
		{Name: "details", TypeName: nullableNested.String(), Type: &nullableNested, Optional: true},
		{Name: "id", TypeName: "number", Type: &number},
	}, []Value{
		mustRecord(t, RecordField{Name: "details", Value: NullValue()}, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	combinedValue, err := tableCombine([]Value{ListValue(TableValue(transformed), TableValue(other))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, ok := combinedValue.Table()
	if !ok { t.Fatalf("combined kind = %v, want table", combinedValue.Kind()) }
	columns := combined.Columns()
	if len(columns) != 2 { t.Fatalf("combined columns = %#v", columns) }
	if columns[0].Name != "details" || columns[0].Type == nil || columns[0].Type.String() != nullableNested.String() ||
		columns[0].TypeName != nullableNested.String() || !columns[0].Optional {
		t.Fatalf("details schema after Select/Rename/Transform/Combine = %#v", columns[0])
	}
	if columns[1].Name != "id" || columns[1].Type == nil || columns[1].Type.String() != "number" ||
		columns[1].TypeName != "number" || columns[1].Optional {
		t.Fatalf("id schema after pipeline = %#v", columns[1])
	}
	materialized, err := combined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 2 { t.Fatalf("combined row count = %d, want 2", materialized.RowCount()) }
	for index := 0; index < materialized.RowCount(); index++ {
		value, found, fieldErr := materialized.rows[index].FieldWithContext("details", NewEvaluationContext())
		if fieldErr != nil || !found || value.Kind() != KindNull {
			t.Fatalf("row %d details = %v found=%t err=%v; want null", index, value, found, fieldErr)
		}
	}
}


func TestLazySelectColumnsRejectsZeroColumnsOnlyWhenRowsExist(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	opens := 0
	lazy, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		opens++
		return source.Iterate()
	})
	if err != nil {
		t.Fatal(err)
	}

	selected, err := lazy.SelectColumnsWithContext(NewEvaluationContext(), nil)
	if err != nil {
		t.Fatalf("construct lazy zero-column projection: %v", err)
	}
	if opens != 0 {
		t.Fatalf("source opened during projection construction %d times; want 0", opens)
	}

	iterator, err := selected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); err == nil || ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want zero-column projection error", ok, err)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times; want exactly once", opens)
	}

	empty, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	emptyLazy, err := NewLazyTable(empty.Columns(), func() (TableRowIterator, error) {
		return empty.Iterate()
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyProjection, err := emptyLazy.SelectColumnsWithContext(NewEvaluationContext(), nil)
	if err != nil {
		t.Fatalf("zero-column projection of lazy empty table: %v", err)
	}
	materialized, err := emptyProjection.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize lazy empty zero-column projection: %v", err)
	}
	if materialized.RowCount() != 0 || len(materialized.Columns()) != 0 {
		t.Fatalf("empty projection schema/rows = %d/%d; want 0/0", len(materialized.Columns()), materialized.RowCount())
	}
}


func TestLazyRenameColumnsKeepsInputLazyAndRepeatable(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "legacy", TypeName: "number", Type: &number, Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "legacy", Value: NumberFromInt64(70)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	opens := 0
	lazy, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		opens++
		return source.Iterate()
	})
	if err != nil {
		t.Fatal(err)
	}

	renamed, err := lazy.RenameColumnsWithContext(NewEvaluationContext(), [][2]string{{"legacy", "current"}})
	if err != nil {
		t.Fatalf("rename lazy table: %v", err)
	}
	if opens != 0 {
		t.Fatalf("source opened during rename construction %d times; want 0", opens)
	}
	if renamed.Plan().Operation != "RenameColumns" {
		t.Fatalf("plan operation = %q; want RenameColumns", renamed.Plan().Operation)
	}
	columns := renamed.Columns()
	if len(columns) != 2 || columns[1].Name != "current" || columns[1].Type == nil ||
		columns[1].Type.String() != "number" || !columns[1].Optional {
		t.Fatalf("renamed schema = %#v; want current:number optional", columns)
	}

	for pass := 0; pass < 2; pass++ {
		iterator, err := renamed.Iterate()
		if err != nil {
			t.Fatalf("pass %d open iterator: %v", pass, err)
		}
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil || !ok {
			_ = iterator.Close()
			t.Fatalf("pass %d first row = (ok=%t, err=%v)", pass, ok, err)
		}
		for name, want := range map[string]string{"id": "7", "current": "70"} {
			value, found, fieldErr := row.FieldWithContext(name, NewEvaluationContext())
			if fieldErr != nil || !found || value.String() != want {
				_ = iterator.Close()
				t.Fatalf("pass %d field %q = %v found=%t err=%v; want %s", pass, name, value, found, fieldErr, want)
			}
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			_ = iterator.Close()
			t.Fatalf("pass %d exhaustion = (ok=%t, err=%v)", pass, ok, err)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("pass %d close: %v", pass, err)
		}
	}
	if opens != 2 {
		t.Fatalf("source opened %d times after two traversals; want 2", opens)
	}
}


func TestLazyRenameColumnsRetriesPendingRowAfterByteBudgetFailure(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "legacy", Value: TextValue("seven")},
	)
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "legacy"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	lazy, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return source.Iterate()
	})
	if err != nil {
		t.Fatal(err)
	}

	// Two schema slots cost 96 bytes; the transform wrapper needs 64 bytes
	// temporarily, leaving too little for the rebuilt two-field record.
	first := NewEvaluationContextWithLimits(nil, 10, 96+64+71)
	renamed, err := lazy.RenameColumnsWithContext(first, [][2]string{{"legacy", "current"}})
	if err != nil {
		t.Fatalf("construct RenameColumns: %v", err)
	}
	iterator, err := renamed.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient byte-limit failure", ok, err)
	}
	outer, outerOK := iterator.(*validatingTableIterator)
	if !outerOK {
		t.Fatalf("RenameColumns iterator = %T, want validatingTableIterator", iterator)
	}
	{
		transform, transformOK := outer.inner.(*transformTableIterator)
		if !transformOK {
			t.Fatalf("RenameColumns inner iterator = %T, want transformTableIterator", outer.inner)
		}
		source, sourceOK := transform.inner.(*validatingTableIterator)
		if !sourceOK {
			t.Fatalf("RenameColumns source iterator = %T, want validatingTableIterator", transform.inner)
		}
		if !source.hasPendingRow || source.pendingRowNormalized {
			t.Fatalf("source retry checkpoint = (pending=%t normalized=%t), want retained raw pending row", source.hasPendingRow, source.pendingRowNormalized)
		}
		if source.pendingRowReservation != nil {
			t.Fatalf("raw pending source retained row reservation %d bytes, want no normalized-row reservation", source.pendingRowReservation.Bytes())
		}
		if source.indexReservation != nil || source.columnIndexes != nil {
			t.Fatalf("raw pending source retained schema cache: reservationPresent=%t indexes=%v, want both released", source.indexReservation != nil, source.columnIndexes)
		}
	}
	if got := first.BytesConsumed(); got != 96 {
		reservationSize := func(token *retainedByteReservation) int64 {
			if token == nil { return 0 }
			return token.Bytes()
		}
		outer, outerOK := iterator.(*validatingTableIterator)
		var outerIndex, outerPending, transformWorking, sourceIndex, sourcePublished int64
		var nestedIndex, nestedPending, nestedPublished int64
		var transformOwned, sourcePending bool
		var inspect func(TableRowIterator)
		inspect = func(current TableRowIterator) {
			switch nested := current.(type) {
			case *validatingTableIterator:
				nestedIndex += reservationSize(nested.indexReservation)
				nestedPending += reservationSize(nested.pendingRowReservation)
				nestedPublished += reservationSize(nested.publishedRowReservation)
				inspect(nested.inner)
			case *transformTableIterator:
				transformOwned = transformOwned || nested.pendingSourceRowOwned
				if nested.workingSet != nil { transformWorking += reservationSize(nested.workingSet.reservation) }
				inspect(nested.inner)
			case *deferredTableIterator:
				inspect(nested.inner)
			}
		}
		if outerOK {
			outerIndex = reservationSize(outer.indexReservation)
			outerPending = reservationSize(outer.pendingRowReservation)
			if transform, ok := outer.inner.(*transformTableIterator); ok {
				if source, ok := transform.inner.(*validatingTableIterator); ok {
					sourceIndex = reservationSize(source.indexReservation)
					sourcePublished = reservationSize(source.publishedRowReservation)
					sourcePending = source.hasPendingRow
				}
			}
			inspect(outer)
		}
		t.Fatalf("first context retained %d bytes after failed rename row; want schema-only 96 (outer=%t outerIndex=%d outerPending=%d transformWorking=%d transformOwnsSource=%t sourceIndex=%d sourcePublished=%d sourcePending=%t subtree-index=%d subtree-pending=%d subtree-published=%d)",
			got, outerOK, outerIndex, outerPending, transformWorking, transformOwned, sourceIndex, sourcePublished, sourcePending,
			nestedIndex, nestedPending, nestedPublished)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 4096)
	got, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want pending renamed row", ok, err)
	}
	value, found, fieldErr := got.FieldWithContext("current", retry)
	if fieldErr != nil || !found || value.String() != TextValue("seven").String() {
		t.Fatalf("retried renamed field = %v found=%t err=%v; want seven", value, found, fieldErr)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("post-retry Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
}
