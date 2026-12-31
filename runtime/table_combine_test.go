package runtime

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableCombineSchemaUnionAndOrder(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.Combine({
		Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "left"}),
		Table.FromRows({{"x", true}}, {"right", "active"})
	}))`)
	want := `{{1, "a", null, null}, {2, "b", null, null}, {null, null, "x", true}}`
	if got := value.String(); got != want { t.Fatalf("got %s, want %s", got, want) }
}

func TestStandardLibraryTableCombineExplicitColumnsAndEmptyInputs(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.Combine({
		Table.FromRows({{1, "a"}}, {"id", "name"}),
		Table.FromRows({{"b", 2}}, {"name", "id"})
	}, {"name", "id"}))`)
	if got, want := value.String(), `{{"a", 1}, {"b", 2}}`; got != want { t.Fatalf("got %s, want %s", got, want) }

	empty := evalWithStandardLibrary(t, `Table.RowCount(Table.Combine({}))`)
	if got, want := empty.String(), "0"; got != want { t.Fatalf("empty combine count = %s, want %s", got, want) }
}

func TestStandardLibraryTableCombineLazyRepeatableAndPlan(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Combine({
		Table.FromRows({{1}, {2}}, {"id"}),
		Table.FromRows({{3}}, {"id"})
	})`)
	table, ok := value.Table()
	if !ok { t.Fatal("expected table") }
	if table.Plan().Operation != "Combine" { t.Fatalf("plan operation = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if len(rows) != 3 { t.Fatalf("pass %d: got %d rows", pass, len(rows)) }
	}
}

func TestStandardLibraryTableCombineRejectsInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`Table.Combine({1})`,
		`Table.Combine({Table.FromRows({{1}}, {"id"})}, {"id", "id"})`,
		`Table.Combine({Table.FromRows({{1}}, {"id"})}, {1})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected error", source) }
	}
}


func TestStandardLibraryTableCombineAcceptsExplicitTableType(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Combine({
		Table.FromRows({{1, "a"}}, {"id", "name"}),
		Table.FromRows({{"b", 2}}, {"name", "id"})
	}, type table [name = text, id = number])`)
	table, ok := value.Table()
	if !ok { t.Fatal("expected table") }
	columns := table.Columns()
	if len(columns) != 2 || columns[0].Name != "name" || columns[1].Name != "id" {
		t.Fatalf("unexpected declared schema: %#v", columns)
	}
	if columns[0].TypeName != "text" || columns[1].TypeName != "number" {
		t.Fatalf("declared types were not preserved: %#v", columns)
	}
	// Table.Combine is lazy: Rows exposes only an already-materialized
	// backing slice. Consume the table through Materialize before inspecting it.
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize explicitly typed Combine result: %v", err)
	}
	rows := materialized.Rows()
	if got, want := ListValue(rows...).String(), `{{"a", 1}, {"b", 2}}`; got != want {
		t.Fatalf("rows = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableCombineTableTypeSelectsColumns(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.Combine({
		Table.FromRows({{1, "a", true}}, {"id", "name", "active"})
	}, type table [name = text]))`)
	if got, want := value.String(), `{{"a"}}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}


func TestTableCombineSchemaTypeMergeAndWidening(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	makeTable := func(column TableColumn, value Value) *Table {
		table, err := NewTable([]TableColumn{column}, []Value{mustRecord(t, RecordField{Name:"value", Value:value})})
		if err != nil { t.Fatal(err) }
		return table
	}
	same, err := tableCombine([]Value{ListValue(
		TableValue(makeTable(TableColumn{Name:"value", TypeName:"number", Type:&number}, NumberFromInt64(1))),
		TableValue(makeTable(TableColumn{Name:"value", TypeName:"number", Type:&number}, NumberFromInt64(2))),
	)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	sameTable, _ := same.Table()
	sameColumn := sameTable.Columns()[0]
	if sameColumn.TypeName != "number" || sameColumn.Type == nil || sameColumn.Type.String() != "number" || sameColumn.Optional {
		t.Fatalf("same-type combine schema = %#v", sameColumn)
	}

	mixed, err := tableCombine([]Value{ListValue(
		TableValue(makeTable(TableColumn{Name:"value", TypeName:"number", Type:&number}, NumberFromInt64(1))),
		TableValue(makeTable(TableColumn{Name:"value", TypeName:"text", Type:&textType}, TextValue("two"))),
	)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	mixedTable, _ := mixed.Table()
	mixedColumn := mixedTable.Columns()[0]
	if mixedColumn.TypeName != "any" || mixedColumn.Type == nil || mixedColumn.Type.Kind != semantic.TypeAny {
		t.Fatalf("mixed-type combine schema = %#v", mixedColumn)
	}
}


func TestStandardLibraryTableCombineEnforcesExplicitSchemaOnConsumption(t *testing.T) {
	source := `Table.ToRows(Table.Combine({Table.FromRows({{"not a number"}}, {"id"})}, type table [id = number]))`;
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected declared Combine schema mismatch to fail during consumption")
	}
}


func TestTableCombineRecursivelyMergesNestedRecordAndListTypes(t *testing.T) {
	number := semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}
	textType := semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}
	leftRecord := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{{Name:"id", Type:number}}}
	rightRecord := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{{Name:"label", Type:textType}}}
	leftList := semantic.Type{Kind:semantic.TypeList, Item:&leftRecord}
	rightList := semantic.Type{Kind:semantic.TypeList, Item:&rightRecord}
	makeEmpty := func(typ semantic.Type) *Table {
		table, err := NewTable([]TableColumn{{Name:"payload", TypeName:typ.String(), Type:&typ}}, nil)
		if err != nil { t.Fatal(err) }
		return table
	}
	value, err := tableCombine([]Value{ListValue(TableValue(makeEmpty(leftList)), TableValue(makeEmpty(rightList)))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	column := table.Columns()[0]
	if column.Type == nil { t.Fatal("expected structural merged type") }
	if got, want := column.Type.String(), "list<record{optional id: number, optional label: text}>"; got != want {
		t.Fatalf("merged nested type = %q, want %q", got, want)
	}
	if column.TypeName != column.Type.String() { t.Fatalf("TypeName %q differs from structural type %q", column.TypeName, column.Type.String()) }
}

func TestTableCombineMergesNullableAndOptionalColumnMetadata(t *testing.T) {
	number := semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}
	nullableNumber := semantic.Type{Kind:semantic.TypeNullable, Item:&number}
	makeEmpty := func(typ semantic.Type, optional bool) *Table {
		table, err := NewTable([]TableColumn{{Name:"value", TypeName:typ.String(), Type:&typ, Optional:optional}}, nil)
		if err != nil { t.Fatal(err) }
		return table
	}
	value, err := tableCombine([]Value{ListValue(
		TableValue(makeEmpty(number, false)),
		TableValue(makeEmpty(nullableNumber, true)),
	)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := value.Table()
	column := table.Columns()[0]
	if column.Type == nil || column.Type.String() != "number?" || column.TypeName != "number?" {
		t.Fatalf("nullable merged schema = %#v", column)
	}
	if !column.Optional { t.Fatal("optional input column must remain optional after Combine") }
}

func TestMergeSemanticTypesRecordFieldTypeConflictWidensLocally(t *testing.T) {
	number := semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}
	textType := semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}
	left := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{
		{Name:"id", Type:number}, {Name:"stable", Type:textType},
	}}
	right := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{
		{Name:"id", Type:textType}, {Name:"stable", Type:textType},
	}}
	merged := mergeSemanticTypes(left, right)
	if merged.Kind != semantic.TypeRecord { t.Fatalf("record merge widened entire shape: %s", merged.String()) }
	if got, want := merged.String(), "record{id: any, stable: text}"; got != want {
		t.Fatalf("merged type = %q, want %q", got, want)
	}
}


func TestTableCombineExplicitSchemaPreservesRequiredColumns(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Combine({Table.FromRows({{1}}, {"id"})}, type table [id = number])`)
	table, ok := value.Table()
	if !ok { t.Fatal("expected table") }
	columns := table.Columns()
	if len(columns) != 1 || columns[0].Name != "id" {
		t.Fatalf("unexpected schema: %#v", columns)
	}
	if columns[0].Optional {
		t.Fatal("explicit required field was widened to Optional by Table.Combine")
	}
}


func TestTableCombineMissingOptionalFieldIsNotTreatedAsExplicitNull(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{
		{Name: "label", TypeName: "text", Type: &textType},
	}, []Value{
		mustRecord(t, RecordField{Name: "label", Value: TextValue("two")}),
	})
	if err != nil { t.Fatal(err) }

	value, err := tableCombine([]Value{ListValue(TableValue(left), TableValue(right))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, ok := value.Table()
	if !ok { t.Fatal("expected combined table") }
	columns := combined.Columns()
	if len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "label" {
		t.Fatalf("combined schema = %#v", columns)
	}
	if !columns[0].Optional || columns[0].Type == nil || columns[0].Type.String() != "number" {
		t.Fatalf("missing id schema = %#v; want Optional number, not Nullable number", columns[0])
	}
	if !columns[1].Optional || columns[1].Type == nil || columns[1].Type.String() != "text" {
		t.Fatalf("missing label schema = %#v; want Optional text, not Nullable text", columns[1])
	}

	materialized, err := combined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("Combine should normalize absent optional fields: %v", err) }
	if materialized.RowCount() != 2 { t.Fatalf("row count = %d, want 2", materialized.RowCount()) }
	for _, missing := range []struct { row int; column string }{{row: 0, column: "label"}, {row: 1, column: "id"}} {
		value, found, fieldErr := materialized.rows[missing.row].FieldWithContext(missing.column, NewEvaluationContext())
		if fieldErr != nil || !found || value.Kind() != KindNull {
			t.Fatalf("row %d missing %q = %v found=%t err=%v; want normalized null", missing.row, missing.column, value, found, fieldErr)
		}
	}
}


type combineCloseErrorIterator struct {
	closeErr error
	closeCalls int
}

func (it *combineCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *combineCloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *combineCloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableCombineIteratorCloseIsIdempotentAndRetainsError(t *testing.T) {
	wantErr := errors.New("upstream close failed")
	upstream := &combineCloseErrorIterator{closeErr: wantErr}
	iterator := &tableCombineIterator{current: upstream}

	firstErr := iterator.Close()
	secondErr := iterator.Close()
	if !errors.Is(firstErr, wantErr) {
		t.Fatalf("first Close error = %v, want %v", firstErr, wantErr)
	}
	if !errors.Is(secondErr, wantErr) {
		t.Fatalf("second Close error = %v, want the same close failure", secondErr)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls = %d, want exactly one", upstream.closeCalls)
	}
}

func TestTableCombineIteratorNaturalExhaustionClosesUpstreamOnce(t *testing.T) {
	wantErr := errors.New("upstream close failed at exhaustion")
	upstream := &combineCloseErrorIterator{closeErr: wantErr}
	iterator := &tableCombineIterator{
		tables: []*Table{nil},
		current: upstream,
	}

	_, ok, nextErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, wantErr) {
		t.Fatalf("Next = (ok=%t, err=%v), want close error", ok, nextErr)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls after exhaustion = %d, want 1", upstream.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after natural close error = %v, want nil (upstream already detached)", err)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls after final Close = %d, want 1", upstream.closeCalls)
	}
}


func TestTableCombineSchemaIncludesEmptyInputsAndSurvivesMaterialization(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableText := semantic.NullableType(textType)
	logical := semantic.Type{Kind: semantic.TypePrimitive, Name: "logical"}

	emptyWithMetadata, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "note", TypeName: "text?", Type: &nullableText, Optional: true},
	}, nil)
	if err != nil { t.Fatal(err) }
	populated, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	})
	if err != nil { t.Fatal(err) }
	emptyWithLaterColumn, err := NewTable([]TableColumn{
		{Name: "active", TypeName: "logical", Type: &logical},
	}, nil)
	if err != nil { t.Fatal(err) }

	value, err := tableCombine([]Value{ListValue(
		TableValue(emptyWithMetadata),
		TableValue(populated),
		TableValue(emptyWithLaterColumn),
	)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, ok := value.Table()
	if !ok { t.Fatal("expected combined table") }

	want := []TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "note", TypeName: "text?", Type: &nullableText, Optional: true},
		{Name: "active", TypeName: "logical", Type: &logical, Optional: true},
	}
	assertTableSchemaEqual(t, combined.Columns(), want)

	materialized, err := combined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 1 { t.Fatalf("row count = %d, want 1", materialized.RowCount()) }
	assertTableSchemaEqual(t, materialized.Columns(), want)

	for _, name := range []string{"note", "active"} {
		got, found, fieldErr := materialized.rows[0].FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || got.Kind() != KindNull {
			t.Fatalf("materialized optional field %q = %v found=%t err=%v; want normalized null", name, got, found, fieldErr)
		}
	}
}

type combineSingleRowIterator struct {
	row Value
	emitted bool
	closeCalls int
}

func (it *combineSingleRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.emitted { return Value{}, false, nil }
	it.emitted = true
	return it.row, true, nil
}

func (it *combineSingleRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *combineSingleRowIterator) tableIteratorCleanupPending() bool { return false }

func TestTableCombineRetainsLazyRowAfterTransientFieldFailure(t *testing.T) {
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(42), nil
		}),
	}})

	upstream := &combineSingleRowIterator{row: row}
	source := &Table{
		columns: []TableColumn{{Name: "id", TypeName: "number"}},
		iteratorFactory: func() (TableRowIterator, error) { return upstream, nil },
	}
	iterator := &tableCombineIterator{
		tables: []*Table{source},
		columns: []TableColumn{{Name: "id", TypeName: "number"}},
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient byte-budget error", ok, err)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want the retained row", ok, err)
	}
	value, found, err := result.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || value.String() != "42" {
		t.Fatalf("retried row id = %v found=%t err=%v, want 42", value, found, err)
	}
	if fieldCalls != 2 {
		t.Fatalf("lazy field evaluations = %d, want 2 (one failed attempt and one retry)", fieldCalls)
	}
	if upstream.closeCalls != 0 {
		t.Fatalf("upstream Close calls before exhaustion = %d, want 0", upstream.closeCalls)
	}

	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("exhaustion Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls after exhaustion = %d, want exactly 1", upstream.closeCalls)
	}
}

type combineReadErrorIterator struct {
	readErr error
	closeErr error
	closeCalls int
}

func (it *combineReadErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}

func (it *combineReadErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *combineReadErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableCombinePermanentReadErrorClosesAndRetainsTerminalError(t *testing.T) {
	readErr := errors.New("upstream read failed")
	closeErr := errors.New("upstream cleanup failed")
	upstream := &combineReadErrorIterator{readErr: readErr, closeErr: closeErr}
	iterator := &tableCombineIterator{
		tables: []*Table{{}},
		current: upstream,
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, readErr) || !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Next = (ok=%t, err=%v), want read and cleanup errors", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, readErr) || !errors.Is(secondErr, closeErr) {
		t.Fatalf("second Next = (ok=%t, err=%v), want retained terminal error", ok, secondErr)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls = %d, want exactly one", upstream.closeCalls)
	}
}

func TestTableCombinePermanentLazyFieldErrorClosesCurrentInput(t *testing.T) {
	fieldErr := errors.New("permanent lazy field failure")
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return Value{}, fieldErr
		}),
	}})
	upstream := &combineSingleRowIterator{row: row}
	iterator := &tableCombineIterator{
		tables: []*Table{{}},
		columns: []TableColumn{{Name: "id", TypeName: "any"}},
		current: upstream,
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, fieldErr) {
		t.Fatalf("first Next = (ok=%t, err=%v), want lazy field error", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, fieldErr) {
		t.Fatalf("second Next = (ok=%t, err=%v), want retained terminal error", ok, secondErr)
	}
	if fieldCalls != 1 {
		t.Fatalf("lazy field evaluations = %d, want 1 after permanent failure", fieldCalls)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls = %d, want exactly one", upstream.closeCalls)
	}
}


func TestTableCombineReleasesRowWorkingSetAfterTransientFieldFailure(t *testing.T) {
	calls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name:"id",
		Thunk:NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			if calls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(42), nil
		}),
	}})
	source := &Table{
		columns: []TableColumn{{Name:"id", TypeName:"number"}},
		iteratorFactory: func() (TableRowIterator, error) { return &combineSingleRowIterator{row:row}, nil },
	}
	iterator := &tableCombineIterator{tables:[]*Table{source}, columns:[]TableColumn{{Name:"id", TypeName:"number"}}}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient byte-limit error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after failed row conversion=%d, want 0", got) }
	result, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after successful row conversion=%d, want 0 temporary bytes", got) }
	if value, found, fieldErr := result.FieldWithContext("id", NewEvaluationContext()); fieldErr != nil || !found || value.String() != "42" {
		t.Fatalf("combined id=%v found=%v err=%v, want 42", value, found, fieldErr)
	}
	if calls != 2 { t.Fatalf("lazy field evaluations=%d, want 2", calls) }
}

func TestTableCombineLineageTracksEveryContributingInput(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Combine({
		Table.FromRows({{1, "a"}}, {"id", "shared"}),
		Table.FromRows({{"b", true}}, {"shared", "active"}),
		Table.FromRows({{3}}, {"id"})
	})`)
	combined, ok := value.Table()
	if !ok { t.Fatal("expected combined table") }
	plan := combined.Plan()
	if len(plan.ColumnLineage) != 3 { t.Fatalf("lineage mappings = %#v", plan.ColumnLineage) }
	wantSources := map[string][]int{"id": {0, 2}, "shared": {0, 1}, "active": {1}}
	for _, mapping := range plan.ColumnLineage {
		want := wantSources[mapping.OutputName]
		if len(mapping.Sources) != len(want) { t.Fatalf("%s sources = %#v, want input indexes %v", mapping.OutputName, mapping.Sources, want) }
		for i, source := range mapping.Sources {
			if source.InputIndex != want[i] || source.ColumnName != mapping.OutputName {
				t.Fatalf("%s source[%d] = %#v, want input=%d column=%s", mapping.OutputName, i, source, want[i], mapping.OutputName)
			}
		}
	}
	graph, err := combined.TraceTableLineageGraph()
	if err != nil { t.Fatalf("trace combine graph: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("combine graph invalid: %v", err) }
	var idRoot string
	for _, root := range graph.Roots { if root.OutputName == "id" { idRoot = root.NodeID } }
	var idInputs []int
	for _, edge := range graph.Edges { if edge.From == idRoot { idInputs = append(idInputs, edge.SourceInputIndex) } }
	if !reflect.DeepEqual(idInputs, []int{0, 2}) { t.Fatalf("id graph inputs = %v, want [0 2]", idInputs) }
	idTrace, err := combined.TraceColumnLineage("id")
	if err != nil { t.Fatalf("trace id lineage: %v", err) }
	if len(idTrace) != 1 || len(idTrace[0].Sources) != 2 { t.Fatalf("id trace = %#v, want two contributing inputs", idTrace) }
	dependencies := graph.DependencyMatrix()
	idDependency, foundID := func() (TableColumnDependency, bool) {
		for _, dependency := range dependencies { if dependency.OutputName == "id" { return dependency, true } }
		return TableColumnDependency{}, false
	}()
	if !foundID || len(idDependency.SourceReferences) != 2 { t.Fatalf("id dependency references = %#v", idDependency) }
	firstSource, secondSource := idDependency.SourceReferences[0], idDependency.SourceReferences[1]
	if firstSource.PlanNodeID == secondSource.PlanNodeID { t.Fatalf("expected distinct source plan nodes: %#v", idDependency.SourceReferences) }
	for _, tc := range []struct{ source TableColumnDependencySource; input int }{{firstSource,0},{secondSource,2}} {
		paths, pathErr := combined.TraceColumnImpactPaths(TableColumnImpactQuery{
			PlanNodeID:tc.source.PlanNodeID, SourceName:"id", InputPath:[]int{tc.input},
		})
		if pathErr != nil { t.Fatalf("trace exact input path %d: %v", tc.input, pathErr) }
		if len(paths) != 1 || !reflect.DeepEqual(paths[0].InputPath, []int{tc.input}) || len(paths[0].EdgePath) != 1 {
			t.Fatalf("impact paths for input %d = %#v", tc.input, paths)
		}
		if paths[0].EdgePath[0].SourceInputIndex != tc.input { t.Fatalf("edge path input = %#v, want %d", paths[0].EdgePath, tc.input) }
	}
	for _, source := range idDependency.SourceReferences {
		impacts, impactErr := combined.TraceColumnImpactReportBySource(source.PlanNodeID, "id")
		if impactErr != nil { t.Fatalf("impact by exact source %s: %v", source.PlanNodeID, impactErr) }
		if len(impacts) != 1 || impacts[0].OutputName != "id" || impacts[0].SourcePlanNodeID != source.PlanNodeID {
			t.Fatalf("exact source impact for %s = %#v", source.PlanNodeID, impacts)
		}
		outputs, queryErr := graph.OutputsDependingOnSource(source.PlanNodeID, "id")
		if queryErr != nil { t.Fatalf("query outputs by source %s: %v", source.PlanNodeID, queryErr) }
		if !reflect.DeepEqual(outputs, []string{"id"}) { t.Fatalf("outputs for source %s = %v, want [id]", source.PlanNodeID, outputs) }
	}
	wantColumns := map[string][]string{"id": {"id"}, "shared": {"shared"}, "active": {"active"}}
	for _, dependency := range dependencies {
		want := wantColumns[dependency.OutputName]
		if len(dependency.SourceColumns) != len(want) { t.Fatalf("dependency %s = %#v, want %v", dependency.OutputName, dependency.SourceColumns, want) }
		for i := range want { if dependency.SourceColumns[i] != want[i] { t.Fatalf("dependency %s = %#v, want %v", dependency.OutputName, dependency.SourceColumns, want) } }
		if len(dependency.SourceReferences) != len(wantSources[dependency.OutputName]) {
			t.Fatalf("dependency %s qualified sources = %#v, want input indexes %v", dependency.OutputName, dependency.SourceReferences, wantSources[dependency.OutputName])
		}
		for i, inputIndex := range wantSources[dependency.OutputName] {
			ref := dependency.SourceReferences[i]
			if ref.ColumnName != dependency.OutputName || ref.Operation == "" || ref.NodeID == "" || ref.PlanNodeID == "" {
				t.Fatalf("dependency %s qualified source[%d] = %#v, missing source identity", dependency.OutputName, i, ref)
			}
			if inputIndex == 0 && dependency.OutputName == "id" && ref.PlanNodeID == dependency.SourceReferences[0].PlanNodeID && i == 1 {
				t.Fatalf("same-named id inputs collapsed: %#v", dependency.SourceReferences)
			}
		}
		if dependency.OutputName == "id" && dependency.SourceReferences[0].PlanNodeID == dependency.SourceReferences[1].PlanNodeID {
			t.Fatalf("same-named id sources share plan identity: %#v", dependency.SourceReferences)
		}
	}
}

func TestTableCombinePreservesExpandedNullableAndOptionalSchema(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "required", Type: textType},
		{Name: "optional", Type: numberType, Optional: true},
	}}
	nullableRecord := semantic.NullableType(recordType)
	nested, err := RecordValue(RecordField{Name: "required", Value: TextValue("from-record")})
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
		t.Fatal(err)
	}
	expandedValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"),
		ListValue(TextValue("required"), TextValue("optional")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := expandedValue.Table()

	nullableText := semantic.NullableType(textType)
	other, err := NewTable([]TableColumn{{
		Name: "required", TypeName: "text?", Type: &nullableText,
	}}, []Value{
		mustRecord(t, RecordField{Name: "required", Value: TextValue("from-other")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	combinedValue, err := tableCombine([]Value{ListValue(TableValue(expanded), TableValue(other))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	combined, ok := combinedValue.Table()
	if !ok {
		t.Fatalf("combined value kind = %v", combinedValue.Kind())
	}
	columns := combined.Columns()
	if len(columns) != 2 || columns[0].Name != "required" || columns[1].Name != "optional" {
		t.Fatalf("combined columns = %#v", columns)
	}
	if columns[0].Type == nil || columns[0].Type.String() != "text?" {
		t.Fatalf("combined required schema = %#v; want text?", columns[0])
	}
	if columns[1].Type == nil || columns[1].Type.String() != "number?" || !columns[1].Optional {
		t.Fatalf("combined optional schema = %#v; want Optional number?", columns[1])
	}

	rows, err := combined.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("consume combined rows: %v", err)
	}
	items, err := rows.ListWithContext(NewEvaluationContext())
	if err != nil || len(items) != 3 {
		t.Fatalf("combined rows = %v, err=%v", items, err)
	}
	for rowIndex := 0; rowIndex < 3; rowIndex++ {
		value, found, fieldErr := items[rowIndex].FieldWithContext("optional", NewEvaluationContext())
		if fieldErr != nil || !found || value.Kind() != KindNull {
			t.Fatalf("row %d optional = %v found=%t err=%v; want normalized null", rowIndex, value, found, fieldErr)
		}
	}
}


type combineCloseFailureIterator struct {
	returned bool
	closeErr error
	closeCalls int
}

func (it *combineCloseFailureIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.returned { return Value{}, false, nil }
	it.returned = true
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	return row, err == nil, err
}

func (it *combineCloseFailureIterator) Close() error { it.closeCalls++; return it.closeErr }

func (it *combineCloseFailureIterator) tableIteratorCleanupPending() bool { return false }

func TestTableCombineNextPreservesExplicitCloseFailure(t *testing.T) {
	closeFailure := errors.New("combine input close failed")
	sourceIterator := &combineCloseFailureIterator{closeErr: closeFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	value, err := tableCombine([]Value{ListValue(TableValue(source))}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Combine: %v", err)
	}
	combined, ok := value.Table()
	if !ok {
		t.Fatal("Table.Combine did not return a table")
	}
	iterator, err := combined.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next() = (ok=%v, err=%v), want one row before explicit Close", ok, err)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close() = %v, want source close failure", err)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("repeated Close() = %v, want cached source close failure", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("Next() after failed Close = (ok=%v, err=%v), want cached close failure", ok, err)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want exactly once", sourceIterator.closeCalls)
	}
}


type combineTerminalFailureIterator struct {
	nextErr error
	closeErr error
	closeCalls int
}

func (it *combineTerminalFailureIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.nextErr
}

func (it *combineTerminalFailureIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *combineTerminalFailureIterator) tableIteratorCleanupPending() bool { return false }

func TestTableCombineTerminalAndCloseFailuresRemainDiscoverable(t *testing.T) {
	nextFailure := errors.New("combine input execution failed")
	closeFailure := errors.New("combine input cleanup failed")
	sourceIterator := &combineTerminalFailureIterator{nextErr: nextFailure, closeErr: closeFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	value, err := tableCombine([]Value{ListValue(TableValue(source))}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Combine: %v", err)
	}
	combined, ok := value.Table()
	if !ok {
		t.Fatal("Table.Combine did not return a table")
	}
	iterator, err := combined.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	_, rowOK, firstErr := iterator.Next(NewEvaluationContext())
	if rowOK || !errors.Is(firstErr, nextFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want both execution and cleanup failures", rowOK, firstErr)
	}
	_, rowOK, replayErr := iterator.Next(NewEvaluationContext())
	if rowOK || !errors.Is(replayErr, nextFailure) || !errors.Is(replayErr, closeFailure) {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want both cached failures", rowOK, replayErr)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", sourceIterator.closeCalls)
	}
}


func TestTableCombineLineageSnapshotsEachInputOperationInOrder(t *testing.T) {
	makeSource := func(operation, details string, value int64) *Table {
		table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "label"}}, []Value{
			mustRecord(t,
				RecordField{Name: "id", Value: NumberFromInt64(value)},
				RecordField{Name: "label", Value: TextValue(operation)},
			),
		})
		if err != nil {
			t.Fatal(err)
		}
		table.planOperation = operation
		table.planDetails = details
		return table
	}
	left := makeSource("LeftInput", "left", 1)
	right := makeSource("RightInput", "right", 2)
	value, err := tableCombine([]Value{ListValue(TableValue(left), TableValue(right))}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Combine: %v", err)
	}
	combined, ok := value.Table()
	if !ok {
		t.Fatal("Table.Combine did not return a table")
	}
	lineage := combined.Plan().ColumnLineage
	if len(lineage) != 2 {
		t.Fatalf("lineage columns = %d, want 2: %+v", len(lineage), lineage)
	}
	for _, mapping := range lineage {
		if len(mapping.Sources) != 2 {
			t.Fatalf("%s sources = %+v, want both inputs", mapping.OutputName, mapping.Sources)
		}
		if mapping.Sources[0].InputIndex != 0 || mapping.Sources[0].Operation != "LeftInput" ||
			mapping.Sources[1].InputIndex != 1 || mapping.Sources[1].Operation != "RightInput" {
			t.Fatalf("%s source order/operation = %+v", mapping.OutputName, mapping.Sources)
		}
	}
	// The lineage is a point-in-time summary and remains stable if source
	// metadata changes after Combine has been constructed.
	left.planOperation = "ChangedLeft"
	right.planOperation = "ChangedRight"
	after := combined.Plan().ColumnLineage
	if after[0].Sources[0].Operation != "LeftInput" || after[0].Sources[1].Operation != "RightInput" {
		t.Fatalf("lineage changed with source metadata: %+v", after[0].Sources)
	}
}

type combineRetryableEOFIterator struct {
	closeErr error
	closeCalls int
	pending bool
}

func (it *combineRetryableEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *combineRetryableEOFIterator) Close() error {
	it.closeCalls++
	if it.closeCalls <= 2 {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}

func (it *combineRetryableEOFIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestTableCombineIntermediateEOFCleanupRemainsRetryable(t *testing.T) {
	cleanupErr := errors.New("intermediate Combine input cleanup pending")
	upstream := &combineRetryableEOFIterator{closeErr: cleanupErr}
	first := &Table{
		columns: []TableColumn{{Name: "id"}},
		iteratorFactory: func() (TableRowIterator, error) { return upstream, nil },
	}
	second, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	iterator := &tableCombineIterator{
		tables: []*Table{first, second},
		columns: []TableColumn{{Name: "id"}},
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, cleanupErr) {
		t.Fatalf("first Next() = (ok=%v, err=%v), want intermediate EOF cleanup failure", ok, firstErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr = %v, want nil for retryable EOF cleanup", iterator.terminalErr)
	}
	if !iterator.tableIteratorCleanupPending() || upstream.closeCalls != 1 {
		t.Fatalf("pending=%v close calls=%d, want ownership retained after the single Next cleanup attempt",
			iterator.tableIteratorCleanupPending(), upstream.closeCalls)
	}

	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("second cleanup attempt = %v, want the still-pending child failure", err)
	}
	if !iterator.tableIteratorCleanupPending() || upstream.closeCalls != 2 {
		t.Fatalf("pending=%v close calls=%d, want ownership retained after second attempt",
			iterator.tableIteratorCleanupPending(), upstream.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third cleanup attempt = %v, want successful cleanup", err)
	}
	if iterator.tableIteratorCleanupPending() || upstream.closeCalls != 3 {
		t.Fatalf("pending=%v close calls=%d, want detached ownership after third attempt",
			iterator.tableIteratorCleanupPending(), upstream.closeCalls)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr after successful cleanup = %v, want nil", iterator.terminalErr)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next() after successful cleanup = (ok=%v, err=%v), want clean closed state", ok, err)
	}
}


type combinePanicNextIterator struct {
	closeErr error
	closeCalls int
}

func (it *combinePanicNextIterator) Next(*EvaluationContext) (Value, bool, error) {
	panic("combine source exploded")
}

func (it *combinePanicNextIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *combinePanicNextIterator) tableIteratorCleanupPending() bool { return false }

func TestTableCombineContainsNextPanicAndClosesSource(t *testing.T) {
	closeFailure := errors.New("combine panic source cleanup failed")
	sourceIterator := &combinePanicNextIterator{closeErr: closeFailure}
	source := &Table{
		columns: []TableColumn{{Name: "id"}},
		iteratorFactory: func() (TableRowIterator, error) { return sourceIterator, nil },
	}
	iterator := &tableCombineIterator{
		tables: []*Table{source},
		columns: []TableColumn{{Name: "id"}},
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil {
		t.Fatalf("Next() = (ok=%v, err=%v), want contained panic error", ok, err)
	}
	if !strings.Contains(err.Error(), "table iterator Next panicked: combine source exploded") {
		t.Fatalf("Next() error = %v, want panic diagnostic", err)
	}
	if !errors.Is(err, closeFailure) {
		t.Fatalf("Next() error = %v, want cleanup failure to remain discoverable", err)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once after panic", sourceIterator.closeCalls)
	}
	_, ok, replayErr := iterator.Next(NewEvaluationContext())
	if ok || !strings.Contains(replayErr.Error(), "table iterator Next panicked: combine source exploded") ||
		!errors.Is(replayErr, closeFailure) {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want both cached panic and cleanup diagnostics", ok, replayErr)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls after replay = %d, want exactly once", sourceIterator.closeCalls)
	}
}
