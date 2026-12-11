package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p101965PendingCloseIterator struct {
	calls int
	pending bool
	firstErr error
}

func (it *p101965PendingCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p101965PendingCloseIterator) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *p101965PendingCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestIteratorWrappersPropagatePendingChildCleanup(t *testing.T) {
	closeFailure := errors.New("wrapped child cleanup pending")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(child TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: child} }},
		{"filter", func(child TableRowIterator) TableRowIterator { return &filterTableIterator{inner: child} }},
		{"fused-filter", func(child TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: child} }},
		{"project-filter", func(child TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: child} }},
		{"filter-project", func(child TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: child} }},
		{"transform", func(child TableRowIterator) TableRowIterator { return &transformTableIterator{inner: child} }},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p101965PendingCloseIterator{pending: true, firstErr: closeFailure}
			wrapper := builder.build(child)
			if err := wrapper.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("first Close=%v, want child cleanup error", err)
			}
			state, ok := wrapper.(tableIteratorCleanupState)
			if !ok || !state.tableIteratorCleanupPending() {
				t.Fatal("wrapper did not propagate pending child cleanup")
			}
			if child.calls != 1 {
				t.Fatalf("child Close calls=%d after first attempt, want 1", child.calls)
			}
			if err := wrapper.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("retry Close=%v, want historical diagnostic", err)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("child calls=%d pending=%t after retry, want 2/false", child.calls, child.pending)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("wrapper still reports pending cleanup after child completed")
			}
		})
	}
}

func TestNestedIteratorWrappersRetainThreeLevelCleanupChain(t *testing.T) {
	closeFailure := errors.New("three-level child cleanup pending")
	child := &p101965PendingCloseIterator{pending: true, firstErr: closeFailure}
	middle := &filterTableIterator{inner: child}
	outer := &validatingTableIterator{inner: middle}
	root := &fusedFilterTableIterator{inner: outer}

	if err := root.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("first root Close=%v, want child cleanup error", err)
	}
	if root.inner != outer || outer.inner != middle || middle.inner != child {
		t.Fatal("first Close broke the three-level ownership chain")
	}
	state, ok := any(root).(tableIteratorCleanupState)
	if !ok || !state.tableIteratorCleanupPending() {
		t.Fatal("root did not expose nested pending cleanup")
	}

	if err := root.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("retry root Close=%v, want historical child diagnostic", err)
	}
	if child.calls != 2 || child.pending {
		t.Fatalf("child calls=%d pending=%t after retry, want 2/false", child.calls, child.pending)
	}
	if root.inner != nil || outer.inner != nil || middle.inner != nil || state.tableIteratorCleanupPending() {
		t.Fatal("completed nested cleanup chain was not detached from the root")
	}
}

func TestProjectionCloseRetriesWorkingSetAndChildTogether(t *testing.T) {
	childFailure := errors.New("projection child cleanup pending")
	child := &p101965PendingCloseIterator{pending: true, firstErr: childFailure}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	iterator := &projectFilterTableIterator{inner: child, workingSet: workingSet}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, childFailure) || !strings.Contains(firstErr.Error(), "evaluation context byte balance") {
		t.Fatalf("first Close=%v, want both child and working-set failures", firstErr)
	}
	if iterator.inner != child || iterator.workingSet != workingSet {
		t.Fatal("first Close lost one of the two pending cleanup owners")
	}
	state, ok := TableRowIterator(iterator).(tableIteratorCleanupState)
	if !ok || !state.tableIteratorCleanupPending() {
		t.Fatal("projection wrapper did not report dual pending cleanup")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	secondErr := iterator.Close()
	if !errors.Is(secondErr, childFailure) {
		t.Fatalf("retry Close=%v, want retained child diagnostic", secondErr)
	}
	if strings.Contains(secondErr.Error(), "evaluation context byte balance") {
		t.Fatalf("retry Close retained repaired working-set failure: %v", secondErr)
	}
	if child.calls != 2 || child.pending || iterator.inner != nil || iterator.workingSet != nil {
		t.Fatalf("cleanup incomplete: child calls=%d pending=%t inner=%v workingSet=%v", child.calls, child.pending, iterator.inner, iterator.workingSet)
	}
	if state.tableIteratorCleanupPending() {
		t.Fatal("projection wrapper still reports pending cleanup after both owners completed")
	}
}

type p101967HistoricalCloseIterator struct {
	calls int
	closeErr error
}

func (it *p101967HistoricalCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p101967HistoricalCloseIterator) Close() error {
	it.calls++
	return it.closeErr
}

func (it *p101967HistoricalCloseIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestFourLevelIteratorCleanupDetachesCompletedHistoricalDiagnostic(t *testing.T) {
	closeFailure := errors.New("historical child close diagnostic")
	child := &p101967HistoricalCloseIterator{closeErr: closeFailure}
	level4 := &filterTableIterator{inner: child}
	level3 := &validatingTableIterator{inner: level4}
	level2 := &fusedFilterTableIterator{inner: level3}
	root := &validatingTableIterator{inner: level2}

	if err := root.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("root Close=%v, want preserved historical diagnostic", err)
	}
	if child.calls != 1 {
		t.Fatalf("leaf Close calls=%d, want exactly one", child.calls)
	}
	if root.inner != nil || level2.inner != nil || level3.inner != nil || level4.inner != nil {
		t.Fatal("completed historical diagnostic retained a child in the four-level chain")
	}
	state, ok := any(root).(tableIteratorCleanupState)
	if !ok || state.tableIteratorCleanupPending() {
		t.Fatal("root reports pending cleanup after completed historical diagnostic")
	}

	if err := root.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("repeated root Close=%v, want cached historical diagnostic", err)
	}
	if child.calls != 1 {
		t.Fatalf("leaf Close calls after repeated root Close=%d, want no replay", child.calls)
	}
}

func TestAllCleanupStateOwnersClearTransitiveOwnershipOnClose(t *testing.T) {
	builders := []struct {
		name string
		build func(*EvaluationContext, TableRowIterator) TableRowIterator
	}{
		{"validating", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: child} }},
		{"filter", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator { return &filterTableIterator{inner: child} }},
		{"fused-filter", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: child} }},
		{"project-filter-working-set", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: child, workingSet: newTableWorkingSet(ctx)} }},
		{"filter-project-working-set", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: child, workingSet: newTableWorkingSet(ctx)} }},
		{"transform-working-set", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &transformTableIterator{inner: child, label: "test", workingSet: newTableWorkingSet(ctx)} }},
		{"project-distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: newRetainedByteReservation(ctx)}} }},
		{"distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: child, resourceReservation: newRetainedByteReservation(ctx)} }},
		{"filter-project-distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &filterProjectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: newRetainedByteReservation(ctx)}} }},
		{"filter-then-project-distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &filterThenProjectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: newRetainedByteReservation(ctx)}} }},
		{"lazy-group-child", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator { return &groupLazyIterator{inner: child} }},
		{"local-group-child-and-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator { return &localGroupStreamingIterator{inner: child, retainedReservation: newRetainedByteReservation(ctx)} }},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
			child := &p101965PendingCloseIterator{}
			iterator := builder.build(ctx, child)
			state, ok := iterator.(tableIteratorCleanupState)
			if !ok {
				t.Fatal("iterator does not implement cleanup-state contract")
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("iterator did not report its initially owned child/resource")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close=%v, want successful cleanup", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("iterator reports pending cleanup after successful Close")
			}
		})
	}
}

func TestRetryableReservationErrorsDoNotPolluteHistoricalCloseDiagnostics(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *retainedByteReservation) TableRowIterator
	}{
		{"distinct", func(child TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
			return &distinctTableIterator{inner: child, resourceReservation: reservation}
		}},
		{"project-distinct", func(child TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
			return &projectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: reservation}}
		}},
		{"filter-project-distinct", func(child TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: reservation}}
		}},
		{"filter-then-project-distinct", func(child TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: reservation}}
		}},
		{"local-group", func(child TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
			return &localGroupStreamingIterator{inner: child, retainedReservation: reservation}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(64); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(64) {
				t.Fatal("failed to inject retained-reservation accounting inconsistency")
			}
			historicalErr := errors.New("completed child close diagnostic")
			child := &p101967HistoricalCloseIterator{closeErr: historicalErr}
			iterator := builder.build(child, reservation)

			firstErr := iterator.Close()
			if !errors.Is(firstErr, historicalErr) || firstErr == nil {
				t.Fatalf("first Close=%v, want historical child diagnostic and reservation failure", firstErr)
			}
			if !strings.Contains(firstErr.Error(), "byte balance") {
				t.Fatalf("first Close=%v, want reservation accounting failure", firstErr)
			}
			if child.calls != 1 {
				t.Fatalf("child Close calls=%d, want 1", child.calls)
			}
			if _, ok, nextErr := iterator.Next(ctx); ok || nextErr == nil || !strings.Contains(nextErr.Error(), "byte balance") {
				t.Fatalf("Next while cleanup pending = (ok=%v, err=%v), want pending reservation error", ok, nextErr)
			}

			if err := ctx.consumeBytes(64); err != nil {
				t.Fatalf("repair reservation accounting: %v", err)
			}
			secondErr := iterator.Close()
			if !errors.Is(secondErr, historicalErr) {
				t.Fatalf("second Close=%v, want historical child diagnostic", secondErr)
			}
			if strings.Contains(secondErr.Error(), "byte balance") {
				t.Fatalf("second Close retained repaired reservation error: %v", secondErr)
			}
			if child.calls != 1 {
				t.Fatalf("child Close calls after retry=%d, want no replay", child.calls)
			}
			if _, ok, nextErr := iterator.Next(ctx); ok || !errors.Is(nextErr, historicalErr) || strings.Contains(nextErr.Error(), "byte balance") {
				t.Fatalf("Next after cleanup retry = (ok=%v, err=%v), want historical diagnostic without repaired reservation error", ok, nextErr)
			}
			if state, ok := iterator.(tableIteratorCleanupState); ok && state.tableIteratorCleanupPending() {
				t.Fatal("iterator still reports pending cleanup after reservation repair")
			}
		})
	}
}

func TestTerminalAndCleanupErrorsRemainIndependentAcrossIteratorFamilies(t *testing.T) {
	operationErr := errors.New("terminal operation failure")
	cleanupErr := errors.New("upstream cleanup failure")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
		finish func(TableRowIterator, error) error
		terminal func(TableRowIterator) error
	}{
		{"validating", func(child TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*validatingTableIterator).finish(err) },
			func(it TableRowIterator) error { return it.(*validatingTableIterator).terminalErr }},
		{"filter", func(child TableRowIterator) TableRowIterator { return &filterTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*filterTableIterator).finish(err) },
			func(it TableRowIterator) error { return it.(*filterTableIterator).terminalErr }},
		{"fused-filter", func(child TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*fusedFilterTableIterator).finish(err) },
			func(it TableRowIterator) error { return it.(*fusedFilterTableIterator).terminalErr }},
		{"project-filter", func(child TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*projectFilterTableIterator).fail(err) },
			func(it TableRowIterator) error { return it.(*projectFilterTableIterator).terminalErr }},
		{"filter-project", func(child TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*filterProjectTableIterator).finish(err) },
			func(it TableRowIterator) error { return it.(*filterProjectTableIterator).terminalErr }},
		{"transform", func(child TableRowIterator) TableRowIterator { return &transformTableIterator{inner: child, label: "test"} },
			func(it TableRowIterator, err error) error { return it.(*transformTableIterator).finish(err) },
			func(it TableRowIterator) error { return it.(*transformTableIterator).terminalErr }},
		{"distinct", func(child TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*distinctTableIterator).finish(err) },
			func(it TableRowIterator) error { return it.(*distinctTableIterator).terminalErr }},
		{"project-distinct", func(child TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*projectDistinctTableIterator).fail(err) },
			func(it TableRowIterator) error { return it.(*projectDistinctTableIterator).terminalErr }},
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator { return &filterProjectDistinctTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*filterProjectDistinctTableIterator).fail(err) },
			func(it TableRowIterator) error { return it.(*filterProjectDistinctTableIterator).terminalErr }},
		{"filter-then-project-distinct", func(child TableRowIterator) TableRowIterator { return &filterThenProjectDistinctTableIterator{inner: child} },
			func(it TableRowIterator, err error) error { return it.(*filterThenProjectDistinctTableIterator).fail(err) },
			func(it TableRowIterator) error { return it.(*filterThenProjectDistinctTableIterator).terminalErr }},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p101965PendingCloseIterator{pending: true, firstErr: cleanupErr}
			iterator := builder.build(child)
			firstErr := builder.finish(iterator, operationErr)
			if !errors.Is(firstErr, operationErr) || !errors.Is(firstErr, cleanupErr) {
				t.Fatalf("finish error=%v, want operation and cleanup causes", firstErr)
			}
			if got := builder.terminal(iterator); !errors.Is(got, operationErr) || errors.Is(got, cleanupErr) {
				t.Fatalf("cached terminalErr=%v, want only operation failure", got)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok ||
				!errors.Is(nextErr, operationErr) || !errors.Is(nextErr, cleanupErr) {
				t.Fatalf("closed Next=(ok=%v, err=%v), want both independent causes", ok, nextErr)
			}

			if err := iterator.Close(); !errors.Is(err, cleanupErr) {
				t.Fatalf("Close retry=%v, want cleanup diagnostic", err)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("child calls=%d pending=%t, want completed second attempt", child.calls, child.pending)
			}
			if got := builder.terminal(iterator); !errors.Is(got, operationErr) || errors.Is(got, cleanupErr) {
				t.Fatalf("terminalErr changed after cleanup retry: %v", got)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok ||
				!errors.Is(nextErr, operationErr) || !errors.Is(nextErr, cleanupErr) {
				t.Fatalf("closed Next after retry=(ok=%v, err=%v), want terminal and retained historical causes", ok, nextErr)
			}
		})
	}
}
