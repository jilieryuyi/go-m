package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableGroupGlobalAndLocal(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(5)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("B")}, RecordField{Name:"score", Value:NumberFromInt64(7)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(11)}),
	})
	if err != nil { t.Fatal(err) }
	countFunction := FunctionValue(&NativeFunction{
		Name:"countRows",
		Parameters: []NativeParameter{{Name:"table"}},
		Contextual:func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table(); if !ok { return Value{}, ErrTypeMismatch }
			count, err := table.CountRows(ctx); if err != nil { return Value{}, err }
			return NumberFromInt64(int64(count)), nil
		},
	})
	ctx := NewEvaluationContext()
	aggregations := []TableAggregation{{Name:"count", Function:countFunction}}
	global, err := source.Group(ctx, []string{"team"}, aggregations, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if global.RowCount() != 2 { t.Fatalf("global groups = %d", global.RowCount()) }
	firstCount, _ := global.rows[0].Field("count")
	secondCount, _ := global.rows[1].Field("count")
	if firstCount.String() != "3" || secondCount.String() != "1" { t.Fatalf("global counts = %s, %s", firstCount, secondCount) }
	local, err := source.Group(ctx, []string{"team"}, aggregations, GroupKindLocal)
	if err != nil { t.Fatal(err) }
	if local.RowCount() != 3 { t.Fatalf("local groups = %d, want 3", local.RowCount()) }
}

func TestTableGroupRejectsInvalidKeysAndAggregation(t *testing.T) {
	source, _ := TableFromRecords([]Value{mustRecord(t, RecordField{Name:"team", Value:TextValue("A")})})
	if _, err := source.Group(NewEvaluationContext(), []string{"missing"}, nil, GroupKindGlobal); err == nil { t.Fatal("expected unknown key error") }
	if _, err := source.Group(NewEvaluationContext(), []string{"team"}, []TableAggregation{{Name:"bad", Function:TextValue("not a function")}}, GroupKindGlobal); err == nil { t.Fatal("expected aggregation type error") }
}

func TestTableGroupMStandardLibraryIntegration(t *testing.T) {
	source, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(5)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("B")}, RecordField{Name:"score", Value:NumberFromInt64(7)}),
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	expression := "Table.Group(source, \"team\", {{\"Rows\", each Table.RowCount(_)}})"
	program, diagnostics := parser.Parse(expression)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	grouped, ok := result.Table()
	if !ok { t.Fatalf("group result is not a table: %v", result) }
	// Global Table.Group is a deferred blocking operator. RowCount reports
	// only already-materialized rows, so consume it explicitly before
	// asserting the grouped result.
	materialized, err := grouped.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 2 { t.Fatalf("group result = %v", result) }
	rows, _ := materialized.rows[0].Field("Rows")
	if rows.String() != "2" { t.Fatalf("first group count = %s", rows) }
}

func TestTableGroupCompositeKeysUseSemanticFallback(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(2))}),
	})
	if err != nil { t.Fatal(err) }
	grouped, err := source.Group(NewEvaluationContext(), []string{"key"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if grouped.RowCount() != 2 { t.Fatalf("composite-key groups = %d, want 2", grouped.RowCount()) }
}


func TestGroupChargesGroupAndOutputRows(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithRowLimit(nil, 5)
	if _, err := source.Group(ctx, []string{"team"}, nil, GroupKindGlobal); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("group output budget error = %v", err)
	}
}

func TestTableGroupHashIndexRespectsByteBudget(t *testing.T) {
	input, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, err := input.Group(ctx, []string{"key"}, nil, GroupKindGlobal); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("expected group hash-index byte budget error, got %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected hash-index reservation = %d, want 0 after rollback", got)
	}
}

func TestTableGroupLazyDefersBlockingWorkAndCanRepeat(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("B")}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "team", TypeName: "text"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	countFunction := FunctionValue(&NativeFunction{
		Name: "countRows",
		Parameters: []NativeParameter{{Name: "table"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table()
			if !ok { return Value{}, ErrTypeMismatch }
			count, err := table.CountRows(ctx)
			if err != nil { return Value{}, err }
			return NumberFromInt64(count), nil
		},
	})
	grouped, err := source.GroupLazy([]string{"team"}, []TableAggregation{{Name: "count", Function: countFunction}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if opened != 0 { t.Fatalf("source opened during planning: %d", opened) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next = (%v, %v, %v)", first, ok, err) }
	count, _ := first.Field("count")
	if count.String() != "2" { t.Fatalf("first group count = %s", count) }
	if opened != 1 { t.Fatalf("first consumption should open source once, got %d", opened) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	secondPass, err := grouped.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if secondPass.RowCount() != 2 { t.Fatalf("second traversal groups = %d", secondPass.RowCount()) }
	if opened != 2 { t.Fatalf("repeat traversal should reopen source, got %d opens", opened) }
}


func TestGroupAggregationTypeMetadataPropagatesAcrossExecutionModes(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	count := FunctionValue(&NativeFunction{
		Name: "countRows",
		Parameters: []NativeParameter{{Name: "rows"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			table, ok := args[0].Table()
			if !ok { return Value{}, ErrTypeMismatch }
			n, err := table.CountRows(ctx)
			if err != nil { return Value{}, err }
			return NumberFromInt64(n), nil
		},
	})
	aggregation := TableAggregation{Name: "count", Function: count, TypeName: "number", Type: &number}
	builders := []struct {
		name string
		build func() (*Table, error)
	}{
		{"materialized", func() (*Table, error) { return source.Group(NewEvaluationContext(), []string{"team"}, []TableAggregation{aggregation}, GroupKindGlobal) }},
		{"lazy", func() (*Table, error) { return source.GroupLazy([]string{"team"}, []TableAggregation{aggregation}, GroupKindGlobal) }},
		{"local-streaming", func() (*Table, error) { return source.GroupLocalStreaming([]string{"team"}, []TableAggregation{aggregation}) }},
	}
	for _, tc := range builders {
		t.Run(tc.name, func(t *testing.T) {
			result, err := tc.build()
			if err != nil { t.Fatal(err) }
			columns := result.Columns()
			if len(columns) != 2 || columns[1].Type == nil || columns[1].Type.String() != "number" {
				t.Fatalf("aggregation schema = %#v", columns)
			}
			materialized, err := result.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			if materialized.RowCount() != 2 { t.Fatalf("group rows = %d", materialized.RowCount()) }
		})
	}
}

func TestGroupAggregationTypeMismatchIsRejected(t *testing.T) {
	source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "team", Value: TextValue("A")})})
	if err != nil { t.Fatal(err) }
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	aggregationCalls := 0
	wrong := FunctionValue(&NativeFunction{
		Name: "wrongType",
		Parameters: []NativeParameter{{Name: "rows"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			aggregationCalls++
			return TextValue("not a number"), nil
		},
	})
	aggregation := []TableAggregation{{Name: "value", Function: wrong, Type: &number}}
	if _, err := source.Group(NewEvaluationContext(), []string{"team"}, aggregation, GroupKindGlobal); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("materialized Group type error = %v", err)
	}
	// Exclude the blocking path above; the count below covers the two lazy
	// execution paths and guards against replay during streaming type checks.
	aggregationCalls = 0
	for _, build := range []struct{name string; fn func() (*Table, error)}{
		{"lazy", func() (*Table, error) { return source.GroupLazy([]string{"team"}, aggregation, GroupKindGlobal) }},
		{"local-streaming", func() (*Table, error) { return source.GroupLocalStreaming([]string{"team"}, aggregation) }},
	} {
		t.Run(build.name, func(t *testing.T) {
			result, err := build.fn()
			if err != nil { t.Fatal(err) }
			_, err = result.Materialize(NewEvaluationContext(), 0)
			if !errors.Is(err, ErrTypeMismatch) { t.Fatalf("type error = %v", err) }
		})
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation callback calls = %d, want one call for each lazy execution path", aggregationCalls)
	}
}

func TestTableGroupPreservesCancellationThroughOutputConstruction(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	aggregation := FunctionValue(&NativeFunction{
		Name: "cancelDuringGroup",
		Parameters: []NativeParameter{{Name: "group"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(1), nil
		},
	})
	ctx := NewEvaluationContextWithContext(host)
	_, err = source.Group(ctx, []string{"key"}, []TableAggregation{{
		Name: "count", Function: aggregation, TypeName: "number",
	}}, GroupKindLocal)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Group error = %v, want caller cancellation", err)
	}
}


func TestStandardLibraryTableGroupComparerCaseInsensitive(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.Group(
		Table.FromRows({{"A", 1}, {"a", 2}, {"B", 3}}, {"key", "value"}),
		"key",
		{{"count", each Table.RowCount(_)}},
		null,
		(x, y) => if Text.Lower(x) = Text.Lower(y) then 0 else 1
	))`)
	if got, want := value.String(), `{{"A", 2}, {"B", 1}}`; got != want {
		t.Fatalf("group comparer result = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableGroupComparerCompositeKeys(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.Group(
		Table.FromRows({{"A", 1, 5}, {"a", 1, 7}, {"A", 2, 9}}, {"k1", "k2", "value"}),
		{"k1", "k2"},
		{{"count", each Table.RowCount(_)}},
		null,
		(x, y) => if Text.Lower(x{0}) = Text.Lower(y{0}) and x{1} = y{1} then 0 else 1
	))`)
	if got, want := value.String(), `{{"A", 1, 2}, {"A", 2, 1}}`; got != want {
		t.Fatalf("composite group comparer result = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableGroupComparerRejectsNonNumber(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Group(
		Table.FromRows({{"A"}, {"a"}}, {"key"}),
		"key",
		{},
		null,
		(x, y) => true
	)`)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
	_, err := table.Materialize(NewEvaluationContext(), 0)
	if err == nil { t.Fatal("expected comparer result type error") }
}

func TestStandardLibraryTableGroupComparerRejectsNonFunction(t *testing.T) {
	for _, source := range []string{
		`Table.Group(Table.FromRows({{"A"}}, {"key"}), "key", {}, null, 1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected comparer argument error", source)
		}
	}
}

func TestTableGroupGlobalHashPathRetainsKeysAndFirstSeenOrder(t *testing.T) {
	rows := make([]Value, 0, 96)
	for i := 0; i < 96; i++ {
		team := "A"
		if i%3 == 1 { team = "B" }
		if i%3 == 2 { team = "C" }
		rows = append(rows, mustRecord(t,
			RecordField{Name: "team", Value: TextValue(team)},
			RecordField{Name: "region", Value: NumberFromInt64(int64(i%2))},
			RecordField{Name: "ordinal", Value: NumberFromInt64(int64(i))},
		))
	}
	source, err := TableFromRecords(rows)
	if err != nil { t.Fatal(err) }
	grouped, err := source.Group(NewEvaluationContext(), []string{"team", "region"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if grouped.RowCount() != 6 { t.Fatalf("groups = %d, want 6", grouped.RowCount()) }
	wantTeams := []string{"A", "B", "C", "A", "B", "C"}
	wantRegions := []string{"0", "1", "0", "1", "0", "1"}
	for i := range wantTeams {
		team, found, fieldErr := grouped.rows[i].FieldWithContext("team", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("group %d team: found=%t err=%v", i, found, fieldErr) }
		region, found, fieldErr := grouped.rows[i].FieldWithContext("region", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("group %d region: found=%t err=%v", i, found, fieldErr) }
		teamName, isText := team.Text()
		if !isText || teamName != wantTeams[i] || region.String() != wantRegions[i] {
			t.Fatalf("group %d key=(%s,%s), want (%s,%s)", i, team, region, wantTeams[i], wantRegions[i])
		}
	}
}

func BenchmarkTableGroupGlobalRepeatedKeys(b *testing.B) {
	rows := make([]Value, 0, 2048)
	teams := [32]string{}
	for i := range teams { teams[i] = "team-" + string(rune('A'+i)) }
	for i := 0; i < 2048; i++ {
		row, err := RecordValue(
			RecordField{Name: "team", Value: TextValue(teams[i%32])},
			RecordField{Name: "region", Value: NumberFromInt64(int64(i%4))},
		)
		if err != nil { b.Fatal(err) }
		rows = append(rows, row)
	}
	source, err := TableFromRecords(rows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := source.Group(NewEvaluationContext(), []string{"team", "region"}, nil, GroupKindGlobal); err != nil { b.Fatal(err) }
	}
}

func TestTableGroupRowKeyPreservesCompositeFallbackEvaluationOrder(t *testing.T) {
	laterCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return ListValue(NumberFromInt64(1)), nil
		})},
		{Name: "later", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			laterCalls++
			return NumberFromInt64(2), nil
		})},
	})
	key, hashable, err := tableGroupRowKey(row, []string{"first", "later"}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if hashable || key != "" { t.Fatalf("group row key = (%q, %t), want empty non-hashable key", key, hashable) }
	if laterCalls != 1 { t.Fatalf("later key field evaluated %d times, want exactly once", laterCalls) }
}


func TestTableGroupRowKeySeparatesCompositeComponentBoundaries(t *testing.T) {
	makeRow := func(values ...Value) Value {
		fields := make([]RecordField, len(values))
		for i, value := range values {
			fields[i] = RecordField{Name: fmt.Sprintf("k%d", i), Value: value}
		}
		row, err := RecordValue(fields...)
		if err != nil { t.Fatal(err) }
		return row
	}
	keys := []string{"k0", "k1"}
	left, leftOK, err := tableGroupRowKey(makeRow(TextValue("a"), TextValue("bc")), keys, NewEvaluationContext())
	if err != nil || !leftOK { t.Fatalf("left key = (%q, %t, %v)", left, leftOK, err) }
	right, rightOK, err := tableGroupRowKey(makeRow(TextValue("ab"), TextValue("c")), keys, NewEvaluationContext())
	if err != nil || !rightOK { t.Fatalf("right key = (%q, %t, %v)", right, rightOK, err) }
	if left == right { t.Fatalf("component-boundary collision: %q", left) }

	typed, typedOK, err := tableGroupRowKey(makeRow(TextValue("1"), NumberFromInt64(1)), keys, NewEvaluationContext())
	if err != nil || !typedOK { t.Fatalf("typed key = (%q, %t, %v)", typed, typedOK, err) }
	otherTyped, otherTypedOK, err := tableGroupRowKey(makeRow(NumberFromInt64(1), TextValue("1")), keys, NewEvaluationContext())
	if err != nil || !otherTypedOK { t.Fatalf("other typed key = (%q, %t, %v)", otherTyped, otherTypedOK, err) }
	if typed == otherTyped { t.Fatalf("type-boundary collision: %q", typed) }
}
