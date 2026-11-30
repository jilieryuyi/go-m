package runtime

import "testing"

type countingJoinIterator struct {
	rows []Value
	nextCalls int
	index int
}
func (it *countingJoinIterator) Next(ctx *EvaluationContext)(Value,bool,error){
	it.nextCalls++
	if ctx!=nil {if err:=ctx.HostContext().Err();err!=nil{return Value{},false,err}}
	if it.index>=len(it.rows){return Value{},false,nil}
	row:=it.rows[it.index];it.index++;return row,true,nil
}
func (it *countingJoinIterator) Close()error{return nil}

func TestTableJoinLazyStreamsLeftRowsOnDemand(t *testing.T){
	leftRows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(3)}),
	}
	rightRows:=[]Value{
		mustRecord(t,RecordField{Name:"key",Value:NumberFromInt64(1)},RecordField{Name:"label",Value:TextValue("one")}),
		mustRecord(t,RecordField{Name:"key",Value:NumberFromInt64(2)},RecordField{Name:"label",Value:TextValue("two")}),
		mustRecord(t,RecordField{Name:"key",Value:NumberFromInt64(3)},RecordField{Name:"label",Value:TextValue("three")}),
	}
	var source *countingJoinIterator
	left,err:=NewLazyTable([]TableColumn{{Name:"id"}},func()(TableRowIterator,error){
		source=&countingJoinIterator{rows:leftRows}
		return source,nil
	})
	if err!=nil{t.Fatal(err)}
	right,err:=TableFromRecords(rightRows);if err!=nil{t.Fatal(err)}
	joined,err:=left.JoinLazy(right,[]string{"id"},[]string{"key"},JoinKindInner)
	if err!=nil{t.Fatal(err)}
	if source!=nil{t.Fatal("JoinLazy opened the left source during planning")}
	it,err:=joined.Iterate();if err!=nil{t.Fatal(err)}
	row,ok,err:=it.Next(NewEvaluationContext())
	if err!=nil||!ok{t.Fatalf("first Next: ok=%v err=%v",ok,err)}
	id,_:=row.Field("id")
	if id.String()!="1"{t.Fatalf("first joined id=%s",id)}
	if source.nextCalls!=1{t.Fatalf("left source pulls=%d; want exactly 1",source.nextCalls)}
	if err:=it.Close();err!=nil{t.Fatal(err)}
}

func TestTableJoinLazyRightOuterEmitsUnmatchedBuildRows(t *testing.T){
	left,err:=TableFromRecords([]Value{mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)})})
	if err!=nil{t.Fatal(err)}
	right,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:NumberFromInt64(1)},RecordField{Name:"v",Value:TextValue("hit")}),
		mustRecord(t,RecordField{Name:"key",Value:NumberFromInt64(2)},RecordField{Name:"v",Value:TextValue("miss")}),
	})
	if err!=nil{t.Fatal(err)}
	joined,err:=left.JoinLazy(right,[]string{"id"},[]string{"key"},JoinKindRightOuter)
	if err!=nil{t.Fatal(err)}
	materialized,err:=joined.Materialize(NewEvaluationContext(),0)
	if err!=nil{t.Fatal(err)}
	if materialized.RowCount()!=2{t.Fatalf("right outer rows=%d; want 2",materialized.RowCount())}
	value,_:=materialized.rows[1].Field("v")
	if value.String()!=`"miss"`{t.Fatalf("unmatched right row value=%s",value)}
}

func TestTableJoinLazyCanBeTraversedRepeatedly(t *testing.T){
	left,_:=TableFromRecords([]Value{mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)})})
	right,_:=TableFromRecords([]Value{mustRecord(t,RecordField{Name:"key",Value:NumberFromInt64(1)})})
	joined,err:=left.JoinLazy(right,[]string{"id"},[]string{"key"},JoinKindInner)
	if err!=nil{t.Fatal(err)}
	for i:=0;i<2;i++{
		count,err:=joined.CountRows(NewEvaluationContext())
		if err!=nil||count!=1{t.Fatalf("traversal %d count=%d err=%v",i,count,err)}
	}
}
