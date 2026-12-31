package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinFilterGroupResumesAcrossRepeatedHostCancellations(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}

	host1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	host2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()

	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P101000CancelAtTwoPipelineBoundaries",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			switch predicateCalls {
			case 1:
				cancel1()
			case 3:
				cancel2()
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}

	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "P101000CountGroups",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				count, err := group.CountRows(ctx)
				if err != nil {
					return Value{}, err
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host1)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first attempt=(ok=%t, err=%v), want first cancellation", ok, nextErr)
	}
	if predicateCalls != 1 || aggregationCalls != 0 {
		t.Fatalf("after first cancellation: predicate=%d aggregation=%d, want 1/0", predicateCalls, aggregationCalls)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host2)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("second attempt=(ok=%t, err=%v), want second cancellation", ok, nextErr)
	}
	if predicateCalls != 3 || aggregationCalls != 0 {
		t.Fatalf("after second cancellation: predicate=%d aggregation=%d, want 3/0", predicateCalls, aggregationCalls)
	}
	rows := make([]Value, 0, 2)
	for {
		row, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("resumed Next: %v", nextErr)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
	}
	if predicateCalls != 4 {
		t.Fatalf("predicate calls=%d, want exactly 4 joined rows", predicateCalls)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls=%d, want exactly 2 groups", aggregationCalls)
	}
	if len(rows) != 2 {
		t.Fatalf("grouped rows=%d, want 2", len(rows))
	}
	for i, wantRegion := range []string{"North", "South"} {
		region, found := rows[i].Field("region")
		if !found {
			t.Fatalf("group %d missing region", i)
		}
		gotRegion, textOK := region.Text()
		if !textOK || gotRegion != wantRegion {
			t.Fatalf("group %d region=%q, want %q", i, gotRegion, wantRegion)
		}
		rowCount, found := rows[i].Field("rowCount")
		if !found || rowCount.String() != "2" {
			t.Fatalf("group %d rowCount=%v found=%t, want 2", i, rowCount, found)
		}
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("final source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}


type p101001FailingCloseSource struct {
	row Value
	nextCalls int
	closeCalls int
	closeErr error
}

func (it *p101001FailingCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p101001FailingCloseSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p101001FailingCloseSource) tableIteratorCleanupPending() bool { return false }

func TestJoinFilterGroupPreservesPredicateAndSourceCloseFailures(t *testing.T) {
	predicateFailure := errors.New("pipeline predicate failed")
	closeFailure := errors.New("pipeline source close failed")
	source := &p101001FailingCloseSource{
		row: mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "department", Value: TextValue("Research")},
		),
		closeErr: closeFailure,
	}
	left, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "department"}},
		func() (TableRowIterator, error) { return source, nil },
	)
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords: %v", err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P101001FailPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			return Value{}, predicateFailure
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"department"}, nil)
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}

	_, ok, nextErr := iterator.Next(NewEvaluationContext())
	t.Logf("first terminal Next: ok=%t err=%v", ok, nextErr)
	logJoinDistinctGroupCloseDiagnostics(t, "after first terminal Next", iterator)
	if ok || !errors.Is(nextErr, predicateFailure) || !errors.Is(nextErr, closeFailure) {
		t.Fatalf("Next=(ok=%t, err=%v), want predicate and close failures", ok, nextErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	t.Logf("repeated terminal Next: ok=%t err=%v", ok, retryErr)
	logJoinDistinctGroupCloseDiagnostics(t, "after repeated terminal Next", iterator)
	if ok || !errors.Is(retryErr, predicateFailure) || !errors.Is(retryErr, closeFailure) {
		t.Fatalf("terminal retry=(ok=%t, err=%v), want both cached failures", ok, retryErr)
	}
	closeErr := iterator.Close()
	t.Logf("explicit Close: err=%v", closeErr)
	logJoinDistinctGroupCloseDiagnostics(t, "after explicit Close", iterator)
	if !errors.Is(closeErr, closeFailure) {
		t.Fatalf("Close=%v, want cached source close failure", closeErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after repeated terminal operations=%d, want exactly one", source.closeCalls)
	}
}
