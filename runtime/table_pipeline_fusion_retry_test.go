package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestProjectFilterDistinctResumesCurrentRowAfterTransientPredicateError(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	predicate := retryTestFunction("project-filter-retry", func(args []Value) (Value, error) {
		calls++
		if calls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(true), nil
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := filtered.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	if distinct.Plan().Operation != "Distinct" {
		t.Fatalf("pipeline did not retain Distinct plan: %#v", distinct.Plan())
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "1" {
		t.Fatalf("retried row id=%s, want 1", id)
	}
	if calls != 2 || opens != 1 {
		t.Fatalf("predicate calls=%d source opens=%d, want 2 and 1", calls, opens)
	}
}

func TestFilterProjectDistinctResumesCurrentRowAfterTransientPredicateError(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(12)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	predicate := retryTestFunction("filter-project-retry", func(args []Value) (Value, error) {
		calls++
		if calls == 1 {
			return Value{}, context.Canceled
		}
		value, found := args[0].Field("keep")
		if !found {
			return Value{}, ErrTypeMismatch
		}
		return value, nil
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "11" {
		t.Fatalf("retried row id=%s, want 11", id)
	}
	if calls != 2 || opens != 1 {
		t.Fatalf("predicate calls=%d source opens=%d, want 2 and 1", calls, opens)
	}
}

func TestProjectFilterDistinctRetriesIndexBudgetWithoutDoubleCounting(t *testing.T) {
	rows := []Value{retryTestRow(31)}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	predicateCalls := 0
	predicate := retryTestFunction("keep-once", func([]Value) (Value, error) {
		predicateCalls++
		return LogicalValue(true), nil
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := filtered.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, stats, err := distinct.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 64)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%t err=%v, want distinct index budget failure", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want retained pipeline row", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "31" {
		t.Fatalf("retried id=%s, want 31", id)
	}
	if consumed != 1 || predicateCalls != 1 {
		t.Fatalf("source consumed=%d predicate calls=%d, want 1 and 1", consumed, predicateCalls)
	}
	operators := stats.Snapshot().Operators
	if operators["Project"].RowsIn != 1 || operators["Project"].RowsOut != 1 {
		t.Fatalf("project stats=%#v", operators["Project"])
	}
	if operators["Filter"].RowsIn != 1 || operators["Filter"].RowsOut != 1 || operators["Filter"].PredicateEvaluations != 1 {
		t.Fatalf("filter stats=%#v", operators["Filter"])
	}
	if operators["Distinct"].RowsIn != 1 || operators["Distinct"].RowsOut != 1 {
		t.Fatalf("distinct stats=%#v", operators["Distinct"])
	}
}

func TestFusedPipelineCloseIsIdempotentAndReplaysError(t *testing.T) {
	closeErr := errors.New("fused pipeline source close failed")
	factories := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: inner}
			},
		},
		{
			name: "filter-project-distinct",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: inner}
			},
		},
	}
	for _, factory := range factories {
		t.Run(factory.name, func(t *testing.T) {
			inner := &lifecycleTestIterator{closeErr: closeErr}
			iterator := factory.wrap(inner)
			for attempt := 1; attempt <= 2; attempt++ {
				if err := iterator.Close(); !errors.Is(err, closeErr) {
					t.Fatalf("Close attempt %d = %v, want original source error", attempt, err)
				}
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
			}
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
					t.Fatalf("Next after Close attempt %d = (ok=%v, err=%v), want cached source close error", attempt, ok, err)
				}
			}
			if inner.nextCalls != 0 {
				t.Fatalf("source Next calls=%d after Close, want 0", inner.nextCalls)
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls after Next replay=%d, want 1", inner.closeCalls)
			}
		})
	}
}

func TestFilterProjectDistinctDoesNotDoubleCountProjectionInputOnRetry(t *testing.T) {
	row := retryTestRow(41)
	stats := newTableExecutionStats()
	predicate := retryTestFunction("keep-for-projection-retry", func([]Value) (Value, error) {
		return LogicalValue(true), nil
	})
	iterator := &filterThenProjectDistinctTableIterator{
		inner:      &sliceTableIterator{rows: []Value{row}},
		predicates: []Value{predicate},
		indexes:    []int{0},
		names:      []string{"missing"},
		stats:      stats,
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
			t.Fatalf("Next attempt %d: ok=%t err=%v, want missing-column error", attempt, ok, err)
		}
	}
	project := stats.Snapshot().Operators["Project"]
	if project.RowsIn != 1 {
		t.Fatalf("Project RowsIn=%d after retry, want 1", project.RowsIn)
	}
	if project.RowsOut != 0 {
		t.Fatalf("Project RowsOut=%d after failed projection, want 0", project.RowsOut)
	}
}

func TestFilterProjectDistinctRetriesIndexBudgetWithoutDoubleCounting(t *testing.T) {
	rows := []Value{retryTestRow(51)}
	consumed := 0
	stats := newTableExecutionStats()
	predicate := retryTestFunction("filter-project-budget-keep", func([]Value) (Value, error) {
		return LogicalValue(true), nil
	})
	iterator := &filterThenProjectDistinctTableIterator{
		inner:      &countingDistinctIterator{rows: rows, consumed: &consumed},
		predicates: []Value{predicate},
		indexes:    []int{0},
		names:      []string{"id"},
		stats:      stats,
		distinct: distinctTableIterator{
			stats:  stats,
			nodeID: stats.operatorNodeIDs("Distinct")["Distinct"],
		},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 64)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%t err=%v, want distinct index budget failure", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want retained row", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "51" {
		t.Fatalf("retried id=%s, want 51", id)
	}
	if consumed != 1 {
		t.Fatalf("source consumed=%d, want exactly 1", consumed)
	}
	operators := stats.Snapshot().Operators
	if operators["Filter"].RowsIn != 1 || operators["Filter"].RowsOut != 1 || operators["Filter"].PredicateEvaluations != 1 {
		t.Fatalf("filter stats=%#v", operators["Filter"])
	}
	if operators["Project"].RowsIn != 1 || operators["Project"].RowsOut != 1 {
		t.Fatalf("project stats=%#v", operators["Project"])
	}
	if operators["Distinct"].RowsIn != 1 || operators["Distinct"].RowsOut != 1 {
		t.Fatalf("distinct stats=%#v", operators["Distinct"])
	}
}

func TestFilterProjectDistinctResumesAtFailingPredicate(t *testing.T) {
	rows := []Value{retryTestRow(61)}
	firstCalls, secondCalls := 0, 0
	first := retryTestFunction("first-filter", func([]Value) (Value, error) {
		firstCalls++
		return LogicalValue(true), nil
	})
	second := retryTestFunction("second-filter", func([]Value) (Value, error) {
		secondCalls++
		if secondCalls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(true), nil
	})
	iterator := &filterThenProjectDistinctTableIterator{
		inner:      &sliceTableIterator{rows: rows},
		predicates: []Value{first, second},
		indexes:    []int{0, 0},
		names:      []string{"id"},
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want second predicate cancellation", ok, err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want row", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "61" {
		t.Fatalf("row id=%s, want 61", id)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("predicate calls first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if iterator.indexes[0] != 1 || iterator.indexes[1] != 1 {
		t.Fatalf("predicate row indexes=%v, want [1 1]", iterator.indexes)
	}
}
