package runtime

import "testing"

func TestEagerTableTransformsConsumeLazySources(t *testing.T) {
	rows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(3)}),
	}
	factoryCalls:=0
	source,err:=NewLazyTable([]TableColumn{{Name:"id"}},func()(TableRowIterator,error){
		factoryCalls++
		return &sliceTableIterator{rows:rows},nil
	})
	if err!=nil{t.Fatal(err)}
	predicate:=FunctionValue(&NativeFunction{Name:"KeepEven",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func(args []Value)(Value,error){
		id,_:=args[0].Field("id")
		return LogicalValue(id.String()=="2"),nil
	}})
	filtered,err:=source.SelectRows(NewEvaluationContext(),predicate)
	if err!=nil{t.Fatal(err)}
	if filtered.iteratorFactory!=nil||filtered.RowCount()!=1{t.Fatalf("eager SelectRows did not materialize: rows=%d lazy=%v",filtered.RowCount(),filtered.iteratorFactory!=nil)}
	id,_:=filtered.rows[0].Field("id")
	if id.String()!="2"{t.Fatalf("filtered id=%s",id)}

	generator:=FunctionValue(&NativeFunction{Name:"CopyID",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func(args []Value)(Value,error){
		value,ok:=args[0].Field("id")
		if !ok{return Value{},ErrTypeMismatch}
		return value,nil
	}})
	added,err:=source.AddColumn(NewEvaluationContext(),"copy",generator)
	if err!=nil{t.Fatal(err)}
	if added.iteratorFactory!=nil||added.RowCount()!=3{t.Fatalf("eager AddColumn did not materialize: rows=%d lazy=%v",added.RowCount(),added.iteratorFactory!=nil)}
	copyValue,_:=added.rows[2].Field("copy")
	if copyValue.String()!="3"{t.Fatalf("copied value=%s",copyValue)}
	if factoryCalls!=2{t.Fatalf("source traversals=%d; want 2",factoryCalls)}
}
