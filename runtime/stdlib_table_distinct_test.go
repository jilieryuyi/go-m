package runtime

import (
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
