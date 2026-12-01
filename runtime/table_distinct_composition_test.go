package runtime

import (
	"math/big"
	"testing"
)

func TestDistinctLazyComposesWithLazyTransforms(t *testing.T) {
	opened:=0
	rows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
	}
	source,err:=NewLazyTable([]TableColumn{{Name:"id",TypeName:"number"}},func()(TableRowIterator,error){
		opened++
		return &sliceTableIterator{rows:rows},nil
	})
	if err!=nil{t.Fatal(err)}
	predicate:=FunctionValue(&NativeFunction{Name:"KeepTwo",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func(args []Value)(Value,error){
		value,ok:=args[0].Field("id")
		if !ok{return Value{},ErrTypeMismatch}
		number,_:=value.Number()
		return LogicalValue(number.Cmp(new(big.Rat).SetInt64(1))>0),nil
	}})
	filtered,err:=source.SelectRowsLazy(predicate)
	if err!=nil{t.Fatal(err)}
	generator:=FunctionValue(&NativeFunction{Name:"Copy",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func(args []Value)(Value,error){
		value,ok:=args[0].Field("id")
		if !ok{return Value{},ErrTypeMismatch}
		return value,nil
	}})
	added,err:=filtered.AddColumnLazy("copy",generator)
	if err!=nil{t.Fatal(err)}
	identity:=FunctionValue(&NativeFunction{Name:"Identity",Parameters:[]NativeParameter{{Name:"value"}},Implementation:func(args []Value)(Value,error){return args[0],nil}})
	transformed,err:=added.TransformColumnsLazy([]TableColumnTransform{{Column:"copy",Function:identity}},Value{})
	if err!=nil{t.Fatal(err)}
	distinct,err:=transformed.DistinctLazy()
	if err!=nil{t.Fatal(err)}
	if opened!=0{t.Fatalf("source opened before consumption: %d",opened)}
	result,err:=distinct.Materialize(NewEvaluationContext(),0)
	if err!=nil{t.Fatal(err)}
	if opened!=1{t.Fatalf("source opened %d times want 1",opened)}
	if result.RowCount()!=1{t.Fatalf("distinct rows=%d want 1",result.RowCount())}
}

func TestDistinctLazyEmitsBeforeConsumingEntireSource(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator,error) {
		return &countingDistinctIterator{rows:rows, consumed:&consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy(); if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate(); if err != nil { t.Fatal(err) }
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next: ok=%v err=%v",ok,err) }
	id,_ := row.Field("id"); if id.String() != "1" { t.Fatalf("first id=%s",id) }
	if consumed != 1 { t.Fatalf("source rows consumed before first output=%d want 1",consumed) }
	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second Next: ok=%v err=%v",ok,err) }
	if consumed != 3 { t.Fatalf("source rows consumed by second output=%d want 3",consumed) }
}

type countingDistinctIterator struct { rows []Value; index int; consumed *int }
func (it *countingDistinctIterator) Next(ctx *EvaluationContext) (Value,bool,error) {
	if it.index >= len(it.rows) { return Value{},false,nil }
	row := it.rows[it.index]; it.index++; *it.consumed = it.index; return row,true,nil
}
func (it *countingDistinctIterator) Close() error { return nil }
