package runtime

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestWindowFilterProjectDistinctCompositionPreservesOrderAndDemand(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(false)}, RecordField{Name: "discard", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("c")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("d")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(true)}, RecordField{Name: "discard", Value: TextValue("e")}),
	}
	consumed, closed := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}, {Name: "discard"}}, func() (TableRowIterator, error) {
		return &pipelineCompositionIterator{rows: rows, consumed: &consumed, closes: &closed}, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(1, 4)
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepMarkedRows", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			value, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			flag, ok := value.Logical()
			if !ok { return Value{}, ErrTypeMismatch }
			return LogicalValue(flag), nil
		},
	})
	filtered, err := window.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }

	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "SelectColumns" || len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Children[0].Operation != "Window" {
		t.Fatalf("unexpected pipeline plan: %#v", plan)
	}
	if consumed != 0 { t.Fatalf("pipeline construction consumed %d rows", consumed) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first row: ok=%v err=%v", ok, err) }
	id, _ := first.Field("id")
	if id.String() != "2" { t.Fatalf("first id=%s, want 2", id) }
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second row: ok=%v err=%v", ok, err) }
	id, _ = second.Field("id")
	if id.String() != "3" { t.Fatalf("second id=%s, want 3", id) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok { t.Fatalf("EOF: ok=%v err=%v", ok, err) }
	if closed != 1 { t.Fatalf("source closes=%d, want 1", closed) }
}

func TestWindowFilterPipelinePropagatesCancellationAndClosesSource(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	closed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &pipelineCompositionIterator{rows: rows, closes: &closed}, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.TakeRowsLazy(2)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "AlwaysKeep", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	}))
	if err != nil { t.Fatal(err) }
	iterator, err := filtered.Iterate()
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx))
	if ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next: ok=%v err=%v, want context.Canceled", ok, nextErr)
	}
	if closed != 1 { t.Fatalf("source closes=%d, want 1", closed) }
}

type pipelineCompositionIterator struct {
	rows []Value
	index int
	consumed *int
	closes *int
}

func (it *pipelineCompositionIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx != nil {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	if it.consumed != nil {
		*it.consumed = it.index
	}
	return row, true, nil
}

func (it *pipelineCompositionIterator) Close() error {
	if it.closes != nil {
		*it.closes++
	}
	it.rows = nil
	return nil
}

func (it *pipelineCompositionIterator) tableIteratorCleanupPending() bool { return false }


func TestJoinFilterProjectDistinctCompositionAcrossTraversals(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
	})
	if err != nil { t.Fatal(err) }

	opened := make([]*pipelineCompositionIterator, 0, 2)
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		closeCount := new(int)
		source := &pipelineCompositionIterator{rows: append([]Value(nil), leftRows...), closes: closeCount}
		opened = append(opened, source)
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	filtered, err := joined.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "KeepIDsAboveOne",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found { return Value{}, ErrTypeMismatch }
			return LogicalValue(id.String() != "1"), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }
	if len(opened) != 0 { t.Fatal("composed pipeline opened its source during planning") }

	// First traversal deliberately stops after one output. The next traversal
	// must get a fresh probe iterator and still produce the complete result.
	first, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := first.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first traversal first row: ok=%v err=%v", ok, err) }
	id, _ := row.Field("id")
	if id.String() != "2" { t.Fatalf("first traversal id=%s, want 2", id) }
	if err := first.Close(); err != nil { t.Fatalf("early close: %v", err) }
	if len(opened) != 1 || opened[0].closes == nil || *opened[0].closes != 1 {
		t.Fatalf("first traversal source lifecycle: opens=%d", len(opened))
	}

	result, err := distinct.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("second traversal: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("second traversal rows=%d, want 2", result.RowCount()) }
	for i, want := range []string{"2", "3"} {
		got, found := result.rows[i].Field("id")
		if !found || got.String() != want { t.Fatalf("row %d id=%v found=%v, want %s", i, got, found, want) }
	}
	if len(opened) != 2 { t.Fatalf("source opens=%d, want one per traversal", len(opened)) }
	for i, source := range opened {
		if source.closes == nil || *source.closes != 1 {
			t.Fatalf("traversal %d source close count=%v, want 1", i, source.closes)
		}
	}
}

func TestWindowFilterProjectPipelineRecoversAcrossRepeatedSourceCancellations(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
	}
	host1, cancel1 := context.WithCancel(context.Background())
	host2, cancel2 := context.WithCancel(context.Background())
	sourceIterator := &pipelineCancelAtReadIterator{
		rows: rows,
		cancelAt: map[int]context.CancelFunc{1: cancel1, 2: cancel2},
	}
	opens, predicateCalls := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		opens++
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(0, -1)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "KeepAllPipelineRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			predicateCalls++
			flag, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			value, valid := flag.Logical()
			if !valid { return Value{}, ErrTypeMismatch }
			return LogicalValue(value), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	iterator, err := projected.Iterate()
	if err != nil { t.Fatal(err) }

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host1))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first cancellation: ok=%t err=%v; want context.Canceled", ok, err)
	}
	if sourceIterator.index != 1 || predicateCalls != 0 {
		t.Fatalf("after first cancellation: reads=%d predicates=%d; want 1/0", sourceIterator.index, predicateCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContextWithContext(host2))
	if err != nil || !ok { t.Fatalf("first resumed row: ok=%t err=%v", ok, err) }
	firstID, _ := first.Field("id")
	if firstID.String() != "1" { t.Fatalf("first resumed id=%s; want 1", firstID) }

	_, ok, err = iterator.Next(NewEvaluationContextWithContext(host2))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("second cancellation: ok=%t err=%v; want context.Canceled", ok, err)
	}
	if sourceIterator.index != 2 || predicateCalls != 1 {
		t.Fatalf("after second cancellation: reads=%d predicates=%d; want 2/1", sourceIterator.index, predicateCalls)
	}

	live := NewEvaluationContext()
	for i, want := range []string{"2", "3"} {
		row, rowOK, nextErr := iterator.Next(live)
		if nextErr != nil || !rowOK { t.Fatalf("row %d: ok=%t err=%v", i+2, rowOK, nextErr) }
		id, found := row.Field("id")
		if !found || id.String() != want { t.Fatalf("row %d id=%v found=%t; want %s", i+2, id, found, want) }
	}
	if _, ok, err := iterator.Next(live); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v; want clean EOF", ok, err)
	}
	if opens != 1 || sourceIterator.index != 3 || sourceIterator.closeCalls != 1 || predicateCalls != 3 {
		t.Fatalf("final state: opens=%d reads=%d closes=%d predicates=%d; want 1/3/1/3",
			opens, sourceIterator.index, sourceIterator.closeCalls, predicateCalls)
	}
}

type pipelineCancelAtReadIterator struct {
	rows []Value
	index int
	cancelAt map[int]context.CancelFunc
	closeCalls int
}

func (it *pipelineCancelAtReadIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	if cancel := it.cancelAt[it.index]; cancel != nil { cancel() }
	return row, true, nil
}

func (it *pipelineCancelAtReadIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *pipelineCancelAtReadIterator) tableIteratorCleanupPending() bool { return false }


// P7-910: closing a composed pipeline while Window retains a row after
// source-side cancellation must release every wrapper without evaluating the
// downstream predicate or closing the source more than once.
func TestWindowFilterProjectEarlyCloseAfterCancellationReleasesSource(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
	}
	host, cancel := context.WithCancel(context.Background())
	sourceIterator := &pipelineCancelAtReadIterator{
		rows: rows,
		cancelAt: map[int]context.CancelFunc{1: cancel},
	}
	predicateCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(0, -1)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "MustNotRunAfterCancellation",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	iterator, err := projected.Iterate()
	if err != nil { t.Fatal(err) }

	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next: ok=%t err=%v; want context.Canceled", ok, nextErr)
	}
	if sourceIterator.index != 1 || predicateCalls != 0 || sourceIterator.closeCalls != 0 {
		t.Fatalf("state after cancellation: reads=%d predicates=%d closes=%d; want 1/0/0",
			sourceIterator.index, predicateCalls, sourceIterator.closeCalls)
	}
	if err := iterator.Close(); err != nil { t.Fatalf("first Close: %v", err) }
	if err := iterator.Close(); err != nil { t.Fatalf("second Close: %v", err) }
	if sourceIterator.closeCalls != 1 || predicateCalls != 0 {
		t.Fatalf("state after close: predicates=%d closes=%d; want 0/1", predicateCalls, sourceIterator.closeCalls)
	}
}


// P7-911: permanent source failures must retain both the read cause and the
// cleanup cause as they cross Window, Filter, and Project wrappers.
func TestWindowFilterProjectPreservesSourceAndCloseErrorChain(t *testing.T) {
	sourceFailure := errors.New("pipeline source read failed")
	closeFailure := errors.New("pipeline source close failed")
	sourceIterator := &scriptedFusionSource{
		nextErrors: []error{sourceFailure},
		closeErr: closeFailure,
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(0, -1)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "NeverReached",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	iterator, stats, err := projected.IterateWithStats()
	if err != nil { t.Fatal(err) }

	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, sourceFailure) || !errors.Is(nextErr, closeFailure) {
			t.Fatalf("Next attempt %d: ok=%t err=%v; want both source and close causes", attempt, ok, nextErr)
		}
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close after terminal failure=%v, want cached close cause", err)
	}
	if sourceIterator.nextCalls != 1 || sourceIterator.closeCalls != 1 {
		t.Fatalf("source calls: Next=%d Close=%d; want 1/1", sourceIterator.nextCalls, sourceIterator.closeCalls)
	}
	got := stats.Snapshot()
	if got.NextCalls != 2 || got.NextErrors != 2 || got.RowsReturned != 0 || !got.Closed {
		t.Fatalf("public stats after cached terminal error=%#v; want calls=2 errors=2 rows=0 closed", got)
	}
	if got.CloseError != closeFailure.Error() {
		t.Fatalf("CloseError=%q, want %q (LastError=%q)", got.CloseError, closeFailure, got.LastError)
	}
	if !strings.Contains(got.LastError, sourceFailure.Error()) || !strings.Contains(got.LastError, closeFailure.Error()) {
		t.Fatalf("LastError=%q; want both causal messages", got.LastError)
	}
}


// P7-912: public traversal counters count attempts, failures, and delivered
// rows independently; operator counters advance only when a retained row is
// committed through the corresponding operator after cancellation recovery.
func TestWindowFilterProjectStatsCheckpointAcrossCancellation(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
	}
	host, cancel := context.WithCancel(context.Background())
	sourceIterator := &pipelineCancelAtReadIterator{
		rows: rows,
		cancelAt: map[int]context.CancelFunc{1: cancel},
	}
	predicateCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(0, -1)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "CountStatsPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			predicateCalls++
			keep, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			value, valid := keep.Logical()
			if !valid { return Value{}, ErrTypeMismatch }
			return LogicalValue(value), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	iterator, stats, err := projected.IterateWithStats()
	if err != nil { t.Fatal(err) }

	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%t err=%v; want context.Canceled", ok, err)
	}
	afterCancel := stats.Snapshot()
	if afterCancel.NextCalls != 1 || afterCancel.NextErrors != 1 || afterCancel.RowsReturned != 0 {
		t.Fatalf("stats after cancellation=%#v; want calls=1 errors=1 rows=0", afterCancel)
	}
	if afterCancel.Operators["Window"].RowsOut != 0 ||
		afterCancel.Operators["Filter"].PredicateEvaluations != 0 ||
		afterCancel.Operators["Project"].RowsOut != 0 {
		t.Fatalf("operator counters advanced before row commit: %#v", afterCancel.Operators)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("resumed Next: ok=%t err=%v", ok, err) }
	id, found := row.Field("id")
	if !found || id.String() != "1" { t.Fatalf("resumed id=%v found=%t; want 1", id, found) }
	afterRow := stats.Snapshot()
	if afterRow.NextCalls != 2 || afterRow.NextErrors != 1 || afterRow.RowsReturned != 1 {
		t.Fatalf("stats after resumed row=%#v; want calls=2 errors=1 rows=1", afterRow)
	}
	if predicateCalls != 1 || afterRow.Operators["Window"].RowsIn != 1 ||
		afterRow.Operators["Window"].RowsOut != 1 ||
		afterRow.Operators["Filter"].RowsIn != 1 ||
		afterRow.Operators["Filter"].RowsOut != 1 ||
		afterRow.Operators["Filter"].PredicateEvaluations != 1 ||
		afterRow.Operators["Project"].RowsIn != 1 ||
		afterRow.Operators["Project"].RowsOut != 1 {
		t.Fatalf("operator counters after resume=%#v predicateCalls=%d", afterRow.Operators, predicateCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v", ok, err)
	}
	final := stats.Snapshot()
	if final.NextCalls != 3 || final.NextErrors != 1 || final.RowsReturned != 1 || !final.Closed {
		t.Fatalf("final stats=%#v; want calls=3 errors=1 rows=1 closed", final)
	}
	if sourceIterator.index != 1 || sourceIterator.closeCalls != 1 || predicateCalls != 1 {
		t.Fatalf("source/predicate lifecycle: reads=%d closes=%d predicates=%d; want 1/1/1",
			sourceIterator.index, sourceIterator.closeCalls, predicateCalls)
	}
}


// P7-915: repeated source-side cancellation must preserve the row and the
// fused Filter -> Project -> Distinct stage cursor across different host
// contexts. Every source row is consumed and every predicate is evaluated once.
func TestWindowFilterProjectDistinctRecoversAcrossRepeatedCancellations(t *testing.T) {
	rows := []Value{
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(1, true), // duplicate key must be rejected after recovery
		retryTestRowWithKeep(3, false),
		retryTestRowWithKeep(4, true),
	}
	hostOne, cancelOne := context.WithCancel(context.Background())
	hostTwo, cancelTwo := context.WithCancel(context.Background())
	sourceIterator := &pipelineCancelAtReadIterator{
		rows: rows,
		cancelAt: map[int]context.CancelFunc{
			1: cancelOne,
			2: cancelTwo,
		},
	}
	predicateCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(0, -1)
	if err != nil { t.Fatal(err) }
	filtered, err := window.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "RepeatedCancellationKeep",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			predicateCalls++
			keep, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			value, valid := keep.Logical()
			if !valid { return Value{}, ErrTypeMismatch }
			return LogicalValue(value), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(hostOne)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first cancellation: ok=%t err=%v", ok, nextErr)
	}
	if sourceIterator.index != 1 || predicateCalls != 0 {
		t.Fatalf("after first cancellation: reads=%d predicates=%d; want 1/0", sourceIterator.index, predicateCalls)
	}
	firstRow, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(hostTwo))
	if nextErr != nil || !ok {
		t.Fatalf("resume after first cancellation: ok=%t err=%v; want first row", ok, nextErr)
	}
	firstID, found := firstRow.Field("id")
	if !found || firstID.String() != "1" { t.Fatalf("first resumed row id=%v found=%t", firstID, found) }

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(hostTwo)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("second cancellation: ok=%t err=%v", ok, nextErr)
	}
	if sourceIterator.index != 2 || predicateCalls != 1 {
		t.Fatalf("after second cancellation: reads=%d predicates=%d; want 2/1", sourceIterator.index, predicateCalls)
	}

	got := []string{firstID.String()}
	for {
		row, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatalf("resumed Next: %v", nextErr) }
		if !ok { break }
		id, found := row.Field("id")
		if !found { t.Fatal("projected row has no id") }
		got = append(got, id.String())
	}
	want := []string{"1", "2", "4"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows after repeated cancellation=%v, want %v", got, want)
	}
	if sourceIterator.index != len(rows) || predicateCalls != len(rows) || sourceIterator.closeCalls != 1 {
		t.Fatalf("final lifecycle: reads=%d predicates=%d closes=%d; want %d/%d/1",
			sourceIterator.index, predicateCalls, sourceIterator.closeCalls, len(rows), len(rows))
	}
	if err := iterator.Close(); err != nil { t.Fatalf("idempotent Close: %v", err) }
	if sourceIterator.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", sourceIterator.closeCalls) }
}
