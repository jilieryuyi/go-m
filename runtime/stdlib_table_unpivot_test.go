package runtime

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableUnpivot(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{
			source: `Table.ToRecords(Table.Unpivot(Table.FromRecords({[key = "x", a = 1, b = null, c = 3], [key = "y", a = 2, b = 4, c = null]}), {"a", "b", "c"}, "attribute", "value"))`,
			want: `{[key = "x", attribute = "a", value = 1], [key = "x", attribute = "c", value = 3], [key = "y", attribute = "a", value = 2], [key = "y", attribute = "b", value = 4]}`,
		},
		{
			source: `Table.ToRecords(Table.UnpivotOtherColumns(Table.FromRecords({[key = "k1", a = 1, b = 2], [key = "k2", a = 3, b = 4]}), {"key"}, "name", "amount"))`,
			want: `{[key = "k1", name = "a", amount = 1], [key = "k1", name = "b", amount = 2], [key = "k2", name = "a", amount = 3], [key = "k2", name = "b", amount = 4]}`,
		},
		{
			source: `Table.ToRecords(Table.UnpivotOtherColumns(Table.FromRecords({[a = 1, b = 2]}), {}, "attribute", "value"))`,
			want: `{[attribute = "a", value = 1], [attribute = "b", value = 2]}`,
		},
		{
			source: `Table.ToRecords(Table.Unpivot(Table.FromRecords({[key = "x", a = null, b = null]}), {"a", "b"}, "attribute", "value"))`,
			want: `{}`,
		},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableUnpivotRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Table.Unpivot(Table.FromRecords({[a = 1]}), {"missing"}, "attribute", "value")`,
		`Table.Unpivot(Table.FromRecords({[a = 1]}), {"a", "a"}, "attribute", "value")`,
		`Table.Unpivot(Table.FromRecords({[key = "x", a = 1]}), {"a"}, "key", "value")`,
		`Table.Unpivot(Table.FromRecords({[a = 1]}), {"a"}, "attribute", "attribute")`,
		`Table.UnpivotOtherColumns(Table.FromRecords({[a = 1]}), {"missing"}, "attribute", "value")`,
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
			t.Errorf("%s: expected argument error", source)
		}
	}
}

func TestTableUnpivotIsLazyAndRepeatable(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "key"}, {Name: "a"}, {Name: "b"}},
		[]Value{
			mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "a", Value: NumberFromInt64(1)}, RecordField{Name: "b", Value: NumberFromInt64(2)}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.UnpivotLazy([]string{"a", "b"}, "attribute", "value", false)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		materialized, collectErr := result.Materialize(NewEvaluationContext(), 0)
		if collectErr != nil {
			t.Fatal(collectErr)
		}
		if materialized.RowCount() != 2 {
			t.Fatalf("pass %d returned %d rows, want 2", pass, materialized.RowCount())
		}
	}
}


func TestTableUnpivotInfersCommonValueType(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	cases := []struct {
		name string
		columns []TableColumn
		wantName string
		wantType string
	}{
		{"same typed columns", []TableColumn{{Name:"id"}, {Name:"a", TypeName:"number", Type:&number}, {Name:"b", TypeName:"number", Type:&number}}, "number", "number"},
		{"mixed typed columns", []TableColumn{{Name:"id"}, {Name:"a", TypeName:"number", Type:&number}, {Name:"b", TypeName:"text", Type:&textType}}, "any", "any"},
		{"unknown and typed columns", []TableColumn{{Name:"id"}, {Name:"a", TypeName:"number", Type:&number}, {Name:"b"}}, "any", "any"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source, err := NewTable(tc.columns, nil)
			if err != nil { t.Fatal(err) }
			result, err := source.UnpivotLazy([]string{"a", "b"}, "attribute", "value", false)
			if err != nil { t.Fatal(err) }
			columns := result.Columns()
			index := tableColumnIndex(columns, "value")
			if index < 0 { t.Fatal("value column missing") }
			got := columns[index]
			if got.TypeName != tc.wantName { t.Fatalf("TypeName = %q, want %q", got.TypeName, tc.wantName) }
			if got.Type == nil || got.Type.String() != tc.wantType { t.Fatalf("Type = %#v, want %q", got.Type, tc.wantType) }
		})
	}
}


func TestTableUnpivotTreatsMissingOptionalFieldsAsNull(t *testing.T) {
	source, err := NewLazyTable(
		[]TableColumn{
			{Name: "key", TypeName: "text"},
			{Name: "a", TypeName: "number", Optional: true},
		},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{
				mustRecord(t, RecordField{Name: "key", Value: TextValue("missing")}),
				mustRecord(t, RecordField{Name: "key", Value: TextValue("present")}, RecordField{Name: "a", Value: NumberFromInt64(7)}),
			}}, nil
		},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy([]string{"a"}, "attribute", "value", false)
	if err != nil { t.Fatal(err) }
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 1 { t.Fatalf("unpivot rows = %d, want 1", materialized.RowCount()) }
	key, found, err := materialized.rows[0].FieldWithContext("key", NewEvaluationContext())
	keyText, isText := key.Text()
	if err != nil || !found || !isText || keyText != "present" {
		t.Fatalf("remaining row key = %v, found=%v, text=%v, err=%v", key, found, isText, err)
	}
}

func TestTableUnpivotPreservesMissingOptionalRetainedFields(t *testing.T) {
	source, err := NewLazyTable(
		[]TableColumn{
			{Name: "key", TypeName: "text?", Type: &semantic.Type{Kind: semantic.TypeNullable, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}}, Optional: true},
			{Name: "a", TypeName: "number"},
		},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{
				mustRecord(t, RecordField{Name: "a", Value: NumberFromInt64(7)}),
			}}, nil
		},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy([]string{"a"}, "attribute", "value", false)
	if err != nil { t.Fatal(err) }
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 1 { t.Fatalf("unpivot rows = %d, want 1", materialized.RowCount()) }
	if _, found, err := materialized.rows[0].FieldWithContext("key", NewEvaluationContext()); err != nil || found {
		t.Fatalf("optional retained key should remain absent, found=%v err=%v", found, err)
	}
}


func TestTableUnpivotValidatesPresentOptionalRetainedFields(t *testing.T) {
	source, err := NewLazyTable(
		[]TableColumn{
			{Name: "key", TypeName: "text?", Type: &semantic.Type{Kind: semantic.TypeNullable, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}}, Optional: true},
			{Name: "a", TypeName: "number"},
		},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(9)}, RecordField{Name: "a", Value: NumberFromInt64(7)}),
			}}, nil
		},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy([]string{"a"}, "attribute", "value", false)
	if err != nil { t.Fatal(err) }
	if _, err := result.Materialize(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("materializing invalid retained key error = %v, want ErrTypeMismatch", err)
	}
}

func TestTableUnpivotDropsNullableFromValueSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	cases := []struct {
		name string
		columns []TableColumn
	}{
		{
			name: "structural nullable",
			columns: []TableColumn{
				{Name: "id"},
				{Name: "a", Type: &nullableNumber},
				{Name: "b", Type: &nullableNumber},
			},
		},
		{
			name: "mixed nullable and required",
			columns: []TableColumn{
				{Name: "id"},
				{Name: "a", TypeName: "number?", Type: &nullableNumber},
				{Name: "b", TypeName: "number", Type: &number},
			},
		},
		{
			name: "legacy nullable names",
			columns: []TableColumn{
				{Name: "id"},
				{Name: "a", TypeName: "number?"},
				{Name: "b", TypeName: "number"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source, err := NewTable(tc.columns, nil)
			if err != nil { t.Fatal(err) }
			result, err := source.UnpivotLazy([]string{"a", "b"}, "attribute", "value", false)
			if err != nil { t.Fatal(err) }
			valueColumn := result.Columns()[tableColumnIndex(result.Columns(), "value")]
			if valueColumn.TypeName != "number" {
				t.Fatalf("value TypeName = %q, want number", valueColumn.TypeName)
			}
			if valueColumn.Type == nil || valueColumn.Type.String() != "number" {
				t.Fatalf("value Type = %#v, want number", valueColumn.Type)
			}
		})
	}
}

// TestTableUnpivotIteratorLifecycle verifies that Unpivot closes its upstream
// iterator exactly once on early termination and can be traversed again from a
// fresh source iterator without mutating the source rows.
func TestTableUnpivotIteratorLifecycle(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("x")},
			RecordField{Name: "a", Value: NumberFromInt64(1)},
			RecordField{Name: "b", Value: NumberFromInt64(2)},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("y")},
			RecordField{Name: "a", Value: NumberFromInt64(3)},
			RecordField{Name: "b", Value: NumberFromInt64(4)},
		),
	}
	snapshots := []string{rows[0].String(), rows[1].String()}
	opened := make([]*lifecycleTestIterator, 0, 2)
	source, err := NewLazyTable(
		[]TableColumn{{Name: "key"}, {Name: "a"}, {Name: "b"}},
		func() (TableRowIterator, error) {
			iterator := &lifecycleTestIterator{rows: append([]Value(nil), rows...)}
			opened = append(opened, iterator)
			return iterator, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	unpivoted, err := source.UnpivotLazy([]string{"a", "b"}, "attribute", "value", false)
	if err != nil {
		t.Fatal(err)
	}

	first, err := unpivoted.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := first.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first unpivot Next: ok=%t err=%v", ok, err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("early close: %v", err)
	}
	if len(opened) != 1 || opened[0].closeCalls != 1 {
		t.Fatalf("early-close lifecycle: opened=%d closeCalls=%v", len(opened), closeCounts(opened))
	}

	materialized, err := unpivoted.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("repeat traversal: %v", err)
	}
	if materialized.RowCount() != 4 {
		t.Fatalf("repeat traversal rows=%d, want 4", materialized.RowCount())
	}
	if len(opened) != 2 {
		t.Fatalf("source factory calls=%d, want 2", len(opened))
	}
	for i, iterator := range opened {
		if iterator.closeCalls != 1 {
			t.Fatalf("source iterator %d close calls=%d, want exactly once", i, iterator.closeCalls)
		}
	}
	for i, row := range rows {
		if got := row.String(); got != snapshots[i] {
			t.Fatalf("source row %d mutated: got %s, want %s", i, got, snapshots[i])
		}
	}
}

func TestUnpivotIteratorCachesJoinedTerminalAndCloseErrors(t *testing.T) {
	nextErr := errors.New("unpivot source read failed")
	closeErr := errors.New("unpivot source close failed")
	inner := &lifecycleTestIterator{nextErr: nextErr, closeErr: closeErr}
	iterator := &unpivotTableIterator{inner: inner, unpivotColumns: []string{"a"}}

	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, nextErr) || !errors.Is(err, closeErr) {
			t.Fatalf("Next attempt %d: ok=%v err=%v; want both source and cleanup causes", attempt, ok, err)
		}
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want exactly once", inner.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close after terminal error=%v, want cached cleanup error", err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls after repeated Close=%d, want exactly once", inner.closeCalls)
	}
}

func TestTableUnpivotReleasesWorkingSetAfterTransientFieldFailureAndCompletedRow(t *testing.T) {
	calls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name:"id", Thunk:NewThunk(func(*EvaluationContext) (Value, error) { return TextValue("k"), nil })},
		{Name:"a", Thunk:NewThunk(func(*EvaluationContext) (Value, error) { calls++; if calls == 1 { return Value{}, ErrEvaluationByteLimit }; return NumberFromInt64(1), nil })},
		{Name:"b", Thunk:NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil })},
	})
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"a"}, {Name:"b"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy([]string{"a", "b"}, "attribute", "value", false)
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 8192)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("first Next = (ok=%v, err=%v), want transient byte-limit error", ok, err) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after transient failure=%d, want 0", got) }
	first, ok, err := invokeTableIteratorNextOwned(iterator, ctx)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want first unpivot row", ok, err) }
	if got := ctx.BytesConsumed(); got <= 0 { t.Fatalf("bytes while row state retained=%d, want positive", got) }
	if value, found, fieldErr := first.FieldWithContext("value", NewEvaluationContext()); fieldErr != nil || !found || value.String() != "1" { t.Fatalf("first unpivot value=%v found=%v err=%v, want 1", value, found, fieldErr) }
	if err := releaseOwnedTableIteratorRow(iterator); err != nil { t.Fatalf("release first output row: %v", err) }
	second, ok, err := invokeTableIteratorNextOwned(iterator, ctx)
	if err != nil || !ok { t.Fatalf("second Next = (ok=%v, err=%v), want second unpivot row", ok, err) }
	if value, found, fieldErr := second.FieldWithContext("value", NewEvaluationContext()); fieldErr != nil || !found || value.String() != "2" { t.Fatalf("second unpivot value=%v found=%v err=%v, want 2", value, found, fieldErr) }
	if err := releaseOwnedTableIteratorRow(iterator); err != nil { t.Fatalf("release second output row: %v", err) }
	if calls != 2 { t.Fatalf("lazy field evaluations=%d, want 2", calls) }
	if _, ok, err := iterator.Next(ctx); err != nil || ok { t.Fatalf("EOF = (ok=%v, err=%v), want clean EOF", ok, err) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after source-row boundary=%d, want 0", got) }
}


func TestTableUnpivotRecordsManyToOneColumnLineage(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"jan"}, {Name:"feb"}}, nil)
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy([]string{"jan", "feb"}, "month", "amount", false)
	if err != nil { t.Fatal(err) }
	want := []ColumnLineage{
		{OutputName:"id", SourceName:"id", SourceOperation:"Materialized"},
		{OutputName:"month", SourceOperation:"Unpivot", SourceColumns:[]string{"jan", "feb"}},
		{OutputName:"amount", SourceOperation:"Unpivot", SourceColumns:[]string{"jan", "feb"}},
	}
	if got := result.Plan().ColumnLineage; !reflect.DeepEqual(got, want) {
		t.Fatalf("Unpivot lineage = %#v, want %#v", got, want)
	}
	graph, err := result.TraceTableLineageGraph()
	if err != nil { t.Fatal(err) }
	if err := graph.Validate(); err != nil { t.Fatalf("Unpivot graph invalid: %v", err) }
	matrix := graph.DependencyMatrix()
	if len(matrix) != 3 ||
		!reflect.DeepEqual(matrix[0].SourceColumns, []string{"id"}) ||
		!reflect.DeepEqual(matrix[1].SourceColumns, []string{"jan", "feb"}) ||
		!reflect.DeepEqual(matrix[2].SourceColumns, []string{"jan", "feb"}) {
		t.Fatalf("Unpivot dependency matrix = %#v", matrix)
	}
}

func TestTableUnpivotOtherColumnsMapsSelectedColumnsToLongOutputs(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"jan"}, {Name:"feb"}}, nil)
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy([]string{"id"}, "attribute", "value", true)
	if err != nil { t.Fatal(err) }
	lineage := result.Plan().ColumnLineage
	if len(lineage) != 3 || lineage[0].OutputName != "id" ||
		!reflect.DeepEqual(lineage[1].SourceColumns, []string{"jan", "feb"}) ||
		!reflect.DeepEqual(lineage[2].SourceColumns, []string{"jan", "feb"}) {
		t.Fatalf("UnpivotOtherColumns lineage = %#v", lineage)
	}
}


func TestTableUnpivotWithNoSelectedColumnsMarksGeneratedFieldsUnresolved(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, nil)
	if err != nil { t.Fatal(err) }
	result, err := source.UnpivotLazy(nil, "attribute", "value", false)
	if err != nil { t.Fatal(err) }
	graph, err := result.TraceTableLineageGraph()
	if err != nil { t.Fatal(err) }
	if err := graph.Validate(); err != nil { t.Fatalf("empty Unpivot graph invalid: %v", err) }
	matrix := graph.DependencyMatrix()
	if len(matrix) != 3 || matrix[0].OutputName != "id" ||
		matrix[1].OutputName != "attribute" || !matrix[1].Unresolved ||
		matrix[2].OutputName != "value" || !matrix[2].Unresolved {
		t.Fatalf("empty Unpivot dependency matrix = %#v", matrix)
	}
}
