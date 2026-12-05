package runtime

import (
	"errors"
	"testing"
)

type transformLifecycleSource struct {
	row Value
	readErr error
	closeErr error
	closeCalls int
	delivered bool
}

func (it *transformLifecycleSource) Next(*EvaluationContext) (Value, bool, error) {
	if it.readErr != nil { return Value{}, false, it.readErr }
	if it.delivered { return Value{}, false, nil }
	it.delivered = true
	return it.row, true, nil
}

func (it *transformLifecycleSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func TestTransformTableIteratorAggregatesCallbackAndCloseFailures(t *testing.T) {
	row := retryTestRow(1)
	callbackErr := errors.New("transform callback failed")
	closeErr := errors.New("transform source close failed")
	source := &transformLifecycleSource{row:row, closeErr:closeErr}
	iterator := &transformTableIterator{
		inner:source,
		label:"Table.ExpandRecordColumn",
		transform:func(Value,*EvaluationContext)(Value,error){return Value{},callbackErr},
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err,callbackErr) || !errors.Is(err,closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want callback and close failures",i+1,ok,err)
		}
	}
	if source.closeCalls!=1 { t.Fatalf("source close calls=%d, want 1",source.closeCalls) }
	if !iterator.closed || iterator.inner!=nil || iterator.transform!=nil || iterator.hasPendingRow || iterator.pendingRow.IsValid() {
		t.Fatal("terminal transform iterator retained owned state")
	}
}

func TestTransformTableIteratorReplaysEOFCloseFailure(t *testing.T) {
	closeErr:=errors.New("transform EOF close failed")
	source:=&transformLifecycleSource{closeErr:closeErr}
	iterator:=&transformTableIterator{
		inner:source,
		label:"Table.ExpandRecordColumn",
		transform:func(value Value,_ *EvaluationContext)(Value,error){return value,nil},
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err,closeErr) { t.Fatalf("EOF Next #%d = (ok=%v, err=%v), want close error",i+1,ok,err) }
	}
	if source.closeCalls!=1 { t.Fatalf("source close calls=%d, want 1",source.closeCalls) }
}

func TestTransformTableIteratorKeepsTransientCallbackRetryable(t *testing.T) {
	row:=retryTestRow(9)
	transient:=errors.New("temporary transform callback failure")
	calls:=0
	source:=&transformLifecycleSource{row:row}
	iterator:=&transformTableIterator{
		inner:source,
		label:"Table.ExpandRecordColumn",
		transform:func(value Value,_ *EvaluationContext)(Value,error){
			calls++
			if calls==1 { return Value{},transient }
			return value,nil
		},
	}
	if _,ok,err:=iterator.Next(NewEvaluationContext()); ok || !errors.Is(err,transient) { t.Fatalf("first Next = (ok=%v, err=%v), want transient",ok,err) }
	if source.closeCalls!=0 { t.Fatal("transient failure closed source") }
	if _,ok,err:=iterator.Next(NewEvaluationContext()); err!=nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v)",ok,err) }
	if calls!=2 || source.closeCalls!=0 { t.Fatalf("callback calls=%d source closes=%d, want 2/0",calls,source.closeCalls) }
}
