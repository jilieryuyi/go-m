package runtime

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)


func TestTableIteratorStatsCloseErrorStripsDetachedTerminalAggregate(t *testing.T) {
	readErr := errors.New("detached child read failure")
	closeErr := errors.New("detached child close failure")
	iterator := &validatingTableIterator{
		terminalErr:     readErr,
		pendingChildErr: errors.Join(readErr, closeErr),
	}
	got := tableIteratorNestedStatsCloseError(iterator)
	if !errors.Is(got, closeErr) {
		t.Fatalf("nested CloseError = %v, want detached child close error", got)
	}
	if errors.Is(got, readErr) {
		t.Fatalf("nested CloseError = %v, unexpectedly includes terminal read error", got)
	}
}

func TestCloseHelperDoesNotCacheDetachedChildTerminalCause(t *testing.T) {
	readErr := errors.New("close helper terminal read failure")
	closeErr := errors.New("close helper independent close failure")
	child := TableRowIterator(&validatingTableIterator{
		terminalErr: readErr,
		closeErr:    closeErr,
	})
	var cachedCloseErr error
	if attemptErr := closeTableIteratorOnceAttemptWithNestedStats(&child, &cachedCloseErr); attemptErr != nil {
		t.Fatalf("close attempt error = %v, want completed cleanup", attemptErr)
	}
	if child != nil {
		t.Fatal("completed child was not detached")
	}
	if !errors.Is(cachedCloseErr, closeErr) {
		t.Fatalf("cached CloseError = %v, want independent close error", cachedCloseErr)
	}
	if errors.Is(cachedCloseErr, readErr) {
		t.Fatalf("cached CloseError = %v, unexpectedly includes terminal read error", cachedCloseErr)
	}
}


func TestCloseHelperRetriesRecoveredLocalGroupRefundWithoutCachingHistory(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject retained-reservation accounting inconsistency")
	}

	child := &localGroupStreamingIterator{retainedReservation: reservation}
	var childIterator TableRowIterator = child
	var cachedCloseErr error

	firstAttemptErr := closeTableIteratorOnceAttempt(&childIterator, &cachedCloseErr)
	if firstAttemptErr == nil || !errors.Is(firstAttemptErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first close attempt = %v, want retained-resource cleanup failure", firstAttemptErr)
	}
	if childIterator != child {
		t.Fatal("LocalGroup child was detached while its reservation refund remained pending")
	}
	if cachedCloseErr != nil {
		t.Fatalf("cached CloseError = %v, want retryable refund to remain attempt-local", cachedCloseErr)
	}
	if diagnostic := child.tableIteratorRecoveredCloseDiagnostic(); diagnostic != nil {
		t.Fatalf("recovered diagnostic while reservation is still owned = %v, want nil", diagnostic)
	}

	// Model a parent that already cached the child's failed Close attempt.
	// The successful retry must remove only that recovered child diagnostic,
	// preserving an unrelated failure already owned by the parent.
	parentErr := errors.New("independent parent close failure")
	cachedCloseErr = errors.Join(parentErr, firstAttemptErr)

	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair reservation accounting: %v", err)
	}
	if attemptErr := closeTableIteratorOnceAttempt(&childIterator, &cachedCloseErr); attemptErr != nil {
		t.Fatalf("retry close attempt = %v, want successful cleanup", attemptErr)
	}
	if childIterator != nil {
		t.Fatal("LocalGroup child was not detached after successful refund retry")
	}
	if !errors.Is(cachedCloseErr, parentErr) {
		t.Fatalf("cached CloseError = %v, want independent parent failure preserved", cachedCloseErr)
	}
	if errors.Is(cachedCloseErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("cached CloseError = %v, want recovered LocalGroup refund removed", cachedCloseErr)
	}
	if diagnostic := child.tableIteratorRecoveredCloseDiagnostic(); diagnostic == nil {
		t.Fatal("LocalGroup did not retain its recovered refund history for direct diagnostic inspection")
	}
}


func TestEqualityCloseRetriesRecoveredLocalGroupRefundWithoutCachingHistory(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject retained-reservation accounting inconsistency")
	}

	child := &localGroupStreamingIterator{retainedReservation: reservation}
	pair := valueEqualityPair{leftTableIterator: child}
	var completedErr error
	firstAttemptErr := closeValueEqualityPairTableIterators(&pair, &completedErr)
	if firstAttemptErr == nil || !errors.Is(firstAttemptErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Equality close attempt = %v, want retained-resource cleanup failure", firstAttemptErr)
	}
	if pair.leftTableIterator != child {
		t.Fatal("Equality detached child while its reservation refund remained pending")
	}

	// Model an Equality owner that retained this child's failed cleanup
	// diagnostic. The successful retry must remove only that recovered cause.
	parentErr := errors.New("independent Equality cleanup failure")
	completedErr = errors.Join(parentErr, firstAttemptErr)
	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair reservation accounting: %v", err)
	}
	if retryErr := closeValueEqualityPairTableIterators(&pair, &completedErr); retryErr != nil {
		t.Fatalf("Equality retry close = %v, want successful cleanup", retryErr)
	}
	if pair.leftTableIterator != nil {
		t.Fatal("Equality did not detach child after successful refund retry")
	}
	if !errors.Is(completedErr, parentErr) {
		t.Fatalf("completed cleanup error = %v, want independent Equality error preserved", completedErr)
	}
	if errors.Is(completedErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("completed cleanup error = %v, want recovered child refund removed", completedErr)
	}
	if reservation.Context() != nil || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("reservation not fully refunded: owner=%p bytes=%d balance=%d", reservation.Context(), reservation.Bytes(), ctx.BytesConsumed())
	}
}


func TestTableExecutionStatsFinishCapturesDeferredCloseError(t *testing.T) {
	stats := newTableExecutionStats()
	readErr := errors.New("deferred stats read failure")
	closeErr := errors.New("deferred stats close failure")

	stats.recordNext(false, readErr)
	stats.finish(nil)
	first := stats.Snapshot()
	if !first.Closed {
		t.Fatal("stats were not closed after terminal Next")
	}
	if first.LastError != readErr.Error() {
		t.Fatalf("initial LastError = %q, want %q", first.LastError, readErr)
	}
	if first.CloseError != "" {
		t.Fatalf("initial CloseError = %q, want empty before deferred cleanup", first.CloseError)
	}

	stats.finish(closeErr)
	got := stats.Snapshot()
	if !got.Closed {
		t.Fatal("stats reopened after deferred cleanup")
	}
	if got.CloseError != closeErr.Error() {
		t.Fatalf("CloseError = %q, want %q", got.CloseError, closeErr)
	}
	if got.LastError != readErr.Error() {
		t.Fatalf("LastError changed to %q, want original %q", got.LastError, readErr)
	}
}

func TestTableOperatorElapsedTimeIsAccumulatedAndSnapshotIsDetached(t *testing.T) {
	stats := newTableExecutionStats()
	stats.addOperatorElapsed("Filter", 17*time.Millisecond)
	snapshot := stats.Snapshot()
	if got := snapshot.Operators["Filter"].ElapsedNanoseconds; got != uint64(17*time.Millisecond) {
		t.Fatalf("filter elapsed nanos = %d", got)
	}
	snapshot.Operators["Filter"] = TableOperatorStats{}
	if got := stats.Snapshot().Operators["Filter"].ElapsedNanoseconds; got != uint64(17*time.Millisecond) {
		t.Fatalf("snapshot mutation changed live elapsed time: %d", got)
	}
}

func TestTableIterateWithStatsMeasuresDeliveredRows(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := table.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	if opens != 1 {
		t.Fatalf("source opens = %d, want 1", opens)
	}
	before := stats.Snapshot()
	if before.NextCalls != 0 || before.RowsReturned != 0 || before.Closed {
		t.Fatalf("initial stats = %#v", before)
	}
	for i := 0; i < 2; i++ {
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
			t.Fatalf("Next %d: ok=%v err=%v", i+1, ok, err)
		}
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%v err=%v", ok, err)
	}
	got := stats.Snapshot()
	if got.NextCalls != 3 || got.RowsReturned != 2 || got.NextErrors != 0 || !got.Closed {
		t.Fatalf("final stats = %#v", got)
	}
	if got.Elapsed < 0 || got.Elapsed > time.Minute {
		t.Fatalf("elapsed = %s", got.Elapsed)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if again := stats.Snapshot(); again.NextCalls != 3 || again.RowsReturned != 2 {
		t.Fatalf("stats changed after idempotent close: %#v", again)
	}
}

func TestTableIterateWithStatsCapturesErrorsAndClose(t *testing.T) {
	sourceErr := errors.New("stats source failure")
	closeErr := errors.New("stats close failure")
	inner := &lifecycleTestIterator{nextErr: sourceErr, closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := table.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, gotErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(gotErr, sourceErr) || !errors.Is(gotErr, closeErr) {
		t.Fatalf("Next: ok=%v err=%v", ok, gotErr)
	}
	snapshot := stats.Snapshot()
	if snapshot.NextCalls != 1 || snapshot.RowsReturned != 0 || snapshot.NextErrors != 1 || !snapshot.Closed {
		t.Fatalf("error stats = %#v", snapshot)
	}
	if snapshot.CloseError != closeErr.Error() {
		t.Fatalf("close error = %q, want %q", snapshot.CloseError, closeErr)
	}
	if snapshot.LastError == "" {
		t.Fatal("LastError is empty")
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableIterateWithStatsCapturesEarlyClose(t *testing.T) {
	inner := &lifecycleTestIterator{}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := table.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	got := stats.Snapshot()
	if !got.Closed || got.NextCalls != 0 || got.RowsReturned != 0 {
		t.Fatalf("early-close stats = %#v", got)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
	}
}

func TestTableIterateWithStatsCapturesOperatorCounters(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "secret", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "secret", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "secret", Value: TextValue("c")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "secret", Value: TextValue("d")}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "secret"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	filtered, err := projected.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "GreaterThanTwo", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, _ := args[0].Field("id")
			return LogicalValue(id.String() == "3" || id.String() == "4"), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	windowed, err := filtered.SliceRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := windowed.IterateWithStats()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("Next: ok=%v err=%v", ok, err) }
	id, _ := row.Field("id")
	if id.String() != "4" { t.Fatalf("row id = %s, want 4", id) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%v err=%v", ok, err)
	}
	got := stats.Snapshot()
	project := got.Operators["Project"]
	if project.RowsIn != 4 || project.RowsOut != 4 {
		t.Fatalf("project stats = %#v", project)
	}
	filter := got.Operators["Filter"]
	if filter.RowsIn != 4 || filter.RowsOut != 2 || filter.RowsRejected != 2 || filter.PredicateEvaluations != 4 {
		t.Fatalf("filter stats = %#v", filter)
	}
	window := got.Operators["Window"]
	if window.RowsIn != 2 || window.RowsSkipped != 1 || window.RowsOut != 1 {
		t.Fatalf("window stats = %#v", window)
	}
	if got.RowsReturned != 1 { t.Fatalf("public rows returned = %d, want 1", got.RowsReturned) }
	// Each unique operator kind is attributed to its stable logical plan node.
	if got.Nodes["n0"].RowsIn != 2 || got.Nodes["n0"].RowsOut != 1 {
		t.Fatalf("window node stats = %#v", got.Nodes["n0"])
	}
	if got.Nodes["n0.0"].RowsIn != 4 || got.Nodes["n0.0"].RowsOut != 2 {
		t.Fatalf("filter node stats = %#v", got.Nodes["n0.0"])
	}
	if got.Nodes["n0.0.0"].RowsIn != 4 || got.Nodes["n0.0.0"].RowsOut != 4 {
		t.Fatalf("project node stats = %#v", got.Nodes["n0.0.0"])
	}
	if got.NodeOperations["n0.0.0"] != "SelectColumns" {
		t.Fatalf("Project counters attributed to logical operation %q, want SelectColumns; node operations = %#v", got.NodeOperations["n0.0.0"], got.NodeOperations)
	}
	if got.Operators["Project"] != got.Nodes["n0.0.0"] {
		t.Fatalf("Project aggregate/node counters diverged: operator=%#v node=%#v", got.Operators["Project"], got.Nodes["n0.0.0"])
	}
	// Snapshot maps are detached: caller mutation must not affect live stats.
	project.RowsIn = 999
	if stats.Snapshot().Operators["Project"].RowsIn != 4 {
		t.Fatal("operator snapshot aliases internal statistics")
	}
}

func TestTableIterateWithStatsCapturesJoinBuildProbeAndMatchCounters(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("hit")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("unmatched")}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := joined.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
		count++
	}
	if count != 2 { t.Fatalf("joined rows = %d, want 2", count) }
	got := stats.Snapshot().Operators["Join"]
	if got.BuildRows != 2 || got.ProbeRows != 2 || got.CandidatePairs != 1 ||
		got.Matches != 1 || got.UnmatchedLeft != 1 || got.UnmatchedRight != 1 {
		t.Fatalf("join counters = %#v", got)
	}
	// Two distinct numeric keys encode to four bytes each: 64-byte map base,
	// two (4+88)-byte key entries, two 8-byte row slots, and 66 bytes for
	// right-side match tracking. These are deterministic budget estimates.
	if got.JoinHashDistinctKeys != 2 {
		t.Fatalf("join distinct hash keys = %d, want 2", got.JoinHashDistinctKeys)
	}
	if got.JoinHashIndexBytes != 264 || got.JoinMatchTrackingBytes != 66 {
		t.Fatalf("join memory counters = %#v, want hash=264 match=66", got)
	}
	if node := stats.Snapshot().Nodes["n0"]; node.BuildRows != 2 || node.ProbeRows != 2 || node.Matches != 1 || node.JoinHashIndexBytes != got.JoinHashIndexBytes || node.JoinHashDistinctKeys != got.JoinHashDistinctKeys || node.JoinMatchTrackingBytes != got.JoinMatchTrackingBytes {
		t.Fatalf("join logical node stats = %#v, aggregate = %#v", node, got)
	}
}

func TestTableIterateWithStatsCapturesLocalStreamingGroupCounters(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "category", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "category", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(20)}),
		mustRecord(t, RecordField{Name: "category", Value: TextValue("b")}, RecordField{Name: "value", Value: NumberFromInt64(30)}),
	})
	if err != nil { t.Fatal(err) }
	countGroupRows := FunctionValue(&NativeFunction{
		Name: "CountGroupRows", Parameters: []NativeParameter{{Name: "group"}},
		Implementation: func(args []Value) (Value, error) {
			group, ok := args[0].Table()
			if !ok { return Value{}, ErrTypeMismatch }
			count, countErr := group.CountRows(NewEvaluationContext())
			if countErr != nil { return Value{}, countErr }
			return NumberFromInt64(count), nil
		},
	})
	grouped, err := source.GroupLocalStreaming([]string{"category"}, []TableAggregation{{Name: "count", Function: countGroupRows, TypeName: "number"}})
	if err != nil { t.Fatal(err) }
	iterator, stats, err := grouped.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
		count++
	}
	if count != 2 { t.Fatalf("groups returned = %d, want 2", count) }
	got := stats.Snapshot().Operators["Group"]
	if got.RowsIn != 3 || got.GroupRows != 3 || got.Groups != 2 || got.RowsOut != 2 || got.AggregationCalls != 2 {
		t.Fatalf("group counters = %#v", got)
	}
	if node := stats.Snapshot().Nodes["n0"]; node.RowsIn != 3 || node.GroupRows != 3 || node.Groups != 2 || node.RowsOut != 2 {
		t.Fatalf("group logical node stats = %#v", node)
	}
}

func TestTableIterateWithStatsCapturesDistinctCountersAndIndexBudget(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(2)}),
	}); if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy(); if err != nil { t.Fatal(err) }
	iterator, stats, err := distinct.IterateWithStats(); if err != nil { t.Fatal(err) }
	for { _, ok, nextErr := iterator.Next(NewEvaluationContext()); if nextErr != nil { t.Fatal(nextErr) }; if !ok { break } }
	got := stats.Snapshot().Operators["Distinct"]
	if got.RowsIn != 3 || got.RowsOut != 2 || got.RowsRejected != 1 { t.Fatalf("distinct counters = %#v",got) }
	node := stats.Snapshot().Nodes["n0"]
	if node.RowsIn != got.RowsIn || node.RowsOut != got.RowsOut || node.RowsRejected != got.RowsRejected || node.DistinctHashIndexBytes != got.DistinctHashIndexBytes { t.Fatalf("distinct node stats=%#v aggregate=%#v", node, got) }
	if got.DistinctHashIndexBytes <= 64 { t.Fatalf("distinct hash estimate=%d",got.DistinctHashIndexBytes) }
}

func TestDistinctLazyEmitsIncrementallyAndTracksStats(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(2)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator,error) {
		return &countingDistinctRows{rows:rows, consumed:&consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy(); if err != nil { t.Fatal(err) }
	iterator, stats, err := distinct.IterateWithStats(); if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next ok=%v err=%v",ok,err) }
	id,_ := row.Field("id"); if id.String()!="1" { t.Fatalf("first id=%s",id) }
	if consumed != 1 { t.Fatalf("consumed=%d want 1",consumed) }
	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second Next ok=%v err=%v",ok,err) }
	if consumed != 3 { t.Fatalf("consumed=%d want 3",consumed) }
	for { _, ok, err = iterator.Next(NewEvaluationContext()); if err != nil { t.Fatal(err) }; if !ok { break } }
	got := stats.Snapshot().Operators["Distinct"]
	if got.RowsIn != 3 || got.RowsOut != 2 || got.RowsRejected != 1 { t.Fatalf("stats=%#v",got) }
	if got.DistinctHashIndexBytes <= 64 { t.Fatalf("hash index estimate=%d",got.DistinctHashIndexBytes) }
}

type countingDistinctRows struct { rows []Value; index int; consumed *int }
func (it *countingDistinctRows) Next(ctx *EvaluationContext) (Value,bool,error) {
	if it.index>=len(it.rows) { return Value{},false,nil }
	row:=it.rows[it.index]; it.index++; *it.consumed=it.index; return row,true,nil
}
func (it *countingDistinctRows) Close() error { return nil }

func (it *countingDistinctRows) tableIteratorCleanupPending() bool { return false }

func TestTableIterateWithStatsCapturesLocalGroupRetainedState(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key",Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key",Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key",Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	count := FunctionValue(&NativeFunction{Name:"Count",Parameters:[]NativeParameter{{Name:"t"}},Implementation:func(args []Value)(Value,error){
		group,ok:=args[0].Table(); if !ok { return Value{},ErrTypeMismatch }
		n,err:=group.CountRows(NewEvaluationContext()); if err!=nil{return Value{},err}; return NumberFromInt64(n),nil
	}})
	grouped,err:=source.GroupLocalStreaming([]string{"key"},[]TableAggregation{{Name:"count",Function:count}}); if err!=nil{t.Fatal(err)}
	iterator,stats,err:=grouped.IterateWithStats(); if err!=nil{t.Fatal(err)}
	for { _,ok,nextErr:=iterator.Next(NewEvaluationContext()); if nextErr!=nil{t.Fatal(nextErr)}; if !ok{break} }
	got:=stats.Snapshot().Operators["Group"]
	if got.GroupRetainedRows!=3 || got.GroupRetainedBytes!=72 { t.Fatalf("local retained state=%#v, want rows=3 bytes=72",got) }
	if got.RowsIn!=3 || got.GroupRows!=3 || got.RowsOut!=2 { t.Fatalf("local group counters=%#v",got) }
	node:=stats.Snapshot().Nodes["n0"]
	if node.GroupRetainedRows!=got.GroupRetainedRows || node.GroupRetainedBytes!=got.GroupRetainedBytes || node.RowsIn!=got.RowsIn || node.RowsOut!=got.RowsOut || node.ElapsedNanoseconds==0 { t.Fatalf("local Group node stats=%#v aggregate=%#v",node,got) }
}

func TestTableExplainAnalyzeReturnsPlanAndTraversalStats(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy()
	if err != nil { t.Fatal(err) }
	report, err := distinct.ExecuteExplainAnalyze(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if report.Plan.Operation!="Distinct" { t.Fatalf("plan operation=%q",report.Plan.Operation) }
	if report.Stats.RowsReturned!=2 || !report.Stats.Closed { t.Fatalf("execution stats=%#v",report.Stats) }
	got:=report.Stats.Operators["Distinct"]
	if got.RowsIn!=3 || got.RowsOut!=2 || got.RowsRejected!=1 { t.Fatalf("distinct stats=%#v",got) }
	if node := report.Stats.Nodes["n0"]; node.RowsIn != 3 || node.RowsOut != 2 || node.RowsRejected != 1 {
		t.Fatalf("distinct plan node stats=%#v", node)
	}
}

func TestTableExplainAnalyzeReturnsPartialStatsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	eval:=NewEvaluationContextWithContext(ctx)
	source,err:=TableFromRecords([]Value{mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)})})
	if err!=nil { t.Fatal(err) }
	report,err:=source.ExecuteExplainAnalyze(eval)
	if !errors.Is(err,context.Canceled) { t.Fatalf("error=%v, want canceled",err) }
	if !report.Stats.Closed || report.Stats.NextErrors!=0 { t.Fatalf("partial stats=%#v; cancellation is checked before iterator Next",report.Stats) }
}


func TestTableExecutionStatsMarksRepeatedOperatorKindsUnattributed(t *testing.T) {
	plan := TablePlanNode{
		ID: "n0", Operation: "Filter",
		Children: []TablePlanNode{
			{ID: "n0.0", Operation: "Filter"},
		},
	}
	stats := newTableExecutionStats(plan)
	stats.addOperator("Filter", TableOperatorStats{RowsIn: 7, RowsOut: 5})
	snapshot := stats.Snapshot()
	if snapshot.Operators["Filter"].RowsIn != 7 {
		t.Fatalf("aggregate filter stats = %#v", snapshot.Operators["Filter"])
	}
	if len(snapshot.Nodes) != 0 {
		t.Fatalf("ambiguous filter nodes were attributed: %#v", snapshot.Nodes)
	}
	if len(snapshot.UnattributedOperators) != 1 || snapshot.UnattributedOperators[0] != "Filter" {
		t.Fatalf("unattributed operators = %#v", snapshot.UnattributedOperators)
	}
}

func TestTablePhysicalIteratorMapsFusedLogicalOperations(t *testing.T) {
	plan := TablePlanNode{
		ID: "n0", Operation: "Filter",
		Children: []TablePlanNode{
			{ID: "n0.0", Operation: "Project",
				Children: []TablePlanNode{{ID: "n0.0.0", Operation: "LazySource"}}},
		},
	}
	iterator := &projectFilterTableIterator{inner: &sliceTableIterator{}}
	nodes := describePhysicalTableIterators(iterator, plan, nil)
	if len(nodes) != 1 {
		t.Fatalf("physical nodes = %#v", nodes)
	}
	node := nodes[0]
	if node.ID != "p0" || node.Iterator != "FusedProjectFilter" || node.MappingStatus != "candidate" {
		t.Fatalf("physical node = %#v", node)
	}
	if len(node.LogicalOperations) != 2 || node.LogicalOperations[0] != "Project" || node.LogicalOperations[1] != "Filter" {
		t.Fatalf("logical operations = %#v", node.LogicalOperations)
	}
	if len(node.LogicalNodeIDs) != 2 || node.LogicalNodeIDs[0] != "n0" || node.LogicalNodeIDs[1] != "n0.0" {
		t.Fatalf("logical node candidates = %#v", node.LogicalNodeIDs)
	}
}

func TestTablePhysicalIteratorMarksRepeatedLogicalCandidatesAmbiguous(t *testing.T) {
	plan := TablePlanNode{
		ID: "n0", Operation: "Filter",
		Children: []TablePlanNode{{ID: "n0.0", Operation: "Filter"}},
	}
	nodes := describePhysicalTableIterators(&fusedFilterTableIterator{inner: &sliceTableIterator{}}, plan, nil)
	if len(nodes) != 1 || nodes[0].MappingStatus != "ambiguous" {
		t.Fatalf("physical mapping = %#v", nodes)
	}
	if len(nodes[0].LogicalNodeIDs) != 2 {
		t.Fatalf("logical candidates = %#v", nodes[0].LogicalNodeIDs)
	}
	filterIDs := nodes[0].LogicalNodeIDsByOperation["Filter"]
	if len(filterIDs) != 2 || filterIDs[0] != "n0" || filterIDs[1] != "n0.0" {
		t.Fatalf("per-operation Filter candidates = %#v", filterIDs)
	}
}

func TestTableExecutionStatsSnapshotDetachesPhysicalMappings(t *testing.T) {
	stats := newTableExecutionStats()
	stats.physicalNodes = []TablePhysicalNode{{
		ID: "p0", Iterator: "FusedProjectFilter",
		LogicalOperations: []string{"Project", "Filter"},
		LogicalNodeIDsByOperation: map[string][]string{"Project": {"n0"}, "Filter": {"n0.0"}},
		LogicalNodeIDs: []string{"n0", "n0.0"}, MappingStatus: "candidate",
	}}
	snapshot := stats.Snapshot()
	snapshot.PhysicalNodes[0].LogicalNodeIDs[0] = "changed"
	snapshot.PhysicalNodes[0].LogicalOperations[0] = "changed"
	snapshot.PhysicalNodes[0].LogicalNodeIDsByOperation["Project"][0] = "changed"
	if got := stats.Snapshot().PhysicalNodes[0]; got.LogicalNodeIDs[0] != "n0" || got.LogicalOperations[0] != "Project" || got.LogicalNodeIDsByOperation["Project"][0] != "n0" {
		t.Fatalf("snapshot mutation changed live physical mappings: %#v", got)
	}
}

func TestFusedProjectFilterAttributesCountersToEachLogicalNode(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "secret", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "secret", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "secret", Value: TextValue("c")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "secret", Value: TextValue("d")}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "secret"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	filtered, err := projected.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "GreaterThanTwo", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, _ := args[0].Field("id")
			return LogicalValue(id.String() == "3" || id.String() == "4"), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	iterator, stats, err := filtered.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	count := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
		count++
	}
	if count != 2 { t.Fatalf("rows returned = %d, want 2", count) }
	got := stats.Snapshot()
	filter := got.Nodes["n0"]
	if filter.RowsIn != 4 || filter.RowsOut != 2 || filter.RowsRejected != 2 || filter.PredicateEvaluations != 4 {
		t.Fatalf("filter logical node stats = %#v", filter)
	}
	project := got.Nodes["n0.0"]
	if project.RowsIn != 4 || project.RowsOut != 4 {
		t.Fatalf("project logical node stats = %#v", project)
	}
	if got.Operators["Filter"] != filter || got.Operators["Project"] != project {
		t.Fatalf("aggregate/node counters diverged: operators=%#v nodes=%#v", got.Operators, got.Nodes)
	}
}


func TestSelectColumnsProjectStatsAliasPreservesNodeIdentityAndAmbiguity(t *testing.T) {
	plan := TablePlanNode{ID: "n0", Operation: "SelectColumns"}
	stats := newTableExecutionStats(plan)
	delta := TableOperatorStats{RowsIn: 3, RowsOut: 3}
	stats.addOperator("Project", delta)
	got := stats.Snapshot()
	if got.Operators["Project"] != delta {
		t.Fatalf("Project aggregate = %#v, want %#v", got.Operators["Project"], delta)
	}
	if got.Nodes["n0"] != delta {
		t.Fatalf("SelectColumns node stats = %#v, want %#v", got.Nodes["n0"], delta)
	}

	ambiguousPlan := TablePlanNode{
		ID: "n0", Operation: "SelectColumns",
		Children: []TablePlanNode{{ID: "n0.0", Operation: "SelectColumns"}},
	}
	ambiguous := newTableExecutionStats(ambiguousPlan)
	ambiguous.addOperator("Project", delta)
	ambiguousSnapshot := ambiguous.Snapshot()
	if ambiguousSnapshot.Operators["Project"] != delta {
		t.Fatalf("ambiguous Project aggregate = %#v, want %#v", ambiguousSnapshot.Operators["Project"], delta)
	}
	if len(ambiguousSnapshot.Nodes) != 0 {
		t.Fatalf("ambiguous SelectColumns nodes received arbitrary attribution: %#v", ambiguousSnapshot.Nodes)
	}
}

func TestTablePhysicalIteratorMapsSelectColumnsToProjectCandidate(t *testing.T) {
	iterator := &transformTableIterator{label: "Table.SelectColumns", inner: &sliceTableIterator{}}
	plan := TablePlanNode{ID: "n0", Operation: "SelectColumns"}
	nodes := describePhysicalTableIterators(iterator, plan, nil)
	if len(nodes) != 1 {
		t.Fatalf("physical nodes = %#v", nodes)
	}
	node := nodes[0]
	if node.MappingStatus != "exact" || !reflect.DeepEqual(node.LogicalOperations, []string{"Project"}) ||
		!reflect.DeepEqual(node.LogicalNodeIDsByOperation["Project"], []string{"n0"}) {
		t.Fatalf("SelectColumns physical mapping = %#v", node)
	}

	// A Project adapter cannot be attributed to one SelectColumns node when
	// the logical plan contains multiple candidates. Preserve every candidate
	// and surface the ambiguity instead of choosing one by traversal order.
	ambiguousPlan := TablePlanNode{
		ID: "n0", Operation: "SelectColumns",
		Children: []TablePlanNode{{ID: "n0.0", Operation: "SelectColumns"}},
	}
	ambiguousNodes := describePhysicalTableIterators(iterator, ambiguousPlan, nil)
	if len(ambiguousNodes) != 1 {
		t.Fatalf("ambiguous physical nodes = %#v", ambiguousNodes)
	}
	ambiguousNode := ambiguousNodes[0]
	if ambiguousNode.MappingStatus != "ambiguous" ||
		!reflect.DeepEqual(ambiguousNode.LogicalNodeIDsByOperation["Project"], []string{"n0", "n0.0"}) {
		t.Fatalf("ambiguous SelectColumns physical mapping = %#v", ambiguousNode)
	}
	summary := SummarizeTablePhysicalMappings(TableExecutionStatsSnapshot{PhysicalNodes: ambiguousNodes})
	if summary.Ambiguous != 1 || !reflect.DeepEqual(summary.AmbiguousOperations, []string{"Project"}) {
		t.Fatalf("ambiguous physical mapping summary = %#v", summary)
	}
}

func TestTablePhysicalIteratorUsesExactOnlyForOneToOneMapping(t *testing.T) {
	plan := TablePlanNode{ID: "n0", Operation: "Filter"}
	nodes := describePhysicalTableIterators(&filterTableIterator{inner: &sliceTableIterator{}}, plan, nil)
	if len(nodes) != 1 {
		t.Fatalf("physical nodes = %#v", nodes)
	}
	if nodes[0].MappingStatus != "exact" || len(nodes[0].LogicalNodeIDs) != 1 || nodes[0].LogicalNodeIDs[0] != "n0" {
		t.Fatalf("one-to-one physical mapping = %#v", nodes[0])
	}
}

func TestMergeTableOperatorStatsSaturatesInsteadOfWrapping(t *testing.T) {
	max := ^uint64(0)
	current := TableOperatorStats{
		RowsIn: max - 2,
		GroupRetainedBytes: max - 10,
		JoinHashIndexBytes: max - 1,
		ElapsedNanoseconds: max,
	}
	delta := TableOperatorStats{
		RowsIn:             3,
		GroupRetainedBytes: 11,
		JoinHashIndexBytes: 2,
		ElapsedNanoseconds: 1,
	}
	got := mergeTableOperatorStats(current, delta)
	if got.RowsIn != max || got.GroupRetainedBytes != max || got.JoinHashIndexBytes != max || got.ElapsedNanoseconds != max {
		t.Fatalf("statistics wrapped instead of saturating: %#v", got)
	}
	got = mergeTableOperatorStats(TableOperatorStats{RowsOut: 4}, TableOperatorStats{RowsOut: 7})
	if got.RowsOut != 11 { t.Fatalf("non-overflowing counter=%d, want 11", got.RowsOut) }
}

func TestTableExecutionStatsLifecycleCountersSaturate(t *testing.T) {
	max := ^uint64(0)
	stats := &TableExecutionStats{
		started: time.Now(),
		nextCalls: max,
		rowsReturned: max - 1,
		nextErrors: max,
	}
	stats.beginNext()
	stats.recordNext(true, nil)
	stats.recordNext(false, errors.New("next failed"))
	got := stats.Snapshot()
	if got.NextCalls != max || got.RowsReturned != max || got.NextErrors != max {
		t.Fatalf("lifecycle counters wrapped: %#v", got)
	}
}


func TestTableExecutionStatsConcurrentSnapshotsAreMonotonic(t *testing.T) {
	const workers = 8
	const iterations = 1000
	stats := newTableExecutionStats()
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				stats.beginNext()
				stats.recordNext(true, nil)
			}
		}()
	}
	go func() {
		wg.Wait()
		close(done)
	}()
	var previous TableExecutionStatsSnapshot
	for {
		select {
		case <-done:
			goto finished
		default:
		}
		current := stats.Snapshot()
		if current.NextCalls < previous.NextCalls || current.RowsReturned < previous.RowsReturned || current.NextErrors < previous.NextErrors {
			t.Fatalf("snapshot counters moved backwards: previous=%#v current=%#v", previous, current)
		}
		previous = current
	}
finished:
	got := stats.Snapshot()
	want := uint64(workers * iterations)
	if got.NextCalls != want || got.RowsReturned != want || got.NextErrors != 0 {
		t.Fatalf("final concurrent counters = calls:%d rows:%d errors:%d, want calls/rows=%d and errors=0",
			got.NextCalls, got.RowsReturned, got.NextErrors, want)
	}
}


func TestMergeTableOperatorStatsSaturatesEveryCounter(t *testing.T) {
	max := ^uint64(0)
	nearMax := max - 1
	current := TableOperatorStats{
		RowsIn: nearMax, RowsOut: nearMax, RowsRejected: nearMax, RowsSkipped: nearMax,
		PredicateEvaluations: nearMax, BuildRows: nearMax, ProbeRows: nearMax,
		CandidatePairs: nearMax, Matches: nearMax, UnmatchedLeft: nearMax,
		UnmatchedRight: nearMax, Groups: nearMax, GroupRows: nearMax,
		AggregationCalls: nearMax, AccumulatorAdds: nearMax,
		GroupAccumulatorBytes: nearMax, GroupRetainedRows: nearMax,
		GroupRetainedBytes: nearMax, GroupHashIndexBytes: nearMax,
		DistinctHashIndexBytes: nearMax, DistinctFallbackBytes: nearMax,
		DistinctFallbackComparisons: nearMax, JoinHashIndexBytes: nearMax,
		JoinMatchTrackingBytes: nearMax, JoinFallbackIndexBytes: nearMax,
		ElapsedNanoseconds: nearMax,
	}
	delta := current
	got := mergeTableOperatorStats(current, delta)
	want := TableOperatorStats{
		RowsIn: max, RowsOut: max, RowsRejected: max, RowsSkipped: max,
		PredicateEvaluations: max, BuildRows: max, ProbeRows: max,
		CandidatePairs: max, Matches: max, UnmatchedLeft: max,
		UnmatchedRight: max, Groups: max, GroupRows: max,
		AggregationCalls: max, AccumulatorAdds: max,
		GroupAccumulatorBytes: max, GroupRetainedRows: max,
		GroupRetainedBytes: max, GroupHashIndexBytes: max,
		DistinctHashIndexBytes: max, DistinctFallbackBytes: max,
		DistinctFallbackComparisons: max, JoinHashIndexBytes: max,
		JoinMatchTrackingBytes: max, JoinFallbackIndexBytes: max,
		ElapsedNanoseconds: max,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("not every operator counter saturated: got=%#v want=%#v", got, want)
	}
}


func TestSummarizeTablePhysicalMappingsReportsConfidenceAndSortedOperations(t *testing.T) {
	snapshot := TableExecutionStatsSnapshot{PhysicalNodes: []TablePhysicalNode{
		{ID: "p0", MappingStatus: "exact", LogicalOperations: []string{"Distinct"}, LogicalNodeIDsByOperation: map[string][]string{"Distinct": {"n0"}}},
		{ID: "p1", MappingStatus: "candidate", LogicalOperations: []string{"Project", "Filter"}, LogicalNodeIDsByOperation: map[string][]string{"Project": {"n1"}, "Filter": {"n2"}}},
		{ID: "p2", MappingStatus: "ambiguous", LogicalOperations: []string{"Filter", "Join"}, LogicalNodeIDsByOperation: map[string][]string{"Filter": {"n3", "n4"}, "Join": {"n5"}}},
		{ID: "p3", MappingStatus: "unmapped", LogicalOperations: []string{"Window", "Group"}, LogicalNodeIDsByOperation: map[string][]string{"Window": {}, "Group": {}}},
	}}
	got := SummarizeTablePhysicalMappings(snapshot)
	if got.PhysicalNodes != 4 || got.Exact != 1 || got.Candidate != 1 || got.Ambiguous != 1 || got.Unmapped != 1 {
		t.Fatalf("mapping summary counts = %#v", got)
	}
	if !reflect.DeepEqual(got.AmbiguousOperations, []string{"Filter"}) {
		t.Fatalf("ambiguous operations = %#v", got.AmbiguousOperations)
	}
	if !reflect.DeepEqual(got.UnmappedOperations, []string{"Group", "Window"}) {
		t.Fatalf("unmapped operations = %#v", got.UnmappedOperations)
	}
	// Summary owns its slices and remains stable if the source snapshot changes.
	snapshot.PhysicalNodes[2].LogicalNodeIDsByOperation["Filter"][0] = "changed"
	if !reflect.DeepEqual(got.AmbiguousOperations, []string{"Filter"}) {
		t.Fatalf("summary changed with source snapshot: %#v", got)
	}
}


// P7-909: a Window → Filter → Project pipeline must retain the full source
// record for predicate evaluation even though the final projection drops the
// predicate-only column. Operator counters must describe the same row flow.
func TestTableIterateWithStatsCapturesWindowFilterProjectCounters(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(false)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(false)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	windowed, err := source.SliceRowsLazy(1, 2)
	if err != nil { t.Fatal(err) }
	filtered, err := windowed.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "KeepSourceField",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			flag, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			keep, valid := flag.Logical()
			if !valid { return Value{}, ErrTypeMismatch }
			return LogicalValue(keep), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }

	iterator, stats, err := projected.IterateWithStats()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next: ok=%t err=%v", ok, err) }
	fields, fieldsOK := row.Fields()
	if !fieldsOK || len(fields) != 1 { t.Fatalf("projected fields=%d valid=%t, want only id", len(fields), fieldsOK) }
	id, found := row.Field("id")
	if !found || id.String() != "2" { t.Fatalf("projected id=%v found=%t, want 2", id, found) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v", ok, err)
	}

	got := stats.Snapshot()
	window := got.Operators["Window"]
	if window.RowsIn != 3 || window.RowsSkipped != 1 || window.RowsOut != 2 {
		t.Fatalf("Window counters=%#v, want in=3 skipped=1 out=2", window)
	}
	filter := got.Operators["Filter"]
	if filter.RowsIn != 2 || filter.RowsOut != 1 || filter.RowsRejected != 1 || filter.PredicateEvaluations != 2 {
		t.Fatalf("Filter counters=%#v, want in=2 out=1 rejected=1 predicates=2", filter)
	}
	project := got.Operators["Project"]
	if project.RowsIn != 1 || project.RowsOut != 1 {
		t.Fatalf("Project counters=%#v, want in=1 out=1", project)
	}
	if got.RowsReturned != 1 || !got.Closed {
		t.Fatalf("public traversal stats=%#v, want one row and closed", got)
	}
}


func TestJoinShortCircuitStatsMergeWithSaturatingSumAndObservation(t *testing.T) {
	current := TableOperatorStats{
		ShortCircuitProbeRows: ^uint64(0) - 1,
	}
	delta := TableOperatorStats{
		ShortCircuitProbeRows: 2,
		CandidatePairsObserved: true,
		ShortCircuitProbeRowsObserved: true,
	}
	got := mergeTableOperatorStats(current, delta)
	if got.ShortCircuitProbeRows != ^uint64(0) {
		t.Fatalf("short-circuit probe rows=%d, want saturated uint64 max", got.ShortCircuitProbeRows)
	}
	if !got.CandidatePairsObserved {
		t.Fatal("candidate-scan observation was lost while merging short-circuit telemetry")
	}
	if !got.ShortCircuitProbeRowsObserved {
		t.Fatal("short-circuit observation was lost while merging telemetry")
	}

	// A later snapshot with no observations must not erase an earlier one,
	// and an observed zero remains distinguishable from missing telemetry.
	got = mergeTableOperatorStats(got, TableOperatorStats{})
	if got.ShortCircuitProbeRows != ^uint64(0) || !got.CandidatePairsObserved || !got.ShortCircuitProbeRowsObserved {
		t.Fatalf("subsequent empty delta changed merged telemetry: %#v", got)
	}
}

func TestJoinKeySkewStatsMergeWithSumAndMaximumSemantics(t *testing.T) {
	current := TableOperatorStats{
		JoinHashDuplicateRows: 12,
		JoinMaxHashBucketRows: 7,
	}
	delta := TableOperatorStats{
		JoinHashDuplicateRows: 9,
		JoinMaxHashBucketRows: 11,
	}
	got := mergeTableOperatorStats(current, delta)
	if got.JoinHashDuplicateRows != 21 {
		t.Fatalf("duplicate rows=%d, want 21", got.JoinHashDuplicateRows)
	}
	if got.JoinMaxHashBucketRows != 11 {
		t.Fatalf("max bucket rows=%d, want 11", got.JoinMaxHashBucketRows)
	}
	got = mergeTableOperatorStats(got, TableOperatorStats{JoinMaxHashBucketRows: 3})
	if got.JoinMaxHashBucketRows != 11 {
		t.Fatalf("max bucket regressed to %d, want 11", got.JoinMaxHashBucketRows)
	}
}


func TestIterateWithJoinPlanStatsBindsBothPlanFingerprints(t *testing.T) {
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{0}}
	iterator, stats, err := table.IterateWithJoinPlanStats(joinPlan)
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	snapshot := stats.Snapshot()
	tableFingerprint, err := TablePlanFingerprint(table.Plan())
	if err != nil { t.Fatal(err) }
	joinFingerprint, err := JoinExecutionPlanFingerprint(table.Plan(), joinPlan)
	if err != nil { t.Fatal(err) }
	if snapshot.PlanFingerprint != tableFingerprint || snapshot.JoinOrderPlanFingerprint != joinFingerprint {
		t.Fatalf("snapshot did not bind both plan identities: %+v", snapshot)
	}
	if snapshot.ExecutionID == "" {
		t.Fatal("snapshot has no execution ID")
	}
}

func TestTableExecutionStatsNilReceiverOperatorUpdatesAreNoops(t *testing.T) {
	var stats *TableExecutionStats
	stats.addOperator("Filter", TableOperatorStats{RowsIn: 1})
	stats.addOperatorElapsed("Filter", time.Second)
	stats.addOperatorAtNode("Filter", "node-1", TableOperatorStats{RowsOut: 1})
	stats.addOperatorElapsedAtNode("Filter", "node-1", time.Second)
}


type persistentCloseErrorStatsIterator struct {
	closeErr error
	closeCalls int
}

func (it *persistentCloseErrorStatsIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *persistentCloseErrorStatsIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (*persistentCloseErrorStatsIterator) tableIteratorCleanupPending() bool { return true }

// P10-3524: Distinct wrappers keep cleanup failures outside their terminal
// read result. Stats must inspect those owners after the public validator
// strips the same cause from its terminal error.
func TestTableIteratorNestedStatsCloseErrorCapturesDistinctCleanup(t *testing.T) {
	closeErr := errors.New("Distinct close failed")
	childErr := errors.New("Distinct child close failed")
	resourceErr := errors.New("Distinct resource release failed")
	distinct := &distinctTableIterator{
		closeErr: closeErr,
		pendingChildErr: childErr,
		resourceReleaseErr: resourceErr,
	}
	got := tableIteratorNestedStatsCloseError(distinct)
	for _, want := range []error{closeErr, childErr, resourceErr} {
		if !errors.Is(got, want) {
			t.Errorf("Distinct nested cleanup %v missing from %v", want, got)
		}
	}

	projectCloseErr := errors.New("ProjectDistinct close failed")
	projectChildErr := errors.New("ProjectDistinct child close failed")
	projectResourceErr := errors.New("ProjectDistinct resource release failed")
	projectDistinct := &projectDistinctTableIterator{
		closeErr: projectCloseErr,
		pendingChildErr: projectChildErr,
		distinct: distinctTableIterator{resourceReleaseErr: projectResourceErr},
	}
	got = tableIteratorNestedStatsCloseError(projectDistinct)
	for _, want := range []error{projectCloseErr, projectChildErr, projectResourceErr} {
		if !errors.Is(got, want) {
			t.Errorf("ProjectDistinct nested cleanup %v missing from %v", want, got)
		}
	}

	// Detached Distinct owners can retain the child's completed Next+Close
	// aggregate in pendingChildErr. Stats must report only the cleanup cause,
	// not duplicate the terminal read failure into CloseError.
	readErr := errors.New("Distinct terminal read failure")
	detachedCloseErr := errors.New("Distinct detached child close failure")
	detachedDistinct := &distinctTableIterator{
		terminalErr:     readErr,
		pendingChildErr: errors.Join(readErr, detachedCloseErr),
	}
	got = tableIteratorNestedStatsCloseError(detachedDistinct)
	if !errors.Is(got, detachedCloseErr) {
		t.Errorf("detached Distinct nested CloseError = %v, want child close error", got)
	}
	if errors.Is(got, readErr) {
		t.Errorf("detached Distinct nested CloseError = %v, unexpectedly includes terminal read error", got)
	}

	projectReadErr := errors.New("ProjectDistinct terminal read failure")
	projectDetachedCloseErr := errors.New("ProjectDistinct detached child close failure")
	detachedProjectDistinct := &projectDistinctTableIterator{
		terminalErr:     projectReadErr,
		pendingChildErr: errors.Join(projectReadErr, projectDetachedCloseErr),
	}
	got = tableIteratorNestedStatsCloseError(detachedProjectDistinct)
	if !errors.Is(got, projectDetachedCloseErr) {
		t.Errorf("detached ProjectDistinct nested CloseError = %v, want child close error", got)
	}
	if errors.Is(got, projectReadErr) {
		t.Errorf("detached ProjectDistinct nested CloseError = %v, unexpectedly includes terminal read error", got)
	}

	conditionReadErr := errors.New("Condition terminal read failure")
	conditionCloseErr := errors.New("Condition detached child close failure")
	condition := &conditionTableIterator{
		terminalErr: conditionReadErr,
		pendingChildErr: errors.Join(conditionReadErr, conditionCloseErr),
	}
	got = tableIteratorNestedStatsCloseError(condition)
	if !errors.Is(got, conditionCloseErr) {
		t.Errorf("detached Condition nested CloseError = %v, want child close error", got)
	}
	if errors.Is(got, conditionReadErr) {
		t.Errorf("detached Condition nested CloseError = %v, unexpectedly includes terminal read error", got)
	}

	for _, name := range []string{"filter-project-distinct", "filter-then-project-distinct"} {
		t.Run(name, func(t *testing.T) {
			readErr := errors.New(name + " terminal read failure")
			closeErr := errors.New(name + " detached child close failure")
			resourceErr := errors.New(name + " resource release failure")
			var iterator TableRowIterator
			switch name {
			case "filter-project-distinct":
				iterator = &filterProjectDistinctTableIterator{
					terminalErr: readErr,
					pendingChildErr: errors.Join(readErr, closeErr),
					distinct: distinctTableIterator{resourceReleaseErr: resourceErr},
				}
			case "filter-then-project-distinct":
				iterator = &filterThenProjectDistinctTableIterator{
					terminalErr: readErr,
					pendingChildErr: errors.Join(readErr, closeErr),
					distinct: distinctTableIterator{resourceReleaseErr: resourceErr},
				}
			}
			got := tableIteratorNestedStatsCloseError(iterator)
			if !errors.Is(got, closeErr) {
				t.Errorf("nested CloseError = %v, want detached child close error", got)
			}
			if errors.Is(got, readErr) {
				t.Errorf("nested CloseError = %v, unexpectedly includes terminal read error", got)
			}
			if !errors.Is(got, resourceErr) {
				t.Errorf("nested CloseError = %v, want distinct resource release error", got)
			}
		})
	}
}

func TestFusedDistinctStatsRemoveNestedTerminalJoinCauses(t *testing.T) {
	for _, name := range []string{"filter-project-distinct", "filter-then-project-distinct"} {
		t.Run(name, func(t *testing.T) {
			readErr := errors.New(name + " terminal read failure")
			readContextErr := errors.New(name + " terminal read context")
			closeErr := errors.New(name + " detached child close failure")
			terminalErr := errors.Join(readErr, readContextErr)
			pendingChildErr := errors.Join(readErr, readContextErr, closeErr)

			var iterator TableRowIterator
			switch name {
			case "filter-project-distinct":
				iterator = &filterProjectDistinctTableIterator{
					terminalErr: terminalErr,
					pendingChildErr: pendingChildErr,
				}
			case "filter-then-project-distinct":
				iterator = &filterThenProjectDistinctTableIterator{
					terminalErr: terminalErr,
					pendingChildErr: pendingChildErr,
				}
			}

			got := tableIteratorNestedStatsCloseError(iterator)
			if !errors.Is(got, closeErr) {
				t.Errorf("nested CloseError = %v, want detached child close error", got)
			}
			if errors.Is(got, readErr) || errors.Is(got, readContextErr) {
				t.Errorf("nested CloseError = %v, unexpectedly includes a terminal read cause", got)
			}
		})
	}
}

func TestTableIterateWithStatsCapturesLastNPendingChildCloseError(t *testing.T) {
	closeErr := errors.New("LastN source close failed")
	inner := &persistentCloseErrorStatsIterator{closeErr: closeErr}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	last, err := source.LastNRowsLazy(1)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := last.IterateWithStats()
	if err != nil { t.Fatal(err) }
	// Open and exhaust LastN so it reaches the source EOF/Close boundary.
	// LastN must retain a failed source Close separately from its terminal
	// read result, allowing both Close() and execution stats to report it.
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, closeErr) {
		t.Fatalf("Next at source EOF = (ok=%t, err=%v), want source close error", ok, nextErr)
	}
	closeResult := iterator.Close()
	if !errors.Is(closeResult, closeErr) {
		t.Fatalf("Close error = %v, want %v", closeResult, closeErr)
	}
	snapshot := stats.Snapshot()
	if snapshot.CloseError != closeErr.Error() {
		t.Fatalf("CloseError = %q, want %q", snapshot.CloseError, closeErr)
	}
	if inner.closeCalls < 1 {
		t.Fatalf("source close calls = %d, want at least 1", inner.closeCalls)
	}
}


// P10-3553: operators must retain the child's stable read cause separately
// when a child Next result already includes its independent Close failure.
func TestTableIteratorFinishPreservesNestedTerminalCause(t *testing.T) {
	readErr := errors.New("nested terminal read failure")
	closeErr := errors.New("nested terminal close failure")
	builders := []struct {
		name string
		finish func(TableRowIterator, error) TableRowIterator
	}{
		{"filter", func(inner TableRowIterator, err error) TableRowIterator {
			it := &filterTableIterator{inner: inner}
			_ = it.finish(err)
			return it
		}},
		{"fused-filter", func(inner TableRowIterator, err error) TableRowIterator {
			it := &fusedFilterTableIterator{inner: inner}
			_ = it.finish(err)
			return it
		}},
		{"filter-project", func(inner TableRowIterator, err error) TableRowIterator {
			it := &filterProjectTableIterator{inner: inner}
			_ = it.finish(err)
			return it
		}},
		{"transform", func(inner TableRowIterator, err error) TableRowIterator {
			it := &transformTableIterator{inner: inner}
			_ = it.finish(err)
			return it
		}},
		{"distinct", func(inner TableRowIterator, err error) TableRowIterator {
			it := &distinctTableIterator{inner: inner}
			_ = it.finish(err)
			return it
		}},
		{"last-n", func(inner TableRowIterator, err error) TableRowIterator {
			it := &lastNTableIterator{inner: inner}
			_ = it.finish(err)
			return it
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &validatingTableIterator{terminalErr: readErr, closeErr: closeErr}
			iterator := builder.finish(child, errors.Join(readErr, closeErr))
			if got := tableIteratorStableTerminalError(iterator); got != readErr {
				t.Fatalf("stable terminal error = %v, want original read error %v", got, readErr)
			}
			if lastN, ok := iterator.(*lastNTableIterator); ok {
				if lastN.terminalErr != readErr {
					t.Fatalf("LastN terminalErr = %v, want original read error %v", lastN.terminalErr, readErr)
				}
				if errors.Is(lastN.closeErr, readErr) {
					t.Fatalf("LastN closeErr = %v, unexpectedly contains terminal read error", lastN.closeErr)
				}
				if errors.Is(lastN.pendingChildErr, readErr) {
					t.Fatalf("LastN pendingChildErr = %v, unexpectedly contains terminal read error", lastN.pendingChildErr)
				}
			}
			if got := tableIteratorNestedStatsCloseError(iterator); !errors.Is(got, closeErr) || errors.Is(got, readErr) {
				t.Fatalf("nested CloseError = %v, want only independent close error", got)
			}
			if lastN, ok := iterator.(*lastNTableIterator); ok {
				if got := lastN.Close(); !errors.Is(got, closeErr) || errors.Is(got, readErr) {
					t.Fatalf("LastN Close = %v, want only independent close error", got)
				}
			}
		})
	}
}


type cleanupForwardingStatsIterator struct {
	pending    bool
	clearCalls int
}

func (*cleanupForwardingStatsIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (*cleanupForwardingStatsIterator) Close() error { return nil }

func (it *cleanupForwardingStatsIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func (it *cleanupForwardingStatsIterator) tableIteratorClearCloseAttemptedFromNext() {
	it.clearCalls++
}

// P10-3696: stats instrumentation must preserve the wrapped iterator cleanup
// ownership and explicit-retry boundary during plan materialization.
func TestStatsTableIteratorForwardsCleanupLifecycle(t *testing.T) {
	inner := &cleanupForwardingStatsIterator{pending: true}
	iterator := &statsTableIterator{inner: inner, stats: &TableExecutionStats{}}

	if pending, stateErr := tableIteratorCleanupPendingSafely(iterator); stateErr != nil || !pending {
		t.Fatalf("wrapped cleanup state = (pending:%t, err:%v), want pending without error", pending, stateErr)
	}

	clearTableIteratorCloseAttemptedFromNext(iterator)
	if inner.clearCalls != 1 {
		t.Fatalf("wrapped explicit-retry boundary calls = %d, want 1", inner.clearCalls)
	}

	inner.pending = false
	if pending, stateErr := tableIteratorCleanupPendingSafely(iterator); stateErr != nil || pending {
		t.Fatalf("wrapped completed cleanup state = (pending:%t, err:%v), want completed without error", pending, stateErr)
	}

	iterator.inner = nil
	if pending, stateErr := tableIteratorCleanupPendingSafely(iterator); stateErr != nil || pending {
		t.Fatalf("nil wrapped cleanup state = (pending:%t, err:%v), want completed without error", pending, stateErr)
	}
}


// P10-3697: cleanup-only EOF remains an observed Next error, but a successful
// Close retry must not leave a stale durable CloseError in execution stats.
func TestStatsTableIteratorDoesNotRetainRecoveredCleanupOnlyEOF(t *testing.T) {
	child := &windowCleanupOnlyEOFIterator{pending: true, failFirstClose: true}
	window := &windowTableIterator{inner: child}
	stats := newTableExecutionStats()
	iterator := &statsTableIterator{inner: window, stats: stats}

	_, ok, nextErr := iterator.Next(NewEvaluationContext())
	var cleanupOnly joinCleanupOnlyError
	if ok || !errors.As(nextErr, &cleanupOnly) {
		t.Fatalf("stats EOF = (ok:%t, err:%v), want cleanup-only Next diagnostic", ok, nextErr)
	}
	if child.closeCalls != 2 || child.pending || window.inner != nil {
		t.Fatalf("child Close calls=%d pending=%t window child attached=%t; want 2/false/false", child.closeCalls, child.pending, window.inner != nil)
	}
	snapshot := stats.Snapshot()
	if snapshot.LastError == "" || !strings.Contains(snapshot.LastError, ErrTableRetainedResourceCleanup.Error()) {
		t.Fatalf("LastError=%q, want original cleanup-only Next diagnostic", snapshot.LastError)
	}
	if snapshot.CloseError != "" {
		t.Fatalf("CloseError=%q, want empty after successful cleanup retry", snapshot.CloseError)
	}
}
