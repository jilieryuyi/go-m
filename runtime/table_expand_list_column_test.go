package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableExpandListColumn(t *testing.T) {
	source := `Table.ToRows(Table.ExpandListColumn(Table.FromRecords({[id=1, tags={"a", "b"}], [id=2, tags={}], [id=3, tags=null]}), "tags"))`
	got := evalToString(t, source)
	want := `{{1, "a"}, {1, "b"}, {3, null}}`
	if got != want {
		t.Fatalf("Table.ExpandListColumn = %s, want %s", got, want)
	}
}

func TestTableExpandListColumnIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "items", Value: ListValue(TextValue("x"), TextValue("y"))})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}, {Name: "items", TypeName: "list"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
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
	if table.Plan().Operation != "ExpandListColumn" {
		t.Fatalf("plan = %q", table.Plan().Operation)
	}
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil {
			t.Fatalf("pass %d: %v", pass, readErr)
		}
		if materialized.RowCount() != 2 {
			t.Fatalf("pass %d row count = %d", pass, materialized.RowCount())
		}
		if got := materialized.Rows()[1].String(); got != `[id = 7, items = "y"]` {
			t.Fatalf("pass %d second row = %s", pass, got)
		}
	}
	if opens != 2 {
		t.Fatalf("source opens = %d, want 2", opens)
	}
}

func TestTableExpandListColumnRejectsInvalidInputs(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "items", Value: TextValue("not a list")})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "items"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tableExpandListColumn([]Value{TableValue(table), TextValue("missing")}, NewEvaluationContext()); err == nil {
		t.Fatal("expected missing-column validation error")
	}
	result, err := tableExpandListColumn([]Value{TableValue(table), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	if _, err := expanded.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected non-list cell error")
	}
}

func TestTableExpandListColumnInfersItemType(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &textType}
	table, err := NewTable([]TableColumn{{Name: "items", TypeName: listType.String(), Type: &listType}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandListColumn([]Value{TableValue(table), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	column := expanded.Columns()[0]
	if column.Type == nil || column.Type.String() != "text" || column.TypeName != "text" {
		t.Fatalf("expanded list item type = %#v", column)
	}
}

func TestTableExpandListColumnNullableListMakesItemNullable(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &textType}
	nullableList := semantic.Type{Kind: semantic.TypeNullable, Item: &listType}
	table, err := NewTable([]TableColumn{{Name: "items", TypeName: nullableList.String(), Type: &nullableList}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandListColumn([]Value{TableValue(table), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	column := expanded.Columns()[0]
	if column.Type == nil || column.Type.String() != "text?" {
		t.Fatalf("nullable expanded item type = %#v", column)
	}
}

func TestExpandListColumnRollsBackPerRowWorkingSetAfterTransientFieldFailure(t *testing.T) {
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return ListValue(TextValue("a"), TextValue("b")), nil
		})},
	})
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "items"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := result.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient byte-limit error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed row=%d, want 0", got)
	}
	first, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want first expanded row", ok, err)
	}
	if got, found, fieldErr := first.FieldWithContext("items", NewEvaluationContext()); fieldErr != nil || !found || got.String() != "\"a\"" {
		t.Fatalf("first expanded item=%v found=%v err=%v, want a", got, found, fieldErr)
	}
	// The public validating iterator retains a 64-byte-per-column schema
	// index until Close. The ExpandList per-row working set must be gone.
	if got, want := ctx.BytesConsumed(), int64(len(expanded.Columns())*64); got != want {
		t.Fatalf("bytes after first emitted row=%d, want only validator schema index %d", got, want)
	}
	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second Next = (ok=%v, err=%v), want second expanded row", ok, err)
	}
	if got, found, fieldErr := second.FieldWithContext("items", NewEvaluationContext()); fieldErr != nil || !found || got.String() != "\"b\"" {
		t.Fatalf("second expanded item=%v found=%v err=%v, want b", got, found, fieldErr)
	}
	// Advancing to the next output row must not accumulate ExpandList
	// working-set bytes; only the reusable validator schema index remains.
	if got, want := ctx.BytesConsumed(), int64(len(expanded.Columns())*64); got != want {
		t.Fatalf("bytes after second emitted row=%d, want only validator schema index %d", got, want)
	}
	if fieldCalls != 2 {
		t.Fatalf("list field evaluations=%d, want 2", fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after ExpandList iterator Close=%d, want 0", got)
	}
}

func TestExpandListColumnAccountsForDynamicOuterFieldWidth(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "items", Value: ListValue(TextValue("x"))},
		RecordField{Name: "runtime_extra", Value: TextValue("dynamic")},
	)
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "items"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, ok := resultValue.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	// The schema has two fields but the runtime row has three. The live set
	// is 48 fixed + 3 detached source fields + 3 output fields = 192 bytes.
	// A 180-byte limit must reject the row; charging only the schema width
	// would miss the extra dynamic field.
	ctx := NewEvaluationContextWithLimits(nil, 10, 180)
	if _, ok, err := iterator.Next(ctx); ok {
		t.Fatal("unexpected expanded row under an under-sized dynamic-width budget")
	} else if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next error = %v, want ErrEvaluationByteLimit", err)
	}
	// Schema validation has already retained its reusable index before the
	// row's dynamic-width working set is rejected.
	if got, want := ctx.BytesConsumed(), int64(len(result.Columns())*64); got != want {
		t.Fatalf("bytes after rejected row = %d, want only validator schema index %d", got, want)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d, want all validator and working-set reservations released", got)
	}
}

func TestTableExpandListColumnPreservesColumnLineage(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "items"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := result.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	want := []ColumnLineage{
		{OutputName: "id", SourceName: "id", SourceOperation: "Materialized"},
		{OutputName: "items", SourceName: "items", SourceOperation: "Materialized"},
	}
	if got := expanded.Plan().ColumnLineage; !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandListColumn lineage = %#v, want %#v", got, want)
	}
	for _, name := range []string{"id", "items"} {
		trace, traceErr := expanded.TraceColumnLineage(name)
		if traceErr != nil {
			t.Fatalf("trace %q: %v", name, traceErr)
		}
		if len(trace) != 1 || trace[0].SourceName != name {
			t.Fatalf("trace %q = %#v", name, trace)
		}
	}
	graph, err := expanded.TraceTableLineageGraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("ExpandListColumn graph invalid: %v", err)
	}
	if matrix := graph.DependencyMatrix(); len(matrix) != 2 {
		t.Fatalf("ExpandListColumn dependency matrix = %#v", matrix)
	}
}

func TestExpandListColumnReservesCompleteOutputFieldVector(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "label", Value: TextValue("kept")},
		RecordField{Name: "items", Value: ListValue(TextValue("x"))},
	)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "label"}, {Name: "items"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	// 48 bytes fixed + 3 detached outer fields + 3 output fields,
	// each field slot estimated at 24 bytes = 192 bytes. The old
	// estimate charged only 120 bytes and admitted this 150-byte budget.
	ctx := NewEvaluationContextWithLimits(nil, 10, 150)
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

func TestComposedExpandOperatorsReleaseWorkingSetsAndRetry(t *testing.T) {
	payload := mustRecord(t, RecordField{Name: "items", Value: ListValue(TextValue("a"), TextValue("b"))})
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "left", Value: TextValue("l")},
		RecordField{Name: "middle", Value: TextValue("m")},
		RecordField{Name: "right", Value: TextValue("r")},
		RecordField{Name: "payload", Value: payload},
	)
	source, err := NewTable([]TableColumn{
		{Name: "id"}, {Name: "left"}, {Name: "middle"}, {Name: "right"}, {Name: "payload"},
	}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	recordExpandedValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	recordExpanded, ok := recordExpandedValue.Table()
	if !ok {
		t.Fatal("ExpandRecordColumn did not return a table")
	}
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(recordExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	listExpanded, ok := listExpandedValue.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	iterator, err := listExpanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// The inner ExpandRecordColumn needs 312 bytes for its simultaneous
	// temporary vectors. A smaller first context must fail transiently and
	// release every reservation before the same composed iterator is retried.
	small := NewEvaluationContextWithLimits(nil, 10, 250)
	if _, ok, err := iterator.Next(small); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("small-budget Next = (ok=%v, err=%v), want transient byte-limit error", ok, err)
	}
	if got := small.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed composed expansion = %d, want 0", got)
	}

	large := NewEvaluationContextWithLimits(nil, 10, 4096)
	first, ok, err := iterator.Next(large)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want first row", ok, err)
	}
	if got := first.String(); got != `[id = 1, left = "l", middle = "m", right = "r", items = "a"]` {
		t.Fatalf("first composed row = %s", got)
	}
	// The outer validating iterator keeps its schema index (five output
	// columns * 64 bytes) for reuse; both Expand operators' working sets
	// must have been released before publication.
	if got, want := large.BytesConsumed(), int64(len(listExpanded.Columns())*64); got != want {
		t.Fatalf("bytes after emitted composed row = %d, want only validator schema index %d", got, want)
	}
	second, ok, err := iterator.Next(large)
	if err != nil || !ok {
		t.Fatalf("second Next = (ok=%v, err=%v), want second row", ok, err)
	}
	if value, found, fieldErr := second.FieldWithContext("items", NewEvaluationContext()); fieldErr != nil || !found || value.String() != `"b"` {
		t.Fatalf("second item = %v found=%v err=%v, want b", value, found, fieldErr)
	}
	if got, want := large.BytesConsumed(), int64(len(listExpanded.Columns())*64); got != want {
		t.Fatalf("bytes after second composed row = %d, want only validator schema index %d", got, want)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := large.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after composed iterator Close = %d, want 0", got)
	}
}

func TestExpandListColumnAcceptsNilContextAndPreservesItemOnCancellation(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(9)},
		RecordField{Name: "items", Value: ListValue(TextValue("first"), TextValue("second"))},
	)
	sourceIterator := &expandCountingIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "items"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	hostCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithLimits(hostCtx, 100, 4096)
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Next = (ok=%v, err=%v), want context cancellation", ok, err)
	}
	if sourceIterator.index != 0 {
		t.Fatalf("outer source advanced under canceled context: index=%d", sourceIterator.index)
	}

	for i, want := range []string{"first", "second"} {
		got, ok, err := iterator.Next(nil)
		if err != nil || !ok {
			t.Fatalf("nil-context retry %d = (ok=%v, err=%v), want row", i, ok, err)
		}
		value, found := got.Field("items")
		gotText, isText := value.Text()
		if !found || !isText || gotText != want {
			t.Fatalf("expanded item %d = %v found=%v text=%q isText=%v, want %q", i, value, found, gotText, isText, want)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExpandListColumnReleasesPartialWorkingSetOnReservationFailure(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "items", Value: ListValue(TextValue("x"))},
	)
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "items"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 48)
	if _, ok, err := iterator.Next(ctx); err == nil || ok {
		t.Fatalf("Next = (ok=%v, err=%v), want reservation failure", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after partial reservation failure = %d, want 0", got)
	}
}

func TestNestedExpandTableThenListRetainsOuterRowWhenOutputFieldCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	idCalls := 0
	outerRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			cancel()
			return NumberFromInt64(23), nil
		})},
		{Name: "nested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return TableValue(mustNestedItemsTable(t)), nil
		})},
	})

	outer, err := NewTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, []Value{outerRow})
	if err != nil {
		t.Fatal(err)
	}
	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	tableExpanded, _ := tableExpandedValue.Table()
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	listExpanded, _ := listExpandedValue.Table()
	iterator, err := listExpanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	canceled := NewEvaluationContextWithLimits(host, 100, 4096)
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation during output field evaluation", ok, err)
	}
	if idCalls != 1 {
		t.Fatalf("lazy outer field calls after cancellation = %d, want 1", idCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want retained list item", ok, err)
	}
	if got, want := row.String(), `[id = 23, items = "first"]`; got != want {
		t.Fatalf("retry row = %s, want %s", got, want)
	}
	if idCalls != 1 {
		t.Fatalf("lazy outer field reevaluated on retry: calls=%d", idCalls)
	}
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second Next = (ok=%v, err=%v)", ok, err)
	}
	if got, want := second.String(), `[id = 23, items = "second"]`; got != want {
		t.Fatalf("second row = %s, want %s", got, want)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func mustNestedItemsTable(t *testing.T) *Table {
	t.Helper()
	row := mustRecord(t, RecordField{
		Name:  "items",
		Value: ListValue(TextValue("first"), TextValue("second")),
	})
	table, err := NewTable([]TableColumn{{Name: "items"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestExpandListColumnReleasesWorkingSetBetweenSkippedEmptyRows(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "items", Value: ListValue()},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "items", Value: ListValue()},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(3)},
			RecordField{Name: "items", Value: ListValue(TextValue("kept"))},
		),
	}
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "items"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	resultValue, err := tableExpandListColumn([]Value{
		TableValue(source), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, ok := resultValue.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// Each skipped row needs 48 fixed + 2*24 field slots = 96 bytes.
	// The emitted row needs 96 bytes of iterator bookkeeping plus 48 bytes
	// for its detached/output field vectors. A 150-byte budget is sufficient
	// per row, but not if skipped-row reservations accumulate in one Next call.
	ctx := NewEvaluationContextWithLimits(nil, 10, 150)
	row, hasRow, err := iterator.Next(ctx)
	if err != nil || !hasRow {
		t.Fatalf("Next after two empty lists = (ok=%v, err=%v), want emitted row", hasRow, err)
	}
	if got, want := row.String(), `[id = 3, items = "kept"]`; got != want {
		t.Fatalf("emitted row = %s, want %s", got, want)
	}
	// Two output columns retain a 128-byte validator schema index. The
	// skipped rows and emitted row must leave no additional working set.
	if got, want := ctx.BytesConsumed(), int64(len(result.Columns())*64); got != want {
		t.Fatalf("bytes after emitted row = %d, want only validator schema index %d", got, want)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after skipped-row iterator Close = %d, want 0", got)
	}
}

func TestNestedExpandTableThenListRetriesItemProducedDuringCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	generatorCalls := 0
	dynamicItems := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			generatorCalls++
			switch index {
			case 0:
				cancel()
				return TextValue("first"), true, nil
			case 1:
				return TextValue("second"), true, nil
			default:
				return Value{}, false, ErrListIndexOutOfRange
			}
		},
	}}
	nestedRow := mustRecord(t, RecordField{Name: "items", Value: dynamicItems})
	nestedSource := &expandCountingIterator{rows: []Value{nestedRow}}
	nested, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return nestedSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(31)},
		RecordField{Name: "nested", Value: TableValue(nested)},
	)
	outerSource := &expandCountingIterator{rows: []Value{outerRow}}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	tableExpanded, _ := tableExpandedValue.Table()
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	listExpanded, _ := listExpandedValue.Table()
	iterator, err := listExpanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	canceled := NewEvaluationContextWithLimits(host, 100, 4096)
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation after dynamic list produced item", ok, err)
	}
	if generatorCalls != 1 {
		t.Fatalf("generator calls after canceled production = %d, want 1", generatorCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first item = (ok=%v, err=%v)", ok, err)
	}
	if got, want := first.String(), `[id = 31, items = "first"]`; got != want {
		t.Fatalf("first output = %s, want %s", got, want)
	}
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second item = (ok=%v, err=%v)", ok, err)
	}
	if got, want := second.String(), `[id = 31, items = "second"]`; got != want {
		t.Fatalf("second output = %s, want %s", got, want)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if generatorCalls != 3 {
		t.Fatalf("generator calls = %d, want 3 (first, second, EOF)", generatorCalls)
	}
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("nested/outer closes = %d/%d, want exactly once", nestedSource.closeCalls, outerSource.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

type p1990ExpandListRetryCloseSource struct {
	calls   int
	pending bool
	failure error
}

func (it *p1990ExpandListRetryCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1990ExpandListRetryCloseSource) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.failure
	}
	it.pending = false
	return nil
}

func (it *p1990ExpandListRetryCloseSource) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestExpandListColumnCloseRetriesPendingChildCleanup(t *testing.T) {
	failure := errors.New("P10-1990 ExpandListColumn child cleanup failure")
	child := &p1990ExpandListRetryCloseSource{pending: true, failure: failure}
	iterator := &expandListColumnIterator{inner: child, column: "items", outerColumnCount: 1}

	if err := iterator.Close(); !errors.Is(err, failure) {
		t.Fatalf("first Close=%v, want child cleanup failure", err)
	}
	if child.calls != 1 || iterator.inner != child || !iterator.tableIteratorCleanupPending() {
		t.Fatalf("first Close lost retry ownership: calls=%d inner=%v pending=%t", child.calls, iterator.inner, iterator.tableIteratorCleanupPending())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close=%v, want nil after pending child cleanup completed", err)
	}
	if child.calls != 2 || child.pending || iterator.inner != nil || iterator.tableIteratorCleanupPending() || iterator.closeErr != nil {
		t.Fatalf("retry did not finish cleanup: calls=%d childPending=%t inner=%v closeErr=%v", child.calls, child.pending, iterator.inner, iterator.closeErr)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil", err)
	}
	if child.calls != 2 {
		t.Fatalf("idempotent Close replayed child callback: calls=%d", child.calls)
	}
}


func TestExpandListColumnCloseReleasesPartiallyConsumedListCursor(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "items", Value: ListValue(TextValue("first"), TextValue("second"))},
	)
	if err != nil {
		t.Fatal(err)
	}
	source := &sliceTableIterator{rows: []Value{row}}
	iterator := &expandListColumnIterator{inner: source, column: "items", outerColumnCount: 2}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want one expanded row", ok, err)
	}
	if got, want := first.String(), `[id = 7, items = "first"]`; got != want {
		t.Fatalf("first row=%s, want %s", got, want)
	}
	cursor := iterator.items
	if cursor == nil || cursor.closed {
		t.Fatal("expected a live list cursor after consuming only the first item")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close=%v", err)
	}
	if !cursor.closed {
		t.Fatal("explicit adapter Close did not close the partially consumed list cursor")
	}
	if iterator.items != nil || iterator.hasPendingRow || iterator.hasPendingItem {
		t.Fatal("explicit adapter Close retained list cursor or pending row/item state")
	}
}


type expandListColumnOwnedRowReleaseFailure struct {
	calls int
	failure error
}

func (it *expandListColumnOwnedRowReleaseFailure) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *expandListColumnOwnedRowReleaseFailure) Close() error {
	return nil
}

func (it *expandListColumnOwnedRowReleaseFailure) releasePublishedRowReservation() error {
	it.calls++
	if it.calls == 1 {
		return it.failure
	}
	return nil
}

func TestExpandListColumnCloseRetriesOwnedSourceRowReleaseOnLaterCall(t *testing.T) {
	failure := errors.New("injected ExpandListColumn source-row release failure")
	owner := &expandListColumnOwnedRowReleaseFailure{failure: failure}
	iterator := &expandListColumnIterator{
		pendingRowOwner: owner,
		pendingRow: mustRecord(t, RecordField{Name: "items", Value: ListValue(TextValue("pending"))}),
		hasPendingRow: true,
		column: "items",
		outerColumnCount: 1,
	}

	if err := iterator.Close(); !errors.Is(err, failure) {
		t.Fatalf("first Close=%v, want source-row release failure", err)
	}
	if owner.calls != 1 || iterator.pendingRowOwner != owner || !iterator.tableIteratorCleanupPending() {
		t.Fatalf("first Close lost retry ownership: release calls=%d owner=%v pending=%t", owner.calls, iterator.pendingRowOwner, iterator.tableIteratorCleanupPending())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close=%v, want successful release retry", err)
	}
	if owner.calls != 2 || iterator.pendingRowOwner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatalf("second Close did not release owner: calls=%d owner=%v pending=%t", owner.calls, iterator.pendingRowOwner, iterator.tableIteratorCleanupPending())
	}
}


func TestExpandListColumnRetainsAcquiredItemWhenOutputWorkingSetReservationFails(t *testing.T) {
	generatorCalls := 0
	list := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			generatorCalls++
			if index == 0 {
				return TextValue("retained"), true, nil
			}
			return Value{}, false, ErrListIndexOutOfRange
		},
	}}
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(41)},
		RecordField{Name: "items", Value: list},
	)
	iterator := &expandListColumnIterator{
		inner:            &sliceTableIterator{rows: []Value{row}},
		column:           "items",
		outerColumnCount: 2,
	}

	// Simulate unrelated live allocations. Only 80 bytes remain, below the
	// adapter's 144-byte output working set, after the generator yields its item.
	ctx := NewEvaluationContextWithLimits(nil, 100, 680)
	if err := ctx.consumeBytes(600); err != nil {
		t.Fatalf("precharge context: %v", err)
	}
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("budget-limited Next = (ok=%v, err=%v), want output working-set byte limit", ok, err)
	}
	if generatorCalls != 1 {
		t.Fatalf("generator calls after reservation failure = %d, want 1", generatorCalls)
	}
	if got := ctx.BytesConsumed(); got != 600 {
		t.Fatalf("bytes after failure = %d, want 600", got)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want retained item", ok, err)
	}
	if got, want := row.String(), `[id = 41, items = "retained"]`; got != want {
		t.Fatalf("retry row = %s, want %s", got, want)
	}
	if generatorCalls != 1 {
		t.Fatalf("retry regenerated item: calls=%d, want 1", generatorCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(600) {
		t.Fatal("failed to release synthetic external charge")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cleanup = %d, want 0", got)
	}
}
