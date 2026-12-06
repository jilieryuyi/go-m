package runtime

import (
	"errors"
	"testing"
)

type groupCloseFailureIterator struct {
	closeErr error
	closeCalls int
}
func (it *groupCloseFailureIterator) Next(*EvaluationContext) (Value,bool,error) {
	return Value{},false,nil
}
func (it *groupCloseFailureIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func TestGroupLazyReplaysExplicitInnerCloseFailureOnNext(t *testing.T) {
	closeErr:=errors.New("group output close failure")
	inner:=&groupCloseFailureIterator{closeErr:closeErr}
	iterator:=&groupLazyIterator{
		inner:inner,
		initialized:true,
		source:&Table{},
		keys:[]string{"key"},
		aggregations:[]TableAggregation{{Name:"count"}},
	}
	if err:=iterator.Close(); !errors.Is(err,closeErr) {
		t.Fatalf("Close() = %v, want inner close failure",err)
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok||!errors.Is(err,closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want replayed close failure",i+1,ok,err)
		}
	}
	if inner.closeCalls!=1 { t.Fatalf("inner Close calls=%d, want 1",inner.closeCalls) }
	if iterator.inner!=nil||iterator.source!=nil||iterator.keys!=nil||iterator.aggregations!=nil {
		t.Fatal("GroupLazy retained owned iterator or plan references after Close")
	}
}
