package runtime

import (
	"errors"
	"testing"
)

type joinEOFCloseIterator struct {
	closeErr error
	nextCalls int
	closeCalls int
}
func (it *joinEOFCloseIterator) Next(*EvaluationContext) (Value,bool,error) {
	it.nextCalls++
	return Value{},false,nil
}
func (it *joinEOFCloseIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func TestStreamJoinReplaysPermanentProbeFailureAfterCleanup(t *testing.T) {
	readErr:=errors.New("permanent probe failure")
	closeErr:=errors.New("probe cleanup failure")
	source:=&failingCloseJoinIterator{readErr:readErr,closeErr:closeErr}
	iterator:=&streamJoinIterator{left:source,initialized:true}
	var first error
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok||!errors.Is(err,readErr)||!errors.Is(err,closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want both terminal causes",i+1,ok,err)
		}
		if i==0 { first=err } else if err.Error()!=first.Error() {
			t.Fatalf("terminal error changed after cleanup: first=%v second=%v",first,err)
		}
	}
	if source.closeCalls!=1 { t.Fatalf("source Close calls=%d, want 1",source.closeCalls) }
}

func TestStreamJoinClosesProbeAtEOFAndReplaysCloseFailure(t *testing.T) {
	closeErr:=errors.New("probe EOF close failure")
	source:=&joinEOFCloseIterator{closeErr:closeErr}
	right:=&Table{columns:[]TableColumn{{Name:"key"}},rows:[]Value{}}
	iterator:=&streamJoinIterator{
		left:source,
		right:right,
		kind:JoinKindInner,
		leftColumns:[]TableColumn{{Name:"id"}},
		initialized:true,
		rightRows:right,
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok||!errors.Is(err,closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want EOF close failure",i+1,ok,err)
		}
	}
	if source.nextCalls!=1||source.closeCalls!=1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1/1",source.nextCalls,source.closeCalls)
	}
}

func TestStreamJoinSuccessfulEOFClosesProbeExactlyOnce(t *testing.T) {
	source:=&joinEOFCloseIterator{}
	right:=&Table{columns:[]TableColumn{{Name:"key"}},rows:[]Value{}}
	iterator:=&streamJoinIterator{
		left:source,
		right:right,
		kind:JoinKindInner,
		leftColumns:[]TableColumn{{Name:"id"}},
		initialized:true,
		rightRows:right,
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok||err!=nil { t.Fatalf("Next #%d = (ok=%v, err=%v), want clean EOF",i+1,ok,err) }
	}
	if source.nextCalls!=1||source.closeCalls!=1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1/1",source.nextCalls,source.closeCalls)
	}
}
