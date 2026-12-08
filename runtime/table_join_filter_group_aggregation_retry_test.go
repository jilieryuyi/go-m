package runtime

import (
	"context"
	"errors"
	"testing"
)

type p10994PipelineSource struct {
	rows []Value
	index int
	nextCalls int
	closeCalls int
}
func (it *p10994PipelineSource) Next(*EvaluationContext) (Value,bool,error) {
	it.nextCalls++
	if it.index>=len(it.rows) { return Value{},false,nil }
	row:=it.rows[it.index]; it.index++
	return row,true,nil
}
func (it *p10994PipelineSource) Close() error { it.closeCalls++; return nil }

func TestJoinFilterGroupPublishesCompletedAggregationAfterCancellation(t *testing.T) {
	host,cancel:=context.WithCancel(context.Background())
	source:=&p10994PipelineSource{rows:[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(11)},RecordField{Name:"team",Value:TextValue("Compiler")}),
	}}
	left,err:=NewLazyTable([]TableColumn{{Name:"id"},{Name:"team"}},func()(TableRowIterator,error){return source,nil})
	if err!=nil { t.Fatal(err) }
	right,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"id2",Value:NumberFromInt64(11)},RecordField{Name:"enabled",Value:LogicalValue(true)}),
	})
	if err!=nil { t.Fatal(err) }
	joined,err:=left.JoinLazy(right,[]string{"id"},[]string{"id2"},JoinKindInner)
	if err!=nil { t.Fatal(err) }

	predicateCalls:=0
	predicate:=FunctionValue(&NativeFunction{
		Name:"P10994FilterOnce",Parameters:[]NativeParameter{{Name:"row"}},
		Contextual:func([]Value,*EvaluationContext)(Value,error){ predicateCalls++; return LogicalValue(true),nil },
	})
	filtered,err:=joined.SelectRowsLazy(predicate)
	if err!=nil { t.Fatal(err) }

	aggregateCalls:=0
	aggregation:=TableAggregation{
		Name:"member_count",
		Function:FunctionValue(&NativeFunction{
			Name:"P10994AggregateThenCancel",Parameters:[]NativeParameter{{Name:"group"}},
			Contextual:func([]Value,*EvaluationContext)(Value,error){
				aggregateCalls++
				cancel()
				return NumberFromInt64(1),nil
			},
		}),
	}
	grouped,err:=filtered.GroupLocalStreaming([]string{"team"},[]TableAggregation{aggregation})
	if err!=nil { t.Fatal(err) }
	iterator,err:=grouped.Iterate()
	if err!=nil { t.Fatal(err) }
	defer iterator.Close()

	if _,ok,err:=iterator.Next(NewEvaluationContextWithContext(host));ok||!errors.Is(err,context.Canceled){
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after aggregate callback",ok,err)
	}
	if aggregateCalls!=1 || predicateCalls!=1 || source.nextCalls!=2 {
		t.Fatalf("after cancel aggregate/filter/source Next=%d/%d/%d, want 1/1/2 (row plus EOF)",aggregateCalls,predicateCalls,source.nextCalls)
	}

	row,ok,err:=iterator.Next(NewEvaluationContext())
	if err!=nil||!ok { t.Fatalf("retry Next=(ok=%t, err=%v), want completed group",ok,err) }
	team,found:=row.Field("team")
	if !found { t.Fatal("group result missing team") }
	if got,_:=team.Text();got!="Compiler" { t.Fatalf("team=%q, want Compiler",got) }
	count,found:=row.Field("member_count")
	if !found||count.String()!="1" { t.Fatalf("member_count=%v found=%t, want 1",count,found) }
	if aggregateCalls!=1||predicateCalls!=1 {
		t.Fatalf("callbacks after retry aggregate/filter=%d/%d, want 1/1",aggregateCalls,predicateCalls)
	}
	if source.nextCalls!=2||source.closeCalls!=1 {
		t.Fatalf("source Next/Close=%d/%d, want 2/1",source.nextCalls,source.closeCalls)
	}
	if _,ok,err:=iterator.Next(NewEvaluationContext());err!=nil||ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF",ok,err)
	}
	if source.closeCalls!=1 { t.Fatalf("source Close calls=%d, want exactly once",source.closeCalls) }
}
