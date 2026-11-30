package runtime

import (
	"errors"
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
	if expanded.RowCount() != 3 { t.Fatalf("expanded left join rows = %d", expanded.RowCount()) }
	firstLabel, _ := expanded.rows[0].Field("label")
	if firstLabel.Kind() != KindNull { t.Fatalf("unmatched left label = %v", firstLabel) }
	secondLabel, _ := expanded.rows[1].Field("label")
	secondLabelText, _ := secondLabel.Text()
	if secondLabelText != "two" { t.Fatalf("matched label = %s", secondLabel) }

	inner, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil || inner.RowCount() != 2 { t.Fatalf("inner join rows=%v err=%v", inner, err) }
	full, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindFullOuter)
	if err != nil || full.RowCount() != 4 { t.Fatalf("full join rows=%v err=%v", full, err) }
	fullExpanded, err := full.ExpandTableColumn(ctx, "matches", []string{"label"}, nil)
	if err != nil { t.Fatal(err) }
	rightOnlyID, _ := fullExpanded.rows[3].Field("id")
	rightOnlyLabel, _ := fullExpanded.rows[3].Field("label")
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
	if !ok || table.RowCount() != 2 { t.Fatalf("expanded M result = %v", result) }
	label, _ := table.rows[1].Field("label")
	labelText, _ := label.Text()
	if labelText != "two" { t.Fatalf("M expanded label = %s", label) }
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
