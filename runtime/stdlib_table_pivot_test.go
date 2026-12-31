package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTablePivot(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(
		Table.FromRecords({
			[key = "x", attribute = "a", value = 1],
			[key = "x", attribute = "c", value = 3],
			[key = "y", attribute = "a", value = 2],
			[key = "y", attribute = "b", value = 4]
		}),
		{"a", "b", "c"},
		"attribute",
		"value"
	))`
	want := `{[key = "x", a = 1, b = null, c = 3], [key = "y", a = 2, b = 4, c = null]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("pivot = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePivotAggregatesDuplicateCells(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(
		Table.FromRecords({
			[key = "x", attribute = "a", value = 1],
			[key = "x", attribute = "c", value = 3],
			[key = "x", attribute = "c", value = 5],
			[key = "y", attribute = "a", value = 2],
			[key = "y", attribute = "b", value = 4]
		}),
		{"a", "b", "c"},
		"attribute",
		"value",
		List.Max
	))`
	want := `{[key = "x", a = 1, b = null, c = 5], [key = "y", a = 2, b = 4, c = null]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("aggregated pivot = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePivotWithoutKeyColumns(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(
		Table.FromRecords({[attribute = "a", value = 1], [attribute = "b", value = 2]}),
		{"a", "b"},
		"attribute",
		"value"
	))`
	want := `{[a = 1, b = 2]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("keyless pivot = %s, want %s", got, want)
	}
}

func TestTablePivotRejectsInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a", "a"}, "attribute", "value")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a"}, "missing", "value")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a"}, "attribute", "missing")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1]}), {"a"}, "attribute", "value", 42)`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "a", value = 1], [key = 1, attribute = "a", value = 2]}), {"a"}, "attribute", "value")`,
		`Table.Pivot(Table.FromRecords({[key = 1, attribute = "other", value = 1]}), {"a"}, "attribute", "value")`,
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

func TestTablePivotPreservesSourceAndPlan(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "key", TypeName: "text"}, {Name: "attribute", TypeName: "text"}, {Name: "value", TypeName: "number"}},
		[]Value{
			mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a")}, "attribute", "value", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	if source.RowCount() != 1 || result.RowCount() != 1 {
		t.Fatalf("source/result rows = %d/%d", source.RowCount(), result.RowCount())
	}
	if result.Plan().Operation != "Pivot" {
		t.Fatalf("plan operation = %q", result.Plan().Operation)
	}
	if got := result.ColumnNames(); len(got) != 2 || got[0] != "key" || got[1] != "a" {
		t.Fatalf("pivot columns = %v", got)
	}
}

func TestStandardLibraryTablePivotPreservesAggregationEncounterOrder(t *testing.T) {
	last := `Table.ToRecords(Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = 10], [key = "x", attribute = "a", value = 20], [key = "x", attribute = "a", value = 30]}), {"a"}, "attribute", "value", List.Last))`
	if got, want := evalToString(t, last), `{[key = "x", a = 30]}`; got != want {
		t.Fatalf("List.Last aggregation = %s, want %s", got, want)
	}
	first := `Table.ToRecords(Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = 10], [key = "x", attribute = "a", value = 20], [key = "x", attribute = "a", value = 30]}), {"a"}, "attribute", "value", List.First))`
	if got, want := evalToString(t, first), `{[key = "x", a = 10]}`; got != want {
		t.Fatalf("List.First aggregation = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePivotKeepsNullCellValues(t *testing.T) {
	source := `Table.ToRecords(Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = null], [key = "x", attribute = "b", value = 2]}), {"a", "b"}, "attribute", "value"))`
	if got, want := evalToString(t, source), `{[key = "x", a = null, b = 2]}`; got != want {
		t.Fatalf("pivot with null cell = %s, want %s", got, want)
	}
}

func TestStandardLibraryTablePivotRejectsNonTextAttributeAndNullAttribute(t *testing.T) {
	for _, source := range []string{`Table.Pivot(Table.FromRecords({[key = 1, attribute = 1, value = 2]}), {"1"}, "attribute", "value")`, `Table.Pivot(Table.FromRecords({[key = 1, attribute = null, value = 2]}), {"a"}, "attribute", "value")`} {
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

func TestTablePivotPreservesValueColumnTypeMetadata(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable([]TableColumn{{Name: "key", TypeName: "text"}, {Name: "attribute", TypeName: "text"}, {Name: "value", TypeName: "number", Type: &numberType}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a"), TextValue("b")}, "attribute", "value", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	if len(columns) != 3 {
		t.Fatalf("columns = %v", result.ColumnNames())
	}
	for _, name := range []string{"a", "b"} {
		var found bool
		for _, column := range columns {
			if column.Name == name {
				found = true
				if column.TypeName != "number?" || column.Type == nil || column.Type.String() != "number?" || column.Optional {
					t.Fatalf("pivot column %q metadata = %#v, want required nullable number", name, column)
				}
			}
		}
		if !found {
			t.Fatalf("pivot column %q missing", name)
		}
	}
	missing, _ := result.rows[0].Field("b")
	if missing.Kind() != KindNull {
		t.Fatalf("missing pivot cell = %s", missing)
	}
}

func TestTablePivotEmptyInputRetainsDeclaredOutputSchema(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key", TypeName: "text"}, {Name: "attribute", TypeName: "text"}, {Name: "value", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a"), TextValue("b")}, "attribute", "value", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 0 {
		t.Fatalf("empty pivot rows = %d", result.RowCount())
	}
	if got, want := result.ColumnNames(), []string{"key", "a", "b"}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("empty pivot columns = %v, want %v", got, want)
	}
}

func TestTablePivotHonorsEvaluationRowBudget(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("y")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(2)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "key"}, {Name: "attribute"}, {Name: "value"}}, func() (TableRowIterator, error) { return &sliceTableIterator{rows: rows}, nil })
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithRowLimit(context.Background(), 1)
	_, err = source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", NullValue())
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Pivot row budget error = %v", err)
	}
}

func TestStandardLibraryTablePivotPropagatesAggregationErrors(t *testing.T) {
	source := `Table.Pivot(Table.FromRecords({[key = "x", attribute = "a", value = 1], [key = "x", attribute = "a", value = 2]}), {"a"}, "attribute", "value", each error "aggregate failed")`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected aggregation callback error to propagate")
	}
}

func TestTablePivotUsesSemanticFallbackForCompositeKeys(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}, RecordField{Name: "attribute", Value: TextValue("b")}, RecordField{Name: "value", Value: NumberFromInt64(20)}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(30)}),
	}
	source, err := NewTable([]TableColumn{{Name: "key", TypeName: "any"}, {Name: "attribute", TypeName: "text"}, {Name: "value", TypeName: "number"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a"), TextValue("b")}, "attribute", "value", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("pivot groups = %d, want 2", result.RowCount())
	}
	first, _ := result.rows[0].Field("a")
	second, _ := result.rows[0].Field("b")
	if n, _ := first.Number(); n.RatString() != "10" {
		t.Fatalf("first group a = %s, want 10", n.RatString())
	}
	if n, _ := second.Number(); n.RatString() != "20" {
		t.Fatalf("first group b = %s, want 20", n.RatString())
	}
	third, _ := result.rows[1].Field("a")
	if n, _ := third.Number(); n.RatString() != "30" {
		t.Fatalf("second group a = %s, want 30", n.RatString())
	}
}

func TestTablePivotChargesPivotValueIndexBeforeAllocation(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key"}, {Name: "attribute"}, {Name: "value"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 32)
	_, err = source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", NullValue())
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("pivot metadata budget error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed pivot metadata reservation consumed %d bytes, want 0", got)
	}
}

func TestTablePivotHonorsCancellationDuringOutputAssembly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source, err := NewTable([]TableColumn{{Name: "key"}, {Name: "attribute"}, {Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = source.Pivot(NewEvaluationContextWithContext(ctx), []Value{TextValue("a")}, "attribute", "value", NullValue())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pivot cancellation error = %v, want context.Canceled", err)
	}
}

func TestTablePivotChargesAggregationArgumentBeforeCallback(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key"}, {Name: "attribute"}, {Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	called := false
	aggregation := FunctionValue(&NativeFunction{
		Name:       "aggregate",
		Parameters: []NativeParameter{{Name: "values"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) { called = true; return args[0], nil },
	})
	ctx := NewEvaluationContextWithLimits(nil, 100, 280)
	_, err = source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", aggregation)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("aggregation argument budget error = %v, want byte limit", err)
	}
	if called {
		t.Fatal("aggregation callback ran before its argument was budgeted")
	}
}

func TestTablePivotWidensTypeForUnannotatedAggregation(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable(
		[]TableColumn{{Name: "key", TypeName: "text"}, {Name: "attribute", TypeName: "text"}, {Name: "value", TypeName: "number", Type: &number}},
		[]Value{mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	aggregator := FunctionValue(&NativeFunction{
		Name:       "toText",
		Parameters: []NativeParameter{{Name: "values"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { return TextValue("aggregated"), nil },
	})
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a")}, "attribute", "value", aggregator)
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	index := tableColumnIndex(columns, "a")
	if index < 0 || columns[index].TypeName != "any" || columns[index].Type == nil || columns[index].Type.Kind != semantic.TypeAny {
		t.Fatalf("aggregated pivot schema = %#v", columns)
	}
}

func TestTablePivotMissingCellsAreNullableNotOptional(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable(
		[]TableColumn{
			{Name: "key", TypeName: "text"},
			{Name: "attribute", TypeName: "text"},
			{Name: "value", TypeName: "number", Type: &number},
		},
		[]Value{
			mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("a"), TextValue("b")}, "attribute", "value", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	for _, name := range []string{"a", "b"} {
		index := tableColumnIndex(columns, name)
		if index < 0 {
			t.Fatalf("missing pivot column %q", name)
		}
		column := columns[index]
		if column.Optional || column.Type == nil || column.Type.Kind != semantic.TypeNullable || column.TypeName != "number?" {
			t.Fatalf("column %q schema = %#v, want required nullable number", name, column)
		}
	}
	if _, err := result.Materialize(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("materialize nullable pivot result: %v", err)
	}
}

func TestTablePivotReleasesTemporaryWorkingSetAfterTransientFailureAndRetry(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "key"}, {Name: "attribute"}, {Name: "value"}},
		[]Value{
			mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
			mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "attribute", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(2)}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	aggregation := FunctionValue(&NativeFunction{
		Name:       "retryAggregate",
		Parameters: []NativeParameter{{Name: "values"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			values, ok := args[0].List()
			if !ok || len(values) == 0 {
				return Value{}, ErrTypeMismatch
			}
			return values[0], nil
		},
	})
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	var reservationEvents []retainedByteReservationReleaseObservation
	restoreObserver := setRetainedByteReservationReleaseObserver(func(event retainedByteReservationReleaseObservation) {
		if event.context == ctx {
			reservationEvents = append(reservationEvents, event)
		}
	})
	_, err = source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", aggregation)
	restoreObserver()
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Pivot error=%v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		for _, event := range reservationEvents {
			owned := int64(0)
			if event.reservation != nil {
				owned = event.reservation.Bytes()
			}
			t.Logf("reservation event: op=%s callsite=%q token=%p bytes=%d ownerBytes=%d before=%d after=%d err=%v",
				event.operation, event.callsite, event.reservation, event.bytes, owned, event.before, event.after, event.err)
		}
		t.Fatalf("bytes after transient failure=%d, want 0", got)
	}

	beforeRetry := ctx.BytesConsumed()
	first, err := source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", aggregation)
	if err != nil {
		t.Fatalf("retry Pivot: %v", err)
	}
	firstCharge := ctx.BytesConsumed() - beforeRetry
	if firstCharge <= 0 {
		t.Fatalf("successful Pivot retained charge=%d, want positive output charge", firstCharge)
	}
	if first.RowCount() != 1 {
		t.Fatalf("first Pivot rows=%d, want 1", first.RowCount())
	}

	beforeSecond := ctx.BytesConsumed()
	second, err := source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", aggregation)
	if err != nil {
		t.Fatalf("second Pivot: %v", err)
	}
	secondCharge := ctx.BytesConsumed() - beforeSecond
	if secondCharge != firstCharge {
		t.Fatalf("repeated Pivot retained charge=%d, first=%d; temporary state may have leaked", secondCharge, firstCharge)
	}
	if second.RowCount() != 1 || calls != 3 {
		t.Fatalf("second rows=%d, aggregate calls=%d; want 1 row and 3 calls", second.RowCount(), calls)
	}
}

func TestTablePivotReleasesTemporarySourceSnapshotAfterSuccess(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "key", TypeName: "text"}, {Name: "attribute", TypeName: "text"}, {Name: "value", TypeName: "number"}},
		[]Value{mustRecord(t,
			RecordField{Name: "key", Value: TextValue("x")},
			RecordField{Name: "attribute", Value: TextValue("a")},
			RecordField{Name: "value", Value: NumberFromInt64(7)},
		)},
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild Pivot output budget: %v", err)
	}
	if got, want := ctx.BytesConsumed(), expected.BytesConsumed(); got != want {
		t.Fatalf("Pivot retained bytes = %d; want output-only budget %d", got, want)
	}
}

func TestTablePivotReleasesTemporarySourceSnapshotAfterRowValidationFailure(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "key", TypeName: "text"}, {Name: "attribute", TypeName: "any"}, {Name: "value", TypeName: "number"}},
		[]Value{mustRecord(t,
			RecordField{Name: "key", Value: TextValue("x")},
			RecordField{Name: "attribute", Value: NumberFromInt64(1)},
			RecordField{Name: "value", Value: NumberFromInt64(7)},
		)},
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := source.Pivot(ctx, []Value{TextValue("a")}, "attribute", "value", NullValue()); err == nil {
		t.Fatal("Pivot with a non-text attribute should fail")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed Pivot = %d; want 0 after releasing snapshot and working set", got)
	}
}

func TestTablePivotRecordsKeyAndGeneratedColumnLineage(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "region"}, {Name: "month"}, {Name: "amount"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.Pivot(NewEvaluationContext(), []Value{TextValue("jan"), TextValue("feb")}, "month", "amount", NullValue())
	if err != nil {
		t.Fatal(err)
	}
	want := []ColumnLineage{
		{OutputName: "region", SourceName: "region", SourceOperation: "Materialized"},
		{OutputName: "jan", SourceOperation: "Pivot", SourceColumns: []string{"month", "amount"}},
		{OutputName: "feb", SourceOperation: "Pivot", SourceColumns: []string{"month", "amount"}},
	}
	if got := result.Plan().ColumnLineage; !reflect.DeepEqual(got, want) {
		t.Fatalf("Pivot lineage = %#v, want %#v", got, want)
	}
	graph, err := result.TraceTableLineageGraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("Pivot graph invalid: %v", err)
	}
	matrix := graph.DependencyMatrix()
	if len(matrix) != 3 ||
		!reflect.DeepEqual(matrix[0].SourceColumns, []string{"region"}) ||
		!reflect.DeepEqual(matrix[1].SourceColumns, []string{"month", "amount"}) ||
		!reflect.DeepEqual(matrix[2].SourceColumns, []string{"month", "amount"}) {
		t.Fatalf("Pivot dependency matrix = %#v", matrix)
	}
}
