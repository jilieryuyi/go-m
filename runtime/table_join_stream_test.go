package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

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

func (it *countingJoinIterator) tableIteratorCleanupPending() bool { return false }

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


type closeTrackingJoinIterator struct {
	closeCalls int
	closeErr error
}

func (it *closeTrackingJoinIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *closeTrackingJoinIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *closeTrackingJoinIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinCloseIsIdempotentAndStopsIteration(t *testing.T) {
	source := &closeTrackingJoinIterator{}
	iterator := &streamJoinIterator{left: source}
	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls = %d; want 1", source.closeCalls)
	}
	if iterator.left != nil { t.Fatal("Join retained probe iterator after Close") }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close: ok=%v err=%v; want exhausted", ok, err)
	}
}

func TestStreamJoinClosePreservesUnderlyingError(t *testing.T) {
	want := fmt.Errorf("source close failed")
	source := &closeTrackingJoinIterator{closeErr: want}
	iterator := &streamJoinIterator{left: source}
	if err := iterator.Close(); err != want {
		t.Fatalf("first Close error = %v; want %v", err, want)
	}
	if err := iterator.Close(); err != want {
		t.Fatalf("second Close error = %v; want cached %v", err, want)
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls = %d; want 1", source.closeCalls)
	}
}


func TestStreamJoinInitializationErrorIsStable(t *testing.T) {
	want := fmt.Errorf("right source unavailable")
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	factoryCalls := 0
	right, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return nil, want
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	logInitializationState := func(stage string) {
		validator, ok := iterator.(*validatingTableIterator)
		if !ok {
			t.Logf("%s: iterator=%T", stage, iterator)
			return
		}
		t.Logf("%s: validator inner=%T terminal=%T(%p) close=%T(%p) pending=%T(%p) closed-result=%T(%p)",
			stage, validator.inner,
			validator.terminalErr, validator.terminalErr,
			validator.closeErr, validator.closeErr,
			validator.pendingChildErr, validator.pendingChildErr,
			validator.closedResultErr, validator.closedResultErr,
		)
		if join, ok := validator.inner.(*streamJoinIterator); ok {
			t.Logf("%s: stream-join initialized=%t init-error=%T(%p) terminal=%T(%p) close=%T(%p) pending=%T(%p) closed-result=%T(%p) terminal-reported=%t",
				stage, join.initialized,
				join.initErr, join.initErr,
				join.terminalErr, join.terminalErr,
				join.closeErr, join.closeErr,
				join.pendingChildErr, join.pendingChildErr,
				join.closedResultErr, join.closedResultErr,
				join.terminalErrReportedToClose,
			)
		}
	}
	var firstResult error
	for attempt := 0; attempt < 2; attempt++ {
		_, _, got := iterator.Next(NewEvaluationContext())
		logInitializationState(fmt.Sprintf("after Next attempt %d (error=%T@%p)", attempt+1, got, got))
		if !errors.Is(got, want) {
			t.Fatalf("Next attempt %d error = %v; want original factory cause %v", attempt+1, got, want)
		}
		if attempt == 0 {
			firstResult = got
		} else if got != firstResult {
			t.Fatalf("Next attempt %d error identity changed: got %p, first result %p", attempt+1, got, firstResult)
		}
	}
	if factoryCalls != 1 {
		t.Fatalf("right source factory calls = %d; want exactly one after terminal failure replay", factoryCalls)
	}
}


type failingCloseJoinIterator struct {
	readErr error
	closeErr error
	closeCalls int
}
func (it *failingCloseJoinIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}
func (it *failingCloseJoinIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *failingCloseJoinIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinTerminalErrorClosesAndReleasesBuildState(t *testing.T) {
	readErr := fmt.Errorf("probe read failed")
	closeErr := fmt.Errorf("probe close failed")
	source := &failingCloseJoinIterator{readErr: readErr, closeErr: closeErr}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	iterator := &streamJoinIterator{
		left: source,
		rightRows: right,
		initialized: true,
		buckets: map[string][]int{"1": {0}},
		fallbackRows: []int{0},
		rightMatched: []bool{false},
		candidates: []int{0},
		currentLeft: mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		// Leave the probe row unloaded so Next exercises the failing source read.
		haveLeft: false,
		trackRight: true,
	}
	_, ok, got := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(got, readErr) || !errors.Is(got, closeErr) {
		t.Fatalf("Next = (ok=%v, err=%v); want both read and close errors", ok, got)
	}
	if source.closeCalls != 1 { t.Fatalf("Close calls = %d; want 1", source.closeCalls) }
	if iterator.rightRows != nil || iterator.buckets != nil || iterator.rightMatched != nil ||
		iterator.fallbackRows != nil || iterator.candidates != nil || iterator.currentLeft.IsValid() {
		t.Fatal("Join retained build/probe state after terminal failure")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
		t.Fatalf("Next after terminal close = (ok=%v, err=%v); want replayed read and close errors", ok, err)
	}
}


func TestStreamJoinBuildBudgetFailureCanRetryWithFreshContext(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	// The fixed hash-index header fits, but the first key entry does not.
	// This must not permanently close the iterator or publish a partial index.
	limited := NewEvaluationContextWithLimits(nil, 100, 64)
	if _, ok, got := iterator.Next(limited); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v); want retryable byte-budget error", ok, got)
	}

	row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want first joined row", ok, err)
	}
	id, found := row.Field("id")
	if !found || id.String() != "1" {
		t.Fatalf("retry row id = %v, found=%v; want 1", id, found)
	}
}


func TestStreamJoinProbeCandidateRetriesWithoutSkippingCandidate(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))})
	rightCalls := 0
	rightKey := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			rightCalls++
			if index == 0 && rightCalls == 1 {
				return Value{}, false, ErrEvaluationByteLimit
			}
			if index == 0 {
				return NumberFromInt64(1), true, nil
			}
			return Value{}, false, nil
		},
	},
	}
	rightRow := mustRecord(t, RecordField{Name: "other", Value: rightKey})
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"key"},
		rightKeys: []string{"other"},
		kind: JoinKindInner,
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "other"}},
			rows: []Value{rightRow},
		},
		fallbackRows: []int{0},
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%v err=%v, want retryable byte-budget error", ok, err)
	}
	if iterator.closed {
		t.Fatal("Join closed after retryable candidate comparison error")
	}
	if iterator.candidateIndex != 0 {
		t.Fatalf("candidate cursor advanced to %d after failed comparison, want 0", iterator.candidateIndex)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%v err=%v, want matching row", ok, err)
	}
	key, found := row.Field("key")
	if !found || key.String() != "{1}" {
		t.Fatalf("retried joined key = %v, found=%v; want {1}", key, found)
	}
	if source.nextCalls != 1 {
		t.Fatalf("left source pulls = %d, want exactly one", source.nextCalls)
	}
	if rightCalls < 2 {
		t.Fatalf("right key generator calls = %d, want at least two", rightCalls)
	}
	_ = iterator.Close()
}


func TestStreamJoinProbeDepthFailureCanRetryWithoutClosing(t *testing.T) {
	leftCalls := 0
	leftKey := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(*EvaluationContext, int64) (Value, bool, error) {
			leftCalls++
			if leftCalls == 1 {
				return Value{}, false, ErrEvaluationDepthLimit
			}
			if leftCalls == 2 {
				return NumberFromInt64(1), true, nil
			}
			return Value{}, false, nil
		},
	}}
	leftRow := mustRecord(t, RecordField{Name: "key", Value: leftKey})
	rightRow := mustRecord(t, RecordField{Name: "other", Value: ListValue(NumberFromInt64(1))})
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"key"},
		rightKeys: []string{"other"},
		kind: JoinKindInner,
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "other"}},
			rows: []Value{rightRow},
		},
		fallbackRows: []int{0},
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient depth failure", ok, err)
	}
	if iterator.closed {
		t.Fatal("Join closed after transient probe comparison failure")
	}
	if !iterator.haveLeft || iterator.candidateIndex != 0 {
		t.Fatalf("probe state after failure: haveLeft=%t candidateIndex=%d; want retained row and candidate 0", iterator.haveLeft, iterator.candidateIndex)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want joined row", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("left source pulls = %d, want 1", source.nextCalls)
	}
	if leftCalls < 2 {
		t.Fatalf("left list generator calls = %d, want retry", leftCalls)
	}
	key, found := row.Field("key")
	if !found || key.Kind() != KindList {
		t.Fatalf("joined key = %v, found=%t; want list", key, found)
	}
	_ = iterator.Close()
}


func TestJoinLazyLifecycleAcrossEarlyCloseAndRepeatedTraversal(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "tag", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "tag", Value: TextValue("two")}),
	})
	if err != nil { t.Fatal(err) }

	opened := make([]*lifecycleTestIterator, 0, 2)
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		iterator := &lifecycleTestIterator{rows: append([]Value(nil), leftRows...)}
		opened = append(opened, iterator)
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if len(opened) != 0 { t.Fatal("JoinLazy opened the probe source during planning") }

	first, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	if len(opened) != 1 { t.Fatalf("first traversal source opens=%d, want 1", len(opened)) }
	if err := first.Close(); err != nil { t.Fatalf("early close: %v", err) }
	if opened[0].closeCalls != 1 { t.Fatalf("early close calls=%d, want 1", opened[0].closeCalls) }

	result, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("second traversal: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("second traversal rows=%d, want 2", result.RowCount()) }
	if len(opened) != 2 { t.Fatalf("source opens=%d, want 2", len(opened)) }
	for i, iterator := range opened {
		if iterator.closeCalls != 1 { t.Fatalf("traversal %d source closes=%d, want 1", i, iterator.closeCalls) }
	}
}

func TestJoinLazyExplicitClosePropagatesProbeCloseFailure(t *testing.T) {
	closeFailure := errors.New("join probe close failed")
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	inner := &lifecycleTestIterator{rows: []Value{row}, closeErr: closeFailure}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next: ok=%v err=%v", ok, err)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close error=%v, want probe close failure", err)
	}
	if inner.closeCalls != 1 { t.Fatalf("probe Close calls=%d, want 1", inner.closeCalls) }
}


func TestStreamJoinOutputFieldFailureRetriesSameCandidate(t *testing.T) {
	payloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TextValue("ready"), nil
		})},
	})
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("right key hashable=%t err=%v", hashable, err)
	}
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindFullOuter,
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows: []Value{rightRow},
		},
		buckets: map[string][]int{key: {0}},
		hashable: true,
		trackRight: true,
		rightMatched: []bool{false},
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v), want lazily constructed joined row", ok, err)
	}
	if iterator.closed {
		t.Fatal("Join closed after publishing a lazy output row")
	}
	if iterator.candidateIndex != 1 {
		t.Fatalf("candidate cursor=%d, want 1 after publishing row", iterator.candidateIndex)
	}
	if len(iterator.rightMatched) != 1 || !iterator.rightMatched[0] {
		t.Fatalf("right match bitmap after publishing row = %v, want [true]", iterator.rightMatched)
	}
	if _, found, err := row.FieldWithContext("payload", NewEvaluationContext()); !found || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first payload read = (found=%v, err=%v), want transient output-field error", found, err)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload evaluations after first read = %d, want 1", payloadCalls)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("retry payload read = (found=%v, err=%v), want value", found, err)
	}
	if got, _ := payload.Text(); got != "ready" {
		t.Fatalf("payload=%q, want ready", got)
	}
	if payloadCalls != 2 {
		t.Fatalf("payload evaluations after retry = %d, want 2", payloadCalls)
	}
	if source.nextCalls != 1 {
		t.Fatalf("left source pulls=%d, want exactly 1", source.nextCalls)
	}
	if iterator.candidateIndex != 1 {
		t.Fatalf("candidate cursor=%d, want 1 after lazy field retry", iterator.candidateIndex)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after emitted row = (ok=%v, err=%v), want EOF", ok, err)
	}
	// The iterator must make one additional source call to observe EOF;
	// the already-emitted row must not be pulled or emitted a second time.
	if source.nextCalls != 2 {
		t.Fatalf("left source pulls after EOF=%d, want one row pull plus one EOF poll", source.nextCalls)
	}
	// Exhausting the final matched build row commits the tail and then
	// closes the iterator. Close deliberately resets cursors while dropping
	// retained state, so assert the observable cleanup boundary instead.
	if !iterator.closed || iterator.rightRows != nil || iterator.rightMatched != nil {
		t.Fatalf("after matched tail exhaustion: closed=%t rightRows=%p rightMatched=%v; want closed and released",
			iterator.closed, iterator.rightRows, iterator.rightMatched)
	}
	_ = iterator.Close()
}

func TestStreamJoinCloseReleasesCompositeProbeCacheReservationExactlyOnce(t *testing.T) {
	source := &closeTrackingJoinIterator{}
	owner := NewEvaluationContext()
	cacheBytes, err := tableJoinProbeKeyCacheBytes(3)
	if err != nil { t.Fatal(err) }
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(cacheBytes); err != nil { t.Fatal(err) }

	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"a", "b", "c"},
		rightKeys: []string{"x", "y", "z"},
		currentLeft: mustRecord(t, RecordField{Name:"a", Value:NumberFromInt64(1)}),
		fallbackLeftKeyValues: make([]Value, 3),
		fallbackLeftKeyValueReady: make([]bool, 3),
		fallbackLeftKeyValuesReservation: reservation,
		haveLeft: true,
	}
	if got := owner.BytesConsumed(); got != cacheBytes {
		t.Fatalf("bytes before Close = %d, want %d", got, cacheBytes)
	}

	if err := iterator.Close(); err != nil { t.Fatalf("first Close: %v", err) }
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after first Close = %d, want 0", got)
	}
	if iterator.fallbackLeftKeyValues != nil ||
		iterator.fallbackLeftKeyValueReady != nil ||
		iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("Close retained composite probe-cache storage or reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls = %d, want 1", source.closeCalls)
	}

	if err := iterator.Close(); err != nil { t.Fatalf("second Close: %v", err) }
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated Close = %d, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls after repeated Close = %d, want 1", source.closeCalls)
	}
}


func TestStreamJoinProbeRowReplacementReleasesPreviousCompositeCache(t *testing.T) {
	nextRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	source := &countingJoinIterator{rows: []Value{nextRow}}
	owner := NewEvaluationContext()
	cacheBytes, err := tableJoinProbeKeyCacheBytes(2)
	if err != nil { t.Fatal(err) }
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(cacheBytes); err != nil { t.Fatal(err) }

	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		currentLeft: mustRecord(t, RecordField{Name: "old", Value: NumberFromInt64(1)}),
		fallbackLeftKeyValues: make([]Value, 2),
		fallbackLeftKeyValueReady: make([]bool, 2),
		fallbackLeftKeyValuesReservation: reservation,
		haveLeft: false,
		initialized: true,
		rightRows: &Table{columns: []TableColumn{{Name: "key"}}},
		buckets: map[string][]int{},
		fallbackRows: []int{},
	}
	if got := owner.BytesConsumed(); got != cacheBytes {
		t.Fatalf("bytes before row replacement = %d, want %d", got, cacheBytes)
	}

	ok, err := iterator.loadLeft(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("loadLeft = (ok=%v, err=%v), want next row", ok, err) }
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after row replacement = %d, want 0", got)
	}
	if iterator.fallbackLeftKeyValues != nil ||
		iterator.fallbackLeftKeyValueReady != nil ||
		iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("probe-row replacement retained previous composite cache")
	}
	gotID, found := iterator.currentLeft.Field("id")
	if !found || gotID.String() != "9" {
		t.Fatalf("current probe id = %v, found=%v; want 9", gotID, found)
	}
	if source.nextCalls != 1 {
		t.Fatalf("probe source pulls = %d, want 1", source.nextCalls)
	}
	_ = iterator.Close()
}

func TestStreamJoinPermanentCandidateErrorReleasesCompositeCache(t *testing.T) {
	source := &closeTrackingJoinIterator{}
	owner := NewEvaluationContext()
	cacheBytes, err := tableJoinProbeKeyCacheBytes(1)
	if err != nil { t.Fatal(err) }
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(cacheBytes); err != nil { t.Fatal(err) }

	left := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	right := mustRecord(t, RecordField{Name: "not_key", Value: NumberFromInt64(1)})
	iterator := &streamJoinIterator{
		left: source,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		initialized: true,
		rightRows: &Table{
			columns: []TableColumn{{Name: "not_key"}},
			rows: []Value{right},
		},
		fallbackRows: []int{0},
		candidates: []int{0},
		currentLeft: left,
		haveLeft: true,
		candidateIndex: 0,
		fallbackLeftKeyValues: make([]Value, 1),
		fallbackLeftKeyValueReady: make([]bool, 1),
		fallbackLeftKeyValuesReservation: reservation,
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if err == nil || ok {
		t.Fatalf("Next = (ok=%v, err=%v), want permanent missing-key error", ok, err)
	}
	if !iterator.closed {
		t.Fatal("Join iterator remained open after permanent candidate error")
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after permanent error = %d, want 0", got)
	}
	if iterator.fallbackLeftKeyValues != nil ||
		iterator.fallbackLeftKeyValueReady != nil ||
		iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("permanent error retained composite cache storage")
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls = %d, want 1", source.closeCalls)
	}
}


type panicJoinProbeIterator struct {
	closeErr error
	closeCalls int
}

func (it *panicJoinProbeIterator) Next(*EvaluationContext) (Value, bool, error) {
	panic("join probe source exploded")
}

func (it *panicJoinProbeIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *panicJoinProbeIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinContainsProbeSourceNextPanic(t *testing.T) {
	closeFailure := errors.New("join probe close failed")
	source := &panicJoinProbeIterator{closeErr: closeFailure}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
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
	_, ok, readErr := iterator.Next(NewEvaluationContext())
	if ok || readErr == nil {
		t.Fatalf("Next = (ok=%v, err=%v), want contained probe panic", ok, readErr)
	}
	if !strings.Contains(readErr.Error(), "table iterator Next panicked: join probe source exploded") {
		t.Fatalf("Next error = %v, want probe panic diagnostic", readErr)
	}
	if !errors.Is(readErr, closeFailure) {
		t.Fatalf("Next error = %v, want probe cleanup error", readErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls = %d, want exactly once", source.closeCalls)
	}
	_, _, repeatedErr := iterator.Next(NewEvaluationContext())
	if repeatedErr == nil || !strings.Contains(repeatedErr.Error(), "join probe source exploded") {
		t.Fatalf("repeated Next error = %v, want cached panic diagnostic", repeatedErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls after replay = %d, want exactly once", source.closeCalls)
	}
}

func TestStreamJoinCloseRetriesPendingNestedEqualityCursor(t *testing.T) {
	closeFailure := errors.New("nested table cursor cleanup failed")
	source := &retryableEqualityCloseIterator{closeErr: closeFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: source}},
	}
	iterator := &streamJoinIterator{pendingEquality: state}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Close error = %v, want nested cursor cleanup failure", firstErr)
	}
	if source.calls != 1 || !source.pending {
		t.Fatalf("first cleanup state: calls=%d pending=%v, want 1 and true", source.calls, source.pending)
	}
	if iterator.pendingEquality == nil || !iterator.pendingEquality.hasPendingCleanup() {
		t.Fatal("Join dropped the nested equality cleanup owner after failed Close")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join did not expose nested equality cleanup to its enclosing owner")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close = %v, want successful cleanup", err)
	}
	if source.calls != 2 || source.pending {
		t.Fatalf("retry cleanup state: calls=%d pending=%v, want 2 and false", source.calls, source.pending)
	}
	if iterator.pendingEquality != nil {
		t.Fatal("Join retained nested equality state after cleanup completed")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("Join still reports pending cleanup after nested equality cursor closed")
	}
}


// A failed cancellation rollback must keep the old cache reservation owned.
// Once its byte ledger is repaired, the next key-preparation attempt releases
// that token before reserving storage for the retry context.
func TestStreamJoinCloseRetriesNestedCursorAndReservationCleanupTogether(t *testing.T) {
	closeFailure := errors.New("nested table cursor cleanup failed")
	source := &retryableEqualityCloseIterator{closeErr: closeFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: source}},
	}
	owner := NewEvaluationContext()
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(1); err != nil {
		t.Fatal(err)
	}
	if !owner.releaseBytes(1) {
		t.Fatal("failed to inject reservation refund inconsistency")
	}

	iterator := &streamJoinIterator{
		pendingEquality: state,
		fallbackLeftKeyValues: make([]Value, 1),
		fallbackLeftKeyValueReady: make([]bool, 1),
		fallbackLeftKeyValuesReservation: reservation,
	}
	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeFailure) ||
		!strings.Contains(firstErr.Error(), "join probe key cache release") {
		t.Fatalf("first Close error = %v, want nested cursor and probe-cache cleanup failures", firstErr)
	}
	if source.calls != 1 || !source.pending {
		t.Fatalf("nested cleanup after first Close: calls=%d pending=%v, want 1 and true", source.calls, source.pending)
	}
	if iterator.pendingEquality == nil || !iterator.pendingEquality.hasPendingCleanup() {
		t.Fatal("first Close dropped nested equality cleanup ownership")
	}
	if iterator.fallbackLeftKeyValuesReservation != reservation || reservation.Bytes() != 1 {
		t.Fatal("first Close dropped the failed probe-cache reservation owner")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("first Close did not report combined pending cleanup")
	}

	if err := owner.consumeBytes(1); err != nil {
		t.Fatalf("repair reservation owner ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close = %v, want all retained cleanup to complete", err)
	}
	if source.calls != 2 || source.pending {
		t.Fatalf("nested cleanup after retry: calls=%d pending=%v, want 2 and false", source.calls, source.pending)
	}
	if iterator.pendingEquality != nil {
		t.Fatal("successful retry retained nested equality state")
	}
	if iterator.fallbackLeftKeyValuesReservation != nil || reservation.Bytes() != 0 || owner.BytesConsumed() != 0 {
		t.Fatal("successful retry retained probe-cache reservation or owner charge")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry still reports pending cleanup")
	}
}

func TestStreamJoinProbeCacheRollbackRefundRetriesBeforeReplacement(t *testing.T) {
	oldContext := NewEvaluationContext()
	oldReservation := newRetainedByteReservation(oldContext)
	cacheBytes, err := tableJoinProbeKeyCacheBytes(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := oldReservation.Reserve(cacheBytes); err != nil {
		t.Fatal(err)
	}
	if !oldContext.releaseBytes(cacheBytes) {
		t.Fatal("failed to inject old-context byte-accounting inconsistency")
	}

	iterator := &streamJoinIterator{
		// Exercise the cache-allocation branch directly. This test verifies
		// reservation rollback/replacement, not hash-key extraction.
		strategy:      JoinStrategyNestedLoop,
		leftKeys:      []string{"a", "b"},
		rightKeys:     []string{"x", "y"},
		leftKeyPending: true,
		fallbackRows: []int{0},
		fallbackLeftKeyValuesReservation: oldReservation,
	}
	firstContext := NewEvaluationContext()
	if err := iterator.prepareLeftKey(firstContext); err == nil ||
		!strings.Contains(err.Error(), "join probe key cache rollback retry") {
		t.Fatalf("first prepareLeftKey = %v, want retained rollback refund failure", err)
	}
	if iterator.fallbackLeftKeyValuesReservation != oldReservation ||
		oldReservation.Bytes() != cacheBytes ||
		firstContext.BytesConsumed() != 0 {
		t.Fatal("failed refund did not preserve the original reservation owner")
	}

	if err := oldContext.consumeBytes(cacheBytes); err != nil {
		t.Fatalf("repair old-context ledger: %v", err)
	}
	retryContext := NewEvaluationContext()
	if err := iterator.prepareLeftKey(retryContext); err != nil {
		t.Fatalf("retry prepareLeftKey = %v", err)
	}
	if iterator.fallbackLeftKeyValuesReservation == nil ||
		iterator.fallbackLeftKeyValuesReservation == oldReservation {
		t.Fatal("retry did not replace the refunded cache reservation")
	}
	if oldReservation.Bytes() != 0 || oldContext.BytesConsumed() != 0 {
		t.Fatalf("old reservation bytes=%d old context bytes=%d; want both zero",
			oldReservation.Bytes(), oldContext.BytesConsumed())
	}
	if iterator.fallbackLeftKeyValuesReservation.Context() != retryContext ||
		retryContext.BytesConsumed() != cacheBytes {
		t.Fatalf("new reservation owner=%p context=%p bytes=%d; want retry context and %d bytes",
			iterator.fallbackLeftKeyValuesReservation.Context(), retryContext,
			retryContext.BytesConsumed(), cacheBytes)
	}
	if len(iterator.fallbackLeftKeyValues) != 2 ||
		len(iterator.fallbackLeftKeyValueReady) != 2 ||
		iterator.leftKeyPending {
		t.Fatal("retry did not publish the complete probe-key cache")
	}
	if err := iterator.clearFallbackLeftKeyValues(); err != nil {
		t.Fatalf("release retry cache: %v", err)
	}
	if retryContext.BytesConsumed() != 0 {
		t.Fatalf("retry context retains %d bytes after cleanup", retryContext.BytesConsumed())
	}
}


func TestStreamJoinCloseRetriesProbeCacheReservationRefund(t *testing.T) {
	owner := NewEvaluationContext()
	cacheBytes, err := tableJoinProbeKeyCacheBytes(2)
	if err != nil {
		t.Fatal(err)
	}
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(cacheBytes); err != nil {
		t.Fatal(err)
	}
	// Simulate a damaged owner ledger so the first cleanup cannot refund.
	if !owner.releaseBytes(cacheBytes) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}

	source := &closeTrackingJoinIterator{}
	iterator := &streamJoinIterator{
		left: source,
		fallbackLeftKeyValues: make([]Value, 2),
		fallbackLeftKeyValueReady: make([]bool, 2),
		fallbackLeftKeyValuesReservation: reservation,
	}
	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "join probe key cache release") {
		t.Fatalf("first Close error = %v, want probe-cache refund failure", firstErr)
	}
	if iterator.fallbackLeftKeyValuesReservation != reservation ||
		reservation.Bytes() != cacheBytes ||
		!iterator.tableIteratorCleanupPending() {
		t.Fatal("failed Close did not retain the probe-cache cleanup owner")
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls = %d, want exactly 1", source.closeCalls)
	}

	if err := owner.consumeBytes(cacheBytes); err != nil {
		t.Fatalf("repair owner ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close = %v, want successful refund", err)
	}
	if iterator.fallbackLeftKeyValuesReservation != nil ||
		reservation.Bytes() != 0 ||
		owner.BytesConsumed() != 0 ||
		iterator.tableIteratorCleanupPending() {
		t.Fatal("successful Close retry did not release the retained probe-cache owner")
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls after retry = %d, want exactly 1", source.closeCalls)
	}
}


func TestStreamJoinCloseRetriesIndependentReservationRefunds(t *testing.T) {
	contexts := []*EvaluationContext{
		NewEvaluationContext(), NewEvaluationContext(), NewEvaluationContext(),
		NewEvaluationContext(), NewEvaluationContext(),
	}
	reservations := make([]*retainedByteReservation, len(contexts))
	for i, owner := range contexts {
		reservations[i] = newRetainedByteReservation(owner)
		if err := reservations[i].Reserve(1); err != nil {
			t.Fatalf("reserve owner %d: %v", i, err)
		}
		if !owner.releaseBytes(1) {
			t.Fatalf("damage owner %d byte ledger", i)
		}
	}

	source := &closeTrackingJoinIterator{}
	iterator := &streamJoinIterator{
		left:                             source,
		materializedRightReservation:     reservations[0],
		fallbackLeftKeyValuesReservation: reservations[1],
		outputReservation:                reservations[2],
		indexReservation:                 reservations[3],
		matchTrackingReservation:         reservations[4],
	}
	if err := iterator.Close(); err == nil {
		t.Fatal("first Close succeeded with five damaged reservation ledgers")
	}
	owners := []*retainedByteReservation{
		iterator.materializedRightReservation, iterator.fallbackLeftKeyValuesReservation,
		iterator.outputReservation, iterator.indexReservation, iterator.matchTrackingReservation,
	}
	for i, owner := range owners {
		if owner != reservations[i] {
			t.Fatalf("first Close lost reservation owner %d: owner=%p want=%p", i, owner, reservations[i])
		}
		if owner.Bytes() != 1 {
			t.Fatalf("first Close reservation owner %d bytes=%d, want 1", i, owner.Bytes())
		}
		if err := contexts[i].consumeBytes(1); err != nil {
			t.Fatalf("repair owner %d ledger: %v", i, err)
		}
	}
	if !iterator.tableIteratorCleanupPending() { t.Fatal("first Close did not retain pending cleanup") }
	if source.closeCalls != 1 { t.Fatalf("probe source Close calls = %d, want 1", source.closeCalls) }

	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close = %v, want all independent refunds to succeed", err)
	}
	owners = []*retainedByteReservation{
		iterator.materializedRightReservation, iterator.fallbackLeftKeyValuesReservation,
		iterator.outputReservation, iterator.indexReservation, iterator.matchTrackingReservation,
	}
	for i, owner := range owners {
		if owner != nil || reservations[i].Bytes() != 0 || contexts[i].BytesConsumed() != 0 {
			t.Fatalf("retry did not release reservation %d: owner=%p token bytes=%d context bytes=%d", i, owner, reservations[i].Bytes(), contexts[i].BytesConsumed())
		}
	}
	if iterator.tableIteratorCleanupPending() { t.Fatal("successful Close retry still reports pending cleanup") }
	if source.closeCalls != 1 { t.Fatalf("probe source Close calls after retry = %d, want 1", source.closeCalls) }
}


func TestStreamJoinPublishedOutputReservationRemainsChargedAfterClose(t *testing.T) {
	originalContext := NewEvaluationContext()
	retryContext := NewEvaluationContext()
	iterator := &streamJoinIterator{}
	const outputFields = 2
	const outputBytes = int64(24 + outputFields*24)

	if err := iterator.reserveOutput(originalContext, outputFields); err != nil {
		t.Fatalf("reserve output: %v", err)
	}
	if got := originalContext.BytesConsumed(); got != outputBytes {
		t.Fatalf("original context bytes = %d, want %d", got, outputBytes)
	}

	if err := iterator.reserveOutput(retryContext, outputFields); err != nil {
		t.Fatalf("transfer output reservation: %v", err)
	}
	if got := originalContext.BytesConsumed(); got != 0 {
		t.Fatalf("original context after transfer = %d, want 0", got)
	}
	if got := retryContext.BytesConsumed(); got != outputBytes {
		t.Fatalf("retry context after transfer = %d, want %d", got, outputBytes)
	}

	iterator.commitOutputReservation(false)
	if iterator.outputReservation != nil {
		t.Fatal("published output reservation is still owned by Join")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after publishing output: %v", err)
	}
	if got := retryContext.BytesConsumed(); got != outputBytes {
		t.Fatalf("consumer context after Join Close = %d, want retained output charge %d", got, outputBytes)
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after published output Close")
	}
}


type eofRetryCloseJoinIterator struct {
	closeCalls int
	pending    bool
	closeErr   error
}

func (*eofRetryCloseJoinIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *eofRetryCloseJoinIterator) Close() error {
	it.closeCalls++
	if it.pending {
		it.pending = false
		return nil
	}
	it.pending = true
	return it.closeErr
}

func (it *eofRetryCloseJoinIterator) tableIteratorCleanupPending() bool {
	return it.pending
}



type eofCompletedCloseFailureJoinIterator struct {
	closeCalls int
	closeErr   error
}

func (*eofCompletedCloseFailureJoinIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *eofCompletedCloseFailureJoinIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (*eofCompletedCloseFailureJoinIterator) tableIteratorCleanupPending() bool {
	return false
}


func TestStreamJoinDiscoveredEOFCompletedProbeCloseDiagnosticPrecedesRightTail(t *testing.T) {
	closeFailure := errors.New("discovered EOF probe cleanup completed with diagnostic")
	source := &eofCompletedCloseFailureJoinIterator{closeErr: closeFailure}
	iterator := &streamJoinIterator{
		left:        source,
		initialized: true,
		kind:        JoinKindRightOuter,
		trackRight:  true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows:    []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})},
		},
		rightMatched: []bool{false},
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Next discovering EOF = (ok=%v, err=%v), want completed-close diagnostic", ok, firstErr)
	}
	if source.closeCalls != 1 || iterator.left != nil || !iterator.leftCloseComplete {
		t.Fatalf("after EOF: Close calls=%d left=%T closeComplete=%v, want detached completed child", source.closeCalls, iterator.left, iterator.leftCloseComplete)
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("second Next after completed cleanup = (ok=%v, err=%v), want cached diagnostic", ok, secondErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("completed cleanup was retried: Close calls=%d, want 1", source.closeCalls)
	}
}

func TestStreamJoinEOFCompletedProbeCloseFailureRemainsObservable(t *testing.T) {
	closeFailure := errors.New("EOF probe cleanup completed with diagnostic")
	source := &eofCompletedCloseFailureJoinIterator{closeErr: closeFailure}
	iterator := &streamJoinIterator{
		left:        source,
		leftDone:    true,
		initialized: true,
		kind:        JoinKindRightOuter,
		trackRight:  true,
		leftColumns: []TableColumn{{Name: "id"}},
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}},
			rows:    []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})},
		},
		rightMatched: []bool{false},
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Next after EOF = (ok=%v, err=%v), want cached completed-close diagnostic", ok, firstErr)
	}
	if source.closeCalls != 1 || iterator.left != nil {
		t.Fatalf("after first Next: Close calls=%d left=%T, want one completed Close and detached child", source.closeCalls, iterator.left)
	}
	if iterator.tableIteratorHasPendingOutput() {
		t.Fatal("completed probe Close diagnostic must take precedence over the unmatched right tail")
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("second Next after completed cleanup = (ok=%v, err=%v), want same cached diagnostic", ok, secondErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("cached completed cleanup was retried: Close calls=%d, want 1", source.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close after completed cleanup = %v, want preserved diagnostic", err)
	}
}

func TestStreamJoinEOFProbeCloseFailureCanBeRetriedExplicitly(t *testing.T) {
	closeFailure := errors.New("EOF probe cleanup requires retry")
	source := &eofRetryCloseJoinIterator{closeErr: closeFailure}
	iterator := &streamJoinIterator{
		left:        source,
		initialized: true,
	}

	_, ok, eofErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(eofErr, closeFailure) {
		t.Fatalf("EOF Next = (ok=%v, err=%v), want cleanup-only close failure", ok, eofErr)
	}
	if _, ok := eofErr.(joinCleanupOnlyError); !ok {
		t.Fatalf("EOF error type = %T, want joinCleanupOnlyError", eofErr)
	}
	if source.closeCalls != 1 || !source.pending {
		t.Fatalf("after EOF: child Close calls=%d pending=%v, want 1 and true", source.closeCalls, source.pending)
	}
	if iterator.left != source || !iterator.tableIteratorCleanupPending() {
		t.Fatal("EOF cleanup failure lost ownership of the pending probe iterator")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit Close retry = %v, want successful cleanup", err)
	}
	if source.closeCalls != 2 || source.pending {
		t.Fatalf("after explicit retry: child Close calls=%d pending=%v, want 2 and false", source.closeCalls, source.pending)
	}
	if iterator.left != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful explicit retry retained probe cleanup ownership")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close after recovery = %v, want nil", err)
	}
	if source.closeCalls != 2 {
		t.Fatalf("repeated Close invoked completed child again: calls=%d, want 2", source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after recovered EOF = (ok=%v, err=%v), want clean EOF", ok, err)
	}
}


func TestStreamJoinNextRetriesPendingProbeCleanupAfterEOF(t *testing.T) {
	closeFailure := errors.New("EOF probe cleanup requires retry")
	source := &eofRetryCloseJoinIterator{closeErr: closeFailure}
	iterator := &streamJoinIterator{
		left:        source,
		initialized: true,
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first EOF Next = (ok=%v, err=%v), want cleanup failure", ok, firstErr)
	}
	if _, ok := firstErr.(joinCleanupOnlyError); !ok {
		t.Fatalf("first EOF error type = %T, want joinCleanupOnlyError", firstErr)
	}
	if source.closeCalls != 1 || !source.pending || !iterator.tableIteratorCleanupPending() {
		t.Fatalf("after first Next: close calls=%d child pending=%v join pending=%v; want 1/true/true",
			source.closeCalls, source.pending, iterator.tableIteratorCleanupPending())
	}

	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || retryErr != nil {
		t.Fatalf("second Next after EOF cleanup failure = (ok=%v, err=%v), want clean EOF", ok, retryErr)
	}
	if source.closeCalls != 2 || source.pending {
		t.Fatalf("after Next retry: child Close calls=%d pending=%v, want 2 and false", source.closeCalls, source.pending)
	}
	if iterator.left != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful Next cleanup retry retained probe ownership")
	}

	_, ok, finalErr := iterator.Next(NewEvaluationContext())
	if ok || finalErr != nil {
		t.Fatalf("repeated Next after cleanup recovery = (ok=%v, err=%v), want stable clean EOF", ok, finalErr)
	}
	if source.closeCalls != 2 {
		t.Fatalf("repeated Next reclosed completed child: calls=%d, want 2", source.closeCalls)
	}
}


func TestStreamJoinRightOuterTailPreservesLazyBuildFields(t *testing.T) {
	payloadCalls := 0
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("tail-payload"), nil
		})},
	})
	source := &countingJoinIterator{}
	iterator := &streamJoinIterator{
		left:        source,
		kind:        JoinKindRightOuter,
		initialized: true,
		leftColumns: []TableColumn{{Name: "left_id"}},
		rightRows: &Table{
			columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
			rows:    []Value{rightRow},
		},
		trackRight:   true,
		rightMatched: []bool{false},
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("right tail Next = (ok=%v, err=%v), want unmatched build row", ok, err)
	}
	if payloadCalls != 0 {
		t.Fatalf("right payload evaluations before demand = %d, want 0", payloadCalls)
	}
	if iterator.rightTailIndex != 1 {
		t.Fatalf("right tail cursor = %d, want 1 after publication", iterator.rightTailIndex)
	}
	leftID, found, err := row.FieldWithContext("left_id", NewEvaluationContext())
	if err != nil || !found || leftID.kind != KindNull {
		t.Fatalf("null-extended left field = (%v, found=%v, err=%v), want null", leftID, found, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("right payload = (found=%v, err=%v), want lazy value", found, err)
	}
	if value, _ := payload.Text(); value != "tail-payload" {
		t.Fatalf("right payload = %q, want tail-payload", value)
	}
	if payloadCalls != 1 {
		t.Fatalf("right payload evaluations after demand = %d, want 1", payloadCalls)
	}
	if source.nextCalls != 1 {
		t.Fatalf("probe source pulls = %d, want one EOF observation", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
