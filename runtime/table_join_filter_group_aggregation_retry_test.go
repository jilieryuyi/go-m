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

func (it *p10994PipelineSource) tableIteratorCleanupPending() bool { return false }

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


// P10-1868 checks that aggregation completion is committed independently for
// successive groups when each callback cancels a different consumer context.
func TestJoinFilterGroupCommitsEachCompletedAggregationAcrossContexts(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "team", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "team", Value: TextValue("B")}),
	})
	if err != nil { t.Fatalf("left table: %v", err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatalf("right table: %v", err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }

	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P101868AcceptRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil { t.Fatalf("SelectRowsLazy: %v", err) }

	hostA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	hostB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "member_count",
		Function: FunctionValue(&NativeFunction{
			Name: "P101868CountThenCancel",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok { return Value{}, ErrTypeMismatch }
				count, err := group.CountRows(ctx)
				if err != nil { return Value{}, err }
				if aggregationCalls == 1 { cancelA() }
				if aggregationCalls == 2 { cancelB() }
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"team"}, []TableAggregation{aggregation})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(hostA)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("group A attempt=(ok=%t, err=%v), want cancellation after aggregation", ok, err)
	}
	if aggregationCalls != 1 || predicateCalls != 2 {
		t.Fatalf("after group A cancellation aggregate/predicate=%d/%d, want 1/2", aggregationCalls, predicateCalls)
	}
	rowA, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("group A retry=(ok=%t, err=%v), want row", ok, err) }
	teamA, found := rowA.Field("team")
	countA, countFound := rowA.Field("member_count")
	teamAText, teamAOK := teamA.Text()
	if !found || !countFound || !teamAOK || teamAText != "A" || countA.String() != "1" {
		t.Fatalf("group A result team=%v found=%t count=%v found=%t, want A/1", teamA, found, countA, countFound)
	}
	if aggregationCalls != 1 { t.Fatalf("group A aggregation replayed: calls=%d, want 1", aggregationCalls) }

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(hostB)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("group B attempt=(ok=%t, err=%v), want second cancellation", ok, err)
	}
	if aggregationCalls != 2 || predicateCalls != 2 {
		t.Fatalf("after group B cancellation aggregate/predicate=%d/%d, want 2/2", aggregationCalls, predicateCalls)
	}
	rowB, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("group B retry=(ok=%t, err=%v), want row", ok, err) }
	teamB, found := rowB.Field("team")
	countB, countFound := rowB.Field("member_count")
	teamBText, teamBOK := teamB.Text()
	if !found || !countFound || !teamBOK || teamBText != "B" || countB.String() != "1" {
		t.Fatalf("group B result team=%v found=%t count=%v found=%t, want B/1", teamB, found, countB, countFound)
	}
	if aggregationCalls != 2 || predicateCalls != 2 {
		t.Fatalf("callbacks after group B retry aggregate/predicate=%d/%d, want 2/2", aggregationCalls, predicateCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF=(ok=%t, err=%v), want clean exhaustion", ok, err)
	}
}
