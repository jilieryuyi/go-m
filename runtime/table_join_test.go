package runtime

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestTableNestedJoinKindsAndExpansion(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"left", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"left", Value:TextValue("b")}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}, RecordField{Name:"left", Value:TextValue("c")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(2)}, RecordField{Name:"label", Value:TextValue("two")}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(3)}, RecordField{Name:"label", Value:TextValue("three")}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(4)}, RecordField{Name:"label", Value:TextValue("four")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContext()

	leftJoin, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }
	if leftJoin.RowCount() != 3 { t.Fatalf("left join rows = %d", leftJoin.RowCount()) }
	expanded, err := leftJoin.ExpandTableColumn(ctx, "matches", []string{"label"}, nil)
	if err != nil { t.Fatal(err) }
	// NestedJoin preserves unmatched left rows with an empty nested table;
	// expanding that table emits no synthetic NULL row.
	if expanded.RowCount() != 2 { t.Fatalf("expanded left join rows = %d, want 2", expanded.RowCount()) }
	firstLabel, _ := expanded.rows[0].Field("label")
	firstLabelText, _ := firstLabel.Text()
	if firstLabelText != "two" { t.Fatalf("first expanded label = %v, want two", firstLabel) }
	secondLabel, _ := expanded.rows[1].Field("label")
	secondLabelText, _ := secondLabel.Text()
	if secondLabelText != "three" { t.Fatalf("second expanded label = %v, want three", secondLabel) }

	inner, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil || inner.RowCount() != 2 { t.Fatalf("inner join rows=%v err=%v", inner, err) }
	full, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindFullOuter)
	if err != nil || full.RowCount() != 4 { t.Fatalf("full join rows=%v err=%v", full, err) }
	fullExpanded, err := full.ExpandTableColumn(ctx, "matches", []string{"label"}, nil)
	if err != nil { t.Fatal(err) }
	if fullExpanded.RowCount() != 3 { t.Fatalf("expanded full join rows = %d, want 3", fullExpanded.RowCount()) }
	rightOnlyID, _ := fullExpanded.rows[2].Field("id")
	rightOnlyLabel, _ := fullExpanded.rows[2].Field("label")
	rightOnlyLabelText, _ := rightOnlyLabel.Text()
	if rightOnlyID.Kind() != KindNull || rightOnlyLabelText != "four" {
		t.Fatalf("full outer unmatched right row id=%v label=%v", rightOnlyID, rightOnlyLabel)
	}
	leftAnti, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftAnti)
	if err != nil || leftAnti.RowCount() != 1 { t.Fatalf("left anti rows=%v err=%v", leftAnti, err) }
	rightAnti, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindRightAnti)
	if err != nil || rightAnti.RowCount() != 1 { t.Fatalf("right anti rows=%v err=%v", rightAnti, err) }
	rightOnly, _ := rightAnti.rows[0].Field("matches")
	rightNested, ok := rightOnly.Table()
	if !ok || rightNested.RowCount() != 1 { t.Fatalf("right anti nested result = %v", rightOnly) }

	duplicateRight, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(2)}, RecordField{Name:"label", Value:TextValue("x")}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(2)}, RecordField{Name:"label", Value:TextValue("y")}),
	})
	many, err := left.NestedJoin(ctx, duplicateRight, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }
	manyValue, _ := many.rows[1].Field("matches")
	manyTable, _ := manyValue.Table()
	if manyTable.RowCount() != 2 { t.Fatalf("duplicate key matches = %d", manyTable.RowCount()) }
}

func TestNestedJoinMStandardLibraryIntegration(t *testing.T) {
	left, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
	})
	right, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(2)}, RecordField{Name:"label", Value:TextValue("two")}),
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("leftTable", TableValue(left)); err != nil { t.Fatal(err) }
	if err := env.Define("rightTable", TableValue(right)); err != nil { t.Fatal(err) }
	source := "Table.ExpandTableColumn(Table.NestedJoin(leftTable, \"id\", rightTable, \"key\", \"matches\", JoinKind.LeftOuter), \"matches\", \"label\")"
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatalf("expanded M result is not a table: %v", result) }
	// The standard-library operator returns a lazy table. Consume it before
	// inspecting its materialized row count or indexed rows.
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("materialize expanded M result: %v", err) }
	if materialized.RowCount() != 1 { t.Fatalf("expanded M result rows = %d, want 1", materialized.RowCount()) }
	label, _ := materialized.rows[0].Field("label")
	labelText, _ := label.Text()
	if labelText != "two" { t.Fatalf("M expanded label = %v", label) }
}

func TestTableHashKeyCanonicalAndFallback(t *testing.T) {
	first, ok, err := tableValuesKey([]Value{NumberFromInt64(2), TextValue("a:b"), NullValue()})
	if err != nil || !ok { t.Fatalf("scalar key: ok=%v err=%v", ok, err) }
	second, ok, err := tableValuesKey([]Value{NumberFromInt64(2), TextValue("a:b"), NullValue()})
	if err != nil || !ok || first != second { t.Fatalf("equal scalar keys differ: %q %q, ok=%v err=%v", first, second, ok, err) }
	if _, ok, err := tableValuesKey([]Value{ListValue(NumberFromInt64(1))}); err != nil || ok {
		t.Fatalf("composite key must use equality fallback: ok=%v err=%v", ok, err)
	}
}

func TestNestedJoinHashPathPreservesFirstSeenAndManyToMany(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:TextValue("x")}),
		mustRecord(t, RecordField{Name:"id", Value:TextValue("y")}),
		mustRecord(t, RecordField{Name:"id", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}, RecordField{Name:"n", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}, RecordField{Name:"n", Value:NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("y")}, RecordField{Name:"n", Value:NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil { t.Fatal(err) }
	if joined.RowCount() != 3 { t.Fatalf("joined rows = %d", joined.RowCount()) }
	for i, want := range []int{2, 1, 2} {
		value, _ := joined.rows[i].Field("matches")
		nested, ok := value.Table()
		if !ok || nested.RowCount() != want { t.Fatalf("row %d nested matches = %v, want %d", i, value, want) }
	}
}


func TestNestedJoinChargesNestedAndOuterOutputRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithRowLimit(nil, 5)
	if _, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("join output budget error = %v", err)
	}
}

func TestTableJoinFlatOutputAndKinds(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"left", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"left", Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(2)}, RecordField{Name:"right", Value:TextValue("two")}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(3)}, RecordField{Name:"right", Value:TextValue("three")}),
	})
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct {
		kind JoinKind
		wantRows int
		wantColumns []string
	}{
		{JoinKindInner, 1, []string{"id", "left", "key", "right"}},
		{JoinKindLeftOuter, 2, []string{"id", "left", "key", "right"}},
		{JoinKindRightOuter, 2, []string{"id", "left", "key", "right"}},
		{JoinKindFullOuter, 3, []string{"id", "left", "key", "right"}},
		{JoinKindLeftAnti, 1, []string{"id", "left"}},
		{JoinKindRightAnti, 1, []string{"key", "right"}},
	} {
		joined, joinErr := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, tc.kind)
		if joinErr != nil { t.Fatalf("kind %d: %v", tc.kind, joinErr) }
		if joined.RowCount() != tc.wantRows { t.Fatalf("kind %d rows=%d want=%d", tc.kind, joined.RowCount(), tc.wantRows) }
		gotColumns := joined.ColumnNames()
		if len(gotColumns) != len(tc.wantColumns) {
			t.Fatalf("kind %d schema = %v, want %v", tc.kind, gotColumns, tc.wantColumns)
		}
		for i, want := range tc.wantColumns {
			if gotColumns[i] != want { t.Fatalf("kind %d schema = %v, want %v", tc.kind, gotColumns, tc.wantColumns) }
		}
		if tc.kind == JoinKindLeftAnti {
			id, found := joined.rows[0].Field("id")
			if !found || id.String() != "1" { t.Fatalf("left anti row = %v, want left id 1", joined.rows[0]) }
		}
		if tc.kind == JoinKindRightAnti {
			key, found := joined.rows[0].Field("key")
			if !found || key.String() != "3" { t.Fatalf("right anti row = %v, want right key 3", joined.rows[0]) }
		}
	}
	full, err := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	leftOnly, _ := full.rows[0].Field("right")
	leftOnlyText, _ := leftOnly.Text()
	if leftOnly.Kind() != KindNull && leftOnlyText != "two" { t.Fatalf("unexpected first full join row right value %v", leftOnly) }
	rightOnly, _ := full.rows[2].Field("id")
	if rightOnly.Kind() != KindNull { t.Fatalf("right-only row left key = %v", rightOnly) }
}

func TestTableJoinCoalescesSameNamedKeyColumn(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "left", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "left", Value: TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "right", Value: TextValue("two")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "right", Value: TextValue("three")}),
	})
	if err != nil { t.Fatal(err) }

	inner, err := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	want := []string{"id", "left", "right"}
	if got := inner.ColumnNames(); len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("inner schema = %v, want %v", got, want)
	}
	if inner.RowCount() != 1 { t.Fatalf("inner rows = %d, want 1", inner.RowCount()) }
	id, found := inner.rows[0].Field("id")
	if !found || id.String() != "2" { t.Fatalf("inner coalesced id = %v, found=%v; want 2", id, found) }

	full, err := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"id"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	if got := full.ColumnNames(); len(got) != 3 { t.Fatalf("full schema = %v, want one coalesced key column", got) }
	if full.RowCount() != 3 { t.Fatalf("full rows = %d, want 3", full.RowCount()) }
	rightOnly, found := full.rows[2].Field("id")
	if !found || rightOnly.String() != "3" { t.Fatalf("right-only coalesced id = %v, found=%v; want 3", rightOnly, found) }

	lineage := full.Plan().ColumnLineage
	var keySources []string
	for _, entry := range lineage {
		if entry.OutputName == "id" { keySources = append(keySources, entry.SourceName) }
	}
	if len(lineage) != 3 || len(keySources) != 1 || keySources[0] != "id" {
		t.Fatalf("coalesced key lineage = %v, want single left source", lineage)
	}
}

func TestTableJoinDoesNotChargeNestedIntermediateRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }

	// Three source rows plus two final output rows: no nested-match or
	// expand-intermediate rows should be charged by the flat operator.
	joined, err := left.Join(NewEvaluationContextWithRowLimit(nil, 5), right,
		[]string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatalf("flat join at exact output budget: %v", err) }
	if joined.RowCount() != 2 { t.Fatalf("joined rows = %d, want 2", joined.RowCount()) }

	if _, err := left.Join(NewEvaluationContextWithRowLimit(nil, 4), right,
		[]string{"id"}, []string{"key"}, JoinKindInner); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("expected shared row budget exhaustion, got %v", err)
	}
}

func TestTableJoinPreservesManyToManyOrder(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: TextValue("x")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("y")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "seq", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "seq", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("y")}, RecordField{Name: "seq", Value: NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if joined.RowCount() != 5 { t.Fatalf("many-to-many rows = %d, want 5", joined.RowCount()) }
	var got []int64
	for _, row := range joined.rows {
		value, _ := row.Field("seq")
		number, _ := value.Number()
		integer, _ := number.Float64()
		got = append(got, int64(integer))
	}
	want := []int64{1, 2, 3, 1, 2}
	for i := range want {
		if got[i] != want[i] { t.Fatalf("row order = %v, want %v", got, want) }
	}
}


func TestTableJoinHashIndexRespectsByteBudget(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 100)
	if _, err := left.Join(ctx, right, []string{"id"}, []string{"key"}, JoinKindInner); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("expected hash-index byte budget error, got %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected hash-index reservation = %d, want 0 after rollback", got)
	}
}

func TestTableJoinRejectsDuplicateOutputNames(t *testing.T) {
	left, err := TableFromRecords([]Value{mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "value", Value: TextValue("left")},
	)})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "value", Value: TextValue("right")},
	)})
	if err != nil { t.Fatal(err) }
	_, err = left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"id"}, JoinKindInner)
	if err == nil {
		t.Fatal("expected duplicate output column error")
	}
	if !strings.Contains(err.Error(), `duplicate output column "value"`) {
		t.Fatalf("duplicate output error = %v, want non-key column report", err)
	}
}

func TestTableJoinMStandardLibraryIntegration(t *testing.T) {
	left, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"name", Value:TextValue("one")}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"name", Value:TextValue("two")}),
	})
	right, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(2)}, RecordField{Name:"label", Value:TextValue("matched")}),
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("leftTable", TableValue(left)); err != nil { t.Fatal(err) }
	if err := env.Define("rightTable", TableValue(right)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("Table.Join(leftTable, \"id\", rightTable, \"key\", JoinKind.LeftOuter)")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	joined, ok := result.Table()
	if !ok || joined.RowCount() != 2 { t.Fatalf("M Table.Join result = %v", result) }
	label, _ := joined.rows[1].Field("label")
	labelText, _ := label.Text()
	if labelText != "matched" { t.Fatalf("joined label = %v", label) }
}


func BenchmarkTableJoinScalarHash(b *testing.B) {
	leftRows := make([]Value, 1000)
	rightRows := make([]Value, 1000)
	for i := 0; i < 1000; i++ {
		leftRows[i] = benchmarkJoinRecord(b, "id", int64(i))
		rightRows[i] = benchmarkJoinRecord(b, "key", int64(i))
	}
	left, err := TableFromRecords(leftRows)
	if err != nil { b.Fatal(err) }
	right, err := TableFromRecords(rightRows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, JoinKindInner); err != nil { b.Fatal(err) }
	}
}

func BenchmarkTableJoinSkewedHash(b *testing.B) {
	leftRows := make([]Value, 1000)
	rightRows := make([]Value, 1000)
	for i := 0; i < 1000; i++ {
		leftRows[i] = benchmarkJoinRecord(b, "id", int64(i%8))
		rightRows[i] = benchmarkJoinRecord(b, "key", int64(i%8))
	}
	left, err := TableFromRecords(leftRows)
	if err != nil { b.Fatal(err) }
	right, err := TableFromRecords(rightRows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := left.Join(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, JoinKindInner); err != nil { b.Fatal(err) }
	}
}

func benchmarkJoinRecord(b *testing.B, name string, value int64) Value {
	record, err := RecordValue(RecordField{Name: name, Value: NumberFromInt64(value)})
	if err != nil { b.Fatal(err) }
	return record
}


func TestTableJoinExpandDistinctCompositionPreservesRowsAndOrder(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: TextValue("x")}, RecordField{Name: "left", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("y")}, RecordField{Name: "left", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("x")}, RecordField{Name: "left", Value: TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "seq", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}, RecordField{Name: "seq", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("y")}, RecordField{Name: "seq", Value: NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }

	// This regression checks composition semantics and stable row order, not
	// a particular cumulative row-budget threshold. NestedJoin, expansion,
	// and Distinct each legitimately account for their own input/output rows.
	ctx := NewEvaluationContext()
	nested, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil { t.Fatalf("NestedJoin: %v", err) }
	expanded, err := nested.ExpandTableColumn(ctx, "matches", []string{"seq"}, nil)
	if err != nil { t.Fatalf("ExpandTableColumn: %v", err) }
	if expanded.RowCount() != 5 { t.Fatalf("expanded rows = %d, want 5", expanded.RowCount()) }

	distinct, err := expanded.Distinct(ctx)
	if err != nil { t.Fatalf("Distinct after join/expand: %v", err) }
	if distinct.RowCount() != 3 { t.Fatalf("distinct rows = %d, want 3", distinct.RowCount()) }

	want := []struct{ id string; seq string }{{"x", "1"}, {"x", "2"}, {"y", "3"}}
	for i, expected := range want {
		id, foundID := distinct.rows[i].Field("id")
		seq, foundSeq := distinct.rows[i].Field("seq")
		idText, idIsText := id.Text()
		if !foundID || !foundSeq || !idIsText || idText != expected.id || seq.String() != expected.seq {
			t.Fatalf("distinct row %d = %v, want id=%s seq=%s", i, distinct.rows[i], expected.id, expected.seq)
		}
	}
}


func TestTableJoinThenGroupSharesEvaluationRowBudget(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}, RecordField{Name: "leftID", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}, RecordField{Name: "leftID", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key2", Value: TextValue("A")}, RecordField{Name: "rightID", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "key2", Value: TextValue("A")}, RecordField{Name: "rightID", Value: NumberFromInt64(20)}),
	})
	if err != nil { t.Fatal(err) }

	// Four input rows and four joined output rows fit. Group must then account
	// for its own retained rows and grouped output against this same context.
	ctx := NewEvaluationContextWithRowLimit(nil, 12)
	joined, err := left.Join(ctx, right, []string{"key"}, []string{"key2"}, JoinKindInner)
	if err != nil { t.Fatalf("Join should fit before Group: %v", err) }
	if joined.RowCount() != 4 { t.Fatalf("joined rows = %d, want 4", joined.RowCount()) }

	_, err = joined.Group(ctx, []string{"key"}, nil, GroupKindGlobal)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Group error = %v, want shared row-budget exhaustion", err)
	}
}

func TestTableJoinThenGroupCompletesWithSharedBudget(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}, RecordField{Name: "leftID", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}, RecordField{Name: "leftID", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key2", Value: TextValue("A")}, RecordField{Name: "rightID", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "key2", Value: TextValue("A")}, RecordField{Name: "rightID", Value: NumberFromInt64(20)}),
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithRowLimit(nil, 32)
	joined, err := left.Join(ctx, right, []string{"key"}, []string{"key2"}, JoinKindInner)
	if err != nil { t.Fatalf("Join: %v", err) }
	grouped, err := joined.Group(ctx, []string{"key"}, nil, GroupKindGlobal)
	if err != nil { t.Fatalf("Group with shared budget: %v", err) }
	if grouped.RowCount() != 1 { t.Fatalf("group count = %d, want 1", grouped.RowCount()) }
	key, found := grouped.rows[0].Field("key")
	keyText, isText := key.Text()
	if !found || !isText || keyText != "A" { t.Fatalf("group key = %v, found=%t, text=%t", key, found, isText) }
}


func TestNestedJoinAllKindsWithPerKeyComparer(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("ALPHA")}, RecordField{Name:"side", Value:TextValue("left-a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("BETA")}, RecordField{Name:"side", Value:TextValue("left-b")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"other", Value:TextValue("alpha")}, RecordField{Name:"payload", Value:TextValue("matched")}),
		mustRecord(t, RecordField{Name:"other", Value:TextValue("GAMMA")}, RecordField{Name:"payload", Value:TextValue("right-only")}),
	})
	if err != nil { t.Fatal(err) }
	comparer := FunctionValue(&NativeFunction{
		Name:"caseInsensitiveComparer",
		Parameters:[]NativeParameter{{Name:"left"}, {Name:"right"}},
		Contextual:func(args []Value, _ *EvaluationContext) (Value, error) {
			l, _ := args[0].Text(); r, _ := args[1].Text()
			if strings.EqualFold(l, r) { return NumberFromInt64(0), nil }
			return NumberFromInt64(1), nil
		},
	})
	cases := []struct { name string; kind JoinKind; wantRows int; wantNested []int }{
		{"inner", JoinKindInner, 1, []int{1}},
		{"left", JoinKindLeftOuter, 2, []int{1, 0}},
		{"right", JoinKindRightOuter, 2, []int{1, 1}},
		{"full", JoinKindFullOuter, 3, []int{1, 0, 1}},
		{"leftAnti", JoinKindLeftAnti, 1, []int{0}},
		{"rightAnti", JoinKindRightAnti, 1, []int{1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"key"}, []string{"other"}, "matches", tc.kind, []Value{comparer})
			if err != nil { t.Fatal(err) }
			if got := joined.RowCount(); got != tc.wantRows { t.Fatalf("rows=%d want=%d", got, tc.wantRows) }
			for i, want := range tc.wantNested {
				v, found := joined.rows[i].Field("matches")
				if !found { t.Fatalf("row %d missing nested table", i) }
				nested, ok := v.Table()
				if !ok || nested.RowCount() != want { t.Fatalf("row %d nested=%v want rows=%d", i, v, want) }
			}
		})
	}
}


func TestStandardLibraryNestedJoinComparerAllJoinKinds(t *testing.T) {
	cases := []struct { kind string; want string }{
		{"0", "1"},
		{"1", "2"},
		{"2", "2"},
		{"3", "3"},
		{"4", "1"},
		{"5", "1"},
	}
	for _, tc := range cases {
		source := `Table.RowCount(Table.NestedJoin(
			Table.FromRecords({[key = "ALPHA"], [key = "BETA"]}),
			{"key"},
			Table.FromRecords({[other = "alpha"], [other = "GAMMA"]}),
			{"other"},
			"matches",
			` + tc.kind + `,
			{Comparer.OrdinalIgnoreCase}
		))`
		if got := evalToString(t, source); got != tc.want {
			t.Errorf("join kind %s: result=%s want=%s", tc.kind, got, tc.want)
		}
	}
}

// P7-922: compare the production hash join with a deliberately simple
// nested-loop oracle over deterministic randomized composite-key inputs.
func TestTableJoinCompositeKeysMatchDeterministicNestedLoopOracle(t *testing.T) {
	type key struct {
		first  int
		second int
	}
	type expectedPair struct {
		left  int
		right int
	}
	rng := rand.New(rand.NewSource(0x7a11ce))
	keyValue := func(n int) Value {
		if n == -1 {
			return NullValue()
		}
		return NumberFromInt64(int64(n))
	}
	sameKey := func(a, b key) bool { return a == b }
	readIndex := func(t *testing.T, row Value, field string) int {
		t.Helper()
		value, found, err := row.FieldWithContext(field, NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("read %q: found=%v err=%v", field, found, err)
		}
		if value.Kind() == KindNull {
			return -1
		}
		number, ok := value.Number()
		if !ok {
			t.Fatalf("%q has kind %v, want number/null", field, value.Kind())
		}
		if !number.IsInt() {
			t.Fatalf("convert %q: %v is not an integer", field, value)
		}
		return int(number.Num().Int64())
	}

	for trial := 0; trial < 80; trial++ {
		leftCount, rightCount := 1+rng.Intn(8), 1+rng.Intn(8)
		leftKeys := make([]key, leftCount)
		rightKeys := make([]key, rightCount)
		leftRows := make([]Value, leftCount)
		rightRows := make([]Value, rightCount)
		for i := range leftRows {
			leftKeys[i] = key{first: rng.Intn(4) - 1, second: rng.Intn(4) - 1}
			leftRows[i] = mustRecord(t,
				RecordField{Name: "a", Value: keyValue(leftKeys[i].first)},
				RecordField{Name: "b", Value: keyValue(leftKeys[i].second)},
				RecordField{Name: "leftIndex", Value: NumberFromInt64(int64(i))},
			)
		}
		for i := range rightRows {
			rightKeys[i] = key{first: rng.Intn(4) - 1, second: rng.Intn(4) - 1}
			rightRows[i] = mustRecord(t,
				RecordField{Name: "x", Value: keyValue(rightKeys[i].first)},
				RecordField{Name: "y", Value: keyValue(rightKeys[i].second)},
				RecordField{Name: "rightIndex", Value: NumberFromInt64(int64(i))},
			)
		}
		left, err := TableFromRecords(leftRows)
		if err != nil { t.Fatalf("trial %d left table: %v", trial, err) }
		right, err := TableFromRecords(rightRows)
		if err != nil { t.Fatalf("trial %d right table: %v", trial, err) }

		var want []expectedPair
		matchedRight := make([]bool, rightCount)
		for li, lk := range leftKeys {
			matched := false
			for ri, rk := range rightKeys {
				if !sameKey(lk, rk) { continue }
				matched = true
				matchedRight[ri] = true
				want = append(want, expectedPair{left: li, right: ri})
			}
			if !matched {
				want = append(want, expectedPair{left: li, right: -1})
			}
		}
		for ri, matched := range matchedRight {
			if !matched {
				want = append(want, expectedPair{left: -1, right: ri})
			}
		}

		got, err := left.Join(NewEvaluationContext(), right,
			[]string{"a", "b"}, []string{"x", "y"}, JoinKindFullOuter)
		if err != nil { t.Fatalf("trial %d full outer join: %v", trial, err) }
		if got.RowCount() != len(want) {
			t.Fatalf("trial %d row count=%d, oracle=%d (left=%v right=%v)",
				trial, got.RowCount(), len(want), leftKeys, rightKeys)
		}
		assertPairs := func(kind JoinKind, expected []expectedPair) {
			t.Helper()
			actual, joinErr := left.Join(NewEvaluationContext(), right,
				[]string{"a", "b"}, []string{"x", "y"}, kind)
			if joinErr != nil { t.Fatalf("trial %d join kind %v: %v", trial, kind, joinErr) }
			if actual.RowCount() != len(expected) {
				t.Fatalf("trial %d kind %v rows=%d oracle=%d left=%v right=%v",
					trial, kind, actual.RowCount(), len(expected), leftKeys, rightKeys)
			}
			for rowIndex, pair := range expected {
				row := actual.rows[rowIndex]
				if kind != JoinKindRightAnti {
					leftIndex := readIndex(t, row, "leftIndex")
					if leftIndex != pair.left {
						t.Fatalf("trial %d kind %v row %d left index=%d oracle=%d",
							trial, kind, rowIndex, leftIndex, pair.left)
					}
				}
				if kind != JoinKindLeftAnti {
					rightIndex := readIndex(t, row, "rightIndex")
					if rightIndex != pair.right {
						t.Fatalf("trial %d kind %v row %d right index=%d oracle=%d",
							trial, kind, rowIndex, rightIndex, pair.right)
					}
				}
			}
		}
		assertPairs(JoinKindFullOuter, want)

		leftMatched := make([]bool, leftCount)
		rightMatched := make([]bool, rightCount)
		var innerPairs, leftPairs, rightPairs, leftAntiPairs, rightAntiPairs []expectedPair
		for li, lk := range leftKeys {
			for ri, rk := range rightKeys {
				if !sameKey(lk, rk) { continue }
				leftMatched[li], rightMatched[ri] = true, true
				pair := expectedPair{left: li, right: ri}
				innerPairs = append(innerPairs, pair)
				leftPairs = append(leftPairs, pair)
				rightPairs = append(rightPairs, pair)
			}
			// LeftOuter preserves left input order. An unmatched left row
			// belongs immediately after that row's (empty) match sequence,
			// not in a tail after all matched rows.
			if !leftMatched[li] {
				pair := expectedPair{left: li, right: -1}
				leftPairs = append(leftPairs, pair)
				leftAntiPairs = append(leftAntiPairs, pair)
			}
		}
		for ri, matched := range rightMatched {
			if !matched {
				pair := expectedPair{left: -1, right: ri}
				rightPairs = append(rightPairs, pair)
				rightAntiPairs = append(rightAntiPairs, pair)
			}
		}
		assertPairs(JoinKindInner, innerPairs)
		assertPairs(JoinKindLeftOuter, leftPairs)
		assertPairs(JoinKindRightOuter, rightPairs)
		assertPairs(JoinKindLeftAnti, leftAntiPairs)
		assertPairs(JoinKindRightAnti, rightAntiPairs)
	}
}



func TestNestedJoinComparerCancellationStopsBeforePublishingMatch(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: TextValue("same")},
			RecordField{Name: "key2", Value: TextValue("also-same")},
		),
	})
	if err != nil {
		t.Fatalf("left table: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "other", Value: TextValue("same")},
			RecordField{Name: "other2", Value: TextValue("also-same")},
		),
	})
	if err != nil {
		t.Fatalf("right table: %v", err)
	}

	hostContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "cancelAfterNestedJoinCompare",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			cancel()
			return NumberFromInt64(0), nil
		},
	})
	subsequentComparerCalls := 0
	subsequentComparer := FunctionValue(&NativeFunction{
		Name:       "mustNotRunAfterNestedJoinCancellation",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			subsequentComparerCalls++
			return NumberFromInt64(0), nil
		},
	})

	joined, err := left.NestedJoin(
		NewEvaluationContextWithContext(hostContext),
		right,
		[]string{"key", "key2"},
		[]string{"other", "other2"},
		"matches",
		JoinKindLeftOuter,
		[]Value{comparer, subsequentComparer},
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("NestedJoin error = %v, want context cancellation", err)
	}
	if joined != nil {
		t.Fatalf("NestedJoin returned a partially published result: %v", joined)
	}
	if comparerCalls != 1 {
		t.Fatalf("first comparer calls = %d, want exactly 1", comparerCalls)
	}
	if subsequentComparerCalls != 0 {
		t.Fatalf("subsequent comparer calls = %d, want 0 after cancellation", subsequentComparerCalls)
	}
}
