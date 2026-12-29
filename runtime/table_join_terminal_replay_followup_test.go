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

func (it *joinEOFCloseIterator) tableIteratorCleanupPending() bool { return false }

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

func TestStreamJoinAggregatesBuildReadAndCloseWithProbeCloseFailures(t *testing.T) {
	buildReadErr := errors.New("join build-side read failed")
	buildCloseErr := errors.New("join build-side close failed")
	probeCloseErr := errors.New("join probe-side close failed")

	buildSource := &failingCloseJoinIterator{readErr: buildReadErr, closeErr: buildCloseErr}
	probeSource := &closeTrackingJoinIterator{closeErr: probeCloseErr}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return probeSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		return buildSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, buildReadErr) ||
			!errors.Is(nextErr, buildCloseErr) || !errors.Is(nextErr, probeCloseErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want build read, build close, and probe close failures",
				attempt+1, ok, nextErr)
		}
	}
	if buildSource.closeCalls != 1 || probeSource.closeCalls != 1 {
		t.Fatalf("source close calls build=%d probe=%d, want exactly once each",
			buildSource.closeCalls, probeSource.closeCalls)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, probeCloseErr) {
		t.Fatalf("Close() after terminal failure = %v, want cached probe close failure", closeErr)
	}
	if buildSource.closeCalls != 1 || probeSource.closeCalls != 1 {
		t.Fatalf("repeated cleanup changed close counts build=%d probe=%d",
			buildSource.closeCalls, probeSource.closeCalls)
	}
}

func TestStreamJoinEveryKindClosesProbeExactlyOnceAtEOF(t *testing.T) {
	right := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{}}
	kinds := []struct {
		name string
		kind JoinKind
		trackRight bool
	}{
		{"inner", JoinKindInner, false},
		{"left outer", JoinKindLeftOuter, false},
		{"right outer", JoinKindRightOuter, true},
		{"full outer", JoinKindFullOuter, true},
		{"left anti", JoinKindLeftAnti, false},
		{"right anti", JoinKindRightAnti, true},
	}

	for _, test := range kinds {
		t.Run(test.name, func(t *testing.T) {
			source := &joinEOFCloseIterator{}
			iterator := &streamJoinIterator{
				left: source,
				right: right,
				kind: test.kind,
				leftColumns: []TableColumn{{Name: "id"}},
				initialized: true,
				rightRows: right,
				trackRight: test.trackRight,
				rightMatched: make([]bool, len(right.rows)),
			}
			for attempt := 0; attempt < 2; attempt++ {
				_, ok, err := iterator.Next(NewEvaluationContext())
				if ok || err != nil {
					t.Fatalf("Next #%d = (ok=%v, err=%v), want clean EOF", attempt+1, ok, err)
				}
			}
			if source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("source calls Next=%d Close=%d, want exactly 1/1", source.nextCalls, source.closeCalls)
			}
		})
	}
}
