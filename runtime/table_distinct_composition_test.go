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
