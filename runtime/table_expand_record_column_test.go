package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableExpandRecordColumn(t *testing.T) {
	source := `Table.ToRows(Table.ExpandRecordColumn(Table.FromRecords({[id=1, info=[name="Ada", age=30]], [id=2, info=null]}), "info", {"name", "age"}, {"person", "years"}))`
	got := evalToString(t, source)
	want := `{{1, "Ada", 30}, {2, null, null}}`
	if got != want {
		t.Fatalf("Table.ExpandRecordColumn = %s, want %s", got, want)
	}
}

func TestTableExpandRecordColumnIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	nested, err := RecordValue(RecordField{Name: "label", Value: TextValue("one")})
	if err != nil {
		t.Fatal(err)
	}
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "data", Value: nested})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}, {Name: "data", TypeName: "record"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandRecordColumn([]Value{TableValue(source), TextValue("data"), ListValue(TextValue("label")), ListValue(TextValue("description"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatal("result is not a table")
	}
	if opens != 0 {
		t.Fatalf("source opened during planning: %d", opens)
	}
	if table.Plan().Operation != "ExpandRecordColumn" {
		t.Fatalf("plan = %q", table.Plan().Operation)
	}
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil {
			t.Fatalf("pass %d: %v", pass, readErr)
		}
		if got := materialized.Rows()[0].String(); got != `[id = 1, description = "one"]` {
			t.Fatalf("pass %d row = %s", pass, got)
		}
	}
	if opens != 2 {
		t.Fatalf("source opens = %d, want 2", opens)
	}
}

func TestTableExpandRecordColumnRejectsInvalidArguments(t *testing.T) {
	nested, err := RecordValue(RecordField{Name: "x", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "data", Value: nested})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "data"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	tests := [][]Value{
		{TableValue(table), TextValue("missing"), ListValue(TextValue("x"))},
		{TableValue(table), TextValue("data"), ListValue()},
		{TableValue(table), TextValue("data"), ListValue(TextValue("x"), TextValue("x"))},
		{TableValue(table), TextValue("data"), ListValue(TextValue("x")), ListValue(TextValue("a"), TextValue("b"))},
		{TableValue(table), TextValue("data"), ListValue(TextValue("x")), ListValue(TextValue("id"))},
	}
	for _, args := range tests {
		if _, err := tableExpandRecordColumn(args, NewEvaluationContext()); err == nil {
			t.Errorf("args %v: expected validation error", args)
		}
	}
}

func TestTableExpandRecordColumnPreservesNestedFieldTypes(t *testing.T) {
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		{Name: "age", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}},
	}}
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "profile", TypeName: recordType.String(), Type: &recordType},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandRecordColumn([]Value{TableValue(table), TextValue("profile"), ListValue(TextValue("name"), TextValue("age"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	columns := expanded.Columns()
	if len(columns) != 3 {
		t.Fatalf("columns = %#v", columns)
	}
	for i, want := range []string{"text", "number"} {
		if columns[i+1].Type == nil || columns[i+1].Type.String() != want {
			t.Errorf("column %q type = %#v, want %s", columns[i+1].Name, columns[i+1].Type, want)
		}
	}
}

func TestTableExpandRecordColumnPreservesOptionalAndOuterNullable(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "required", Type: textType},
		{Name: "optional", Type: numberType, Optional: true},
	}}
	nullableRecord := semantic.Type{Kind: semantic.TypeNullable, Item: &recordType}
	table, err := NewTable([]TableColumn{
		{Name: "payload", TypeName: nullableRecord.String(), Type: &nullableRecord},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandRecordColumn([]Value{
		TableValue(table), TextValue("payload"),
		ListValue(TextValue("required"), TextValue("optional")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	columns := expanded.Columns()
	if len(columns) != 2 {
		t.Fatalf("columns = %#v", columns)
	}
	if columns[0].Type == nil || columns[0].Type.String() != "text?" || columns[0].Optional {
		t.Errorf("required nullable field schema = %#v", columns[0])
	}
	if columns[1].Type == nil || columns[1].Type.String() != "number?" || !columns[1].Optional {
		t.Errorf("optional nullable field schema = %#v", columns[1])
	}
}

func TestTableExpandRecordColumnUnknownNestedSchemaUsesAny(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "payload", TypeName: "record"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandRecordColumn([]Value{
		TableValue(table), TextValue("payload"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	column := expanded.Columns()[0]
	if column.Type == nil || column.Type.Kind != semantic.TypeAny || column.TypeName != "any" {
		t.Fatalf("unknown nested schema should widen to any: %#v", column)
	}
}

func TestExpandRecordColumnRollsBackPerRowWorkingSetAfterTransientFieldFailure(t *testing.T) {
	fieldCalls := 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "name", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TextValue("ready"), nil
		})},
	})
	outerRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
		{Name: "data", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return nested, nil })},
	})
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "data"}}, []Value{outerRow})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("data"), ListValue(TextValue("name")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient field budget error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed row=%d, want 0", got)
	}
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err)
	}
	value, found, err := row.FieldWithContext("name", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded field found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "ready" {
		t.Fatalf("expanded field=%q, want ready", got)
	}
	// The validating iterator retains a reusable 64-byte-per-column
	// schema index; ExpandRecord's temporary working set must be released.
	if got, want := ctx.BytesConsumed(), int64(len(result.Columns())*64); got != want {
		t.Fatalf("bytes after successful row=%d, want only validator schema index %d", got, want)
	}
	if fieldCalls != 2 {
		t.Fatalf("nested field evaluations=%d, want 2", fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after ExpandRecord iterator Close=%d, want 0", got)
	}
}

func TestExpandRecordColumnLineageRetainsNestedFieldPath(t *testing.T) {
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		{Name: "age", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}},
	}}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "profile", TypeName: recordType.String(), Type: &recordType},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("profile"),
		ListValue(TextValue("name"), TextValue("age")),
		ListValue(TextValue("person_name"), TextValue("person_age")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := value.Table()
	if !ok {
		t.Fatal("ExpandRecordColumn did not return a table")
	}
	lineage := expanded.Plan().ColumnLineage
	if len(lineage) != 3 {
		t.Fatalf("lineage = %#v", lineage)
	}
	if lineage[0].OutputName != "id" || lineage[0].SourceName != "id" {
		t.Fatalf("pass-through lineage = %#v", lineage[0])
	}
	for i, want := range []struct{ name, field string }{
		{"person_name", "name"}, {"person_age", "age"},
	} {
		got := lineage[i+1]
		if got.OutputName != want.name || got.SourceName != "profile" ||
			len(got.SourcePath) != 1 || got.SourcePath[0] != want.field {
			t.Fatalf("nested lineage[%d] = %#v, want output=%q source=profile path=%q", i, got, want.name, want.field)
		}
		graph, graphErr := expanded.TraceColumnLineageGraph(want.name)
		if graphErr != nil {
			t.Fatalf("trace %q: %v", want.name, graphErr)
		}
		foundPath := false
		for _, node := range graph.Nodes {
			if node.Column == "person_name" || node.Column == "person_age" {
				foundPath = len(node.SourcePath) == 1 && node.SourcePath[0] == want.field
			}
		}
		if !foundPath {
			t.Fatalf("graph for %q does not retain nested path %q: %#v", want.name, want.field, graph.Nodes)
		}
		if err := graph.Validate(); err != nil {
			t.Fatalf("graph for %q invalid: %v", want.name, err)
		}
	}
}

func TestTableExpandRecordColumnTypedNullableRowsConformToExpandedSchema(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "required", Type: textType},
		{Name: "optional", Type: numberType, Optional: true},
	}}
	nullableRecord := semantic.NullableType(recordType)
	nested, err := RecordValue(RecordField{Name: "required", Value: TextValue("present")})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{
		Name: "payload", TypeName: nullableRecord.String(), Type: &nullableRecord,
	}}, []Value{
		mustRecord(t, RecordField{Name: "payload", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "payload", Value: nested}),
	})
	if err != nil {
		t.Fatalf("construct typed source: %v", err)
	}

	expandedValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"),
		ListValue(TextValue("required"), TextValue("optional")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("expand typed nullable record: %v", err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatalf("expanded result kind = %v", expandedValue.Kind())
	}
	columns := expanded.Columns()
	if len(columns) != 2 || columns[0].Type == nil || columns[0].Type.String() != "text?" || columns[0].Optional {
		t.Fatalf("required output schema = %#v", columns)
	}
	if columns[1].Type == nil || columns[1].Type.String() != "number?" || !columns[1].Optional {
		t.Fatalf("optional output schema = %#v", columns)
	}

	rows, err := expanded.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("consume expanded rows: %v", err)
	}
	items, err := rows.ListWithContext(NewEvaluationContext())
	if err != nil || len(items) != 2 {
		t.Fatalf("expanded rows = %v, err=%v", items, err)
	}
	for _, name := range []string{"required", "optional"} {
		value, found, fieldErr := items[0].FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.Kind() != KindNull {
			t.Fatalf("null outer record row field %q = %v found=%t err=%v; want present null", name, value, found, fieldErr)
		}
	}
	required, found, err := items[1].FieldWithContext("required", NewEvaluationContext())
	if err != nil || !found || required.String() != `"present"` {
		t.Fatalf("expanded required field = %v found=%t err=%v", required, found, err)
	}
	optional, found, err := items[1].FieldWithContext("optional", NewEvaluationContext())
	if err != nil || !found || optional.Kind() != KindNull {
		t.Fatalf("missing optional field = %v found=%t err=%v; want normalized null", optional, found, err)
	}
}

func TestExpandRecordColumnReservesCompleteOutputFieldVector(t *testing.T) {
	nested := mustRecord(t, RecordField{Name: "value", Value: TextValue("x")})
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "left", Value: TextValue("a")},
		RecordField{Name: "middle", Value: TextValue("b")},
		RecordField{Name: "right", Value: TextValue("c")},
		RecordField{Name: "payload", Value: nested},
	)
	source, err := NewTable([]TableColumn{
		{Name: "id"}, {Name: "left"}, {Name: "middle"}, {Name: "right"}, {Name: "payload"},
	}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, ok := resultValue.Table()
	if !ok {
		t.Fatal("ExpandRecordColumn did not return a table")
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	// 48 bytes of fixed working state + 5 outer fields + 1 selected
	// nested field + 5 output fields, at 24 bytes each = 312 bytes.
	// The previous estimate charged only 192 bytes and admitted 250.
	ctx := NewEvaluationContextWithLimits(nil, 10, 250)
	if _, ok, err := iterator.Next(ctx); ok {
		t.Fatal("unexpected expanded row under an under-sized working-set budget")
	} else if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next error = %v, want ErrEvaluationByteLimit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after rejected row = %d, want 0", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExpandRecordColumnReleasesPartialWorkingSetOnReservationFailure(t *testing.T) {
	nested := mustRecord(t, RecordField{Name: "name", Value: TextValue("Ada")})
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "info", Value: nested},
	)
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "info"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("info"), ListValue(TextValue("name")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close ExpandRecordColumn reservation-failure iterator: %v", closeErr)
		}
	})

	ctx := NewEvaluationContextWithLimits(nil, 100, 48)
	if _, ok, err := iterator.Next(ctx); err == nil || ok {
		t.Fatalf("Next = (ok=%v, err=%v), want reservation failure", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after partial reservation failure = %d, want 0", got)
	}
}

func TestExpandRecordColumnPreservesPendingRowWhenCanceledDuringFieldExpansion(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	fieldCalls := 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "name", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			cancel()
			return TextValue("Ada"), nil
		})},
	})
	outer := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "data", Value: nested},
	)
	sourceIterator := &expandRecordCountingRowIterator{row: outer}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "data"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("data"), ListValue(TextValue("name")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close ExpandRecordColumn cancellation iterator: %v", closeErr)
		}
	})

	firstContext := NewEvaluationContextWithLimits(host, 100, 4096)
	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation before row publication", ok, err)
	}
	if sourceIterator.calls != 1 {
		t.Fatalf("source reads after cancellation = %d, want 1 retained row", sourceIterator.calls)
	}
	if fieldCalls != 1 {
		t.Fatalf("nested field evaluations after cancellation = %d, want 1", fieldCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err)
	}
	name, found, err := got.FieldWithContext("name", NewEvaluationContext())
	if err != nil || !found || name.String() != "\"Ada\"" {
		t.Fatalf("expanded name = %v found=%v err=%v, want Ada", name, found, err)
	}
	if sourceIterator.calls != 1 {
		t.Fatalf("source reads during retry = %d, want 1 (no re-read)", sourceIterator.calls)
	}
	if fieldCalls != 1 {
		t.Fatalf("nested field thunk reran during retry = %d, want 1", fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", sourceIterator.closeCalls)
	}
}

func TestExpandRecordColumnRetainsSharedWorkingSetAcrossRefundFailure(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	fieldCalls := 0
	payload := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			fieldCalls++
			// Generic transform owner (64) + ExpandRecord scratch (48) +
			// two outer slots (48) + one selected slot (24) + two output
			// slots (48) = 232 bytes.
			if !eval.releaseBytes(232) {
				return Value{}, errors.New("could not inject ExpandRecordColumn refund failure")
			}
			return NumberFromInt64(73), nil
		})},
	})
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(5)},
		RecordField{Name: "payload", Value: payload},
	)
	source := &expandListFailureRowIterator{row: row}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandRecordColumn([]Value{
		TableValue(table), TextValue("payload"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, ok := resultValue.Table()
	if !ok {
		t.Fatal("ExpandRecordColumn did not return a table")
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close ExpandRecordColumn refund-retry iterator: %v", closeErr)
		}
	})

	if row, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "working set cleanup") ||
		!errors.Is(err, ErrTableWorkingSetCleanup) || !isTransientEvaluationError(err) {
		t.Fatalf("first Next=(%v,%t,%v), want retryable working-set refund failure", row, ok, err)
	}
	if fieldCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("field evaluations=%d source reads=%d, want 1/1", fieldCalls, source.nextCalls)
	}

	if err := ctx.consumeBytes(232); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	row, ok, err = iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next=(%v,%t,%v), want retained expanded row", row, ok, err)
	}
	value, found, err := row.FieldWithContext("value", ctx)
	if err != nil || !found || value.String() != "73" {
		t.Fatalf("expanded value=%v found=%t err=%v, want 73", value, found, err)
	}
	if fieldCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after retry field evaluations=%d source reads=%d, want 1/1", fieldCalls, source.nextCalls)
	}
	// The returned normalized row remains charged to the caller context;
	// the temporary transform and expansion working sets must be refunded.
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("bytes after recovered row=%d, want 128 retained output bytes", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
