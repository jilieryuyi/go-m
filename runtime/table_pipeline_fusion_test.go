package runtime

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
)

func TestFilterProjectDistinctFusesAndPreservesProjectedSemantics(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "hidden", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "hidden", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "hidden", Value: TextValue("c")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "hidden", Value: TextValue("d")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "hidden", Value: TextValue("e")}),
	}
	consumed, opened := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "hidden"}}, func() (TableRowIterator, error) {
		opened++
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepIDsAboveOne",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found {
				return Value{}, ErrTypeMismatch
			}
			number, ok := id.Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue(number.Cmp(new(big.Rat).SetInt64(1)) > 0), nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := filtered.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "SelectColumns" {
		t.Fatalf("unexpected logical plan: %#v", plan)
	}
	if opened != 0 {
		t.Fatalf("source opened during plan construction: %d", opened)
	}

	iterator, stats, err := distinct.IterateWithStats()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%v err=%v", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "2" {
		t.Fatalf("first id = %s, want 2", firstID)
	}
	if consumed != 3 {
		t.Fatalf("source rows consumed before first output = %d, want 3", consumed)
	}
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second Next: ok=%v err=%v", ok, err)
	}
	secondID, _ := second.Field("id")
	if secondID.String() != "3" {
		t.Fatalf("second id = %s, want 3", secondID)
	}
	if consumed != 5 {
		t.Fatalf("source rows consumed before second output = %d, want 5", consumed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%v err=%v", ok, err)
	}
	if opened != 1 {
		t.Fatalf("source opens = %d, want 1", opened)
	}

	operators := stats.Snapshot().Operators
	if got := operators["Project"]; got.RowsIn != 5 || got.RowsOut != 5 {
		t.Fatalf("project stats = %#v", got)
	}
	if got := operators["Filter"]; got.RowsIn != 5 || got.RowsOut != 3 || got.RowsRejected != 2 || got.PredicateEvaluations != 5 {
		t.Fatalf("filter stats = %#v", got)
	}
	if got := operators["Distinct"]; got.RowsIn != 3 || got.RowsOut != 2 {
		t.Fatalf("distinct stats = %#v", got)
	}
}

// A fused iterator can retain its child pointer after the child has
// completed EOF cleanup. That ownership reference alone is not pending work:
// the probe must reflect the child's cleanup state and the fusion's own
// retained reservations/checkpoints.
// tableIteratorCleanupChildForTest exposes the direct child of the wrappers
// covered by TestFusedDistinctCleanupPendingReflectsChildStateNotOwnership.
// Keeping this diagnostic in the existing test file makes failures distinguish
// stale child cleanup state from wrapper-local ownership bookkeeping.
func tableIteratorCleanupChildForTest(iterator TableRowIterator) TableRowIterator {
	switch it := iterator.(type) {
	case *filterTableIterator:
		return it.inner
	case *fusedFilterTableIterator:
		return it.inner
	case *projectFilterTableIterator:
		return it.inner
	case *filterProjectTableIterator:
		return it.inner
	case *transformTableIterator:
		return it.inner
	case *distinctTableIterator:
		return it.inner
	case *windowTableIterator:
		return it.inner
	case *conditionTableIterator:
		return it.inner
	case *lastNTableIterator:
		return it.inner
	case *unpivotTableIterator:
		return it.inner
	default:
		return nil
	}
}

func TestFusedDistinctCleanupPendingReflectsChildStateNotOwnership(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child}
		}},
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			completedChild := &sliceTableIterator{}
			iterator := builder.build(completedChild)
			pending, stateErr := tableIteratorCleanupPendingSafely(iterator)
			if stateErr != nil || pending {
				t.Fatalf("completed child cleanup state = (pending=%t, err=%v), want false/nil", pending, stateErr)
			}
			if inner := fusedDistinctInner(iterator); inner != completedChild {
				t.Fatalf("completed child detached during state probe: got %T, want retained child", inner)
			}

			// Completed descendants must remain non-pending through every
			// ownership wrapper, not just when the fused child is a leaf.
			wrappedChild := &validatingTableIterator{inner: &sliceTableIterator{}}
			iterator = builder.build(wrappedChild)
			pending, stateErr = tableIteratorCleanupPendingSafely(iterator)
			if stateErr != nil || pending {
				t.Fatalf("completed nested child cleanup state = (pending=%t, err=%v), want false/nil", pending, stateErr)
			}

			deferredChild := &deferredTableIterator{inner: &sliceTableIterator{}}
			iterator = builder.build(deferredChild)
			pending, stateErr = tableIteratorCleanupPendingSafely(iterator)
			if stateErr != nil || pending {
				t.Fatalf("completed deferred child cleanup state = (pending=%t, err=%v), want false/nil", pending, stateErr)
			}

			completedOwners := []struct {
				name string
				iter TableRowIterator
			}{
				{"filter", &filterTableIterator{inner: &sliceTableIterator{}}},
				{"fused-filter", &fusedFilterTableIterator{inner: &sliceTableIterator{}}},
				{"project-filter", &projectFilterTableIterator{inner: &sliceTableIterator{}}},
				{"filter-project", &filterProjectTableIterator{inner: &sliceTableIterator{}}},
				{"transform", &transformTableIterator{inner: &sliceTableIterator{}}},
				{"distinct", &distinctTableIterator{inner: &sliceTableIterator{}}},
				{"window", &windowTableIterator{inner: &sliceTableIterator{}}},
				{"condition", &conditionTableIterator{inner: &sliceTableIterator{}}},
				{"last-n", &lastNTableIterator{inner: &sliceTableIterator{}}},
				{"unpivot", &unpivotTableIterator{inner: &sliceTableIterator{}}},
			}
			for _, owner := range completedOwners {
				child := tableIteratorCleanupChildForTest(owner.iter)
				childPending, childStateErr := tableIteratorCleanupPendingSafely(child)
				pending, stateErr = tableIteratorCleanupPendingSafely(owner.iter)
				if stateErr != nil || pending {
					t.Errorf("%s completed child cleanup state = (pending=%t, err=%v); child=(%T, pending=%t, err=%v); owner=%#v, want false/nil",
						owner.name, pending, stateErr, child, childPending, childStateErr, owner.iter)
				}
			}

			pendingChild := &sliceTableIterator{rows: []Value{}}
			iterator = builder.build(pendingChild)
			pending, stateErr = tableIteratorCleanupPendingSafely(iterator)
			if stateErr != nil || !pending {
				t.Fatalf("pending child cleanup state = (pending=%t, err=%v), want true/nil", pending, stateErr)
			}

			pendingNestedChild := &validatingTableIterator{inner: &sliceTableIterator{rows: []Value{}}}
			iterator = builder.build(pendingNestedChild)
			pending, stateErr = tableIteratorCleanupPendingSafely(iterator)
			if stateErr != nil || !pending {
				t.Fatalf("pending nested child cleanup state = (pending=%t, err=%v), want true/nil", pending, stateErr)
			}
		})
	}
}

func fusedDistinctInner(iterator TableRowIterator) TableRowIterator {
	switch it := iterator.(type) {
	case *filterProjectDistinctTableIterator:
		return it.inner
	case *filterThenProjectDistinctTableIterator:
		return it.inner
	default:
		return nil
	}
}

func TestFilterProjectDistinctIsRepeatable(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "label", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "label", Value: TextValue("b")}),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "label"}}, func() (TableRowIterator, error) {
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
	filtered, err := projected.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "Keep", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	}))
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := filtered.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		count, countErr := distinct.CountRows(NewEvaluationContext())
		if countErr != nil || count != 1 {
			t.Fatalf("pass %d count=%d err=%v", pass, count, countErr)
		}
	}
	if opens != 2 {
		t.Fatalf("source opens=%d, want 2", opens)
	}
}

func TestWindowAndFilterOrderRemainObservable(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	}
	source, err := NewTable([]TableColumn{{Name: "id"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	even := FunctionValue(&NativeFunction{
		Name: "KeepEven", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			value, _ := args[0].Field("id")
			number, _ := value.Number()
			return LogicalValue(number.Num().Int64()%2 == 0), nil
		},
	})

	// Filter -> Take(1) yields the first matching row, 2.
	filtered, err := source.SelectRowsLazy(even)
	if err != nil {
		t.Fatal(err)
	}
	filterThenWindow, err := filtered.TakeRowsLazy(1)
	if err != nil {
		t.Fatal(err)
	}
	filteredResult, err := filterThenWindow.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if filteredResult.RowCount() != 1 {
		t.Fatalf("Filter -> Take row count = %d", filteredResult.RowCount())
	}
	got, _ := filteredResult.Rows()[0].Field("id")
	if got.String() != "2" {
		t.Fatalf("Filter -> Take result = %s, want 2", got)
	}

	// Take(1) -> Filter examines only the first source row, so it is empty.
	window, err := source.TakeRowsLazy(1)
	if err != nil {
		t.Fatal(err)
	}
	windowThenFilter, err := window.SelectRowsLazy(even)
	if err != nil {
		t.Fatal(err)
	}
	windowResult, err := windowThenFilter.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if windowResult.RowCount() != 0 {
		t.Fatalf("Take -> Filter row count = %d, want 0", windowResult.RowCount())
	}
}

// P10-1988 returns fresh wrappers around one stable cause on each retry.
type p1988FusionRetryCloseIterator struct {
	calls    int
	failures int
	cause    error
}

func (it *p1988FusionRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1988FusionRetryCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return fmt.Errorf("fused source close attempt %d: %w", it.calls, it.cause)
	}
	return nil
}

func (it *p1988FusionRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

func TestFilterProjectDistinctCloseDeduplicatesWrappedSourceErrors(t *testing.T) {
	cause := errors.New("P10-1988 filter-project-distinct source close failure")
	child := &p1988FusionRetryCloseIterator{failures: 3, cause: cause}
	iterator := &filterProjectDistinctTableIterator{inner: child}
	assertFusionCloseRetries(t, iterator.Close, func() bool {
		return iterator.inner == child && iterator.tableIteratorCleanupPending()
	}, child, cause)
}

func TestFilterThenProjectDistinctCloseDeduplicatesWrappedSourceErrors(t *testing.T) {
	cause := errors.New("P10-1988 filter-then-project-distinct source close failure")
	child := &p1988FusionRetryCloseIterator{failures: 3, cause: cause}
	iterator := &filterThenProjectDistinctTableIterator{inner: child}
	assertFusionCloseRetries(t, iterator.Close, func() bool {
		return iterator.inner == child && iterator.tableIteratorCleanupPending()
	}, child, cause)
}

func assertFusionCloseRetries(t *testing.T, closeFn func() error, pending func() bool, child *p1988FusionRetryCloseIterator, cause error) {
	t.Helper()
	for attempt := 1; attempt <= 3; attempt++ {
		err := closeFn()
		if !errors.Is(err, cause) {
			t.Fatalf("Close attempt %d=%v, want original cause", attempt, err)
		}
		if count := strings.Count(err.Error(), cause.Error()); count != 1 {
			t.Fatalf("Close attempt %d repeated cause %d times: %v", attempt, count, err)
		}
		if !pending() {
			t.Fatalf("Close attempt %d discarded pending child ownership", attempt)
		}
		if child.calls != attempt {
			t.Fatalf("Close attempt %d child calls=%d", attempt, child.calls)
		}
	}
	if err := closeFn(); err != nil {
		t.Fatalf("successful retry=%v, want nil after transient child cleanup completed", err)
	}
	if pending() {
		t.Fatal("successful retry retained child ownership")
	}
	if child.calls != 4 {
		t.Fatalf("successful retry child calls=%d, want 4", child.calls)
	}
	if err := closeFn(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil after cleanup completed", err)
	}
	if child.calls != 4 {
		t.Fatalf("idempotent Close replayed child callback: %d", child.calls)
	}
}

func TestFusedDistinctClosePreservesIndependentOperationAndChildCauses(t *testing.T) {
	operationErr := errors.New("P10-1989 fused operation failure")
	childErr := errors.New("P10-1989 fused child cleanup failure")
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child}
		}},
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator := builder.build(child)
			var got error
			switch it := iterator.(type) {
			case *filterProjectDistinctTableIterator:
				got = it.fail(operationErr)
			case *filterThenProjectDistinctTableIterator:
				got = it.fail(operationErr)
			}
			for _, cause := range []error{operationErr, childErr} {
				if !errors.Is(got, cause) {
					t.Fatalf("failure=%v, missing cause %v", got, cause)
				}
				if count := strings.Count(got.Error(), cause.Error()); count != 1 {
					t.Fatalf("cause %q appears %d times: %v", cause, count, got)
				}
			}
			if !iterator.(tableIteratorCleanupState).tableIteratorCleanupPending() {
				t.Fatal("pending child ownership was lost")
			}
			if retryErr := iterator.Close(); retryErr != nil {
				t.Fatalf("retry Close=%v, want nil after retryable child cleanup succeeds; operation error was already returned by fail", retryErr)
			}
			if child.calls != 2 || iterator.(tableIteratorCleanupState).tableIteratorCleanupPending() {
				t.Fatalf("cleanup calls=%d pending=%t", child.calls, iterator.(tableIteratorCleanupState).tableIteratorCleanupPending())
			}
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, replayErr := iterator.Next(NewEvaluationContext()); ok ||
					!errors.Is(replayErr, operationErr) || errors.Is(replayErr, childErr) {
					t.Fatalf("Next after cleanup retry attempt %d = (ok=%t, err=%v), want only permanent operation error", attempt, ok, replayErr)
				}
			}
			if err := iterator.Close(); err != nil || child.calls != 2 {
				t.Fatalf("idempotent Close=%v child calls=%d, want nil and no extra callback", err, child.calls)
			}
		})
	}
}

// P10-2015 ensures fail() does not hide a retryable child Close error.
// The operation error and cleanup error must both remain discoverable, while
// the child remains owned until a later Close successfully releases it.
func TestFusedDistinctFailurePreservesRetryableChildCleanupError(t *testing.T) {
	operationErr := errors.New("P10-2015 fused operation failure")
	childErr := errors.New("P10-2015 fused child cleanup failure")
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
		fail  func(TableRowIterator, error) error
	}{
		{
			name: "project-filter-distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: child}
			},
			fail: func(iterator TableRowIterator, err error) error {
				return iterator.(*filterProjectDistinctTableIterator).fail(err)
			},
		},
		{
			name: "filter-project-distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: child}
			},
			fail: func(iterator TableRowIterator, err error) error {
				return iterator.(*filterThenProjectDistinctTableIterator).fail(err)
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator := builder.build(child)
			got := builder.fail(iterator, operationErr)
			for _, cause := range []error{operationErr, childErr} {
				if !errors.Is(got, cause) {
					t.Fatalf("failure=%v, missing cause %v", got, cause)
				}
				if count := strings.Count(got.Error(), cause.Error()); count != 1 {
					t.Fatalf("cause %q appears %d times: %v", cause, count, got)
				}
			}
			state := iterator.(tableIteratorCleanupState)
			if !state.tableIteratorCleanupPending() {
				t.Fatal("failed child cleanup lost ownership")
			}
			if child.calls != 1 {
				t.Fatalf("child Close calls=%d, want 1", child.calls)
			}
			retryErr := iterator.Close()
			if retryErr != nil {
				t.Fatalf("successful retry Close=%v, want nil after child cleanup succeeds; operation error was already returned by fail", retryErr)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("successful retry retained child ownership")
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls=%d, want 2", child.calls)
			}
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, replayErr := iterator.Next(NewEvaluationContext()); ok ||
					!errors.Is(replayErr, operationErr) || errors.Is(replayErr, childErr) {
					t.Fatalf("Next after cleanup retry attempt %d = (ok=%t, err=%v), want only permanent operation error", attempt, ok, replayErr)
				}
			}
			if err := iterator.Close(); err != nil || child.calls != 2 {
				t.Fatalf("idempotent Close=%v child calls=%d, want nil and no extra callback", err, child.calls)
			}
		})
	}
}


func TestFusedDistinctIteratorsDoNotPromoteCleanupOnlyEOFToTerminalFailure(t *testing.T) {
	t.Run("filter-project-distinct", func(t *testing.T) {
		child := &windowCleanupOnlyEOFIterator{pending: true, failFirstClose: true}
		iterator := &filterProjectDistinctTableIterator{inner: child}
		_, ok, err := iterator.Next(NewEvaluationContext())
		var cleanupOnly joinCleanupOnlyError
		if ok || !errors.As(err, &cleanupOnly) {
			t.Fatalf("fused EOF = (ok:%t, err:%v), want cleanup-only diagnostic", ok, err)
		}
		if iterator.terminalErr != nil {
			t.Fatalf("cleanup-only EOF promoted to terminal error: %v", iterator.terminalErr)
		}
		if iterator.skipChildCloseOnce || iterator.pendingChildErr == nil {
			t.Fatalf("cleanup-only EOF handoff: skip=%t pendingErr=%v; want pending diagnostic without a phantom child-Close boundary", iterator.skipChildCloseOnce, iterator.pendingChildErr)
		}
		if err := iterator.Close(); err == nil || iterator.inner == nil || !child.pending {
			t.Fatalf("first Close retry = %v, childAttached=%t pending=%t; want failure and retained child", err, iterator.inner != nil, child.pending)
		}
		if err := iterator.Close(); err != nil || iterator.inner != nil || child.pending {
			t.Fatalf("second Close retry = %v, childAttached=%t pending=%t; want successful detach", err, iterator.inner != nil, child.pending)
		}
		if iterator.terminalErr != nil || iterator.closeErr != nil || iterator.pendingChildErr != nil {
			t.Fatalf("successful retry retained terminal=%v close=%v pending=%v", iterator.terminalErr, iterator.closeErr, iterator.pendingChildErr)
		}
	})
	t.Run("filter-then-project-distinct", func(t *testing.T) {
		child := &windowCleanupOnlyEOFIterator{pending: true, failFirstClose: true}
		iterator := &filterThenProjectDistinctTableIterator{inner: child}
		_, ok, err := iterator.Next(NewEvaluationContext())
		var cleanupOnly joinCleanupOnlyError
		if ok || !errors.As(err, &cleanupOnly) {
			t.Fatalf("fused EOF = (ok:%t, err:%v), want cleanup-only diagnostic", ok, err)
		}
		if iterator.terminalErr != nil {
			t.Fatalf("cleanup-only EOF promoted to terminal error: %v", iterator.terminalErr)
		}
		if iterator.skipChildCloseOnce || iterator.pendingChildErr == nil {
			t.Fatalf("cleanup-only EOF handoff: skip=%t pendingErr=%v; want pending diagnostic without a phantom child-Close boundary", iterator.skipChildCloseOnce, iterator.pendingChildErr)
		}
		if err := iterator.Close(); err == nil || iterator.inner == nil || !child.pending {
			t.Fatalf("first Close retry = %v, childAttached=%t pending=%t; want failure and retained child", err, iterator.inner != nil, child.pending)
		}
		if err := iterator.Close(); err != nil || iterator.inner != nil || child.pending {
			t.Fatalf("second Close retry = %v, childAttached=%t pending=%t; want successful detach", err, iterator.inner != nil, child.pending)
		}
		if iterator.terminalErr != nil || iterator.closeErr != nil || iterator.pendingChildErr != nil {
			t.Fatalf("successful retry retained terminal=%v close=%v pending=%v", iterator.terminalErr, iterator.closeErr, iterator.pendingChildErr)
		}
	})
}



func iteratorPendingChildErr(iterator TableRowIterator) error {
	switch it := iterator.(type) {
	case *filterProjectDistinctTableIterator:
		return it.pendingChildErr
	case *filterThenProjectDistinctTableIterator:
		return it.pendingChildErr
	default:
		return nil
	}
}

func iteratorCleanupPending(iterator TableRowIterator) bool {
	pending, err := tableIteratorCleanupPendingSafely(iterator)
	return pending || err != nil
}

func iteratorSkipChildCloseOnce(iterator TableRowIterator) bool {
	switch it := iterator.(type) {
	case *filterProjectDistinctTableIterator:
		return it.skipChildCloseOnce
	case *filterThenProjectDistinctTableIterator:
		return it.skipChildCloseOnce
	default:
		return false
	}
}

func TestFusedDistinctEOFConsumesDeferredChildCloseAtDistinctBoundary(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator { return &filterProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true} }},
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator { return &filterThenProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true} }},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			cause := errors.New("P10-3708 deferred EOF child cleanup")
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: cause}
			iterator := builder.build(child)
			if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) || errors.Is(err, cause) {
				t.Fatalf("first Close=%v, want only the deferred cleanup handoff", err)
			}
			if child.calls != 0 {
				t.Fatalf("first Close invoked child %d times, want 0 while consuming the handoff", child.calls)
			}
			var deferred tableIteratorDeferredCleanupError
			if !errors.As(iteratorPendingChildErr(iterator), &deferred) {
				t.Fatalf("first Close lost the synthetic handoff diagnostic: %v", iteratorPendingChildErr(iterator))
			}
			if iteratorSkipChildCloseOnce(iterator) {
				t.Fatal("first Close did not consume the fused owner's one-shot handoff")
			}
			if !iteratorCleanupPending(iterator) {
				t.Fatal("first Close detached the child before a retry attempt")
			}
			if err := iterator.Close(); !errors.Is(err, cause) {
				t.Fatalf("second Close=%v, want first child cleanup failure", err)
			}
			if child.calls != 1 || !iteratorCleanupPending(iterator) {
				t.Fatalf("after second Close: child calls=%d cleanup pending=%t, want 1/true",
					child.calls, iteratorCleanupPending(iterator))
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("third Close=%v, want successful cleanup retry", err)
			}
			if child.calls != 2 || tableIteratorCleanupPending(iterator) {
				t.Fatalf("after third Close: child calls=%d cleanup pending=%t, want 2/false",
					child.calls, tableIteratorCleanupPending(iterator))
			}
		})
	}
}
