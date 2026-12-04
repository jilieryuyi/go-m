package runtime

import (
	"errors"
	"testing"
	"strconv"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryDistinctDefersSourceConsumption(t *testing.T) {
	opened:=0
	rows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
	}
	source,err:=NewLazyTable([]TableColumn{{Name:"id",TypeName:"number"}},func()(TableRowIterator,error){
		opened++
		return &sliceTableIterator{rows:rows},nil
	})
	if err!=nil{t.Fatal(err)}
	env:=NewEnvironment(nil)
	if err:=InstallStandardLibrary(env);err!=nil{t.Fatal(err)}
	if err:=env.Define("source",TableValue(source));err!=nil{t.Fatal(err)}
	program,diagnostics:=parser.Parse("Table.Distinct(source)")
	if len(diagnostics)!=0{t.Fatalf("parse: %v",diagnostics)}
	value,err:=NewEvaluator().Evaluate(program.Expression,env)
	if err!=nil{t.Fatal(err)}
	result,ok:=value.Table()
	if !ok{t.Fatalf("result kind=%v",value.Kind())}
	if opened!=0{t.Fatalf("source opened during planning: %d",opened)}
	materialized,err:=result.Materialize(NewEvaluationContext(),0)
	if err!=nil{t.Fatal(err)}
	if materialized.RowCount()!=2{t.Fatalf("distinct rows=%d want 2",materialized.RowCount())}
	first,_:=materialized.rows[0].Field("id")
	second,_:=materialized.rows[1].Field("id")
	if first.String()!="1"||second.String()!="2"{t.Fatalf("order=%s,%s",first,second)}
	if opened!=1{t.Fatalf("source opened %d times want 1",opened)}
}

func TestDistinctLazyCompositeFallback(t *testing.T) {
	source,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t,RecordField{Name:"key",Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t,RecordField{Name:"key",Value:ListValue(NumberFromInt64(2))}),
	})
	if err!=nil{t.Fatal(err)}
	lazy,err:=source.DistinctLazy()
	if err!=nil{t.Fatal(err)}
	result,err:=lazy.Materialize(NewEvaluationContext(),0)
	if err!=nil{t.Fatal(err)}
	if result.RowCount()!=2{t.Fatalf("rows=%d want 2",result.RowCount())}
}

func TestDistinctUsesStableHashIndexForScalarRows(t *testing.T) {
	rows := make([]Value, 0, 2000)
	for i := 0; i < 2000; i++ { rows = append(rows, mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(int64(i % 100))})) }
	table, err := TableFromRecords(rows); if err != nil { t.Fatal(err) }
	result, err := table.Distinct(NewEvaluationContext()); if err != nil { t.Fatal(err) }
	if result.RowCount() != 100 { t.Fatalf("distinct rows=%d want 100", result.RowCount()) }
	for i, row := range result.rows { value, ok := row.Field("id"); if !ok { t.Fatalf("row %d missing id", i) }; number, _ := value.Number(); if number.RatString() != strconv.Itoa(i) { t.Fatalf("row %d id=%s want %d", i, number.RatString(), i) } }
}

func TestDistinctPreservesCompositeFallbackSemantics(t *testing.T) {
	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "value", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name: "value", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name: "value", Value: ListValue(NumberFromInt64(2))}),
	}); if err != nil { t.Fatal(err) }
	result, err := table.Distinct(NewEvaluationContext()); if err != nil { t.Fatal(err) }
	if result.RowCount() != 2 { t.Fatalf("distinct rows=%d want 2", result.RowCount()) }
}

func TestDistinctLazyCompositeFallbackDoesNotDisableScalarHashing(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"value",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"value",Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"value",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"value",Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"value",Value:NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	lazy, err := source.DistinctLazy()
	if err != nil { t.Fatal(err) }
	result, err := lazy.Materialize(NewEvaluationContext(),0)
	if err != nil { t.Fatal(err) }
	if result.RowCount()!=3 { t.Fatalf("distinct rows=%d want 3",result.RowCount()) }
	first,_:=result.rows[0].Field("value")
	second,_:=result.rows[1].Field("value")
	third,_:=result.rows[2].Field("value")
	if first.String()!="1" || second.Kind()!=KindList || third.String()!="2" {
		t.Fatalf("unexpected stable mixed scalar/composite order: %v, %v, %v",first,second,third)
	}
}


func TestDistinctRetriesCurrentRowAfterIndexBudgetFailure(t *testing.T) {
	rows := []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(17)})}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, stats, err := distinct.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 64)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%t err=%v, want distinct index budget failure", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok { t.Fatalf("retry Next: ok=%t err=%v, want retained row", ok, err) }
	id, _ := row.Field("id")
	if id.String() != "17" { t.Fatalf("retried id=%s, want 17", id) }
	if consumed != 1 { t.Fatalf("source consumed %d rows, want exactly one", consumed) }
	got := stats.Snapshot().Operators["Distinct"]
	if got.RowsIn != 1 || got.RowsOut != 1 {
		t.Fatalf("distinct stats after retry = %#v, want RowsIn=1 RowsOut=1", got)
	}
}

func TestProjectDistinctRetriesCurrentRowAfterIndexBudgetFailure(t *testing.T) {
	rows := []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(23)})}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, stats, err := distinct.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 64)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%t err=%v, want distinct index budget failure", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok { t.Fatalf("retry Next: ok=%t err=%v, want retained projected row", ok, err) }
	id, _ := row.Field("id")
	if id.String() != "23" { t.Fatalf("retried projected id=%s, want 23", id) }
	if consumed != 1 { t.Fatalf("source consumed %d rows, want exactly one", consumed) }
	got := stats.Snapshot().Operators
	if got["Project"].RowsIn != 1 || got["Project"].RowsOut != 1 {
		t.Fatalf("project stats after retry = %#v", got["Project"])
	}
	if got["Distinct"].RowsIn != 1 || got["Distinct"].RowsOut != 1 {
		t.Fatalf("distinct stats after retry = %#v", got["Distinct"])
	}
}


func TestDistinctNestedRecordListKeysUseStructuralEquality(t *testing.T) {
	makeKey := func(label string, values ...int64) Value {
		items := make([]Value, 0, len(values))
		for _, value := range values {
			items = append(items, NumberFromInt64(value))
		}
		return mustRecord(t,
			RecordField{Name: "meta", Value: mustRecord(t,
				RecordField{Name: "label", Value: TextValue(label)},
				RecordField{Name: "active", Value: LogicalValue(true)},
			)},
			RecordField{Name: "items", Value: ListValue(items...)},
		)
	}
	keyA := makeKey("alpha", 1, 2, 3)
	keyAEqual := makeKey("alpha", 1, 2, 3)
	keyB := makeKey("alpha", 1, 2, 4)
	keyC := makeKey("beta", 1, 2, 3)

	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: keyA}),
		mustRecord(t, RecordField{Name: "key", Value: keyAEqual}),
		mustRecord(t, RecordField{Name: "key", Value: keyB}),
		mustRecord(t, RecordField{Name: "key", Value: keyC}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords: %v", err)
	}
	result, err := table.Distinct(NewEvaluationContext())
	if err != nil {
		t.Fatalf("Distinct: %v", err)
	}
	if result.RowCount() != 3 {
		t.Fatalf("distinct rows=%d, want 3", result.RowCount())
	}
	want := []Value{keyA, keyB, keyC}
	context := NewEvaluationContext()
	for index, expected := range want {
		actual, found, err := result.rows[index].FieldWithContext("key", context)
		if err != nil {
			t.Fatalf("read key %d: %v", index, err)
		}
		if !found {
			t.Fatalf("row %d is missing key", index)
		}
		equal, err := valuesEqualWithContext(actual, expected, context)
		if err != nil {
			t.Fatalf("compare key %d: %v", index, err)
		}
		if !equal {
			t.Fatalf("key %d does not preserve first-seen structural value", index)
		}
	}
}


func TestStandardLibraryDistinctSupportsEquationCriteriaColumns(t *testing.T) {
	resultValue := evalWithStandardLibrary(t, `Table.Distinct(Table.FromRows({{1, "first"}, {1, "duplicate"}, {2, "second"}}, {"id", "label"}), {"id"})`)
	result, ok := resultValue.Table()
	if !ok { t.Fatalf("Table.Distinct result kind = %v", resultValue.Kind()) }
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("materialize: %v", err) }
	if materialized.RowCount() != 2 { t.Fatalf("distinct rows = %d, want 2", materialized.RowCount()) }
	first, found, err := materialized.rows[0].FieldWithContext("label", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("first label found=%t err=%v", found, err) }
	if got, _ := first.Text(); got != "first" { t.Fatalf("first retained label = %q, want first", got) }
	second, found, err := materialized.rows[1].FieldWithContext("label", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("second label found=%t err=%v", found, err) }
	if got, _ := second.Text(); got != "second" { t.Fatalf("second label = %q, want second", got) }
}

func TestStandardLibraryDistinctRejectsInvalidEquationCriteria(t *testing.T) {
	for _, source := range []string{
		`Table.Distinct(Table.FromRows({{1}}, {"id"}), {"missing"})`,
		`Table.Distinct(Table.FromRows({{1}}, {"id"}), {"id", "id"})`,
		`Table.Distinct(Table.FromRows({{1}}, {"id"}), {})`,
		`Table.Distinct(Table.FromRows({{1}}, {"id"}), "id")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected an equationCriteria error", source)
		}
	}
}


func TestStandardLibraryDistinctNestedRecordListKeys(t *testing.T) {
	source := `Table.Distinct(Table.FromRows({
		{[meta = [label = "alpha", active = true], items = {1, 2, 3}]},
		{[meta = [label = "alpha", active = true], items = {1, 2, 3}]},
		{[meta = [label = "alpha", active = true], items = {1, 2, 4}]},
		{[meta = [label = "beta", active = true], items = {1, 2, 3}]}
	}, {"key"}))`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("materialize: %v", err) }
	if materialized.RowCount() != 3 { t.Fatalf("distinct rows = %d, want 3", materialized.RowCount()) }
}


func TestStandardLibraryDistinctCompositeEquationCriteriaIgnoresOtherColumns(t *testing.T) {
	source := `Table.Distinct(Table.FromRows({
		{[meta = [label = "alpha"], items = {1, 2}}, "first"},
		{[meta = [label = "alpha"], items = {1, 2}}, "duplicate"},
		{[meta = [label = "alpha"], items = {1, 3}}, "different"}
	}, {"key", "label"}), {"key"})`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("materialize: %v", err) }
	if materialized.RowCount() != 2 { t.Fatalf("distinct rows = %d, want 2", materialized.RowCount()) }
	first, found, err := materialized.rows[0].FieldWithContext("label", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("first label found=%t err=%v", found, err) }
	if got, _ := first.Text(); got != "first" { t.Fatalf("first retained label = %q, want first", got) }
}


func TestStandardLibraryDistinctSupportsComparerFunction(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Distinct(
		Table.FromRows({{1, "first"}, {1, "duplicate"}, {2, "second"}}, {"id", "label"}),
		(x, y) => x[id] = y[id]
	)`)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("materialize: %v", err) }
	if materialized.RowCount() != 2 { t.Fatalf("distinct rows = %d, want 2", materialized.RowCount()) }
	first, found, err := materialized.rows[0].FieldWithContext("label", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("first label found=%t err=%v", found, err) }
	if got, _ := first.Text(); got != "first" { t.Fatalf("first retained label = %q, want first", got) }
}

func TestStandardLibraryDistinctComparerMustReturnLogical(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.Distinct(Table.FromRows({{1}}, {"id"}), (x, y) => 1)`)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
	_, err := table.Materialize(NewEvaluationContext(), 0)
	if err == nil { t.Fatal("expected comparer result type error") }
}
