package runtime

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

type nonComparableTableIteratorCloseError []string

func (err nonComparableTableIteratorCloseError) Error() string {
	return strings.Join(err, ":")
}

// ---- runtime/table_iterator_callback_panic_test.go ----
func TestSelectRowsLazyPredicatePanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatalf("source table: %v", err)
	}
	lazy, err := source.SelectRowsLazy(panickingTableCallback("P101908SelectRows", "predicate failure"))
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}
	_, err = lazy.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "Table.SelectRows predicate panicked") {
		t.Fatalf("SelectRows error = %v, want contained predicate panic", err)
	}
}

func TestAddColumnLazyGeneratorPanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatalf("source table: %v", err)
	}
	lazy, err := source.AddColumnLazy("computed", panickingTableCallback("P101908AddColumn", "generator failure"))
	if err != nil {
		t.Fatalf("AddColumnLazy: %v", err)
	}
	_, err = lazy.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "Table.AddColumn generator panicked") {
		t.Fatalf("AddColumn error = %v, want contained generator panic", err)
	}
}

// ---- runtime/table_iterator_cancellation_test.go ----
type cancelAfterRowTableIterator struct {
	row    Value
	cancel context.CancelFunc
	calls  int
}

func (it *cancelAfterRowTableIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *cancelAfterRowTableIterator) Close() error { return nil }

func (it *cancelAfterRowTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTablePipelineChecksCancellationAfterSourceAcquisition(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})

	tests := []struct {
		name  string
		build func(TableRowIterator, *int) TableRowIterator
	}{
		{
			name: "transform",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				return &transformTableIterator{inner: inner, label: "test transform", transform: func(row Value, _ *EvaluationContext) (Value, error) {
					*calls++
					return row, nil
				}}
			},
		},
		{
			name: "filter",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})}
			},
		},
		{
			name: "fused filter",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				predicate := FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{predicate}, indexes: []int{0}}
			},
		},
		{
			name: "project then filter",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				predicate := FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0}}
			},
		},
		{
			name: "filter then project",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				predicate := FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})
				return &filterProjectTableIterator{inner: inner, predicates: []Value{predicate}, indexes: []int{0}, names: []string{"id"}}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			source := &cancelAfterRowTableIterator{row: row, cancel: cancel}
			callbackCalls := 0
			iterator := test.build(source, &callbackCalls)

			if got, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) || ok || got.IsValid() {
				t.Fatalf("canceled Next = (%v, %t, %v), want invalid, false, context.Canceled", got, ok, err)
			}
			if callbackCalls != 0 {
				t.Fatalf("callbacks after source cancellation = %d, want 0", callbackCalls)
			}
			if source.calls != 1 {
				t.Fatalf("source Next calls after cancellation = %d, want 1", source.calls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("healthy retry = (%v, %t, %v), want one row", got, ok, err)
			}
			if callbackCalls != 1 {
				t.Fatalf("callback calls after retry = %d, want exactly 1", callbackCalls)
			}
			if source.calls != 1 {
				t.Fatalf("retry advanced source again: calls=%d", source.calls)
			}
		})
	}
}

type cancelAfterRowValidationIterator struct {
	row    Value
	cancel context.CancelFunc
	calls  int
}

func (it *cancelAfterRowValidationIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *cancelAfterRowValidationIterator) Close() error { return nil }

func (it *cancelAfterRowValidationIterator) tableIteratorCleanupPending() bool { return false }

func TestValidatingIteratorRetainsRowWhenSourceCancelsBeforePublish(t *testing.T) {
	row := retryTestRow(912)
	host, cancel := context.WithCancel(context.Background())
	source := &cancelAfterRowValidationIterator{row: row, cancel: cancel}
	iterator := &validatingTableIterator{
		inner:         source,
		normalizeRows: false,
	}

	got, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || got.IsValid() || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (%v, %t, %v), want invalid row, false, context.Canceled", got, ok, err)
	}
	if !iterator.hasPendingRow || iterator.pendingRow.String() != row.String() {
		t.Fatal("validating iterator did not retain the row acquired before cancellation")
	}
	if source.calls != 1 {
		t.Fatalf("source Next calls after cancellation = %d, want 1", source.calls)
	}

	got, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok || got.String() != row.String() {
		t.Fatalf("retry Next = (%v, %t, %v), want the retained source row", got, ok, err)
	}
	if source.calls != 1 {
		t.Fatalf("retry advanced source again: calls=%d, want 1", source.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDistinctIteratorsRetainRowsAcrossSourceCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(913)})
	tests := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
			},
		},
		{
			name: "project distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{
					inner:    inner,
					names:    []string{"id"},
					distinct: distinctTableIterator{seen: make(map[string]struct{})},
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			source := &cancelAfterRowValidationIterator{row: row, cancel: cancel}
			iterator := test.build(source)
			got, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
			if ok || got.IsValid() || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled Next = (%v, %t, %v), want invalid row, false, context.Canceled", got, ok, err)
			}
			if source.calls != 1 {
				t.Fatalf("source Next calls after cancellation = %d, want 1", source.calls)
			}
			got, ok, err = iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("healthy retry = (%v, %t, %v), want one row", got, ok, err)
			}
			if source.calls != 1 {
				t.Fatalf("retry advanced source again: calls=%d, want 1", source.calls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
		})
	}
}

// ---- runtime/table_iterator_cleanup_ownership_test.go ----
// p103704NilClosePendingIterator models wrappers that intentionally defer
// cleanup while returning nil from the current Close boundary.
type p103704NilClosePendingIterator struct {
	calls   int
	pending bool
}

func (*p103704NilClosePendingIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p103704NilClosePendingIterator) Close() error {
	it.calls++
	if it.calls > 1 {
		it.pending = false
	}
	return nil
}

func (it *p103704NilClosePendingIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// Explicitly report that no Close has yet been attempted: pending ownership
// alone must not suppress the first EOF Close boundary.
func (*p103704NilClosePendingIterator) tableIteratorCloseAttempted() bool { return false }

type p3729SettledEOFWithCloseErrorIterator struct {
	closeErr error
	calls    int
}

func (*p3729SettledEOFWithCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p3729SettledEOFWithCloseErrorIterator) Close() error {
	it.calls++
	return it.closeErr
}

func (*p3729SettledEOFWithCloseErrorIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestRemoveTableIteratorTerminalCauseFromCleanupOnlyHandoff(t *testing.T) {
	terminalErr := errors.New("already reported source read failure")
	cleanupErr := errors.New("independent source close failure")
	pending := joinCleanupOnlyError{err: errors.Join(terminalErr, cleanupErr)}

	got := removeTableIteratorCloseCauseFromCleanupOnly(pending, terminalErr)
	if errors.Is(got, terminalErr) {
		t.Fatalf("cleanup handoff retained already-reported terminal cause: %v", got)
	}
	if !errors.Is(got, cleanupErr) {
		t.Fatalf("cleanup handoff lost independent Close failure: %v", got)
	}
	var cleanupOnly joinCleanupOnlyError
	if !errors.As(got, &cleanupOnly) {
		t.Fatalf("filtered handoff lost cleanup-only classification: %T %v", got, got)
	}
}

func TestRetryTableIteratorEOFCleanupPreservesConcreteFinalErrorAfterDeferredHandoff(t *testing.T) {
	closeErr := errors.New("final EOF close failed after deferred handoff")
	child := &p3729SettledEOFWithCloseErrorIterator{closeErr: closeErr}
	initialErr := joinCleanupOnlyError{err: tableIteratorDeferredCleanupError{}}
	// Nested validators may append the same synthetic handoff at multiple
	// owner boundaries. Repetition alone must not turn it into a concrete
	// cleanup failure and trigger an eager retry during Next.
	repeatedMarker := joinCleanupOnlyError{err: errors.Join(
		tableIteratorDeferredCleanupError{},
		errors.Join(tableIteratorDeferredCleanupError{}, tableIteratorDeferredCleanupError{}),
	)}
	if !isOnlyTableIteratorDeferredCleanupError(repeatedMarker) {
		t.Fatalf("repeated synthetic marker %v was not recognized as a deferred-only handoff", repeatedMarker)
	}
	mixedMarker := joinCleanupOnlyError{err: errors.Join(tableIteratorDeferredCleanupError{}, errors.New("concrete close failure"))}
	if isOnlyTableIteratorDeferredCleanupError(mixedMarker) {
		t.Fatalf("mixed cleanup diagnostic %v was incorrectly classified as synthetic-only", mixedMarker)
	}
	// A cleanup-only wrapper may itself be one branch of a larger join.
	// Classification must inspect every sibling instead of errors.As-selecting
	// the first nested wrapper and silently dropping a concrete Close failure.
	joinedWrapperAndConcrete := errors.Join(
		joinCleanupOnlyError{err: tableIteratorDeferredCleanupError{}},
		errors.New("joined concrete close failure"),
	)
	if isOnlyTableIteratorDeferredCleanupError(joinedWrapperAndConcrete) {
		t.Fatalf("joined cleanup wrapper and concrete failure %v were incorrectly classified as synthetic-only", joinedWrapperAndConcrete)
	}
	wrappedMarker := joinCleanupOnlyError{err: fmt.Errorf("nested handoff: %w", tableIteratorDeferredCleanupError{})}
	if !isOnlyTableIteratorDeferredCleanupError(wrappedMarker) {
		t.Fatalf("wrapped synthetic marker %v was not recognized", wrappedMarker)
	}
	refundFailure := fmt.Errorf("reservation refund failed: %w", ErrTableRetainedResourceCleanup)
	if isOnlyTableIteratorDeferredCleanupError(refundFailure) {
		t.Fatalf("real retained-resource failure %v was incorrectly classified as synthetic-only", refundFailure)
	}
	markerAndRefund := joinCleanupOnlyError{err: errors.Join(tableIteratorDeferredCleanupError{}, refundFailure)}
	if isOnlyTableIteratorDeferredCleanupError(markerAndRefund) {
		t.Fatalf("synthetic marker plus real refund failure %v was incorrectly classified as synthetic-only", markerAndRefund)
	}

	err := retryTableIteratorEOFCleanup(child, initialErr)
	if !errors.Is(err, closeErr) {
		t.Fatalf("EOF cleanup retry error=%v, want completed Close failure", err)
	}
	if child.calls != 1 {
		t.Fatalf("Close calls=%d, want one distinct retry boundary", child.calls)
	}
}

func TestRetryTableIteratorEOFCleanupAdvancesFusedCloseDeferral(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true}
		}},
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true}
		}},
		{"validating-filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			fused := &filterThenProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true}
			return &validatingTableIterator{inner: fused}
		}},
		{"validating-project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			fused := &filterProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true}
			return &validatingTableIterator{inner: fused}
		}},
		{"nested-validating-fused-validating", func(child TableRowIterator) TableRowIterator {
			inner := &validatingTableIterator{inner: child}
			fused := &filterThenProjectDistinctTableIterator{inner: inner, skipChildCloseOnce: true}
			return &validatingTableIterator{inner: fused}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p103704NilClosePendingIterator{pending: true}
			iterator := builder.build(child)
			if err := retryTableIteratorEOFCleanup(iterator, nil); err != nil {
				t.Fatalf("EOF cleanup retry=%v, want nil", err)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("child Close calls=%d pending=%t, want 2/false after retry", child.calls, child.pending)
			}
			if state := iterator.(tableIteratorCleanupState); state.tableIteratorCleanupPending() {
				t.Fatal("fused iterator retained ownership after EOF cleanup completed")
			}
			if nested, ok := iterator.(*validatingTableIterator); ok {
				if nested.inner != nil {
					t.Fatal("validating root retained fused ownership after EOF cleanup completed")
				}
			}
		})
	}
}

func TestOnlyTableIteratorCleanupHandoffError(t *testing.T) {
	marker := tableIteratorDeferredCleanupError{}
	for name, err := range map[string]error{
		"retained-resource sentinel":     ErrTableRetainedResourceCleanup,
		"deferred marker":                marker,
		"cleanup-only retained sentinel": joinCleanupOnlyError{err: ErrTableRetainedResourceCleanup},
		"joined synthetic markers":       errors.Join(marker, ErrTableRetainedResourceCleanup),
	} {
		t.Run(name, func(t *testing.T) {
			if !isOnlyTableIteratorCleanupHandoffError(err) {
				t.Fatalf("classification=false for synthetic handoff %T %v", err, err)
			}
		})
	}

	concreteCloseErr := errors.New("concrete source Close failure")
	for name, err := range map[string]error{
		"concrete Close error":                       concreteCloseErr,
		"sentinel plus concrete Close error":         errors.Join(ErrTableRetainedResourceCleanup, concreteCloseErr),
		"deferred marker plus concrete Close error":  errors.Join(marker, concreteCloseErr),
		"cleanup-only wrapper with concrete sibling": joinCleanupOnlyError{err: errors.Join(ErrTableRetainedResourceCleanup, concreteCloseErr)},
	} {
		t.Run(name, func(t *testing.T) {
			if isOnlyTableIteratorCleanupHandoffError(err) {
				t.Fatalf("classification=true for concrete cleanup failure %T %v", err, err)
			}
		})
	}
}
func TestFusedDistinctEOFRetryReachesNestedValidatingSource(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			inner := &validatingTableIterator{inner: child}
			fused := &filterThenProjectDistinctTableIterator{inner: inner}
			return &validatingTableIterator{inner: fused}
		}},
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			inner := &validatingTableIterator{inner: child}
			fused := &filterProjectDistinctTableIterator{inner: inner}
			return &validatingTableIterator{inner: fused}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p103704NilClosePendingIterator{pending: true}
			root := builder.build(child)
			_, ok, nextErr := root.Next(NewEvaluationContext())
			if ok {
				t.Fatal("Next returned a row at EOF")
			}
			if nextErr == nil || !errors.Is(nextErr, ErrTableRetainedResourceCleanup) {
				t.Fatalf("Next error=%v, want retained cleanup diagnostic", nextErr)
			}
			if child.calls != 1 || !child.pending {
				t.Fatalf("after EOF Next: child Close calls=%d pending=%t, want 1/true", child.calls, child.pending)
			}
			outer, ok := root.(*validatingTableIterator)
			if !ok {
				t.Fatalf("root type=%T, want validating iterator", root)
			}
			var fusedHandoff func() bool
			var fusedInner TableRowIterator
			switch fused := outer.inner.(type) {
			case *filterThenProjectDistinctTableIterator:
				fusedHandoff = func() bool { return fused.skipChildCloseOnce }
				fusedInner = fused.inner
			case *filterProjectDistinctTableIterator:
				fusedHandoff = func() bool { return fused.skipChildCloseOnce }
				fusedInner = fused.inner
			default:
				t.Fatalf("outer child type=%T, want fused distinct iterator", outer.inner)
			}
			if !outer.skipChildCloseOnce {
				t.Fatalf("outer validator failed to publish its EOF handoff: outer=%#v fusedHandoff=%t nested=%#v", outer, fusedHandoff(), fusedInner)
			}
			if !fusedHandoff() {
				t.Fatalf("fused owner failed to retain its EOF handoff before caller Close: outerPendingChildErr=%v nested=%T", outer.pendingChildErr, fusedInner)
			}

			// Exercise the public Close retry contract rather than relying on
			// the materializer's bounded retry helper. The fused wrapper may
			// consume one deferred boundary before the next Close reaches source.
			firstCloseErr := root.Close()
			if firstCloseErr == nil || !errors.Is(firstCloseErr, ErrTableRetainedResourceCleanup) {
				t.Fatalf("first explicit Close=%v, want retained cleanup diagnostic", firstCloseErr)
			}
			if child.calls != 1 || !child.pending {
				t.Fatalf("after first explicit Close: child Close calls=%d pending=%t, want 1/true", child.calls, child.pending)
			}
			// The first caller Close must preserve the fused owner's own
			// one-shot handoff. The second caller Close advances that nested
			// boundary and clears the marker before reaching the leaf.
			if outer, ok := root.(*validatingTableIterator); ok {
				pending, stateErr := tableIteratorCleanupPendingSafely(outer.inner)
				t.Logf("after EOF Next before explicit Close: outerSkip=%t outerPublished=%t closeAttemptedFromNext=%t pendingChildErr=%v fused=%T fusedPending=%t fusedStateErr=%v", outer.skipChildCloseOnce, outer.fusedCloseHandoffPublished, outer.closeAttemptedFromNext, outer.pendingChildErr, fusedInner, pending, stateErr)
			}
			assertFusedHandoff := func(want bool) {
				t.Helper()
				if got := fusedHandoff(); got != want {
					t.Fatalf("fused skipChildCloseOnce=%t, want %t", got, want)
				}
			}
			assertFusedHandoff(true)
			if outer.skipChildCloseOnce {
				t.Fatal("first explicit Close did not consume the outer validator handoff")
			}
			if !outer.fusedCloseHandoffPublished {
				t.Fatal("first explicit Close did not record the surfaced fused handoff")
			}
			if nested, ok := fusedInner.(*validatingTableIterator); ok {
				pending, stateErr := tableIteratorCleanupPendingSafely(nested.inner)
				t.Logf("before second explicit Close: nested=%#v leaf=%T leafPending=%t leafStateErr=%v leafCloseAttempted=%t", nested, nested.inner, pending, stateErr, hasTableIteratorCloseAttempted(nested.inner))
			}
			if err := root.Close(); err != nil {
				t.Fatalf("second explicit Close=%v, want nil after cleanup completes", err)
			}
			assertFusedHandoff(false)
			if outer.fusedCloseHandoffPublished {
				t.Fatal("second explicit Close retained the surfaced fused handoff")
			}
			if nested, ok := fusedInner.(*validatingTableIterator); ok {
				pending, stateErr := tableIteratorCleanupPendingSafely(nested.inner)
				t.Logf("after second explicit Close: nested=%#v leaf=%T leafPending=%t leafStateErr=%v leafCloseAttempted=%t", nested, nested.inner, pending, stateErr, hasTableIteratorCloseAttempted(nested.inner))
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("after second explicit Close: child Close calls=%d pending=%t, want 2/false", child.calls, child.pending)
			}
			if state := root.(tableIteratorCleanupState); state.tableIteratorCleanupPending() {
				t.Fatal("fused root retained ownership after EOF cleanup completed")
			}
			if outer, ok := root.(*validatingTableIterator); ok && outer.inner != nil {
				t.Fatal("validating root retained fused ownership after EOF cleanup completed")
			}
		})
	}
}

func TestValidatingEOFRetryReachesNestedRetainedSource(t *testing.T) {
	child := &p103704NilClosePendingIterator{pending: true}
	inner := &validatingTableIterator{inner: child}
	outer := &validatingTableIterator{inner: inner}

	_, ok, nextErr := outer.Next(NewEvaluationContext())
	if ok {
		t.Fatal("Next returned a row at EOF")
	}
	if nextErr == nil || !errors.Is(nextErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Next error=%v, want retained cleanup diagnostic", nextErr)
	}
	if child.calls != 1 || !child.pending {
		t.Fatalf("after EOF Next: child Close calls=%d pending=%t, want 1/true", child.calls, child.pending)
	}

	if !outer.skipChildCloseOnce {
		t.Fatalf("outer validator failed to publish its retained-resource EOF handoff: pendingChildErr=%v nested=%T", outer.pendingChildErr, outer.inner)
	}

	// The first public Close consumes the outer Validator's own handoff.
	// It must not re-enter the nested validator during the same EOF attempt.
	if err := outer.Close(); err == nil || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first explicit Close=%v, want retained cleanup diagnostic", err)
	}
	if child.calls != 1 || !child.pending {
		t.Fatalf("after first explicit Close: child Close calls=%d pending=%t, want 1/true", child.calls, child.pending)
	}

	// A second caller boundary clears descendant Next-close provenance and
	// reaches the retained leaf exactly once.
	if err := outer.Close(); err != nil {
		t.Fatalf("second explicit Close=%v, want nil after cleanup completes", err)
	}
	if child.calls != 2 || child.pending {
		t.Fatalf("after second explicit Close: child Close calls=%d pending=%t, want 2/false", child.calls, child.pending)
	}
	if outer.inner != nil {
		t.Fatal("outer validator retained nested ownership after EOF cleanup completed")
	}
}

func TestIteratorWrappersRetainChildWhenNilCloseStillPending(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(child TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: child} }},
		{"filter", func(child TableRowIterator) TableRowIterator { return &filterTableIterator{inner: child} }},
		{"rename-headers", func(child TableRowIterator) TableRowIterator { return &renameTableRowsIterator{inner: child} }},
		{"demote-headers", func(child TableRowIterator) TableRowIterator { return &demoteHeadersIterator{inner: child} }},
		{"fused-filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child}
		}},
		{"fused-project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p103704NilClosePendingIterator{pending: true}
			wrapper := builder.build(child)
			if err := wrapper.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
				t.Fatalf("first Close=%v, want retained-cleanup diagnostic", err)
			}
			if state := wrapper.(tableIteratorCleanupState); !state.tableIteratorCleanupPending() {
				t.Fatal("wrapper detached a child whose nil Close still reported pending cleanup")
			}
			if child.calls != 1 || !child.pending {
				t.Fatalf("after first Close: calls=%d pending=%t, want 1/true", child.calls, child.pending)
			}

			if err := wrapper.Close(); err != nil {
				t.Fatalf("retry Close=%v, want nil after cleanup completes", err)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("after retry: calls=%d pending=%t, want 2/false", child.calls, child.pending)
			}
			if state := wrapper.(tableIteratorCleanupState); state.tableIteratorCleanupPending() {
				t.Fatal("wrapper still reports pending cleanup after child completed")
			}
		})
	}
}

func TestNestedIteratorWrappersRetainNilClosePendingCleanup(t *testing.T) {
	child := &p103704NilClosePendingIterator{pending: true}
	middle := &filterTableIterator{inner: child}
	outer := &validatingTableIterator{inner: middle}
	root := &filterThenProjectDistinctTableIterator{inner: outer}

	if err := root.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first root Close=%v, want retained-cleanup diagnostic", err)
	}
	if root.inner != outer || outer.inner != middle || middle.inner != child {
		t.Fatal("first Close detached a still-pending nested owner")
	}
	if state := TableRowIterator(root).(tableIteratorCleanupState); !state.tableIteratorCleanupPending() {
		t.Fatal("root did not expose nested pending cleanup")
	}

	if err := root.Close(); err != nil {
		t.Fatalf("retry root Close=%v, want nil after nested cleanup completes", err)
	}
	if child.calls != 2 || child.pending {
		t.Fatalf("leaf Close calls=%d pending=%t, want 2/false", child.calls, child.pending)
	}
	if root.inner != nil || outer.inner != nil || middle.inner != nil {
		t.Fatal("completed nested ownership chain was not detached")
	}
}

type p101965PendingCloseIterator struct {
	calls    int
	pending  bool
	firstErr error
}

func (it *p101965PendingCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p101965PendingCloseIterator) Close() error {
	it.calls++
	if it.calls == 1 && it.firstErr != nil {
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
		name  string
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
			if err := wrapper.Close(); err != nil {
				t.Fatalf("retry Close=%v, want nil after transient child cleanup completed", err)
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

	if err := root.Close(); err != nil {
		t.Fatalf("retry root Close=%v, want nil after transient child cleanup completed", err)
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
	if secondErr != nil {
		t.Fatalf("retry Close=%v, want nil after child and working-set cleanup completed", secondErr)
	}
	if child.calls != 2 || child.pending || iterator.inner != nil || iterator.workingSet != nil {
		t.Fatalf("cleanup incomplete: child calls=%d pending=%t inner=%v workingSet=%v", child.calls, child.pending, iterator.inner, iterator.workingSet)
	}
	if state.tableIteratorCleanupPending() {
		t.Fatal("projection wrapper still reports pending cleanup after both owners completed")
	}
}

type p101967HistoricalCloseIterator struct {
	calls    int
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

func TestFilterCleanupStateIncludesRetainedRowsAndCallbackReservation(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"filter", func(child TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: child}
		}},
		{"fused-filter", func(child TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: child}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p101965PendingCloseIterator{}
			ctx := NewEvaluationContext()
			iterator := builder.build(child)
			state := iterator.(tableIteratorCleanupState)

			switch it := iterator.(type) {
			case *filterTableIterator:
				it.pendingSourceRowOwned = true
				if !state.tableIteratorCleanupPending() {
					t.Fatal("filter did not report retained source-row ownership")
				}
				it.pendingSourceRowOwned = false
				it.publishedRowOwned = true
				if !state.tableIteratorCleanupPending() {
					t.Fatal("filter did not report published-row ownership")
				}
				it.publishedRowOwned = false
				it.pendingCallbackArgumentReservation = newRetainedByteReservation(ctx)
				if err := it.pendingCallbackArgumentReservation.Reserve(8); err != nil {
					t.Fatalf("reserve filter callback arguments: %v", err)
				}
				it.pendingCallbackArgumentCharged = true
				if !state.tableIteratorCleanupPending() {
					t.Fatal("filter did not report pending callback reservation")
				}
			case *fusedFilterTableIterator:
				it.pendingSourceRowOwned = true
				if !state.tableIteratorCleanupPending() {
					t.Fatal("fused filter did not report retained source-row ownership")
				}
				it.pendingSourceRowOwned = false
				it.publishedRowOwned = true
				if !state.tableIteratorCleanupPending() {
					t.Fatal("fused filter did not report published-row ownership")
				}
				it.publishedRowOwned = false
				it.pendingCallbackArgumentReservation = newRetainedByteReservation(ctx)
				if err := it.pendingCallbackArgumentReservation.Reserve(8); err != nil {
					t.Fatalf("reserve fused-filter callback arguments: %v", err)
				}
				if !state.tableIteratorCleanupPending() {
					t.Fatal("fused filter did not report pending callback reservation")
				}
			}
			if got := ctx.BytesConsumed(); got != 8 {
				t.Fatalf("callback reservation charged bytes = %d, want 8", got)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close() = %v", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("filter wrapper retained cleanup ownership after Close")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("Close left callback reservation charged: %d bytes", got)
			}
		})
	}
}

func TestAllCleanupStateOwnersClearTransitiveOwnershipOnClose(t *testing.T) {
	builders := []struct {
		name  string
		build func(*EvaluationContext, TableRowIterator) TableRowIterator
	}{
		{"validating", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &validatingTableIterator{inner: child}
		}},
		{"filter", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: child}
		}},
		{"fused-filter", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: child}
		}},
		{"project-filter-working-set", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &projectFilterTableIterator{inner: child, workingSet: newTableWorkingSet(ctx)}
		}},
		{"filter-project-working-set", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &filterProjectTableIterator{inner: child, workingSet: newTableWorkingSet(ctx)}
		}},
		{"transform-working-set", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &transformTableIterator{inner: child, label: "test", workingSet: newTableWorkingSet(ctx)}
		}},
		{"project-distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: newRetainedByteReservation(ctx)}}
		}},
		{"distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: child, resourceReservation: newRetainedByteReservation(ctx)}
		}},
		{"filter-project-distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: newRetainedByteReservation(ctx)}}
		}},
		{"filter-then-project-distinct-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: newRetainedByteReservation(ctx)}}
		}},
		{"lazy-group-child", func(_ *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &groupLazyIterator{inner: child}
		}},
		{"local-group-child-and-reservation", func(ctx *EvaluationContext, child TableRowIterator) TableRowIterator {
			return &localGroupStreamingIterator{inner: child, retainedReservation: newRetainedByteReservation(ctx)}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
			child := &p101965PendingCloseIterator{pending: true}
			iterator := builder.build(ctx, child)
			if !child.tableIteratorCleanupPending() {
				t.Fatalf("builder %q changed the child's initial cleanup state before the wrapper probe", builder.name)
			}
			state, ok := iterator.(tableIteratorCleanupState)
			if !ok {
				t.Fatal("iterator does not implement cleanup-state contract")
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatalf("iterator %q did not report its initially owned child/resource: childPending=%t wrapper=%#v", builder.name, child.tableIteratorCleanupPending(), iterator)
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
		name  string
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
			if group, ok := iterator.(*localGroupStreamingIterator); ok &&
				group.reservationDirectCloseHistoryRequired {
				t.Fatal("refund concurrent with a completed child diagnostic was incorrectly promoted to direct-Close history")
			}
			if _, ok, nextErr := iterator.Next(ctx); ok || nextErr == nil || !strings.Contains(nextErr.Error(), "byte balance") {
				t.Fatalf("Next while cleanup pending = (ok=%v, err=%v), want pending reservation error", ok, nextErr)
			}

			if err := ctx.consumeBytes(64); err != nil {
				t.Fatalf("repair reservation accounting: %v", err)
			}
			var releaseObservations []retainedByteReservationReleaseObservation
			restoreObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
				releaseObservations = append(releaseObservations, observation)
			})
			secondErr := iterator.Close()
			restoreObserver()
			if !errors.Is(secondErr, historicalErr) {
				t.Fatalf("second Close=%v, want historical child diagnostic", secondErr)
			}
			if strings.Contains(secondErr.Error(), "byte balance") || errors.Is(secondErr, ErrTableRetainedResourceCleanup) {
				var diagnostics strings.Builder
				for _, observation := range releaseObservations {
					fmt.Fprintf(&diagnostics, " [token=%p owner=%p bytes=%d before=%d after=%d err=%v]",
						observation.reservation, observation.context, observation.bytes,
						observation.before, observation.after, observation.err)
				}
				t.Fatalf("second Close retained repaired reservation error: %v; ctx=%p balance=%d token=%p owner=%p bytes=%d observations:%s",
					secondErr, ctx, ctx.BytesConsumed(), reservation, reservation.Context(), reservation.Bytes(), diagnostics.String())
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
		name                  string
		build                 func(TableRowIterator) TableRowIterator
		finish                func(TableRowIterator, error) error
		terminal              func(TableRowIterator) error
		closeExcludesTerminal bool
	}{
		{
			name:     "validating",
			build:    func(child TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*validatingTableIterator).finish(err) },
			terminal: func(it TableRowIterator) error { return it.(*validatingTableIterator).terminalErr },
		},
		{
			name:     "filter",
			build:    func(child TableRowIterator) TableRowIterator { return &filterTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*filterTableIterator).finish(err) },
			terminal: func(it TableRowIterator) error { return it.(*filterTableIterator).terminalErr },
		},
		{
			name:     "fused-filter",
			build:    func(child TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*fusedFilterTableIterator).finish(err) },
			terminal: func(it TableRowIterator) error { return it.(*fusedFilterTableIterator).terminalErr },
		},
		{
			name:     "project-filter",
			build:    func(child TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*projectFilterTableIterator).fail(err) },
			terminal: func(it TableRowIterator) error { return it.(*projectFilterTableIterator).terminalErr },
		},
		{
			name:     "filter-project",
			build:    func(child TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*filterProjectTableIterator).finish(err) },
			terminal: func(it TableRowIterator) error { return it.(*filterProjectTableIterator).terminalErr },
		},
		{
			name: "transform",
			build: func(child TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: child, label: "test"}
			},
			finish:   func(it TableRowIterator, err error) error { return it.(*transformTableIterator).finish(err) },
			terminal: func(it TableRowIterator) error { return it.(*transformTableIterator).terminalErr },
		},
		{
			name:     "distinct",
			build:    func(child TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*distinctTableIterator).finish(err) },
			terminal: func(it TableRowIterator) error { return it.(*distinctTableIterator).terminalErr },
		},
		{
			name:     "project-distinct",
			build:    func(child TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: child} },
			finish:   func(it TableRowIterator, err error) error { return it.(*projectDistinctTableIterator).fail(err) },
			terminal: func(it TableRowIterator) error { return it.(*projectDistinctTableIterator).terminalErr },
		},
		{
			name: "filter-project-distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: child}
			},
			finish:                func(it TableRowIterator, err error) error { return it.(*filterProjectDistinctTableIterator).fail(err) },
			terminal:              func(it TableRowIterator) error { return it.(*filterProjectDistinctTableIterator).terminalErr },
			closeExcludesTerminal: true,
		},
		{
			name: "filter-then-project-distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: child}
			},
			finish: func(it TableRowIterator, err error) error {
				return it.(*filterThenProjectDistinctTableIterator).fail(err)
			},
			terminal:              func(it TableRowIterator) error { return it.(*filterThenProjectDistinctTableIterator).terminalErr },
			closeExcludesTerminal: true,
		},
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

			closeErr := iterator.Close()
			if builder.closeExcludesTerminal {
				if closeErr != nil {
					t.Fatalf("Close retry=%v, want nil because fused Distinct Close reports cleanup only", closeErr)
				}
			} else if !errors.Is(closeErr, operationErr) || errors.Is(closeErr, cleanupErr) {
				t.Fatalf("Close retry=%v, want only the persistent operation error", closeErr)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("child calls=%d pending=%t, want completed second attempt", child.calls, child.pending)
			}
			if got := builder.terminal(iterator); !errors.Is(got, operationErr) || errors.Is(got, cleanupErr) {
				t.Fatalf("terminalErr changed after cleanup retry: %v", got)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok ||
				!errors.Is(nextErr, operationErr) || errors.Is(nextErr, cleanupErr) {
				t.Fatalf("closed Next after retry=(ok=%v, err=%v), want only the operation cause", ok, nextErr)
			}
		})
	}
}

// ---- runtime/table_iterator_cleanup_test.go ----
// A Distinct wrapper owns two independent cleanup obligations: its upstream
// iterator and its retained-byte reservation. A failed reservation refund must
// remain retryable without repeating the upstream Close call.
func TestDistinctIteratorCloseJoinsAndRetriesIndependentCleanup(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	for _, test := range []struct {
		name string
		make func(*countingTableIterator, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &distinctTableIterator{inner: source, resourceReservation: reservation}
			},
		},
		{
			name: "project distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &projectDistinctTableIterator{
					inner:    source,
					distinct: distinctTableIterator{resourceReservation: reservation},
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			const retainedBytes int64 = 64
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(retainedBytes); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(retainedBytes) {
				t.Fatal("failed to arrange aggregate-ledger mismatch")
			}

			source := &countingTableIterator{closeErr: closeErr}
			iterator := test.make(source, reservation)
			firstErr := iterator.Close()
			if !errors.Is(firstErr, closeErr) {
				t.Fatalf("first Close error = %v, want upstream close error", firstErr)
			}
			if firstErr == nil || !strings.Contains(firstErr.Error(), "release") {
				t.Fatalf("first Close error = %v, want joined reservation refund error", firstErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}
			if reservation.Bytes() != retainedBytes || reservation.Context() != ctx {
				t.Fatal("failed refund must retain the reservation owner token")
			}

			if err := ctx.consumeBytes(retainedBytes); err != nil {
				t.Fatalf("restore aggregate ledger for retry: %v", err)
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, closeErr) {
				t.Fatalf("retry Close error = %v, want persistent upstream close error", retryErr)
			}
			if errors.Is(retryErr, ErrTableRetainedResourceCleanup) ||
				(retryErr != nil && strings.Contains(retryErr.Error(), "retained resource release")) {
				t.Fatalf("retry Close still reports a reservation refund failure: %v (iterator=%T state=%+v sourceCloseCalls=%d reservation=%p/%d owner=%p contextBytes=%d)", retryErr, iterator, iterator, source.closeCalls, reservation, reservation.Bytes(), reservation.Context(), ctx.BytesConsumed())
			}
			if reservation.Bytes() != 0 || reservation.Context() != nil {
				t.Fatal("successful retry did not release the reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}

// P10-1959: temporary working-set refunds are independent from upstream
// Close errors. A failed refund remains visible through Next and can be
// retried without replaying the upstream Close call.
func TestWorkingSetIteratorCloseRetriesRefundWithoutCachingItAsCloseError(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{
			name: "project-filter",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &projectFilterTableIterator{inner: source, workingSet: workingSet}
			},
		},
		{
			name: "filter-project",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &filterProjectTableIterator{inner: source, workingSet: workingSet}
			},
		},
		{
			name: "transform",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &transformTableIterator{inner: source, label: "test transform", workingSet: workingSet}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			workingSet := newTableWorkingSet(ctx)
			if err := workingSet.Reserve(64); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(1) {
				t.Fatal("failed to arrange aggregate-ledger mismatch")
			}

			source := &countingTableIterator{}
			iterator := builder.build(source, workingSet)
			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "working set close cleanup") {
				t.Fatalf("first Close = %v, want working-set refund failure", firstErr)
			}
			if workingSet.reservation.Bytes() != 64 {
				t.Fatalf("failed refund changed reservation bytes to %d", workingSet.reservation.Bytes())
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil {
				t.Fatalf("Next after failed Close = (ok=%t, err=%v), want cleanup error", ok, nextErr)
			}
			if retryErr := iterator.Close(); retryErr == nil {
				t.Fatal("repeated Close with damaged ledger unexpectedly succeeded")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after failed retries = %d, want 1", source.closeCalls)
			}

			if err := ctx.consumeBytes(1); err != nil {
				t.Fatal(err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close after ledger repair = %v, want successful refund", err)
			}
			if workingSet.reservation.Bytes() != 0 || workingSet.reservation.Context() != nil {
				t.Fatal("successful retry did not release working-set reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want 1", source.closeCalls)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
				t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want EOF", ok, nextErr)
			}
		})
	}
}

// P10-1959 also keeps an independent upstream Close failure after the local
// working-set refund has been repaired.
func TestWorkingSetIteratorCloseRetryPreservesUpstreamCloseError(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	builders := []struct {
		name  string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{"project-filter", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &projectFilterTableIterator{inner: source, workingSet: ws}
		}},
		{"filter-project", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &filterProjectTableIterator{inner: source, workingSet: ws}
		}},
		{"transform", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &transformTableIterator{inner: source, label: "test transform", workingSet: ws}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			ws := newTableWorkingSet(ctx)
			if err := ws.Reserve(64); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(1) {
				t.Fatal("failed to arrange aggregate-ledger mismatch")
			}
			source := &countingTableIterator{closeErr: closeErr}
			iterator := builder.build(source, ws)
			if err := iterator.Close(); !errors.Is(err, closeErr) || !strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("first Close = %v, want both upstream and refund errors", err)
			}
			if err := ctx.consumeBytes(1); err != nil {
				t.Fatal(err)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) || strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("retry Close = %v, want only persistent upstream error", err)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
				t.Fatalf("Next after successful refund retry = (ok=%t, err=%v), want upstream close error", ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls=%d, want 1", source.closeCalls)
			}
		})
	}
}

type p1976RetryCloseIterator struct {
	closeCalls int
}

func (*p1976RetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1976RetryCloseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return errors.New("temporary child cleanup failure")
	}
	return nil
}

func (it *p1976RetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.closeCalls == 1
}

// P10-1976: wrappers must retain a child after failed Close and retry it when
// Close is called again. The original error remains observable, but ownership
// is released once the child confirms cleanup.
func TestRecordsTableIteratorReportsSourceCleanupState(t *testing.T) {
	iterator := &recordsTableIterator{
		records: TextValue("retained source"),
		columns: []TableColumn{{Name: "id"}},
	}
	if pending, err := tableIteratorCleanupPendingSafely(iterator); err != nil || !pending {
		t.Fatalf("initial cleanup state = (pending=%t, err=%v), want pending", pending, err)
	}
	iterator.releaseSource()
	if pending, err := tableIteratorCleanupPendingSafely(iterator); err != nil || pending {
		t.Fatalf("released cleanup state = (pending=%t, err=%v), want complete", pending, err)
	}
}

func TestIteratorWrappersRetainAndRetryFailedChildClose(t *testing.T) {
	builders := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{"filter", func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner} }},
		{"fused-filter", func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner} }},
		{"validating", func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{"project-filter", func(inner TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: inner} }},
		{"filter-project", func(inner TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: inner} }},
		{"transform", func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner} }},
		{"window", func(inner TableRowIterator) TableRowIterator { return &windowTableIterator{inner: inner} }},
		{"last-n", func(inner TableRowIterator) TableRowIterator { return &lastNTableIterator{inner: inner} }},
		{"condition", func(inner TableRowIterator) TableRowIterator { return &conditionTableIterator{inner: inner} }},
		{"remove-last-n", func(inner TableRowIterator) TableRowIterator { return &removeLastNTableIterator{inner: inner} }},
		{"table-view", func(inner TableRowIterator) TableRowIterator { return &tableViewIterator{inner: inner} }},
		{"matching-rows", func(inner TableRowIterator) TableRowIterator { return &matchingRowsIterator{inner: inner} }},
		{"remove-rows", func(inner TableRowIterator) TableRowIterator { return &removeRowsTableIterator{inner: inner} }},
		{"reverse-rows", func(inner TableRowIterator) TableRowIterator { return &reverseRowsTableIterator{inner: inner} }},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1976RetryCloseIterator{}
			wrapper := builder.wrap(child)
			if err := wrapper.Close(); err == nil || !strings.Contains(err.Error(), "temporary child cleanup failure") {
				t.Fatalf("first Close=%v, want injected child failure", err)
			}
			var retained TableRowIterator
			switch it := wrapper.(type) {
			case *filterTableIterator:
				retained = it.inner
			case *fusedFilterTableIterator:
				retained = it.inner
			case *validatingTableIterator:
				retained = it.inner
			case *projectFilterTableIterator:
				retained = it.inner
			case *filterProjectTableIterator:
				retained = it.inner
			case *transformTableIterator:
				retained = it.inner
			case *windowTableIterator:
				retained = it.inner
			case *lastNTableIterator:
				retained = it.inner
			case *conditionTableIterator:
				retained = it.inner
			case *removeLastNTableIterator:
				retained = it.inner
			case *tableViewIterator:
				retained = it.inner
			case *matchingRowsIterator:
				retained = it.inner
			case *removeRowsTableIterator:
				retained = it.inner
			case *reverseRowsTableIterator:
				retained = it.inner
			}
			if retained == nil {
				t.Fatal("wrapper discarded child after failed Close")
			}
			if pending, stateErr := tableIteratorCleanupPendingSafely(wrapper); stateErr != nil || !pending {
				t.Fatalf("cleanup state after failed child Close = (pending=%t, err=%v), want pending", pending, stateErr)
			}
			_ = wrapper.Close()
			if child.closeCalls != 2 {
				t.Fatalf("child Close calls=%d, want 2", child.closeCalls)
			}
			switch it := wrapper.(type) {
			case *filterTableIterator:
				retained = it.inner
			case *fusedFilterTableIterator:
				retained = it.inner
			case *validatingTableIterator:
				retained = it.inner
			case *projectFilterTableIterator:
				retained = it.inner
			case *filterProjectTableIterator:
				retained = it.inner
			case *transformTableIterator:
				retained = it.inner
			case *windowTableIterator:
				retained = it.inner
			case *lastNTableIterator:
				retained = it.inner
			case *conditionTableIterator:
				retained = it.inner
			case *removeLastNTableIterator:
				retained = it.inner
			case *tableViewIterator:
				retained = it.inner
			case *matchingRowsIterator:
				retained = it.inner
			case *removeRowsTableIterator:
				retained = it.inner
			case *reverseRowsTableIterator:
				retained = it.inner
			}
			if retained != nil {
				t.Fatal("wrapper retained child after successful retry")
			}
			if pending, stateErr := tableIteratorCleanupPendingSafely(wrapper); stateErr != nil || pending {
				t.Fatalf("cleanup state after successful retry = (pending=%t, err=%v), want complete", pending, stateErr)
			}
		})
	}
}

// A retry initiated at the outermost wrapper must propagate through every
// layer, not merely retry a directly-owned child.
func TestNestedIteratorWrappersRetryChildCloseFromOutermostLayer(t *testing.T) {
	leaf := &p1976RetryCloseIterator{}
	var chain TableRowIterator = leaf
	chain = &filterTableIterator{inner: chain}
	chain = &transformTableIterator{inner: chain, label: "nested"}
	chain = &validatingTableIterator{inner: chain}
	chain = &fusedFilterTableIterator{inner: chain}
	if err := chain.Close(); err == nil || !strings.Contains(err.Error(), "temporary child cleanup failure") {
		t.Fatalf("first outer Close=%v, want leaf cleanup failure", err)
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("leaf Close calls after first attempt=%d, want 1", leaf.closeCalls)
	}
	if err := chain.Close(); err != nil {
		t.Fatalf("retry outer Close=%v, want successful cleanup with transient diagnostic cleared", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("leaf Close calls after retry=%d, want 2", leaf.closeCalls)
	}
	if err := chain.Close(); err != nil {
		t.Fatalf("third outer Close=%v, want nil after cleanup completed", err)
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("leaf Close calls after completed cleanup=%d, want still 2", leaf.closeCalls)
	}
}

func TestDistinctFamiliesExposeCompletedNestedCleanup(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
		child func(TableRowIterator) TableRowIterator
	}{
		{"distinct", func(inner TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
		}, func(it TableRowIterator) TableRowIterator { return it.(*distinctTableIterator).inner }},
		{"project-distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
		}, func(it TableRowIterator) TableRowIterator { return it.(*projectDistinctTableIterator).inner }},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			leaf := &p1976RetryCloseIterator{}
			wrapper := builder.build(leaf)
			if err := wrapper.Close(); err == nil {
				t.Fatal("first Close unexpectedly succeeded")
			}
			if builder.child(wrapper) == nil {
				t.Fatal("failed child Close lost ownership reference")
			}
			_ = wrapper.Close()
			if leaf.closeCalls != 2 {
				t.Fatalf("leaf Close calls=%d, want 2", leaf.closeCalls)
			}
			if builder.child(wrapper) != nil {
				t.Fatal("completed child cleanup retained reference")
			}
			state := wrapper.(tableIteratorCleanupState)
			if state.tableIteratorCleanupPending() {
				t.Fatal("cleanup state still pending after successful retry")
			}
		})
	}
}

func TestStreamJoinRetainsAndRetriesFailedLeftClose(t *testing.T) {
	left := &p1976RetryCloseIterator{}
	join := &streamJoinIterator{left: left}
	firstErr := join.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "temporary child cleanup failure") {
		t.Fatalf("first Join Close=%v, want injected left cleanup failure", firstErr)
	}
	if join.left == nil {
		t.Fatal("Join discarded left iterator after failed Close")
	}
	if !join.tableIteratorCleanupPending() {
		t.Fatal("Join should report pending child cleanup")
	}

	secondErr := join.Close()
	if secondErr != nil {
		t.Fatalf("second Join Close=%v, want successful cleanup with transient diagnostic cleared", secondErr)
	}
	if left.closeCalls != 2 {
		t.Fatalf("left Close calls=%d, want 2", left.closeCalls)
	}
	if join.left != nil {
		t.Fatal("Join retained left iterator after successful retry")
	}
	if join.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after successful retry")
	}

	_ = join.Close()
	if left.closeCalls != 2 {
		t.Fatalf("left Close calls after terminal retry=%d, want 2", left.closeCalls)
	}
}

// P10-1980: Join owns several independent reservation tokens. A failed
// aggregate-ledger refund must not prevent later tokens from being attempted,
// and each failed token must remain available for a subsequent Close retry.
func TestStreamJoinCloseRetriesMultipleReservationRefundsIndependently(t *testing.T) {
	ctx := NewEvaluationContext()
	const each int64 = 32
	reservations := make([]*retainedByteReservation, 5)
	for i := range reservations {
		reservations[i] = newRetainedByteReservation(ctx)
		if err := reservations[i].Reserve(each); err != nil {
			t.Fatalf("reserve token %d: %v", i, err)
		}
	}
	owners := &streamJoinIterator{
		materializedRightReservation:     reservations[0],
		fallbackLeftKeyValuesReservation: reservations[1],
		outputReservation:                reservations[2],
		indexReservation:                 reservations[3],
		matchTrackingReservation:         reservations[4],
	}
	total := each * int64(len(reservations))
	if !ctx.releaseBytes(total) {
		t.Fatal("failed to arrange aggregate-ledger mismatch")
	}

	firstErr := owners.Close()
	if firstErr == nil {
		t.Fatal("Close unexpectedly succeeded with a damaged aggregate ledger")
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != each || reservation.Context() != ctx {
			t.Fatalf("reservation %d lost ownership after failed refund: bytes=%d context=%p", i, reservation.Bytes(), reservation.Context())
		}
	}
	if !owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports no pending cleanup while reservation tokens remain")
	}

	if err := ctx.consumeBytes(total); err != nil {
		t.Fatalf("restore aggregate ledger for retry: %v", err)
	}
	if err := owners.Close(); err != nil {
		t.Fatalf("Close after ledger repair: %v", err)
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("reservation %d still owns resources after retry", i)
		}
	}
	if owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after all reservation refunds succeeded")
	}
}

// P10-1981: reservation refunds are independent even when Join retains tokens
// charged to different EvaluationContexts after a partial context handoff.
func TestStreamJoinCloseRetriesOnlyFailedReservationRefund(t *testing.T) {
	const each int64 = 32
	contexts := make([]*EvaluationContext, 5)
	reservations := make([]*retainedByteReservation, len(contexts))
	for i := range contexts {
		contexts[i] = NewEvaluationContext()
		reservations[i] = newRetainedByteReservation(contexts[i])
		if err := reservations[i].Reserve(each); err != nil {
			t.Fatalf("reserve token %d: %v", i, err)
		}
	}
	owners := &streamJoinIterator{
		materializedRightReservation:     reservations[0],
		fallbackLeftKeyValuesReservation: reservations[1],
		outputReservation:                reservations[2],
		indexReservation:                 reservations[3],
		matchTrackingReservation:         reservations[4],
	}

	// Damage only one ledger. Close must still refund every independent token
	// whose owner can complete, rather than short-circuiting after the failure.
	if !contexts[2].releaseBytes(each) {
		t.Fatal("failed to arrange one-context ledger mismatch")
	}
	firstErr := owners.Close()
	if firstErr == nil {
		t.Fatal("Close unexpectedly succeeded with one damaged reservation ledger")
	}
	for i, reservation := range reservations {
		if i == 2 {
			if reservation.Bytes() != each || reservation.Context() != contexts[i] {
				t.Fatalf("failed token lost ownership: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
			}
			continue
		}
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("independent token %d was not refunded: bytes=%d context=%p", i, reservation.Bytes(), reservation.Context())
		}
	}
	if !owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports no pending cleanup while one reservation remains")
	}

	if err := contexts[2].consumeBytes(each); err != nil {
		t.Fatalf("repair damaged reservation ledger: %v", err)
	}
	if err := owners.Close(); err != nil {
		t.Fatalf("Close after repairing the one failed ledger: %v", err)
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("token %d still owns resources after retry", i)
		}
	}
	if owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after the final refund retry")
	}
}

// P10-1982: Join must recover a failed child Close and a failed reservation
// refund independently. Repairing one owner must not cause the other owner
// to be retried unnecessarily or discarded prematurely.
func TestStreamJoinCloseRecoversChildAndReservationIndependently(t *testing.T) {
	ctx := NewEvaluationContext()
	const retained int64 = 64
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retained); err != nil {
		t.Fatalf("reserve Join resource: %v", err)
	}
	if !ctx.releaseBytes(retained) {
		t.Fatal("failed to arrange reservation ledger mismatch")
	}

	left := &p1976RetryCloseIterator{}
	join := &streamJoinIterator{
		left:             left,
		indexReservation: reservation,
	}

	firstErr := join.Close()
	if firstErr == nil ||
		!strings.Contains(firstErr.Error(), "temporary child cleanup failure") ||
		!strings.Contains(firstErr.Error(), "join hash index reservation release") {
		t.Fatalf("first Close=%v, want both child and reservation cleanup failures", firstErr)
	}
	if left.closeCalls != 1 {
		t.Fatalf("child Close calls after first attempt=%d, want 1", left.closeCalls)
	}
	if join.left == nil {
		t.Fatal("Join discarded child after failed child Close")
	}
	if reservation.Bytes() != retained || reservation.Context() != ctx {
		t.Fatalf("failed reservation lost ownership: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
	}
	if !join.tableIteratorCleanupPending() {
		t.Fatal("Join reports no pending cleanup after two independent failures")
	}

	// Repair only the reservation ledger. The next outer Close must retry both
	// owners: the child gets its second Close attempt and the token is refunded.
	if err := ctx.consumeBytes(retained); err != nil {
		t.Fatalf("repair reservation ledger: %v", err)
	}
	secondErr := join.Close()
	if secondErr != nil {
		t.Fatalf("second Close=%v, want successful cleanup with transient child and reservation diagnostics cleared", secondErr)
	}
	if left.closeCalls != 2 {
		t.Fatalf("child Close calls after recovery=%d, want 2", left.closeCalls)
	}
	if join.left != nil {
		t.Fatal("Join retained child after successful retry")
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatalf("reservation still owned after recovery: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
	}
	if join.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after both owners recovered")
	}

	// A third Close must not invoke the child again or attempt another refund.
	_ = join.Close()
	if left.closeCalls != 2 {
		t.Fatalf("child Close calls after terminal retry=%d, want 2", left.closeCalls)
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatal("terminal Close changed the already-released reservation")
	}
}

// P10-2016 guards the failure path shared by non-fused iterator wrappers:
// finish must return a retryable child cleanup error from the first Close
// attempt, while a later successful Close must clear that transient cause.
func TestIteratorFinishPreservesRetryableChildCleanupErrors(t *testing.T) {
	operationErr := errors.New("P10-2016 operation failure")
	childErr := errors.New("P10-2016 child cleanup failure")
	builders := []struct {
		name   string
		build  func(TableRowIterator) TableRowIterator
		finish func(TableRowIterator, error) error
	}{
		{
			name: "filter-project",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: child}
			},
			finish: func(iterator TableRowIterator, err error) error {
				return iterator.(*filterProjectTableIterator).finish(err)
			},
		},
		{
			name: "transform",
			build: func(child TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: child, label: "P10-2016"}
			},
			finish: func(iterator TableRowIterator, err error) error {
				return iterator.(*transformTableIterator).finish(err)
			},
		},
		{
			name: "distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: child}
			},
			finish: func(iterator TableRowIterator, err error) error {
				return iterator.(*distinctTableIterator).finish(err)
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator := builder.build(child)
			got := builder.finish(iterator, operationErr)
			for _, cause := range []error{operationErr, childErr} {
				if !errors.Is(got, cause) {
					t.Fatalf("finish=%v, missing cause %v", got, cause)
				}
				if count := strings.Count(got.Error(), cause.Error()); count != 1 {
					t.Fatalf("cause %q appears %d times: %v", cause, count, got)
				}
			}
			state := iterator.(tableIteratorCleanupState)
			if !state.tableIteratorCleanupPending() {
				t.Fatal("failed cleanup lost child ownership")
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, operationErr) {
				t.Fatalf("retry Close=%v, want operation error", retryErr)
			}
			if errors.Is(retryErr, childErr) {
				t.Fatalf("successful retry retained transient child error: %v", retryErr)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("successful retry retained child ownership")
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls=%d, want 2", child.calls)
			}
		})
	}
}

// P10-2017 extends retryable cleanup error propagation coverage to the two
// remaining non-fused/fused wrappers whose fail paths previously discarded
// the attempt-local result returned by Close.
func TestRemainingIteratorFailuresPreserveRetryableChildCleanupErrors(t *testing.T) {
	operationErr := errors.New("P10-2017 operation failure")
	childErr := errors.New("P10-2017 child cleanup failure")
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
		fail  func(TableRowIterator, error) error
	}{
		{
			name: "project-filter",
			build: func(child TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: child}
			},
			fail: func(iterator TableRowIterator, err error) error {
				return iterator.(*projectFilterTableIterator).fail(err)
			},
		},
		{
			name: "project-distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: child}
			},
			fail: func(iterator TableRowIterator, err error) error {
				return iterator.(*projectDistinctTableIterator).fail(err)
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
					t.Fatalf("fail=%v, missing cause %v", got, cause)
				}
				if count := strings.Count(got.Error(), cause.Error()); count != 1 {
					t.Fatalf("cause %q appears %d times: %v", cause, count, got)
				}
			}
			state := iterator.(tableIteratorCleanupState)
			if !state.tableIteratorCleanupPending() {
				t.Fatal("failed cleanup lost child ownership")
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, operationErr) {
				t.Fatalf("retry Close=%v, want operation error", retryErr)
			}
			if errors.Is(retryErr, childErr) {
				t.Fatalf("successful retry retained transient child error: %v", retryErr)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("successful retry retained child ownership")
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls=%d, want 2", child.calls)
			}
		})
	}
}

// P10-2018 exercises two independent retryable cleanup obligations failing
// in the same Close attempt: a child iterator and a local reservation.
func TestIteratorCloseRetriesChildAndLocalResourceIndependently(t *testing.T) {
	childErr := errors.New("P10-2018 temporary child cleanup failure")
	for _, test := range []struct {
		name         string
		build        func(*EvaluationContext, TableRowIterator) (TableRowIterator, func() int64)
		repair       func(*EvaluationContext) error
		resourceErr  error
		damageLedger func(*EvaluationContext) bool
	}{
		{
			name: "project-filter-working-set",
			build: func(ctx *EvaluationContext, child TableRowIterator) (TableRowIterator, func() int64) {
				workingSet := newTableWorkingSet(ctx)
				if err := workingSet.Reserve(64); err != nil {
					t.Fatal(err)
				}
				return &projectFilterTableIterator{inner: child, workingSet: workingSet},
					func() int64 { return workingSet.reservation.Bytes() }
			},
			repair: func(ctx *EvaluationContext) error {
				if err := ctx.consumeBytes(1); err != nil {
					return errors.New("failed to repair working-set aggregate ledger")
				}
				return nil
			},
			resourceErr:  ErrTableWorkingSetCleanup,
			damageLedger: func(ctx *EvaluationContext) bool { return ctx.releaseBytes(1) },
		},
		{
			name: "project-distinct-reservation",
			build: func(ctx *EvaluationContext, child TableRowIterator) (TableRowIterator, func() int64) {
				reservation := newRetainedByteReservation(ctx)
				if err := reservation.Reserve(64); err != nil {
					t.Fatal(err)
				}
				return &projectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: reservation}},
					func() int64 { return reservation.Bytes() }
			},
			repair: func(ctx *EvaluationContext) error {
				if err := ctx.consumeBytes(64); err != nil {
					return errors.New("failed to repair distinct aggregate ledger")
				}
				return nil
			},
			resourceErr:  ErrTableRetainedResourceCleanup,
			damageLedger: func(ctx *EvaluationContext) bool { return ctx.releaseBytes(64) },
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator, bytes := test.build(ctx, child)
			if !test.damageLedger(ctx) {
				t.Fatal("failed to damage aggregate resource ledger")
			}

			firstErr := iterator.Close()
			if !errors.Is(firstErr, childErr) {
				t.Fatalf("first Close=%v, want child cleanup cause", firstErr)
			}
			if !errors.Is(firstErr, test.resourceErr) {
				t.Fatalf("first Close=%v, want resource cleanup cause %v", firstErr, test.resourceErr)
			}
			if bytes() != 64 {
				t.Fatalf("failed local refund changed retained bytes to %d", bytes())
			}
			if child.calls != 1 {
				t.Fatalf("child Close calls=%d, want 1", child.calls)
			}

			// Let the child recover while the local refund is still damaged.
			// The second Close must finish only the child obligation and keep
			// the reservation token for a later independent retry.
			partialErr := iterator.Close()
			if !errors.Is(partialErr, test.resourceErr) {
				t.Fatalf("partial recovery Close=%v, want remaining resource error %v", partialErr, test.resourceErr)
			}
			if errors.Is(partialErr, childErr) {
				t.Fatalf("partial recovery retained resolved child error: %v", partialErr)
			}
			if bytes() != 64 {
				t.Fatalf("partial recovery lost retained bytes: %d", bytes())
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls after partial recovery=%d, want 2", child.calls)
			}

			if err := test.repair(ctx); err != nil {
				t.Fatal(err)
			}
			if retryErr := iterator.Close(); retryErr != nil {
				t.Fatalf("Close after resource repair=%v, want success", retryErr)
			}
			if bytes() != 0 {
				t.Fatalf("retained bytes after retry=%d, want 0", bytes())
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls after resource retry=%d, want still 2", child.calls)
			}
			if state := iterator.(tableIteratorCleanupState); state.tableIteratorCleanupPending() {
				t.Fatal("iterator reports pending cleanup after both owners recovered")
			}
		})
	}
}

type panickingIteratorCleanupProbe struct {
	closeCalls int
	closeErr   error
}

func (*panickingIteratorCleanupProbe) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panickingIteratorCleanupProbe) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (*panickingIteratorCleanupProbe) tableIteratorCleanupPending() bool {
	panic("cleanup-state probe failed")
}

// All iterator wrappers share closeTableIteratorOnce. A panic from the
// optional cleanup-state contract must not escape that common Close boundary.
func TestIteratorCloseContainsCleanupStateProbePanic(t *testing.T) {
	closeErr := errors.New("child Close failed")
	child := &panickingIteratorCleanupProbe{closeErr: closeErr}
	iterator := &filterTableIterator{inner: child}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Close error = %v, want child Close cause", firstErr)
	}
	if firstErr == nil || !strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("first Close error = %v, want contained probe panic", firstErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls = %d, want 1", child.closeCalls)
	}
	if iterator.inner == nil || !iterator.tableIteratorCleanupPending() {
		t.Fatal("wrapper dropped child ownership after an unknown cleanup-state result")
	}

	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("second Close error = %v, want contained probe panic", secondErr)
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close calls after retry = %d, want 2", child.closeCalls)
	}
	if iterator.inner == nil {
		t.Fatal("retry detached child while cleanup state remained unknown")
	}
}

// ---- runtime/table_iterator_close_error_dedup_test.go ----
type p1980RepeatedCloseErrorIterator struct {
	closeCalls int
	closeErr   error
}

func (it *p1980RepeatedCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1980RepeatedCloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// P10-1980 verifies that repeated cleanup retries preserve the original
// diagnostic without adding another copy of the same cause to the error tree.
func TestCloseTableIteratorOnceDeduplicatesRepeatedCause(t *testing.T) {
	cause := errors.New("P10-1980 repeated child close failure")
	child := &p1980RepeatedCloseErrorIterator{closeErr: cause}
	var owner TableRowIterator = child
	var closed bool
	var diagnostic error

	for attempt := 1; attempt <= 4; attempt++ {
		err := closeTableIteratorOnce(&owner, &closed, &diagnostic)
		if !errors.Is(err, cause) {
			t.Fatalf("attempt %d error=%v, want original cause", attempt, err)
		}
		if got := strings.Count(err.Error(), cause.Error()); got != 1 {
			t.Fatalf("attempt %d diagnostic contains cause %d times, want once: %v", attempt, got, err)
		}
	}
	if child.closeCalls != 4 {
		t.Fatalf("child Close calls=%d, want 4 retry attempts", child.closeCalls)
	}
	if owner == nil {
		t.Fatal("child without cleanup-state contract should remain owned for retry")
	}
}

func TestStreamJoinCloseDeduplicatesRepeatedProbeCloseCause(t *testing.T) {
	cause := errors.New("P10-1980 repeated Join probe close failure")
	probe := &p1980RepeatedCloseErrorIterator{closeErr: cause}
	iterator := &streamJoinIterator{left: probe}

	for attempt := 1; attempt <= 4; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("attempt %d Join.Close error=%v, want original cause", attempt, err)
		}
		if got := strings.Count(err.Error(), cause.Error()); got != 1 {
			t.Fatalf("attempt %d Join diagnostic contains cause %d times, want once: %v", attempt, got, err)
		}
	}
	if probe.closeCalls != 4 {
		t.Fatalf("probe Close calls=%d, want 4 retry attempts", probe.closeCalls)
	}
	if iterator.left != probe || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join lost the still-owned probe iterator after repeated Close failures")
	}
}

func TestAppendTableIteratorCloseErrorDeduplicatesWrappedCause(t *testing.T) {
	cause := errors.New("P10-1981 shared cleanup cause")
	first := fmt.Errorf("first layer: %w", cause)
	second := fmt.Errorf("retry layer: %w", cause)

	got := appendTableIteratorCloseError(first, second)
	if !errors.Is(got, cause) {
		t.Fatalf("joined error=%v, want shared cause", got)
	}
	if count := strings.Count(got.Error(), cause.Error()); count != 1 {
		t.Fatalf("wrapped cause appears %d times, want once: %v", count, got)
	}
	if !strings.Contains(got.Error(), "first layer") {
		t.Fatalf("deduplication replaced original diagnostic context: %v", got)
	}
}

func TestAppendTableIteratorCloseErrorPreservesNewCauseInJoinedRetry(t *testing.T) {
	firstCause := errors.New("P10-1981 first resource release")
	secondCause := errors.New("P10-1981 second resource release")
	thirdCause := errors.New("P10-1981 newly failing resource")
	current := errors.Join(firstCause, secondCause)
	retry := errors.Join(fmt.Errorf("retry context: %w", firstCause), thirdCause)

	got := appendTableIteratorCloseError(current, retry)
	for _, cause := range []error{firstCause, secondCause, thirdCause} {
		if !errors.Is(got, cause) {
			t.Fatalf("joined error=%v, missing independent cause %v", got, cause)
		}
	}
	for _, cause := range []error{firstCause, secondCause, thirdCause} {
		if count := strings.Count(got.Error(), cause.Error()); count != 1 {
			t.Fatalf("cause %q appears %d times, want once: %v", cause, count, got)
		}
	}
}

func TestAppendTableIteratorCloseErrorPreservesContextualStepsSharingClassification(t *testing.T) {
	classification := errors.New("shared retained-resource classification")
	firstCause := errors.New("evaluation context byte balance is smaller than retained reservation release")
	secondCause := errors.New("evaluation context byte balance is smaller than retained reservation refund")
	first := fmt.Errorf("%w: first cleanup step: %w", classification, firstCause)
	second := fmt.Errorf("%w: second cleanup step: %w", classification, secondCause)

	got := appendTableIteratorCloseError(first, second)
	if !errors.Is(got, firstCause) || !errors.Is(got, secondCause) {
		t.Fatalf("joined error=%v, want both independent cleanup causes", got)
	}
	for _, context := range []string{"first cleanup step", "second cleanup step"} {
		if !strings.Contains(got.Error(), context) {
			t.Fatalf("joined error=%v, missing contextual cleanup step %q", got, context)
		}
	}
	if count := strings.Count(got.Error(), classification.Error()); count != 2 {
		t.Fatalf("shared classification appears %d times, want both contextual steps: %v", count, got)
	}
}

func TestSameTableIteratorCloseCausesHandlesNonComparableErrors(t *testing.T) {
	first := nonComparableTableIteratorCloseError{"same", "cleanup"}
	second := nonComparableTableIteratorCloseError{"same", "cleanup"}
	if !sameTableIteratorCloseCauses(first, second) {
		t.Fatal("same-text non-comparable cleanup causes should be treated as equivalent")
	}
	third := nonComparableTableIteratorCloseError{"different", "cleanup"}
	if sameTableIteratorCloseCauses(first, third) {
		t.Fatal("different non-comparable cleanup causes should remain distinct")
	}
}

func TestAppendTableIteratorCloseErrorDeduplicatesSameOperationRetry(t *testing.T) {
	firstCause := errors.New("evaluation context byte balance is smaller than retained reservation release (balance=0, release=64)")
	secondCause := errors.New("evaluation context byte balance is smaller than retained reservation release (balance=0, release=64)")
	first := fmt.Errorf("%w: Table.ExpandTableColumn working set close cleanup: %w", ErrTableWorkingSetCleanup, firstCause)
	second := fmt.Errorf("%w: Table.ExpandTableColumn working set close cleanup: %w", ErrTableWorkingSetCleanup, secondCause)

	got := appendTableIteratorCloseError(nil, first)
	got = appendTableIteratorCloseError(got, second)
	if !errors.Is(got, firstCause) {
		t.Fatalf("aggregated error=%v, want the first cleanup cause", got)
	}
	if count := strings.Count(got.Error(), firstCause.Error()); count != 1 {
		t.Fatalf("same-operation retry cause appears %d times, want once: %v", count, got)
	}
	if count := strings.Count(got.Error(), ErrTableWorkingSetCleanup.Error()); count != 1 {
		t.Fatalf("same-operation cleanup classification appears %d times, want once: %v", count, got)
	}
}

func TestAppendTableIteratorCloseErrorDeduplicatesSharedCauseAcrossContextualMultiWrappers(t *testing.T) {
	classification := ErrTableWorkingSetCleanup
	firstCause := errors.New("evaluation context byte balance is smaller than retained reservation release (balance=0, release=64)")
	secondCause := errors.New("evaluation context byte balance is smaller than retained reservation release (balance=0, release=64)")
	first := fmt.Errorf("%w: Table.ExpandTableColumn working set close cleanup: %w", classification, firstCause)
	second := fmt.Errorf("%w: Table.TransformColumns working set close cleanup: %w", classification, secondCause)

	got := appendTableIteratorCloseError(first, second)
	if !errors.Is(got, classification) || !errors.Is(got, firstCause) {
		t.Fatalf("aggregated error=%v, want the shared cleanup classification and refund cause", got)
	}
	if count := strings.Count(got.Error(), "working set close cleanup"); count != 1 {
		t.Fatalf("shared refund cause has %d contextual cleanup diagnostics, want one: %v", count, got)
	}
	if !strings.Contains(got.Error(), "Table.ExpandTableColumn") {
		t.Fatalf("deduplication discarded the first diagnostic context: %v", got)
	}
	if strings.Contains(got.Error(), "Table.TransformColumns") {
		t.Fatalf("deduplication retained a duplicate operation context: %v", got)
	}
}

func TestAppendTableIteratorCloseErrorPreservesDistinctCausesWithSameMessage(t *testing.T) {
	firstResourceErr := errors.New("resource release failed")
	secondResourceErr := errors.New("resource release failed")

	got := appendTableIteratorCloseError(firstResourceErr, secondResourceErr)
	if !errors.Is(got, firstResourceErr) || !errors.Is(got, secondResourceErr) {
		t.Fatalf("joined error=%v, must preserve both distinct resource causes", got)
	}
	if count := strings.Count(got.Error(), "resource release failed"); count != 2 {
		t.Fatalf("same-text independent causes appear %d times, want 2: %v", count, got)
	}
}

func TestAppendTableIteratorCloseErrorPreservesWrappedDistinctCauses(t *testing.T) {
	firstCause := errors.New("first independent cleanup")
	secondCause := errors.New("second independent cleanup")
	first := fmt.Errorf("first layer: %w", firstCause)
	second := fmt.Errorf("retry layer: %w", secondCause)

	got := appendTableIteratorCloseError(first, second)
	if !errors.Is(got, firstCause) || !errors.Is(got, secondCause) {
		t.Fatalf("joined error=%v, want both independent wrapped causes", got)
	}
	for _, cause := range []error{firstCause, secondCause} {
		if count := strings.Count(got.Error(), cause.Error()); count != 1 {
			t.Fatalf("cause %q appears %d times, want once: %v", cause, count, got)
		}
	}
}

func TestAppendTableIteratorCloseErrorPreservesDistinctContextualStepsSharingCause(t *testing.T) {
	classification := errors.New("shared retained-resource classification")
	indexErr := fmt.Errorf("schema index release: %w", classification)
	rowErr := fmt.Errorf("pending row release: %w", classification)

	got := appendTableIteratorCloseError(indexErr, rowErr)
	if !errors.Is(got, classification) {
		t.Fatalf("joined error=%v, want shared cleanup classification", got)
	}
	for _, step := range []string{"schema index release", "pending row release"} {
		if !strings.Contains(got.Error(), step) {
			t.Fatalf("joined error=%v, missing independent cleanup step %q", got, step)
		}
	}
	if count := strings.Count(got.Error(), classification.Error()); count != 2 {
		t.Fatalf("shared classification appears %d times, want both contextual steps: %v", count, got)
	}
}

func TestAppendTableIteratorCloseErrorNestedJoinRetryIsStable(t *testing.T) {
	first := errors.New("P10-1983 first cleanup")
	second := errors.New("P10-1983 second cleanup")
	third := errors.New("P10-1983 third cleanup")
	wrappedFirst := fmt.Errorf("outer release: %w", first)
	initial := errors.Join(wrappedFirst, errors.Join(second, first))

	got := appendTableIteratorCloseError(nil, initial)
	got = appendTableIteratorCloseError(got, errors.Join(
		fmt.Errorf("retry release: %w", first),
		third,
		fmt.Errorf("second retry: %w", second),
	))
	for attempt := 0; attempt < 5; attempt++ {
		got = appendTableIteratorCloseError(got, initial)
		got = appendTableIteratorCloseError(got, errors.Join(first, second, third))
	}

	for _, cause := range []error{first, second, third} {
		if !errors.Is(got, cause) {
			t.Fatalf("aggregated error=%v, missing cause %v", got, cause)
		}
		if count := strings.Count(got.Error(), cause.Error()); count != 1 {
			t.Fatalf("cause %q appears %d times after nested retries, want once: %v", cause, count, got)
		}
	}
	if !strings.Contains(got.Error(), "outer release") {
		t.Fatalf("first diagnostic context was lost: %v", got)
	}
}

func TestAppendTableIteratorCloseErrorIgnoresNilNestedComponents(t *testing.T) {
	cause := errors.New("P10-1983 surviving cleanup")
	got := appendTableIteratorCloseError(nil, errors.Join(nil, cause, errors.Join(nil)))
	if !errors.Is(got, cause) {
		t.Fatalf("aggregated error=%v, want surviving cause", got)
	}
	if count := strings.Count(got.Error(), cause.Error()); count != 1 {
		t.Fatalf("surviving cause appears %d times, want once: %v", count, got)
	}
}

// P10-1987 models a child that wraps the same cause with fresh context on
// every retry. Distinct must aggregate by underlying cause, not wrapper text.
type p1987DistinctWrappedCloseIterator struct {
	calls    int
	failures int
	cause    error
}

func (it *p1987DistinctWrappedCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1987DistinctWrappedCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return fmt.Errorf("Distinct source close attempt %d: %w", it.calls, it.cause)
	}
	return nil
}

func (it *p1987DistinctWrappedCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

func TestDistinctCloseDeduplicatesFreshlyWrappedChildErrors(t *testing.T) {
	cause := errors.New("P10-1987 source reservation cleanup failure")
	child := &p1987DistinctWrappedCloseIterator{failures: 3, cause: cause}
	iterator := &distinctTableIterator{inner: child, seen: map[string]struct{}{"key": {}}}

	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("Close attempt %d=%v, want original child cause", attempt, err)
		}
		if count := strings.Count(err.Error(), cause.Error()); count != 1 {
			t.Fatalf("Close attempt %d repeated cause %d times: %v", attempt, count, err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatalf("Close attempt %d discarded pending child ownership", attempt)
		}
		if child.calls != attempt {
			t.Fatalf("Close attempt %d child calls=%d", attempt, child.calls)
		}
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("successful cleanup retry=%v, want nil after transient child cleanup completed", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if child.calls != 4 {
		t.Fatalf("child Close calls=%d, want 4", child.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v, want nil after cleanup completed", err)
	}
	if child.calls != 4 {
		t.Fatalf("idempotent Close replayed child callback: %d", child.calls)
	}
}

func TestProjectDistinctCloseDeduplicatesFreshlyWrappedChildErrors(t *testing.T) {
	cause := errors.New("P10-1987 projected source cleanup failure")
	child := &p1987DistinctWrappedCloseIterator{failures: 3, cause: cause}
	iterator := &projectDistinctTableIterator{inner: child}

	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("Close attempt %d=%v, want original child cause", attempt, err)
		}
		if count := strings.Count(err.Error(), cause.Error()); count != 1 {
			t.Fatalf("Close attempt %d repeated cause %d times: %v", attempt, count, err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatalf("Close attempt %d discarded pending child ownership", attempt)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("successful cleanup retry=%v, want nil after transient child cleanup completed", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if child.calls != 4 {
		t.Fatalf("child Close calls=%d, want 4", child.calls)
	}
}

// ---- runtime/table_iterator_close_lifecycle_test.go ----
func TestTableIteratorWrappersCloseUpstreamExactlyOnce(t *testing.T) {
	tests := []struct {
		name     string
		build    func(*countingTableIterator) TableRowIterator
		isClosed func(TableRowIterator) bool
	}{
		{
			name: "validating",
			build: func(source *countingTableIterator) TableRowIterator {
				return &validatingTableIterator{inner: source, columns: []TableColumn{{Name: "id"}}, normalizeRows: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*validatingTableIterator)
				return it.closed && it.inner == nil && len(it.columns) == 0 && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "filter",
			build: func(source *countingTableIterator) TableRowIterator {
				return &filterTableIterator{inner: source, predicate: TextValue("callback"), pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*filterTableIterator)
				return it.closed && it.inner == nil && it.predicate.Kind() == KindInvalid && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "fused filter",
			build: func(source *countingTableIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: source, stats: newTableExecutionStats(), nodeIDs: map[string]string{"filter": "node"}, predicates: []Value{TextValue("callback")}, indexes: []int{0}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*fusedFilterTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeIDs == nil && len(it.predicates) == 0 && len(it.indexes) == 0 && !it.hasPendingRow
			},
		},
		{
			name: "project filter",
			build: func(source *countingTableIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: source, stats: newTableExecutionStats(), nodeIDs: map[string]string{"filter": "node"}, names: []string{"id"}, predicates: []Value{TextValue("callback")}, indexes: []int{0}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*projectFilterTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeIDs == nil && len(it.names) == 0 && len(it.predicates) == 0 && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "filter project",
			build: func(source *countingTableIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: source, stats: newTableExecutionStats(), nodeIDs: map[string]string{"filter-project": "node"}, names: []string{"id"}, outputNames: []string{"id"}, predicates: []Value{TextValue("callback")}, indexes: []int{0}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*filterProjectTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeIDs == nil && len(it.names) == 0 && len(it.outputNames) == 0 && len(it.predicates) == 0 && !it.hasPendingRow
			},
		},
		{
			name: "transform",
			build: func(source *countingTableIterator) TableRowIterator {
				return &transformTableIterator{inner: source, stats: newTableExecutionStats(), transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil }, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*transformTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.transform == nil && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "distinct",
			build: func(source *countingTableIterator) TableRowIterator {
				return &distinctTableIterator{inner: source, stats: newTableExecutionStats(), nodeID: "distinct-node", keyNames: []string{"id"}, comparer: TextValue("comparer"), seen: map[string]struct{}{"x": {}}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*distinctTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeID == "" && len(it.keyNames) == 0 && it.comparer.Kind() == KindInvalid && it.seen == nil && it.fallback == nil && !it.hasPendingRow
			},
		},
		{
			name: "project distinct",
			build: func(source *countingTableIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: source, stats: newTableExecutionStats(), names: []string{"id"}, pendingRow: TextValue("pending"), hasPendingRow: true, distinct: distinctTableIterator{stats: newTableExecutionStats(), nodeID: "distinct-node", keyNames: []string{"id"}, comparer: TextValue("comparer"), seen: map[string]struct{}{"x": {}}}}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*projectDistinctTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && len(it.names) == 0 && !it.hasPendingRow && !it.pendingRow.IsValid() && it.distinct.closed && it.distinct.stats == nil && it.distinct.nodeID == "" && len(it.distinct.keyNames) == 0 && it.distinct.comparer.Kind() == KindInvalid && it.distinct.seen == nil
			},
		},
		{
			name: "transform columns",
			build: func(source *countingTableIterator) TableRowIterator {
				return &transformColumnsTableIterator{inner: source, operations: map[string]TableColumnTransform{"id": {}}, defaultTransform: TextValue("callback"), missingNames: []string{"missing"}, pendingRow: TextValue("pending"), hasPendingRow: true, fields: []RecordField{{Name: "id", Value: TextValue("retained")}}, fieldsReady: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*transformColumnsTableIterator)
				return it.closed && it.inner == nil && it.operations == nil && it.defaultTransform.Kind() == KindInvalid && it.missingNames == nil && !it.hasPendingRow && !it.pendingRow.IsValid() && it.fields == nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := &countingTableIterator{}
			iterator := test.build(source)
			if err := iterator.Close(); err != nil {
				t.Fatalf("first Close() = %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close() = %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly one", source.closeCalls)
			}
			if !test.isClosed(iterator) {
				t.Fatal("wrapper retained owned state after Close")
			}
		})
	}
}

func TestTableIteratorClosePreservesFinalElapsedMetrics(t *testing.T) {
	t.Run("fused filter EOF", func(t *testing.T) {
		stats := newTableExecutionStats()
		iterator := &fusedFilterTableIterator{
			inner:   &countingTableIterator{},
			stats:   stats,
			nodeIDs: map[string]string{"Filter": "filter-node"},
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			t.Fatalf("Next() = (ok=%v, err=%v), want clean EOF", ok, err)
		}
		if got := stats.Snapshot().Operators["Filter"].ElapsedNanoseconds; got == 0 {
			t.Fatal("final EOF Next duration was lost when Close cleared iterator diagnostics")
		}
	})

	t.Run("transform EOF", func(t *testing.T) {
		stats := newTableExecutionStats()
		iterator := &transformTableIterator{
			inner: &countingTableIterator{},
			stats: stats,
			label: "Table.SelectColumns",
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			t.Fatalf("Next() = (ok=%v, err=%v), want clean EOF", ok, err)
		}
		if got := stats.Snapshot().Operators["Project"].ElapsedNanoseconds; got == 0 {
			t.Fatal("final EOF Next duration was lost when Close cleared iterator diagnostics")
		}
	})
}

type p8130CloseErrorIterator struct {
	closeCalls int
	closeErr   error
}

func (it *p8130CloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p8130CloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// closeErr is a historical diagnostic: the double never retains anything to
// retry, so wrappers may detach it while replaying the cause.
func (*p8130CloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratorWrappersPreserveCloseErrorsAndDoNotRetry(t *testing.T) {
	closeFailure := errors.New("upstream close failed")
	builders := []struct {
		name  string
		build func(*p8130CloseErrorIterator) TableRowIterator
	}{
		{"validating", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &validatingTableIterator{inner: source, columns: []TableColumn{{Name: "id"}}}
		}},
		{"filter", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterTableIterator{inner: source, predicate: TextValue("predicate")}
		}},
		{"fused filter", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: source, predicates: []Value{TextValue("predicate")}}
		}},
		{"project filter", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &projectFilterTableIterator{inner: source, names: []string{"id"}}
		}},
		{"filter project", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterProjectTableIterator{inner: source, names: []string{"id"}}
		}},
		{"transform", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &transformTableIterator{inner: source, transform: func(v Value, _ *EvaluationContext) (Value, error) { return v, nil }}
		}},
		{"distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &distinctTableIterator{inner: source}
		}},
		{"project distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: source}
		}},
		{"transform columns", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &transformColumnsTableIterator{inner: source}
		}},
		{"fused project filter distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: source}
		}},
		{"fused filter project distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: source}
		}},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &p8130CloseErrorIterator{closeErr: closeFailure}
			iterator := test.build(source)
			firstErr := iterator.Close()
			if !errors.Is(firstErr, closeFailure) {
				t.Fatalf("first Close() = %v, want upstream close cause", firstErr)
			}
			_, ok, nextErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(nextErr, closeFailure) {
				t.Fatalf("Next() after failed Close = (ok=%t, err=%v), want cached upstream close cause", ok, nextErr)
			}
			secondErr := iterator.Close()
			if !errors.Is(secondErr, closeFailure) {
				t.Fatalf("second Close() = %v, want cached upstream close cause", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly one", source.closeCalls)
			}
		})
	}
}

func TestTableConsumersSurfaceIteratorCloseErrors(t *testing.T) {
	closeFailure := errors.New("consumer source close failed")
	newTable := func() *Table {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return &p8130CloseErrorIterator{closeErr: closeFailure}, nil
		})
		if err != nil {
			t.Fatalf("NewLazyTable() error = %v", err)
		}
		return table
	}

	t.Run("CountRows", func(t *testing.T) {
		_, err := newTable().CountRows(NewEvaluationContext())
		if !errors.Is(err, closeFailure) {
			t.Fatalf("CountRows() error = %v, want iterator close cause", err)
		}
	})

	t.Run("Materialize", func(t *testing.T) {
		_, err := newTable().Materialize(NewEvaluationContext(), 0)
		if !errors.Is(err, closeFailure) {
			t.Fatalf("Materialize() error = %v, want iterator close cause", err)
		}
	})
}

func TestJoinCloseReleasesRetainedSourceAndDiagnosticReferences(t *testing.T) {
	right, err := NewTable([]TableColumn{{Name: "right"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stats := newTableExecutionStats()
	iterator := &streamJoinIterator{
		right:       right,
		leftKeys:    []string{"left"},
		rightKeys:   []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		stats:       stats,
		nodeID:      "join-node",
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.right != nil || iterator.leftKeys != nil || iterator.rightKeys != nil ||
		iterator.leftColumns != nil || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("Join iterator retained source/schema/diagnostic references after Close")
	}
}

func TestGroupIteratorCloseReleasesDiagnosticReferences(t *testing.T) {
	t.Run("blocking group", func(t *testing.T) {
		iterator := &groupLazyIterator{
			source:       &Table{},
			keys:         []string{"key"},
			aggregations: []TableAggregation{{Name: "count"}},
			comparer:     TextValue("comparer"),
			stats:        newTableExecutionStats(),
			nodeID:       "group-node",
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil ||
			iterator.comparer.IsValid() || iterator.stats != nil || iterator.nodeID != "" {
			t.Fatal("blocking Group iterator retained source or diagnostic references after Close")
		}
	})

	t.Run("local streaming group EOF preserves final metrics", func(t *testing.T) {
		stats := newTableExecutionStats()
		iterator := &localGroupStreamingIterator{
			inner:        &sliceTableIterator{},
			inputColumns: []TableColumn{{Name: "key"}},
			keys:         []string{"key"},
			stats:        stats,
			nodeID:       "group-node",
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			t.Fatalf("Next() = (ok=%v, err=%v), want clean EOF", ok, err)
		}
		if got := stats.Snapshot().Operators["Group"].ElapsedNanoseconds; got == 0 {
			t.Fatal("final EOF duration was lost when Group Close cleared diagnostics")
		}
		if iterator.stats != nil || iterator.nodeID != "" || iterator.inputColumns != nil || iterator.keys != nil {
			t.Fatal("local Group iterator retained metadata after EOF Close")
		}
	})
}

type p8131TerminalSourceIterator struct {
	nextErr    error
	closeErr   error
	closeCalls int
}

func (it *p8131TerminalSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.nextErr
}

func (it *p8131TerminalSourceIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8131TerminalSourceIterator) tableIteratorCleanupPending() bool { return false }

func TestJoinTerminalCleanupPreservesFinalElapsedMetrics(t *testing.T) {
	sourceFailure := errors.New("join probe source failed")
	closeFailure := errors.New("join probe cleanup failed")
	right, err := NewTable([]TableColumn{{Name: "right"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stats := newTableExecutionStats()
	source := &p8131TerminalSourceIterator{nextErr: sourceFailure, closeErr: closeFailure}
	iterator := &streamJoinIterator{
		left:        source,
		right:       right,
		leftKeys:    []string{"left"},
		rightKeys:   []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		kind:        JoinKindInner,
		stats:       stats,
		nodeID:      "join-node",
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, sourceFailure) || !errors.Is(err, closeFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want source and cleanup causes", ok, err)
	}
	if got := stats.Snapshot().Operators["Join"].ElapsedNanoseconds; got == 0 {
		t.Fatal("final Join elapsed metric was lost when terminal cleanup cleared diagnostics")
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls=%d, want exactly once", source.closeCalls)
	}
	if iterator.right != nil || iterator.left != nil || iterator.stats != nil ||
		iterator.leftKeys != nil || iterator.rightKeys != nil || iterator.leftColumns != nil {
		t.Fatal("terminal Join retained source/schema/diagnostic references")
	}
}

func TestGroupLazyPermanentInitializationFailureClosesAndReleasesState(t *testing.T) {
	stats := newTableExecutionStats()
	iterator := &groupLazyIterator{
		source:       &Table{},
		keys:         []string{"missing"},
		aggregations: []TableAggregation{{Name: "count"}},
		comparer:     TextValue("comparer"),
		stats:        stats,
		nodeID:       "group-init-node",
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil {
		t.Fatalf("Next() = (ok=%v, err=%v), want permanent initialization failure", ok, err)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent initialization failure did not terminate the iterator")
	}
	if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil ||
		iterator.comparer.IsValid() || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("failed Group iterator retained plan or diagnostic references")
	}
	if got := stats.Snapshot().Operators["Group"].ElapsedNanoseconds; got == 0 {
		t.Fatal("initialization-failure cleanup lost the final Group elapsed metric")
	}

	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedErr != iterator.terminalErr {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal error %v", ok, repeatedErr, iterator.terminalErr)
	}
}

func TestJoinPermanentBuildInitializationFailureClosesAndReleasesState(t *testing.T) {
	buildFailure := errors.New("join build source failed")
	buildCloseFailure := errors.New("join build source close failed")
	probeCloseFailure := errors.New("join probe source close failed")
	buildSource := &p8131TerminalSourceIterator{nextErr: buildFailure, closeErr: buildCloseFailure}
	probeSource := &p8131TerminalSourceIterator{closeErr: probeCloseFailure}
	right, err := NewLazyTable([]TableColumn{{Name: "right"}}, func() (TableRowIterator, error) {
		return buildSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stats := newTableExecutionStats()
	iterator := &streamJoinIterator{
		left:        probeSource,
		right:       right,
		leftKeys:    []string{"left"},
		rightKeys:   []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		kind:        JoinKindInner,
		stats:       stats,
		nodeID:      "join-build-failure-node",
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, buildFailure) ||
		!errors.Is(firstErr, buildCloseFailure) ||
		!errors.Is(firstErr, probeCloseFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want build and both cleanup causes", ok, firstErr)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent build failure did not leave Join in a terminal state")
	}
	if iterator.left != nil || iterator.right != nil || iterator.rightRows != nil ||
		iterator.materializedRight != nil || iterator.leftKeys != nil ||
		iterator.rightKeys != nil || iterator.leftColumns != nil ||
		iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("failed Join retained source, build, schema, or diagnostic references")
	}
	if buildSource.closeCalls != 1 || probeSource.closeCalls != 1 {
		t.Fatalf("source Close calls = (build=%d, probe=%d), want exactly once each",
			buildSource.closeCalls, probeSource.closeCalls)
	}
	if got := stats.Snapshot().Operators["Join"].ElapsedNanoseconds; got == 0 {
		t.Fatal("final Join elapsed metric was lost during permanent build-failure cleanup")
	}

	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	t.Logf("Join build replay: first=%v repeated=%v terminal=%v terminalResult=%v initErr=%v close=%v pending=%v cleanup=%v closedResult=%v", firstErr, repeatedErr, iterator.terminalErr, iterator.terminalResultErr, iterator.initErr, iterator.closeErr, iterator.pendingChildErr, iterator.closeCleanupErr, iterator.closedResultErr)
	if ok || repeatedErr != iterator.terminalErr {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal error %v", ok, repeatedErr, iterator.terminalErr)
	}
	if buildSource.closeCalls != 1 || probeSource.closeCalls != 1 {
		t.Fatal("repeated Next retried source cleanup")
	}
}

func TestJoinPermanentHashIndexKeyFailureClosesAndReleasesState(t *testing.T) {
	probeCloseFailure := errors.New("join probe close after hash key failure")
	probeSource := &p8131TerminalSourceIterator{closeErr: probeCloseFailure}
	// Deliberately construct an invalid internal snapshot: public Table
	// constructors reject non-record rows, while this exercises the defensive
	// boundary between materialization and hash-index construction.
	right := &Table{
		columns: []TableColumn{{Name: "right"}},
		rows:    []Value{TextValue("not a record")},
	}
	stats := newTableExecutionStats()
	iterator := &streamJoinIterator{
		left:        probeSource,
		right:       right,
		leftKeys:    []string{"left"},
		rightKeys:   []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		kind:        JoinKindInner,
		stats:       stats,
		nodeID:      "join-hash-key-failure-node",
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil || !errors.Is(firstErr, probeCloseFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want hash-key and probe-close failures", ok, firstErr)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent hash-key failure did not terminate Join")
	}
	if iterator.left != nil || iterator.right != nil || iterator.rightRows != nil ||
		iterator.materializedRight != nil || iterator.buckets != nil ||
		iterator.leftKeys != nil || iterator.rightKeys != nil ||
		iterator.leftColumns != nil || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("hash-index failure retained Join source, index, schema, or diagnostic references")
	}
	if probeSource.closeCalls != 1 {
		t.Fatalf("probe Close calls = %d, want exactly once", probeSource.closeCalls)
	}
	if got := stats.Snapshot().Operators["Join"].ElapsedNanoseconds; got == 0 {
		t.Fatal("final Join elapsed metric was lost during hash-index failure cleanup")
	}
	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	t.Logf("Join hash-key replay: first=%v repeated=%v terminal=%v terminalResult=%v initErr=%v close=%v pending=%v cleanup=%v closedResult=%v", firstErr, repeatedErr, iterator.terminalErr, iterator.terminalResultErr, iterator.initErr, iterator.closeErr, iterator.pendingChildErr, iterator.closeCleanupErr, iterator.closedResultErr)
	if ok || repeatedErr != iterator.terminalErr {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal error %v", ok, repeatedErr, iterator.terminalErr)
	}
	if probeSource.closeCalls != 1 {
		t.Fatal("repeated Next retried probe cleanup")
	}
}

func TestTableIterateClosesPartiallyInitializedFactoryIteratorAndJoinsErrors(t *testing.T) {
	factoryFailure := errors.New("iterator factory initialization failed")
	closeFailure := errors.New("partial iterator cleanup failed")
	partial := &p8130CloseErrorIterator{closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return partial, factoryFailure
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	iterator, iterateErr := table.Iterate()
	if iterator != nil {
		t.Fatal("Iterate returned an iterator after factory initialization failed")
	}
	if !errors.Is(iterateErr, factoryFailure) || !errors.Is(iterateErr, closeFailure) {
		t.Fatalf("Iterate error = %v, want both factory and partial cleanup causes", iterateErr)
	}
	if partial.closeCalls != 1 {
		t.Fatalf("partial iterator Close calls = %d, want exactly one", partial.closeCalls)
	}
}

func TestJoinNextPreservesExplicitCloseFailure(t *testing.T) {
	closeFailure := errors.New("join probe close failed")
	source := &p8130CloseErrorIterator{closeErr: closeFailure}
	iterator := &streamJoinIterator{left: source}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close() = %v, want probe close failure", err)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("repeated Close() = %v, want cached probe close failure", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("Next() after failed Close = (ok=%v, err=%v), want cached close failure", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe Close calls = %d, want exactly one", source.closeCalls)
	}
	if iterator.left != nil || iterator.right != nil || iterator.materializedRight != nil ||
		iterator.buckets != nil || iterator.indexReservation != nil || iterator.materializedRightReservation != nil {
		t.Fatal("Join iterator retained owned resources after Close")
	}
}

type p10805FactoryPartialIterator struct {
	closeCalls int
	closeErr   error
	panicClose bool
}

func (it *p10805FactoryPartialIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p10805FactoryPartialIterator) Close() error {
	it.closeCalls++
	if it.panicClose {
		panic("partial iterator close panic")
	}
	return it.closeErr
}

func (it *p10805FactoryPartialIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIterateClosesPartialFactoryResultAndPreservesBothFailures(t *testing.T) {
	factoryFailure := errors.New("factory initialization failed")
	closeFailure := errors.New("partial iterator cleanup failed")

	t.Run("factory and close errors", func(t *testing.T) {
		partial := &p10805FactoryPartialIterator{closeErr: closeFailure}
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return partial, factoryFailure
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil {
			t.Fatal("Iterate returned an iterator after factory failure")
		}
		if !errors.Is(err, factoryFailure) || !errors.Is(err, closeFailure) {
			t.Fatalf("Iterate error = %v, want both factory and cleanup causes", err)
		}
		if partial.closeCalls != 1 {
			t.Fatalf("partial iterator Close calls = %d, want exactly one", partial.closeCalls)
		}
	})

	t.Run("close panic is contained", func(t *testing.T) {
		partial := &p10805FactoryPartialIterator{panicClose: true}
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return partial, factoryFailure
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil {
			t.Fatal("Iterate returned an iterator after factory failure")
		}
		if !errors.Is(err, factoryFailure) || err.Error() == "" {
			t.Fatalf("Iterate error = %v, want original factory failure", err)
		}
		if partial.closeCalls != 1 {
			t.Fatalf("partial iterator Close calls = %d, want exactly one", partial.closeCalls)
		}
	})

	t.Run("nil iterator with error", func(t *testing.T) {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return nil, factoryFailure
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil || !errors.Is(err, factoryFailure) {
			t.Fatalf("Iterate = (%v, %v), want nil iterator and factory failure", iterator, err)
		}
	})

	t.Run("nil iterator without error", func(t *testing.T) {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil || err == nil {
			t.Fatalf("Iterate = (%v, %v), want nil iterator and explicit error", iterator, err)
		}
	})
}

type p10806PanicCloseIterator struct {
	closeCalls int
}

func (it *p10806PanicCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p10806PanicCloseIterator) Close() error {
	it.closeCalls++
	panic("upstream cleanup panic")
}

func (it *p10806PanicCloseIterator) tableIteratorCleanupPending() bool { return false }

func TestCoreTableIteratorsContainUpstreamClosePanics(t *testing.T) {
	builders := []struct {
		name  string
		build func(*p10806PanicCloseIterator) TableRowIterator
	}{
		{"fused project filter distinct", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: source}
		}},
		{"fused filter project distinct", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: source}
		}},
		{"group lazy", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &groupLazyIterator{inner: source}
		}},
		{"local group streaming", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &localGroupStreamingIterator{inner: source}
		}},
		{"join", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &streamJoinIterator{left: source}
		}},
		{"combine", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &tableCombineIterator{current: source}
		}},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &p10806PanicCloseIterator{}
			iterator := test.build(source)
			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "upstream cleanup panic") {
				t.Fatalf("Close() error = %v, want contained cleanup panic", firstErr)
			}
			secondErr := iterator.Close()
			if secondErr == nil || !strings.Contains(secondErr.Error(), "upstream cleanup panic") {
				t.Fatalf("repeated Close() error = %v, want replayed cleanup panic", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly once", source.closeCalls)
			}
		})
	}
}

func TestNestedTableIteratorOwnersContainClosePanics(t *testing.T) {
	t.Run("expand table closes nested and outer", func(t *testing.T) {
		nested := &p10806PanicCloseIterator{}
		outer := &p10806PanicCloseIterator{}
		iterator := &expandTableColumnIterator{nested: nested, outer: outer}
		first := iterator.Close()
		if first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") {
			t.Fatalf("Close() = %v, want contained nested/outer cleanup panic", first)
		}
		second := iterator.Close()
		if second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("repeated Close() = %v, want replayed cleanup panic", second)
		}
		if nested.closeCalls != 1 || outer.closeCalls != 1 {
			t.Fatalf("nested/outer close calls = %d/%d, want 1/1", nested.closeCalls, outer.closeCalls)
		}
	})

	t.Run("expand list", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		iterator := &expandListColumnIterator{inner: inner}
		first := iterator.Close()
		second := iterator.Close()
		if first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") ||
			second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("first/repeated Close() = %v / %v, want replayed contained panic", first, second)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("inner close calls = %d, want exactly once", inner.closeCalls)
		}
	})

	t.Run("table column list adapter", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		state := &tableColumnListState{iterator: inner}
		err := state.closeIterator()
		if err == nil || !strings.Contains(err.Error(), "upstream cleanup panic") {
			t.Fatalf("closeIterator() = %v, want contained cleanup panic", err)
		}
		if state.iterator != nil || inner.closeCalls != 1 {
			t.Fatalf("adapter retained iterator=%t, close calls=%d; want released and exactly once", state.iterator != nil, inner.closeCalls)
		}
		if err := state.closeIterator(); err != nil {
			t.Fatalf("second closeIterator() = %v, want no-op after ownership release", err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("inner close calls after repeat = %d, want 1", inner.closeCalls)
		}
	})
}

func TestTableViewAndCombineContainUpstreamClosePanics(t *testing.T) {
	t.Run("table view", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		iterator := &tableViewIterator{inner: inner, initialized: true}
		first := iterator.Close()
		second := iterator.Close()
		if first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") {
			t.Fatalf("Close() = %v, want contained upstream panic", first)
		}
		if second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("repeated Close() = %v, want cached cleanup panic", second)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("upstream close calls = %d, want exactly once", inner.closeCalls)
		}
	})

	t.Run("combine at input EOF", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		source, err := NewLazyTable([]TableColumn{{Name: "x"}}, func() (TableRowIterator, error) {
			return inner, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator := &tableCombineIterator{tables: []*Table{source}, columns: []TableColumn{{Name: "x"}}}
		_, ok, first := iterator.Next(NewEvaluationContext())
		if ok || first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") {
			t.Fatalf("Next() = (ok=%v, err=%v), want contained EOF cleanup panic", ok, first)
		}
		_, ok, second := iterator.Next(NewEvaluationContext())
		if ok || second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal cleanup panic", ok, second)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("upstream close calls = %d, want exactly once", inner.closeCalls)
		}
	})
}

func TestExpandTableColumnAggregatesNestedEOFAndOuterCloseFailuresWithReplay(t *testing.T) {
	nestedFailure := errors.New("nested EOF close failed")
	outerFailure := errors.New("outer cleanup close failed")
	nested := &p8130CloseErrorIterator{closeErr: nestedFailure}
	outer := &p8130CloseErrorIterator{closeErr: outerFailure}
	iterator := &expandTableColumnIterator{
		outer:            outer,
		nested:           nested,
		column:           "details",
		fields:           []string{"value"},
		outputNames:      []string{"value"},
		optionalFields:   map[string]bool{},
		outerColumnCount: 1,
	}

	var firstErr error
	for attempt := 0; attempt < 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, nestedFailure) || !errors.Is(err, outerFailure) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want both nested EOF and outer cleanup failures", attempt+1, ok, err)
		}
		if attempt == 0 {
			firstErr = err
		} else if err.Error() != firstErr.Error() {
			t.Fatalf("terminal error changed after replay: first=%q second=%q", firstErr, err)
		}
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("nested/outer Close calls=%d/%d, want exactly 1/1", nested.closeCalls, outer.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, nestedFailure) || !errors.Is(err, outerFailure) {
		t.Fatalf("Close after terminal failure=%v, want both cached cleanup failures", err)
	}
}

func TestMaterializeCloseErrorIteratorRollsBackSnapshotReservation(t *testing.T) {
	closeFailure := errors.New("materialize source close failed")
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &p8130CloseErrorIterator{closeErr: closeFailure}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	snapshot, err := table.Materialize(ctx, 0)
	if !errors.Is(err, closeFailure) {
		t.Fatalf("Materialize error = %v, want source close failure", err)
	}
	if snapshot != nil {
		t.Fatalf("Materialize returned snapshot %v after iterator close failure", snapshot)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after close failure = %d, want complete reservation rollback", got)
	}
}

func TestSliceTableIteratorReleasesRowsAfterFinalYield(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	last := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: ListValue(TextValue("nested"))},
	)
	source := []Value{first, last}
	iterator := &sliceTableIterator{rows: source}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || got.String() != first.String() {
		t.Fatalf("first Next() = (%s, %t, %v)", got.String(), ok, err)
	}
	if iterator.rows == nil {
		t.Fatal("iterator released source before yielding the final row")
	}

	got, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok || got.String() != last.String() {
		t.Fatalf("final Next() = (%s, %t, %v)", got.String(), ok, err)
	}
	if iterator.rows != nil || iterator.index != 0 {
		t.Fatal("iterator retained source rows after yielding the final row")
	}
	if got.String() != last.String() {
		t.Fatalf("returned final row changed after source release: %s", got.String())
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next() after final yield = (ok=%t, err=%v), want clean EOF", ok, err)
	}

	// Empty materialized tables have no final row to trigger the normal
	// release path. Their first EOF observation must release the empty slice.
	empty := &sliceTableIterator{rows: make([]Value, 0)}
	if !empty.tableIteratorCleanupPending() {
		t.Fatal("non-nil empty source should initially be owned")
	}
	if _, ok, err := empty.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("empty Next() = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if empty.tableIteratorCleanupPending() || empty.rows != nil || empty.index != 0 {
		t.Fatal("empty iterator retained its source slice after EOF")
	}

	// Exercise the public materialized-table boundary as well: the validating
	// wrapper must observe the leaf's completed EOF cleanup and detach it.
	emptyTable, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	validated, err := emptyTable.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := validated.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("validated empty Next() = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if pending, stateErr := tableIteratorCleanupPendingSafely(validated); stateErr != nil || pending {
		t.Fatalf("validated empty iterator cleanup pending=%t, err=%v; want fully detached", pending, stateErr)
	}
	if err := validated.Close(); err != nil {
		t.Fatalf("validated empty iterator Close() = %v, want nil", err)
	}
}

func TestClosedTableIteratorsReplayCloseErrorsBeforeCancellation(t *testing.T) {
	closeFailure := errors.New("explicit iterator close failure")
	wrappers := []struct {
		name string
		new  func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{"filter", func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner} }},
		{"fused filter", func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner} }},
		{"project filter", func(inner TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: inner} }},
		{"filter project", func(inner TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: inner} }},
		{"transform", func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner} }},
		{"distinct", func(inner TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: inner} }},
		{"project distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{}}
		}},
	}

	for _, wrapper := range wrappers {
		t.Run(wrapper.name, func(t *testing.T) {
			source := &p8203GroupCloseSource{closeErr: closeFailure}
			iterator := wrapper.new(source)
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("Close()=%v, want explicit close failure", err)
			}

			hostContext, cancel := context.WithCancel(context.Background())
			cancel()
			evaluationContext := NewEvaluationContextWithLimits(hostContext, 10, 1024)
			_, ok, err := iterator.Next(evaluationContext)
			if ok || !errors.Is(err, closeFailure) {
				t.Fatalf("Next()=(ok=%t, err=%v), want cached close failure ahead of cancellation", ok, err)
			}
			if errors.Is(err, context.Canceled) {
				t.Fatalf("Next() returned cancellation instead of stable terminal close failure: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls=%d, want exactly once", source.closeCalls)
			}
		})
	}
}

// ---- runtime/table_iterator_close_matrix_test.go ----
type panicCloseTableIterator struct {
	closeCalls int
}

func (it *panicCloseTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panicCloseTableIterator) Close() error {
	it.closeCalls++
	panic("synthetic upstream close panic")
}

func (it *panicCloseTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratorWrappersCloseUpstreamExactlyOnceAfterPanic(t *testing.T) {
	tests := []struct {
		name string
		make func(TableRowIterator) TableRowIterator
	}{
		{
			name: "validating",
			make: func(inner TableRowIterator) TableRowIterator {
				return &validatingTableIterator{inner: inner, columns: []TableColumn{{Name: "id"}}}
			},
		},
		{
			name: "filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: Value{kind: KindFunction}}
			},
		},
		{
			name: "fused filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{{kind: KindFunction}}}
			},
		},
		{
			name: "project filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{{kind: KindFunction}}}
			},
		},
		{
			name: "filter project",
			make: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{{kind: KindFunction}}}
			},
		},
		{
			name: "transform",
			make: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner, transform: func(Value, *EvaluationContext) (Value, error) { return Value{}, nil }}
			},
		},
		{
			name: "distinct",
			make: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
			},
		},
		{
			name: "project distinct",
			make: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner, names: []string{"id"}}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := &panicCloseTableIterator{}
			iterator := test.make(source)

			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "synthetic upstream close panic") {
				t.Fatalf("first Close error = %v, want recovered upstream panic", firstErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}

			secondErr := iterator.Close()
			if secondErr == nil || !strings.Contains(secondErr.Error(), "synthetic upstream close panic") {
				t.Fatalf("second Close error = %v, want stable original cleanup error", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}

// ---- runtime/table_iterator_eof_cleanup_test.go ----
type p1972EOFWithCloseErrorIterator struct {
	closeErr   error
	closeCalls int
}

func (*p1972EOFWithCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1972EOFWithCloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// P10-1972: EOF is not an operation failure. A child Close error must remain
// solely in the cleanup channel; caching it in terminalErr makes subsequent
// closed-state Next calls join the same cause twice.
func TestEOFChildCloseErrorIsNotDuplicatedByClosedNext(t *testing.T) {
	builders := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(inner TableRowIterator) TableRowIterator {
			return &validatingTableIterator{inner: inner}
		}},
		{"filter", func(inner TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: inner}
		}},
		{"fused-filter", func(inner TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: inner}
		}},
		{"project-filter", func(inner TableRowIterator) TableRowIterator {
			return &projectFilterTableIterator{inner: inner}
		}},
		{"filter-project", func(inner TableRowIterator) TableRowIterator {
			return &filterProjectTableIterator{inner: inner}
		}},
		{"transform", func(inner TableRowIterator) TableRowIterator {
			return &transformTableIterator{inner: inner, label: "Transform"}
		}},
		{"distinct", func(inner TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
		}},
		{"project-distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{
				inner:    inner,
				distinct: distinctTableIterator{seen: make(map[string]struct{})},
			}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			closeErr := errors.New("injected EOF child close failure")
			source := &p1972EOFWithCloseErrorIterator{closeErr: closeErr}
			iterator := builder.wrap(source)

			_, ok, firstErr := iterator.Next(NewEvaluationContext())
			if ok {
				t.Fatal("Next returned a row after source EOF")
			}
			if !errors.Is(firstErr, closeErr) {
				t.Fatalf("first Next error=%v, want child close cause (source Close calls=%d iterator=%#v)", firstErr, source.closeCalls, iterator)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after first EOF Next=%d, want exactly 1 (iterator=%#v)", source.closeCalls, iterator)
			}
			if got := strings.Count(firstErr.Error(), closeErr.Error()); got != 1 {
				t.Fatalf("first Next contains child close cause %d times, want 1: %v", got, firstErr)
			}

			_, ok, secondErr := iterator.Next(NewEvaluationContext())
			if ok {
				t.Fatal("closed Next returned a row")
			}
			if !errors.Is(secondErr, closeErr) {
				t.Fatalf("closed Next error=%v, want child close cause", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("closed Next repeated source Close: calls=%d, want 1", source.closeCalls)
			}
			if got := strings.Count(secondErr.Error(), closeErr.Error()); got != 1 {
				t.Fatalf("closed Next contains child close cause %d times, want 1: %v", got, secondErr)
			}
		})
	}
}

// ---- runtime/table_iterator_eof_lifecycle_test.go ----
type eofCountingTableIterator struct {
	nextCalls  int
	closeCalls int
	closeErr   error
}

func (it *eofCountingTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *eofCountingTableIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *eofCountingTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratorWrappersCloseUpstreamOnEOF(t *testing.T) {
	builders := []struct {
		name     string
		build    func(TableRowIterator) TableRowIterator
		isClosed func(TableRowIterator) bool
	}{
		{
			name: "validating",
			build: func(inner TableRowIterator) TableRowIterator {
				return &validatingTableIterator{inner: inner, columns: []TableColumn{{Name: "id"}}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*validatingTableIterator).closed },
		},
		{
			name: "filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: Value{kind: KindFunction}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*filterTableIterator).closed },
		},
		{
			name: "fused filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{Value{kind: KindFunction}}, indexes: []int{0}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*fusedFilterTableIterator).closed },
		},
		{
			name: "project filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{Value{kind: KindFunction}}, indexes: []int{0}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*projectFilterTableIterator).closed },
		},
		{
			name: "filter project",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner, names: []string{"id"}, outputNames: []string{"id"}, predicates: []Value{Value{kind: KindFunction}}, indexes: []int{0}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*filterProjectTableIterator).closed },
		},
		{
			name: "transform",
			build: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner, transform: func(v Value, _ *EvaluationContext) (Value, error) { return v, nil }}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*transformTableIterator).closed },
		},
		{
			name: "distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*distinctTableIterator).closed },
		},
		{
			name: "project distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner, names: []string{"id"}, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*projectDistinctTableIterator).closed },
		},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &eofCountingTableIterator{}
			iterator := test.build(source)

			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || ok || row.IsValid() {
				t.Fatalf("first Next = (%v, %t, %v), want clean EOF", row, ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls at EOF = %d, want 1", source.closeCalls)
			}
			if !test.isClosed(iterator) {
				t.Fatal("wrapper did not enter closed state at EOF")
			}

			row, ok, err = iterator.Next(NewEvaluationContext())
			if err != nil || ok || row.IsValid() {
				t.Fatalf("repeated Next = (%v, %t, %v), want stable EOF", row, ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after repeated Next = %d, want still 1", source.closeCalls)
			}
		})
	}
}

func TestTableIteratorWrappersSurfaceCloseFailureAtEOF(t *testing.T) {
	closeFailure := errors.New("upstream close failed")
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{"filter", func(inner TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: inner, predicate: Value{kind: KindFunction}}
		}},
		{"fused filter", func(inner TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: inner, predicates: []Value{Value{kind: KindFunction}}}
		}},
		{"transform", func(inner TableRowIterator) TableRowIterator {
			return &transformTableIterator{inner: inner, transform: func(v Value, _ *EvaluationContext) (Value, error) { return v, nil }}
		}},
		{"distinct", func(inner TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
		}},
		{"project distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
		}},
	}
	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &eofCountingTableIterator{closeErr: closeFailure}
			iterator := test.build(source)
			_, ok, err := iterator.Next(NewEvaluationContext())
			if ok || err == nil || !errors.Is(err, closeFailure) {
				t.Fatalf("Next at EOF = (ok=%t, err=%v), want close failure", ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}
			_, ok, retryErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(retryErr, closeFailure) {
				t.Fatalf("repeated Next = (ok=%t, err=%v), want same close failure", ok, retryErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}

// ---- runtime/table_iterator_materialized_test.go ----
func TestMaterializedTableIteratorDoesNotRenormalizeRows(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	context := NewEvaluationContextWithLimits(nil, 1, 0)
	got, ok, err := iterator.Next(context)
	if err != nil {
		t.Fatalf("Next with zero byte budget: %v", err)
	}
	if !ok || got.Kind() != KindRecord {
		t.Fatalf("Next = (%v, %t), want materialized record", got, ok)
	}
	if consumed := context.BytesConsumed(); consumed != 0 {
		t.Fatalf("materialized iteration consumed %d bytes, want 0", consumed)
	}
}

// ---- runtime/table_iterator_panic_boundary_test.go ----
type iteratorPanicBoundarySource struct {
	closeErr   error
	closeCalls int
}

func (it *iteratorPanicBoundarySource) Next(*EvaluationContext) (Value, bool, error) {
	panic("wrapped source exploded")
}

func (it *iteratorPanicBoundarySource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *iteratorPanicBoundarySource) tableIteratorCleanupPending() bool { return false }

func assertIteratorPanicBoundary(t *testing.T, iterator TableRowIterator, source *iteratorPanicBoundarySource, closeErr error) {
	t.Helper()
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil {
		t.Fatalf("Next() = (ok=%v, err=%v), want contained source panic", ok, err)
	}
	if !strings.Contains(err.Error(), "table iterator Next panicked: wrapped source exploded") {
		t.Fatalf("Next() error = %v, want panic diagnostic", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("Next() error = %v, want source cleanup failure", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", source.closeCalls)
	}
}

func TestTransformColumnsIteratorContainsSourceNextPanic(t *testing.T) {
	closeErr := errors.New("transform-columns source close failed")
	source := &iteratorPanicBoundarySource{closeErr: closeErr}
	iterator := &transformColumnsTableIterator{inner: source}
	assertIteratorPanicBoundary(t, iterator, source, closeErr)
}

func TestFilterProjectDistinctIteratorContainsSourceNextPanic(t *testing.T) {
	closeErr := errors.New("filter-project-distinct source close failed")
	source := &iteratorPanicBoundarySource{closeErr: closeErr}
	iterator := &filterProjectDistinctTableIterator{inner: source}
	assertIteratorPanicBoundary(t, iterator, source, closeErr)
}

func TestFilterThenProjectDistinctIteratorContainsSourceNextPanic(t *testing.T) {
	closeErr := errors.New("filter-then-project-distinct source close failed")
	source := &iteratorPanicBoundarySource{closeErr: closeErr}
	iterator := &filterThenProjectDistinctTableIterator{inner: source}
	assertIteratorPanicBoundary(t, iterator, source, closeErr)
}

// ---- runtime/table_iterator_retry_test.go ----
func retryTestRow(id int64) Value {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(id)})
	if err != nil {
		panic(err)
	}
	return row
}

func retryTestFunction(name string, implementation func([]Value) (Value, error)) Value {
	return FunctionValue(&NativeFunction{
		Name:           name,
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: implementation,
	})
}

// retryTestComparer mirrors retryTestFunction for two-argument callbacks such
// as Distinct equality comparers, which receive the candidate and stored rows.
func retryTestComparer(name string, implementation func([]Value) (Value, error)) Value {
	return FunctionValue(&NativeFunction{
		Name:           name,
		Parameters:     []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: implementation,
	})
}

// distinctCallbackBytes reports the budget consumed by callback argument
// tuples. Distinct charges one Value slot per predicate argument and two per
// comparer invocation, and those charges are retained after the callback
// returns, so tests that assert retained reservation bytes must add them.
func distinctCallbackBytes(predicateCalls, comparerCalls int) int64 {
	slotBytes := int64(unsafe.Sizeof(Value{}))
	return int64(predicateCalls)*slotBytes + int64(comparerCalls)*2*slotBytes
}

func nextRetryTestRow(t *testing.T, iterator TableRowIterator) Value {
	t.Helper()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if !ok {
		t.Fatal("Next returned EOF, want a row")
	}
	return row
}

type retryOnceTableIterator struct {
	rows                []Value
	index               int
	failed              bool
	closed              bool
	closeCalls          int
	wrappedCancellation bool
}

func (it *retryOnceTableIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if !it.failed {
		it.failed = true
		if it.wrappedCancellation {
			return Value{}, false, fmt.Errorf("source read context: %w", context.Canceled)
		}
		return Value{}, false, context.Canceled
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *retryOnceTableIterator) Close() error {
	it.closed = true
	it.closeCalls++
	return nil
}

func (it *retryOnceTableIterator) tableIteratorCleanupPending() bool { return false }

func TestSliceRowsResumesSkipAndOutputAfterTransientReads(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows: rows}
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	window, err := source.SliceRowsLazy(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := window.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("transient during skip: ok=%v err=%v", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	value, _ := row.Field("id")
	if value.String() != "2" {
		t.Fatalf("window row = %s, want 2", value)
	}
	if sourceIterator.closed {
		t.Fatal("window closed source before consuming its limited row")
	}
}

func TestLastNResumesSourceAfterTransientReadError(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows: rows, wrappedCancellation: true}
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	last, err := source.LastNRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := last.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first LastN Next: ok=%v err=%v, want cancellation", ok, err)
	}
	for i, want := range []int64{3, 4} {
		row := nextRetryTestRow(t, iterator)
		value, _ := row.Field("id")
		number, _ := value.Number()
		if number.Num().Int64() != want {
			t.Fatalf("LastN row %d = %s, want %d", i, number.RatString(), want)
		}
	}
	if !sourceIterator.closed {
		t.Fatal("LastN did not close source after successful retry")
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("LastN source Close calls = %d, want exactly once", sourceIterator.closeCalls)
	}
}

func TestConditionWindowResumesPredicateAfterTransientError(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(1), retryTestRow(2)})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	predicate := retryTestFunction("condition-retry", func(args []Value) (Value, error) {
		calls++
		if calls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(true), nil
	})
	window, err := source.FirstNRowsByConditionLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := window.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first condition Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	value, _ := row.Field("id")
	if value.String() != "1" {
		t.Fatalf("retried condition row = %s, want 1", value)
	}
	if calls != 2 {
		t.Fatalf("predicate calls = %d, want 2", calls)
	}
}

func TestConditionWindowResumesAfterTransientSourceRead(t *testing.T) {
	rows := []Value{retryTestRow(11), retryTestRow(12)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows: rows}
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := retryTestFunction("always-true", func(args []Value) (Value, error) {
		return LogicalValue(true), nil
	})
	window, err := source.FirstNRowsByConditionLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := window.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first condition source read: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	value, _ := row.Field("id")
	if value.String() != "11" {
		t.Fatalf("retried condition source row = %s, want 11", value)
	}
	if sourceIterator.closed {
		t.Fatal("condition window closed source after transient read error")
	}
}

func TestFusedFilterResumesAtFailedPredicateWithoutSkippingRow(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	firstCalls, secondCalls := 0, 0
	first := retryTestFunction("first", func(args []Value) (Value, error) {
		firstCalls++
		return LogicalValue(true), nil
	})
	second := retryTestFunction("second", func(args []Value) (Value, error) {
		secondCalls++
		if secondCalls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(true), nil
	})
	filtered, err := source.SelectRowsLazy(first)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err = filtered.SelectRowsLazy(second)
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := filtered.Iterate()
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
		t.Fatalf("retried row id = %s, want 1", id)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("predicate calls first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times, want 1", opens)
	}
}

func TestProjectThenFilterResumesWithoutReprojectingOrSkippingRow(t *testing.T) {
	rows := []Value{retryTestRow(7), retryTestRow(8)}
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
	predicate := retryTestFunction("retry-once", func(args []Value) (Value, error) {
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
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "7" {
		t.Fatalf("retried projected row id = %s, want 7", id)
	}
	if calls != 2 {
		t.Fatalf("predicate calls = %d, want 2", calls)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times, want 1", opens)
	}
}

func TestMSourceProjectFilterRetryPreservesCurrentRow(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(41), retryTestRow(42)})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	predicate := retryTestFunction("RetryPredicate", func(args []Value) (Value, error) {
		calls++
		if calls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(true), nil
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("RetryPredicate", predicate); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`Table.SelectRows(Table.SelectColumns(source, {"id"}), each RetryPredicate(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", diagnostics)
	}
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate M expression: %v", err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatalf("M result is not a table: %v", result)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first M iterator Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "41" {
		t.Fatalf("M retry returned row %s, want 41", id)
	}
	if calls != 2 {
		t.Fatalf("M predicate calls = %d, want 2", calls)
	}
}

func TestTransformIteratorWorkingSetBudgetFailureRetainsRowForRetry(t *testing.T) {
	row := retryTestRow(73)
	inner := &sliceTableIterator{rows: []Value{row}}
	calls := 0
	iterator := &transformTableIterator{
		inner: inner,
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			return value, nil
		},
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 63)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want working-set budget error", ok, err)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed reservation=%d, want 0", got)
	}
	if calls != 0 {
		t.Fatalf("transform calls after failed reservation=%d, want 0", calls)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	result, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after transform returned=%d, want 0 temporary bytes", got)
	}
	id, found := result.Field("id")
	if !found || id.String() != "73" {
		t.Fatalf("retry row id=%v found=%v, want 73", id, found)
	}
	if calls != 1 {
		t.Fatalf("transform calls=%d, want 1", calls)
	}
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err)
	}
}

func TestTransformIteratorCancellationReleasesWorkingSetAndResumes(t *testing.T) {
	row := retryTestRow(84)
	calls := 0
	iterator := &transformTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, context.Canceled
			}
			return value, nil
		},
	}
	firstContext := NewEvaluationContextWithLimits(nil, 100, 128)
	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cancellation=%d, want 0", got)
	}
	secondContext := NewEvaluationContextWithLimits(nil, 100, 128)
	result, ok, err := iterator.Next(secondContext)
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want row", ok, err)
	}
	if got := secondContext.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after resumed row=%d, want 0", got)
	}
	id, found := result.Field("id")
	if !found || id.String() != "84" {
		t.Fatalf("resumed row id=%v found=%v, want 84", id, found)
	}
	if calls != 2 {
		t.Fatalf("transform calls=%d, want 2", calls)
	}
	if _, ok, err := iterator.Next(secondContext); err != nil || ok {
		t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err)
	}
}

func TestDeepTransformPipelineReleasesNestedWorkingSets(t *testing.T) {
	var iterator TableRowIterator = &sliceTableIterator{rows: []Value{retryTestRow(95)}}
	const stages = 16
	for i := 0; i < stages; i++ {
		iterator = &transformTableIterator{
			inner:     iterator,
			label:     "Table.TransformColumns",
			transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		}
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, stages*64)
	result, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("deep pipeline Next = (ok=%v, err=%v), want row", ok, err)
	}
	id, found := result.Field("id")
	if !found || id.String() != "95" {
		t.Fatalf("deep pipeline id=%v found=%v, want 95", id, found)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after nested transforms=%d, want 0", got)
	}
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("deep pipeline EOF = (ok=%v, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after close=%d, want 0", got)
	}
}

func TestTransformIteratorPendingRowDoesNotRunCallbackAfterCancellation(t *testing.T) {
	row := retryTestRow(85)
	calls := 0
	iterator := &transformTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			return value, nil
		},
	}

	// Acquire and retain the source row under a healthy context, then cancel
	// the next consumer before the pending transform is allowed to run.
	iterator.pendingRow = row
	iterator.hasPendingRow = true
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pending-row Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if calls != 0 {
		t.Fatalf("transform calls after canceled read = %d, want 0", calls)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || result.String() != row.String() {
		t.Fatalf("healthy retry = (%v, %t, %v), want original row", result, ok, err)
	}
	if calls != 1 {
		t.Fatalf("transform calls after retry = %d, want 1", calls)
	}
}

func TestFilterIteratorPendingRowDoesNotRunPredicateAfterCancellation(t *testing.T) {
	row := retryTestRow(86)
	calls := 0
	predicate := retryTestFunction("count-predicate", func([]Value) (Value, error) {
		calls++
		return LogicalValue(true), nil
	})
	iterator := &filterTableIterator{
		inner:         &sliceTableIterator{rows: []Value{row}},
		predicate:     predicate,
		pendingRow:    row,
		hasPendingRow: true,
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pending-row Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if calls != 0 {
		t.Fatalf("predicate calls after canceled read = %d, want 0", calls)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || result.String() != row.String() {
		t.Fatalf("healthy retry = (%v, %t, %v), want original row", result, ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after retry = %d, want 1", calls)
	}
}

func TestTransformIteratorCachesSuccessfulResultWhenContextCancelsBeforePublish(t *testing.T) {
	row := retryTestRow(359)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	iterator := &transformTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return value, nil
		},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation before publish", ok, err)
	}
	if calls != 1 {
		t.Fatalf("transform calls after canceled publish = %d, want 1", calls)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want cached result", ok, err)
	}
	if result.String() != row.String() {
		t.Fatalf("retry result = %v, want original row %v", result, row)
	}
	if calls != 1 {
		t.Fatalf("transform calls after retry = %d, want 1 (no duplicate callback)", calls)
	}
}

func TestFilterIteratorCachesSuccessfulPredicateWhenContextCancelsBeforeCommit(t *testing.T) {
	row := retryTestRow(360)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &filterTableIterator{
		inner:     &sliceTableIterator{rows: []Value{row}},
		predicate: predicate,
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation before commit", ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after canceled commit = %d, want 1", calls)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want retained row", ok, err)
	}
	if result.String() != row.String() {
		t.Fatalf("retry result = %v, want original row %v", result, row)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after retry = %d, want 1 (no duplicate callback)", calls)
	}
}

func TestFusedFilterCachesEachSuccessfulPredicateAcrossCancellation(t *testing.T) {
	row := retryTestRow(361)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("fused-cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &fusedFilterTableIterator{
		inner:      &sliceTableIterator{rows: []Value{row}},
		predicates: []Value{predicate},
		indexes:    []int{0},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || result.String() != row.String() {
		t.Fatalf("retry = (%v, %t, %v), want original row", result, ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls = %d, want 1", calls)
	}
}

func TestProjectFilterCachesPredicateDecisionAcrossCancellation(t *testing.T) {
	row := retryTestRow(362)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("project-filter-cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &projectFilterTableIterator{
		inner:      &sliceTableIterator{rows: []Value{row}},
		names:      []string{"id"},
		predicates: []Value{predicate},
		indexes:    []int{0},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry = (ok=%t, err=%v), want projected row", ok, err)
	}
	if _, found := result.Field("id"); !found {
		t.Fatalf("projected retry row missing id: %v", result)
	}
	if calls != 1 {
		t.Fatalf("predicate calls = %d, want 1", calls)
	}
}

func TestFilterProjectCachesPredicateDecisionAcrossCancellation(t *testing.T) {
	row := retryTestRow(363)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("filter-project-cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &filterProjectTableIterator{
		inner:      &sliceTableIterator{rows: []Value{row}},
		predicates: []Value{predicate},
		indexes:    []int{0},
		names:      []string{"id"},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry = (ok=%t, err=%v), want projected row", ok, err)
	}
	if _, found := result.Field("id"); !found {
		t.Fatalf("projected retry row missing id: %v", result)
	}
	if calls != 1 {
		t.Fatalf("predicate calls = %d, want 1", calls)
	}
}

func TestDistinctCommitsCachedHashDecisionAfterCancellation(t *testing.T) {
	row := retryTestRow(364)
	key := "already-inserted"
	iterator := &distinctTableIterator{
		seen:               map[string]struct{}{key: {}},
		pendingKey:         key,
		pendingKeyHashable: true,
		hasPendingKey:      true,
		pendingDuplicate:   false,
		hasPendingDecision: true,
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := iterator.accept(row, NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled decision commit error = %v, want context.Canceled", err)
	}
	if iterator.index != 0 {
		t.Fatalf("index after canceled commit = %d, want 0", iterator.index)
	}
	if len(iterator.seen) != 1 {
		t.Fatalf("hash index size after canceled commit = %d, want 1", len(iterator.seen))
	}
	keep, err := iterator.accept(row, NewEvaluationContext())
	if err != nil || !keep {
		t.Fatalf("retry accept = (%t, %v), want keep", keep, err)
	}
	if iterator.index != 1 {
		t.Fatalf("index after retry = %d, want 1", iterator.index)
	}
	if len(iterator.seen) != 1 {
		t.Fatalf("hash index size after retry = %d, want 1 (no duplicate insertion)", len(iterator.seen))
	}
	if iterator.hasPendingDecision || iterator.hasPendingKey {
		t.Fatal("successful commit retained pending transaction state")
	}
}

func TestDistinctCommitsCachedDuplicateDecisionAfterCancellation(t *testing.T) {
	row := retryTestRow(365)
	iterator := &distinctTableIterator{
		seen:               map[string]struct{}{"duplicate": {}},
		pendingKey:         "duplicate",
		pendingKeyHashable: true,
		hasPendingKey:      true,
		pendingDuplicate:   true,
		hasPendingDecision: true,
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := iterator.accept(row, NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled duplicate commit error = %v, want context.Canceled", err)
	}
	keep, err := iterator.accept(row, NewEvaluationContext())
	if err != nil || keep {
		t.Fatalf("duplicate retry = (%t, %v), want rejected row", keep, err)
	}
	if iterator.index != 1 {
		t.Fatalf("duplicate index after retry = %d, want 1", iterator.index)
	}
	if len(iterator.seen) != 1 {
		t.Fatalf("duplicate hash index size = %d, want 1", len(iterator.seen))
	}
}

func TestDistinctCloseReleasesPendingTransactionState(t *testing.T) {
	iterator := &distinctTableIterator{
		pendingRow:         retryTestRow(366),
		hasPendingRow:      true,
		pendingKey:         "pending",
		pendingKeyHashable: true,
		hasPendingKey:      true,
		fallbackCursor:     3,
		pendingDuplicate:   true,
		hasPendingDecision: true,
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.hasPendingRow || iterator.hasPendingKey || iterator.hasPendingDecision || iterator.pendingKey != "" || iterator.fallbackCursor != 0 {
		t.Fatalf("Close retained transaction state: %+v", iterator)
	}
}

func TestDistinctCachesComputedHashKeyAcrossBudgetRetry(t *testing.T) {
	keyCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			return NumberFromInt64(912), nil
		}),
	}})
	source := &sliceTableIterator{rows: []Value{row}}
	iterator := &distinctTableIterator{
		inner:    source,
		keyNames: []string{"id"},
		seen:     make(map[string]struct{}),
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 128)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%v err=%v, want hash-index budget failure", ok, err)
	}
	if keyCalls != 1 {
		t.Fatalf("key evaluations after budget failure = %d, want 1", keyCalls)
	}
	if !iterator.hasPendingKey || iterator.pendingKey == "" {
		t.Fatal("successfully computed hash key was not retained across budget failure")
	}
	if len(iterator.seen) != 0 || iterator.index != 0 {
		t.Fatalf("budget failure partially committed distinct state: seen=%d index=%d", len(iterator.seen), iterator.index)
	}
	rowOut, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%v err=%v", ok, err)
	}
	// Distinct emits the source row unchanged. A lazy-record source stays lazy
	// because forcing a field for the key does not materialize the record, so
	// read the field through the context-aware accessor.
	id, found, err := rowOut.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "912" {
		t.Fatalf("retry row id=%v found=%v err=%v, want 912", id, found, err)
	}
	if keyCalls != 1 {
		t.Fatalf("key evaluations after retry = %d, want exactly once", keyCalls)
	}
	if len(iterator.seen) != 1 || iterator.index != 1 {
		t.Fatalf("committed state after retry: seen=%d index=%d, want 1 and 1", len(iterator.seen), iterator.index)
	}
}

func TestProjectDistinctResumesProjectionFieldsAfterCancellation(t *testing.T) {
	idCalls := 0
	tagCalls := 0
	host, cancel := context.WithCancel(context.Background())
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(73), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			tagCalls++
			if tagCalls == 1 {
				cancel()
			}
			return TextValue("stable"), nil
		})},
	})
	iterator := &projectDistinctTableIterator{
		inner:    &sliceTableIterator{rows: []Value{row}},
		names:    []string{"id", "tag"},
		distinct: distinctTableIterator{keyNames: []string{"id", "tag"}, seen: make(map[string]struct{})},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation while projecting second field", ok, err)
	}
	if idCalls != 1 || tagCalls != 1 {
		t.Fatalf("field evaluations after cancellation: id=%d tag=%d, want 1 and 1", idCalls, tagCalls)
	}
	if iterator.projectionCursor != 1 || len(iterator.pendingFields) != 1 || !iterator.hasPendingRow {
		t.Fatalf("projection checkpoint lost: cursor=%d fields=%d pendingRow=%v", iterator.projectionCursor, len(iterator.pendingFields), iterator.hasPendingRow)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%v, err=%v), want projected row", ok, err)
	}
	if idCalls != 1 {
		t.Fatalf("first projected field reevaluated %d times, want once", idCalls)
	}
	if tagCalls != 2 {
		t.Fatalf("second projected field evaluations = %d, want retry after context-scoped cancellation", tagCalls)
	}
	id, foundID := result.Field("id")
	tag, foundTag := result.Field("tag")
	if !foundID || id.String() != "73" || !foundTag || tag.String() != "\"stable\"" {
		t.Fatalf("projected result fields: id=%v (%v), tag=%v (%v)", id, foundID, tag, foundTag)
	}
	if iterator.distinct.index != 1 || len(iterator.distinct.seen) != 1 {
		t.Fatalf("distinct commit state: index=%d seen=%d, want 1 and 1", iterator.distinct.index, len(iterator.distinct.seen))
	}
}

func TestReverseThenRemoveRowsResumesAcrossContextsWithoutSkippingRows(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows: rows}
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	reversed, err := source.ReverseRowsLazy()
	if err != nil {
		t.Fatal(err)
	}
	window, err := reversed.RemoveRowsLazy(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := window.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	canceled := NewEvaluationContext()
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first composed Next = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	healthy := NewEvaluationContext()
	// RemoveRowsLazy(1, 1) removes only the second row of the reversed
	// sequence. The prefix row (id=4) remains part of the result.
	for index, want := range []int64{4, 2, 1} {
		row, ok, err := iterator.Next(healthy)
		if err != nil || !ok {
			t.Fatalf("composed row %d: ok=%v err=%v", index, ok, err)
		}
		value, found, err := row.FieldWithContext("id", NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("row %d id: found=%v err=%v", index, found, err)
		}
		number, valid := value.Number()
		if !valid || number.Num().Int64() != want {
			t.Fatalf("composed row %d id = %v, want %d", index, value, want)
		}
	}
	if _, ok, err := iterator.Next(healthy); err != nil || ok {
		t.Fatalf("composed terminal Next: ok=%v err=%v, want clean exhaustion", ok, err)
	}
	if sourceIterator.index != len(rows) {
		t.Fatalf("source consumed %d rows, want %d", sourceIterator.index, len(rows))
	}
	if !sourceIterator.closed {
		t.Fatal("composed pipeline did not close source after exhaustion")
	}
}

// ---- runtime/table_iterator_test.go ----
type countingTableIterator struct {
	rows       []Value
	nextCalls  int
	closed     bool
	closeCalls int
	closeErr   error
}

func (it *countingTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls > len(it.rows) {
		return Value{}, false, nil
	}
	return it.rows[it.nextCalls-1], true, nil
}
func (it *countingTableIterator) Close() error { it.closeCalls++; it.closed = true; return it.closeErr }

// unwrapValidatingTableIterator peels the runtime's public API validation
// boundary so a test can assert the concrete iterator the operator built.
func unwrapValidatingTableIterator(iterator TableRowIterator) TableRowIterator {
	if validating, ok := iterator.(*validatingTableIterator); ok {
		return validating.inner
	}
	return iterator
}

// Close always releases everything this double owns; closeErr is a historical
// diagnostic, not pending work. Declaring that explicitly keeps wrappers from
// retaining a child that has nothing left to retry.
func (*countingTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTableMaterializeLimitDoesNotReadPastLimit(t *testing.T) {
	makeRow := func(id int64) Value {
		row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(id)})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	rows := []Value{makeRow(1), makeRow(2)}
	var source *countingTableIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &countingTableIterator{rows: rows}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	_, err = table.Materialize(ctx, 1)
	if !errors.Is(err, ErrTableMaterializationLimit) {
		t.Fatalf("Materialize error = %v, want materialization limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after partial materialization limit = %d, want complete rollback", got)
	}
	if source == nil {
		t.Fatal("iterator factory was not called")
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want exactly 1 (must not probe beyond limit)", source.nextCalls)
	}
	if !source.closed {
		t.Fatal("source iterator was not closed after limit error")
	}
}

func TestTableMaterializeLimitJoinsIteratorCloseError(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("source cleanup failed")
	var source *countingTableIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &countingTableIterator{rows: []Value{row}, closeErr: closeErr}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	_, err = table.Materialize(ctx, 1)
	if !errors.Is(err, ErrTableMaterializationLimit) {
		t.Fatalf("Materialize error = %v, want row limit", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("Materialize error = %v, want joined close error", err)
	}
	if source == nil || !source.closed {
		t.Fatal("source iterator must be closed even when Close returns an error")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after limit and close errors = %d, want complete rollback", got)
	}
}

func TestTableMaterializeJoinsNextAndCloseErrorsAndRollsBack(t *testing.T) {
	nextErr := errors.New("source read failed")
	closeErr := errors.New("source close failed")
	var source *lifecycleTestIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &lifecycleTestIterator{nextErr: nextErr, closeErr: closeErr}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	partial, err := table.Materialize(ctx, 0)
	if partial != nil {
		t.Fatalf("Materialize returned partial snapshot %v after source failure", partial)
	}
	if !errors.Is(err, nextErr) {
		t.Fatalf("Materialize error = %v, want source read error", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("Materialize error = %v, want joined source close error", err)
	}
	if source == nil || source.closeCalls != 1 {
		t.Fatalf("source close calls = %v, want exactly one close", source)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after source read and close errors = %d, want complete rollback", got)
	}
}

func TestLazyTableIteratorIsRepeatableAndCountsOnDemand(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 0 {
		t.Fatal("lazy table opened its source during construction")
	}

	first, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := first.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first row: ok=%v err=%v", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "1" {
		t.Fatalf("first id = %s", id)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	count, err := table.CountRows(NewEvaluationContext())
	if err != nil || count != 3 {
		t.Fatalf("CountRows = %d, %v", count, err)
	}
	if factoryCalls != 2 {
		t.Fatalf("factory calls = %d", factoryCalls)
	}
	// maxRows is a hard cap checked before the next source read, so a limit of
	// exactly the source row count reports ErrTableMaterializationLimit too.
	materialized, err := table.Materialize(NewEvaluationContext(), 4)
	if err != nil || materialized.RowCount() != 3 {
		t.Fatalf("Materialize = %v, %v", materialized, err)
	}
	if _, err := table.Materialize(NewEvaluationContext(), 2); !errors.Is(err, ErrTableMaterializationLimit) {
		t.Fatalf("materialization limit error = %v", err)
	}
	sorted, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "id", Descending: true}}, NullValue())
	if err != nil {
		t.Fatal(err)
	}
	sortedRows, err := sorted.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	sortedItems, err := sortedRows.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	sortedID, _ := sortedItems[0].Field("id")
	if sortedID.String() != "3" {
		t.Fatalf("sort over lazy source first id = %s", sortedID)
	}
	projected, err := table.SelectColumns([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	projectedCount, err := projected.CountRows(NewEvaluationContext())
	if err != nil || projectedCount != 3 {
		t.Fatalf("projection over lazy source = %d rows, %v", projectedCount, err)
	}
}

func TestLazyTableSelectRowsShortCircuitsAndPropagatesErrors(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	predicate := FunctionValue(&NativeFunction{Name: "KeepSecond", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		calls++
		id, _ := args[0].Field("id")
		return LogicalValue(id.String() == "2"), nil
	}})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("filtered first row: ok=%v err=%v", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "2" {
		t.Fatalf("filtered id = %s", id)
	}
	if calls != 2 {
		t.Fatalf("predicate calls = %d; expected short-circuit after matching row", calls)
	}
	_ = iterator.Close()

	bad := FunctionValue(&NativeFunction{Name: "BadPredicate", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		return TextValue("not logical"), nil
	}})
	broken, err := source.SelectRowsLazy(bad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broken.CountRows(NewEvaluationContext()); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("predicate type error = %v", err)
	}
}

func TestFilterIteratorRetainsCompletedPredicateAcrossCancellation(t *testing.T) {
	for _, fused := range []bool{false, true} {
		name := "filter"
		if fused {
			name = "fused filter"
		}
		t.Run(name, func(t *testing.T) {
			row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
			inner := &lifecycleTestIterator{rows: []Value{row}}
			host, cancel := context.WithCancel(context.Background())
			calls := 0
			predicate := FunctionValue(&NativeFunction{
				Name:       "CancelAfterKeep",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func([]Value) (Value, error) {
					calls++
					cancel()
					return LogicalValue(true), nil
				},
			})

			var iterator TableRowIterator
			if fused {
				iterator = &fusedFilterTableIterator{
					inner: inner, predicates: []Value{predicate}, indexes: []int{0},
				}
			} else {
				iterator = &filterTableIterator{inner: inner, predicate: predicate}
			}
			defer iterator.Close()

			cancelled := NewEvaluationContextWithContext(host)
			if _, ok, err := iterator.Next(cancelled); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled filter Next = (ok=%t, err=%v), want cancellation", ok, err)
			}
			if calls != 1 {
				t.Fatalf("predicate calls after cancellation = %d, want 1", calls)
			}

			result, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry filter Next = (ok=%t, err=%v), want retained row", ok, err)
			}
			if id, _ := result.Field("id"); id.String() != "1" {
				t.Fatalf("retry row id = %s, want 1", id)
			}
			if calls != 1 {
				t.Fatalf("predicate calls after retry = %d, want no re-execution", calls)
			}
			if inner.nextCalls != 1 {
				t.Fatalf("source Next calls = %d, want 1", inner.nextCalls)
			}
		})
	}
}

func TestFusedFilterIteratorResumesAtNextPredicateAfterCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	inner := &lifecycleTestIterator{rows: []Value{row}}
	host, cancel := context.WithCancel(context.Background())
	firstCalls, secondCalls := 0, 0
	first := FunctionValue(&NativeFunction{
		Name:       "CancelFirstPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			firstCalls++
			cancel()
			return LogicalValue(true), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name:       "SecondPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			secondCalls++
			return LogicalValue(true), nil
		},
	})
	iterator := &fusedFilterTableIterator{
		inner: inner, predicates: []Value{first, second}, indexes: []int{0, 0},
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled fused filter Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 0 {
		t.Fatalf("predicate calls after cancellation = (%d, %d), want (1, 0)", firstCalls, secondCalls)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry fused filter Next = (ok=%t, err=%v), want retained row", ok, err)
	}
	if id, _ := result.Field("id"); id.String() != "1" {
		t.Fatalf("retry row id = %s, want 1", id)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("predicate calls after retry = (%d, %d), want (1, 1)", firstCalls, secondCalls)
	}
	if inner.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want 1", inner.nextCalls)
	}
}

func TestLazyTableAddAndTransformColumns(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "label", Value: TextValue("a")})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "label"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	double := FunctionValue(&NativeFunction{Name: "Double", Parameters: []NativeParameter{{Name: "value"}}, Implementation: func(args []Value) (Value, error) {
		calls++
		number, _ := args[0].Number()
		return NumberValue(new(big.Rat).Mul(number, big.NewRat(2, 1))), nil
	}})
	added, err := source.AddColumnLazy("double", FunctionValue(&NativeFunction{Name: "RowValue", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		return id, nil
	}}))
	if err != nil {
		t.Fatal(err)
	}
	transformed, err := added.TransformColumnsLazy([]TableColumnTransform{{Column: "double", Function: double, TypeName: "number"}}, NullValue())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("transform ran before row consumption")
	}
	records, err := transformed.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	items, err := records.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	value, _ := items[0].Field("double")
	if value.String() != "8" || calls != 1 {
		t.Fatalf("transformed value=%s calls=%d", value, calls)
	}
	if transformed.Columns()[2].TypeName != "number" {
		t.Fatal("column type metadata was not retained")
	}
}

func TestLazyTableHonorsCancellationAndHostCodecMaterializes(t *testing.T) {
	rows := []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := table.CountRows(NewEvaluationContextWithContext(ctx)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled count error = %v", err)
	}
	encoded, err := NewValueCodec().Encode(TableValue(table), NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := NewValueCodec().Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	materialized, ok := decoded.Table()
	if !ok || materialized.RowCount() != 1 {
		t.Fatalf("decoded table = %v", decoded)
	}
}

func TestTableBufferCreatesIndependentMaterializedSnapshot(t *testing.T) {
	rows := []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	buffered, err := source.Buffer(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 1 {
		t.Fatalf("source factory calls = %d", factoryCalls)
	}
	if buffered.iteratorFactory != nil {
		t.Fatal("buffered snapshot must be materialized")
	}
	if buffered.RowCount() != 1 {
		t.Fatalf("buffered rows = %d", buffered.RowCount())
	}
	rows[0] = mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)})
	value, _ := buffered.rows[0].Field("id")
	if value.String() != "1" {
		t.Fatalf("buffer changed with source backing rows: %s", value)
	}
}

func TestTableBufferMStandardLibraryIntegration(t *testing.T) {
	source, _ := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse("Table.Buffer(Table.SelectRows(source, each [id] > 1))")
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatal(err)
	}
	table, ok := result.Table()
	if !ok || table.iteratorFactory != nil || table.RowCount() != 1 {
		t.Fatalf("Table.Buffer result = %v", result)
	}
}

func TestEvaluationRowBudgetIsSharedAcrossTableOperations(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithRowLimit(context.Background(), 3)
	first, err := table.Materialize(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if first.RowCount() != 2 || ctx.RowsConsumed() != 2 {
		t.Fatalf("first materialization rows=%d consumed=%d", first.RowCount(), ctx.RowsConsumed())
	}

	_, err = table.CountRows(ctx)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second operation error = %v", err)
	}
	if got := ctx.RowsConsumed(); got != 3 {
		t.Fatalf("consumed rows = %d, want 3", got)
	}
}

func TestEvaluationRowBudgetAppliesToDirectIteratorConsumption(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithRowLimit(context.Background(), 1)
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("first Next: ok=%v err=%v", ok, err)
	}
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second Next: ok=%v err=%v", ok, err)
	}
	if ctx.RowsConsumed() != 1 {
		t.Fatalf("consumed rows = %d, want 1", ctx.RowsConsumed())
	}
}

func TestEvaluationRowBudgetDefaultAndCancellation(t *testing.T) {
	ctx := NewEvaluationContextWithRowLimit(context.Background(), 0)
	if ctx.RowLimit() != DefaultEvaluationRowLimit {
		t.Fatalf("default row limit = %d", ctx.RowLimit())
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	bound := NewEvaluationContextWithRowLimit(cancelled, 5)
	if err := bound.consumeRows(1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled budget error = %v", err)
	}
	if bound.RowsConsumed() != 0 {
		t.Fatalf("cancelled context consumed %d rows", bound.RowsConsumed())
	}
}

func TestConsecutiveLazyFiltersAreFusedAndPreservePredicateOrder(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	sourceOpens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		sourceOpens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var firstCalls, secondCalls []string
	first := FunctionValue(&NativeFunction{Name: "First", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		firstCalls = append(firstCalls, id.String())
		return LogicalValue(id.String() != "1"), nil
	}})
	second := FunctionValue(&NativeFunction{Name: "Second", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		secondCalls = append(secondCalls, id.String())
		return LogicalValue(true), nil
	}})
	one, err := source.SelectRowsLazy(first)
	if err != nil {
		t.Fatal(err)
	}
	two, err := one.SelectRowsLazy(second)
	if err != nil {
		t.Fatal(err)
	}
	if two.filterSource != source || len(two.filterPredicates) != 2 {
		t.Fatal("filters were not fused")
	}
	iterator, err := two.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first result: ok=%v err=%v", ok, err)
	}
	id, _ := row.Field("id")
	if id.String() != "2" {
		t.Fatalf("first result id = %s", id)
	}
	if got := strings.Join(firstCalls, ","); got != "1,2" {
		t.Fatalf("first predicate calls = %s", got)
	}
	if got := strings.Join(secondCalls, ","); got != "2" {
		t.Fatalf("second predicate calls = %s", got)
	}
	if sourceOpens != 1 {
		t.Fatalf("source opened %d times, want 1", sourceOpens)
	}
}

func TestSelectColumnsLazyIsLazyAndComposesAdjacentProjections(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "a", Value: NumberFromInt64(1)}, RecordField{Name: "b", Value: NumberFromInt64(2)}, RecordField{Name: "c", Value: NumberFromInt64(3)}),
	}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "a"}, {Name: "b"}, {Name: "c"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := source.SelectColumnsLazy([]string{"a", "b", "c"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := first.SelectColumnsLazy([]string{"c", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 {
		t.Fatalf("projection opened source eagerly: %d", opens)
	}
	if second.projectionSource != source {
		t.Fatal("adjacent projections were not composed")
	}
	iter, err := second.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iter.Close()
	row, ok, err := iter.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next: ok=%v err=%v", ok, err)
	}
	c, _ := row.Field("c")
	a, _ := row.Field("a")
	if c.String() != "3" || a.String() != "1" {
		t.Fatalf("projected values c=%s a=%s", c, a)
	}
	if opens != 1 {
		t.Fatalf("source opens=%d, want 1", opens)
	}
}

type lifecycleTestIterator struct {
	rows       []Value
	index      int
	nextCalls  int
	nextErr    error
	closeErr   error
	closeCalls int
	afterNext  func()
}

func (it *lifecycleTestIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextErr != nil {
		return Value{}, false, it.nextErr
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	if it.afterNext != nil {
		it.afterNext()
	}
	return row, true, nil
}

func (it *lifecycleTestIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// This double owns nothing beyond its row slice, so Close always completes the
// cleanup it has to do; closeErr is a historical diagnostic, not pending work.
func (*lifecycleTestIterator) tableIteratorCleanupPending() bool { return false }

func TestTransformIteratorRetainsCompletedResultAcrossCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	inner := &lifecycleTestIterator{rows: []Value{row}}
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	iterator := &transformTableIterator{
		inner: inner,
		label: "TestTransform",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return TextValue("transformed"), nil
		},
	}
	defer iterator.Close()

	cancelled := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(cancelled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled transform Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if calls != 1 {
		t.Fatalf("transform calls after cancellation = %d, want 1", calls)
	}

	retry := NewEvaluationContext()
	result, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained result", ok, err)
	}
	if result.String() != `"transformed"` {
		t.Fatalf("retry result = %s, want transformed", result)
	}
	if calls != 1 {
		t.Fatalf("transform calls after retry = %d, want no re-execution", calls)
	}
	if inner.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want 1", inner.nextCalls)
	}
}

func TestLazyIteratorWrappersCloseExactlyOnceAndReplayError(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	factories := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{"filter", func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner} }},
		{"fused filter", func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner} }},
		{"project filter", func(inner TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: inner} }},
		{"filter project", func(inner TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: inner} }},
		{"transform", func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner} }},
		{"distinct", func(inner TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: inner} }},
		{"project distinct", func(inner TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: inner} }},
	}
	for _, factory := range factories {
		t.Run(factory.name, func(t *testing.T) {
			inner := &lifecycleTestIterator{closeErr: closeErr}
			iterator := factory.wrap(inner)
			for attempt := 1; attempt <= 2; attempt++ {
				if err := iterator.Close(); !errors.Is(err, closeErr) {
					t.Fatalf("Close attempt %d = %v, want original upstream error", attempt, err)
				}
			}
			if inner.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly 1", inner.closeCalls)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
				t.Fatalf("Next after Close = (ok=%v, err=%v), want cached upstream close error", ok, err)
			}
			if inner.nextCalls != 0 {
				t.Fatalf("upstream Next calls after Close = %d, want 0", inner.nextCalls)
			}
		})
	}
}

func TestTableIteratorClosesExactlyOnceOnExhaustion(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	inner := &lifecycleTestIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next: ok=%v err=%v", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("exhaustion Next: ok=%v err=%v", ok, err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("close calls after exhaustion = %d, want 1", inner.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("close calls after repeated Close = %d, want 1", inner.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after close: ok=%v err=%v, want clean exhaustion", ok, err)
	}
}

func TestTableIteratorClosesOnCancellationBudgetAndSourceError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	t.Run("cancellation", func(t *testing.T) {
		inner := &lifecycleTestIterator{rows: []Value{row}}
		table, _ := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return inner, nil })
		iterator, err := table.Iterate()
		if err != nil {
			t.Fatal(err)
		}
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		_, ok, err := iterator.Next(NewEvaluationContextWithContext(cancelled))
		if ok || !errors.Is(err, context.Canceled) {
			t.Fatalf("Next: ok=%v err=%v", ok, err)
		}
		if inner.nextCalls != 0 || inner.closeCalls != 0 {
			t.Fatalf("pre-cancelled source Next/Close = %d/%d, want 0/0", inner.nextCalls, inner.closeCalls)
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); !ok || err != nil {
			t.Fatalf("retry Next: ok=%v err=%v, want retained source", ok, err)
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("close calls after explicit cleanup = %d, want 1", inner.closeCalls)
		}
	})

	t.Run("row budget", func(t *testing.T) {
		inner := &lifecycleTestIterator{rows: []Value{row, row}}
		table, _ := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return inner, nil })
		iterator, err := table.Iterate()
		if err != nil {
			t.Fatal(err)
		}
		ctx := NewEvaluationContextWithRowLimit(context.Background(), 1)
		if _, ok, err := iterator.Next(ctx); !ok || err != nil {
			t.Fatalf("first Next: ok=%v err=%v", ok, err)
		}
		if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrEvaluationRowLimit) {
			t.Fatalf("budget Next: ok=%v err=%v", ok, err)
		}
		// A row-budget limit is retryable with a fresh evaluation context.
		// The iterator must retain its pending row and keep the source alive.
		if inner.closeCalls != 0 {
			t.Fatalf("close calls after retryable budget error = %d, want 0", inner.closeCalls)
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("close calls after explicit cleanup = %d, want 1", inner.closeCalls)
		}
	})

	t.Run("source error", func(t *testing.T) {
		sourceErr := errors.New("source failed")
		inner := &lifecycleTestIterator{nextErr: sourceErr}
		table, _ := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return inner, nil })
		iterator, err := table.Iterate()
		if err != nil {
			t.Fatal(err)
		}
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, sourceErr) {
			t.Fatalf("Next: ok=%v err=%v", ok, err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("close calls = %d, want 1", inner.closeCalls)
		}
	})
}

func TestTableIteratorReturnsCloseErrorAtEndOfStream(t *testing.T) {
	closeErr := errors.New("close failed")
	inner := &lifecycleTestIterator{closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return inner, nil })
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, closeErr) {
		t.Fatalf("end-of-stream: ok=%v err=%v", ok, err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("close calls = %d, want 1", inner.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("repeated Close error = %v, want %v", err, closeErr)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("close calls after repeated Close = %d, want 1", inner.closeCalls)
	}
}

func TestTableIteratorClosesEarlyAndKeepsPrimaryError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	t.Run("early close", func(t *testing.T) {
		inner := &lifecycleTestIterator{rows: []Value{row, row}}
		table, _ := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return inner, nil })
		iterator, err := table.Iterate()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); !ok || err != nil {
			t.Fatalf("Next: ok=%v err=%v", ok, err)
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("close calls = %d, want 1", inner.closeCalls)
		}
	})
	t.Run("primary source error", func(t *testing.T) {
		sourceErr := errors.New("primary source error")
		closeErr := errors.New("secondary close error")
		inner := &lifecycleTestIterator{nextErr: sourceErr, closeErr: closeErr}
		table, _ := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return inner, nil })
		iterator, err := table.Iterate()
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = iterator.Next(NewEvaluationContext())
		if !errors.Is(err, sourceErr) {
			t.Fatalf("error = %v, want primary source error", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("error = %v, want joined close error", err)
		}
		_, ok, againErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(againErr, sourceErr) {
			t.Fatalf("Next after terminal error: ok=%v err=%v, want cached primary error", ok, againErr)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("close calls = %d, want 1", inner.closeCalls)
		}
	})
}

func TestMaterializeJoinsEarlyExitAndIteratorCloseErrors(t *testing.T) {
	closeFailure := errors.New("materialize source close failed")
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &materializeCloseErrorIterator{rows: []Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		}, closeErr: closeFailure}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = source.Materialize(NewEvaluationContext(), 1)
	if !errors.Is(err, ErrTableMaterializationLimit) || !errors.Is(err, closeFailure) {
		t.Fatalf("error=%v, want both materialization limit and close failure", err)
	}
}

type materializeCloseErrorIterator struct {
	rows     []Value
	index    int
	closeErr error
	closed   bool
}

func (it *materializeCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *materializeCloseErrorIterator) Close() error {
	if it.closed {
		return nil
	}
	it.closed = true
	return it.closeErr
}

func (it *materializeCloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestLazyTableTypeValidationUsesCallerResourceBudget(t *testing.T) {
	listItemType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &listItemType}
	nested := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	nested.listGenerator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		if err := ctx.consumeBytes(64); err != nil {
			return Value{}, false, err
		}
		return NumberFromInt64(1), true, nil
	}
	row := mustRecord(t, RecordField{Name: "items", Value: nested})
	table, err := NewLazyTable([]TableColumn{{
		Name: "items", TypeName: "list", Type: &listType,
	}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	ctx := NewEvaluationContextWithLimits(nil, 10, 8)
	if _, ok, err := iterator.Next(ctx); !errors.Is(err, ErrEvaluationByteLimit) || ok {
		t.Fatalf("Next = ok:%t err:%v, want byte budget error", ok, err)
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("failed nested validation consumed %d bytes, want atomic failure", ctx.BytesConsumed())
	}
	if ctx.RowsConsumed() != 0 {
		t.Fatalf("failed row normalization consumed %d rows, want 0 before publication", ctx.RowsConsumed())
	}

	// The source has already yielded this row. Retrying the same iterator with
	// a larger per-evaluation budget must normalize and publish the retained
	// row exactly once. NewLazyTable validates and snapshots its declared schema
	// during construction using its own constructor context. The caller's retry
	// context owns only the iterator schema index (64), normalized row (88), and
	// nested list item (64): 216 bytes. The nested item and published outer row
	// each consume one row slot.
	rowContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	if _, ok, err := iterator.Next(rowContext); err != nil || !ok {
		t.Fatalf("retry with sufficient budget: ok=%t err=%v", ok, err)
	}
	if rowContext.BytesConsumed() != 216 {
		t.Fatalf("retry consumed %d bytes, want 216 (iterator schema index + normalized row + nested list item)", rowContext.BytesConsumed())
	}
	if rowContext.RowsConsumed() != 2 {
		t.Fatalf("successful retry consumed %d rows, want nested item plus published row", rowContext.RowsConsumed())
	}
}

func TestValidatingIteratorCancellationDuringNormalizationDoesNotChargeRow(t *testing.T) {
	itemType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &itemType}
	host, cancel := context.WithCancel(context.Background())
	cancelOnFirstValue := true

	nested := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	nested.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		if cancelOnFirstValue {
			cancelOnFirstValue = false
			cancel()
		}
		return NumberFromInt64(9), true, nil
	}
	row := mustRecord(t, RecordField{Name: "items", Value: nested})
	table, err := NewLazyTable([]TableColumn{{
		Name: "items", TypeName: "list", Type: &listType,
	}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	cancelled := NewEvaluationContextWithContext(host)
	if _, ok, nextErr := iterator.Next(cancelled); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled normalization Next = (ok=%t, err=%v), want cancellation", ok, nextErr)
	}
	if got := cancelled.RowsConsumed(); got != 0 {
		t.Fatalf("cancelled normalization consumed %d rows, want 0", got)
	}

	retry := NewEvaluationContext()
	if _, ok, nextErr := iterator.Next(retry); nextErr != nil || !ok {
		t.Fatalf("retry after cancelled normalization = (ok=%t, err=%v), want retained row", ok, nextErr)
	}
	if got := retry.RowsConsumed(); got != 2 {
		t.Fatalf("successful retry consumed %d rows, want nested list item plus published row", got)
	}
}

func TestValidatingIteratorRetainsNormalizedRowAcrossPublicationBudgetRetry(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(91)})
	upstream := &validatingRetryIterator{row: row}
	iterator := &validatingTableIterator{
		inner:         upstream,
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}

	// Let normalization allocate its output, but deny admission of the outer
	// published row. The normalized row must stay pending without row charge.
	short := NewEvaluationContextWithLimits(nil, 0, 10_000)
	if _, ok, err := iterator.Next(short); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("short-budget Next = (ok=%t, err=%v), want row-budget failure", ok, err)
	}
	if got := short.BytesConsumed(); got == 0 {
		t.Fatal("normalization did not run before publication admission")
	}
	if got := short.RowsConsumed(); got != 0 {
		t.Fatalf("failed publication consumed %d rows, want 0", got)
	}

	// A new context admits the pending row. No source read or normalization
	// should be repeated, and exactly one outer row is charged.
	retry := NewEvaluationContextWithLimits(nil, 1, 10_000)
	published, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want published row", ok, err)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("retry did not receive the pending normalized row's retained-byte charge")
	}
	if got := short.BytesConsumed(); got != 64 {
		t.Fatalf("original context retained %d bytes after ownership transfer, want only 64-byte schema index", got)
	}
	if got := retry.RowsConsumed(); got != 1 {
		t.Fatalf("retry consumed %d rows, want exactly one", got)
	}
	if upstream.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want 1", upstream.nextCalls)
	}
	id, found := published.Field("id")
	if !found || id.String() != "91" {
		t.Fatalf("published id = %v found=%t, want 91", id, found)
	}
	publishedBytes := retry.BytesConsumed()
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := short.BytesConsumed(); got != 0 {
		t.Fatalf("original context retained %d bytes after Close, want 0", got)
	}
	if got := retry.BytesConsumed(); got != publishedBytes {
		t.Fatalf("published row charge changed on iterator Close: got %d, want %d", got, publishedBytes)
	}
}

func TestTableToRecordsCloseFailureIsTerminal(t *testing.T) {
	closeErr := errors.New("ToRecords source close failed")

	t.Run("source error preserves close error", func(t *testing.T) {
		sourceErr := context.Canceled
		inner := &lifecycleTestIterator{closeErr: closeErr}
		opens := 0
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			opens++
			return inner, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		state := &tableRecordsListState{table: table}
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		_, ok, err := state.next(NewEvaluationContextWithContext(cancelled), 0)
		if ok || !errors.Is(err, sourceErr) || !errors.Is(err, closeErr) {
			t.Fatalf("next = (ok=%t, err=%v), want source and close errors", ok, err)
		}
		if !state.closed {
			t.Fatal("adapter must become terminal after close failure")
		}
		_, ok, err = state.next(NewEvaluationContext(), 0)
		if ok || err != nil {
			t.Fatalf("next after terminal failure = (ok=%t, err=%v)", ok, err)
		}
		if opens != 1 {
			t.Fatalf("source opened %d times after terminal close failure, want 1", opens)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
		}
	})

	t.Run("end of stream close failure is surfaced", func(t *testing.T) {
		inner := &lifecycleTestIterator{closeErr: closeErr}
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return inner, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		state := &tableRecordsListState{table: table}
		_, ok, err := state.next(NewEvaluationContext(), 0)
		if ok || !errors.Is(err, closeErr) {
			t.Fatalf("EOF = (ok=%t, err=%v), want close error", ok, err)
		}
		if !state.closed {
			t.Fatal("adapter must become terminal after EOF close failure")
		}
		_, ok, err = state.next(NewEvaluationContext(), 0)
		if ok || err != nil {
			t.Fatalf("next after terminal EOF = (ok=%t, err=%v)", ok, err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("source close calls = %d, want 1", inner.closeCalls)
		}
	})

}

func TestTableIteratorRetainsRowWhenSharedBudgetIsExhausted(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	firstContext := NewEvaluationContextWithRowLimit(context.Background(), 1)
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%v err=%v", ok, err)
	}
	id, _ := first.Field("id")
	if id.String() != "1" {
		t.Fatalf("first row id=%s, want 1", id)
	}

	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("budget-limited Next: ok=%v err=%v, want row limit", ok, err)
	}
	if firstContext.RowsConsumed() != 1 {
		t.Fatalf("first context consumed %d rows, want 1", firstContext.RowsConsumed())
	}

	retryContext := NewEvaluationContextWithRowLimit(context.Background(), 1)
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%v err=%v", ok, err)
	}
	id, _ = second.Field("id")
	if id.String() != "2" {
		t.Fatalf("retried row id=%s, want 2 (must not skip pending row)", id)
	}
	if retryContext.RowsConsumed() != 1 {
		t.Fatalf("retry context consumed %d rows, want 1", retryContext.RowsConsumed())
	}
}

func TestTableIterateClosesPartiallyInitializedIteratorOnFactoryError(t *testing.T) {
	factoryErr := errors.New("iterator initialization failed")
	closeErr := errors.New("partial iterator cleanup failed")
	inner := &lifecycleTestIterator{closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, factoryErr
	})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := table.Iterate()
	if iterator != nil {
		t.Fatal("Iterate returned an iterator after factory failure")
	}
	if !errors.Is(err, factoryErr) || !errors.Is(err, closeErr) {
		t.Fatalf("Iterate error = %v, want factory and cleanup errors", err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("partial iterator close calls = %d, want exactly 1", inner.closeCalls)
	}
}

func TestTableIterateFactoryErrorWithoutPartialIterator(t *testing.T) {
	factoryErr := errors.New("iterator initialization failed")
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return nil, factoryErr
	})
	if err != nil {
		t.Fatal(err)
	}
	if iterator, err := table.Iterate(); iterator != nil || !errors.Is(err, factoryErr) {
		t.Fatalf("Iterate = (%v, %v), want nil iterator and factory error", iterator, err)
	}
}

func TestFusedFilterProjectRetainsRowAcrossTransientPredicateFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	source := &lifecycleTestIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "RetryOnce",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := table.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want retryable byte-budget error", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained row", ok, err)
	}
	id, found := result.Field("id")
	if !found || id.String() != "7" {
		t.Fatalf("retried row id = %v, want 7", id)
	}
	if calls != 2 {
		t.Fatalf("predicate calls = %d, want 2 (one failed attempt and one retry)", calls)
	}
	if source.index != 1 {
		t.Fatalf("source advanced to %d, want exactly one row", source.index)
	}
}

func TestFusedProjectionResumesAfterTransientFieldFailure(t *testing.T) {
	for _, mode := range []string{"project-filter", "filter-project"} {
		t.Run(mode, func(t *testing.T) {
			firstCalls := 0
			secondCalls := 0
			secondFailure := true
			row := Value{kind: KindRecord, lazyFields: []LazyRecordField{
				{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					firstCalls++
					return NumberFromInt64(1), nil
				})},
				{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					secondCalls++
					if secondFailure {
						secondFailure = false
						return Value{}, ErrEvaluationByteLimit
					}
					return NumberFromInt64(2), nil
				})},
			}}
			source := &lifecycleTestIterator{rows: []Value{row}}
			var iterator TableRowIterator
			if mode == "project-filter" {
				iterator = &projectFilterTableIterator{
					inner: source,
					names: []string{"first", "second"},
				}
			} else {
				iterator = &filterProjectTableIterator{
					inner: source,
					names: []string{"first", "second"},
				}
			}
			projected, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("first Next = (ok=%t, err=%v), want projected row", ok, err)
			}
			if firstCalls != 0 || secondCalls != 0 {
				t.Fatalf("projection eagerly forced lazy fields: first=%d second=%d", firstCalls, secondCalls)
			}
			first, found, fieldErr := projected.FieldWithContext("first", NewEvaluationContext())
			if fieldErr != nil || !found || first.String() != "1" {
				t.Fatalf("first projected field = (%v, %v, %v), want 1", first, found, fieldErr)
			}
			if _, found, fieldErr := projected.FieldWithContext("second", NewEvaluationContext()); !found || !errors.Is(fieldErr, ErrEvaluationByteLimit) {
				t.Fatalf("second projected field failure = (found=%t, err=%v), want transient field error", found, fieldErr)
			}
			second, found, fieldErr := projected.FieldWithContext("second", NewEvaluationContext())
			if fieldErr != nil || !found || second.String() != "2" {
				t.Fatalf("second projected field retry = (%v, %v, %v), want 2", second, found, fieldErr)
			}
			if firstCalls != 1 {
				t.Fatalf("first field evaluated %d times, want 1", firstCalls)
			}
			if secondCalls != 2 {
				t.Fatalf("second field evaluated %d times, want 2", secondCalls)
			}
			if source.index != 1 {
				t.Fatalf("source advanced %d times, want 1", source.index)
			}
			if err := iterator.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLazyTableOperatorLifecycleMatrix(t *testing.T) {
	row := func(id int64, label string) Value {
		return mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(id)},
			RecordField{Name: "label", Value: TextValue(label)},
		)
	}
	originalRows := []Value{row(1, "one"), row(2, "two")}
	originalSnapshots := []string{originalRows[0].String(), originalRows[1].String()}
	tests := []struct {
		name  string
		build func(*Table) (*Table, error)
	}{
		{
			name: "select rows",
			build: func(source *Table) (*Table, error) {
				predicate := FunctionValue(&NativeFunction{
					Name:           "KeepAllRows",
					Parameters:     []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
				})
				return source.SelectRowsLazy(predicate)
			},
		},
		{
			name: "add column",
			build: func(source *Table) (*Table, error) {
				generator := FunctionValue(&NativeFunction{
					Name:       "CopyID",
					Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func(args []Value) (Value, error) {
						value, found := args[0].Field("id")
						if !found {
							return Value{}, errors.New("missing id")
						}
						return value, nil
					},
				})
				return source.AddColumnLazy("copy", generator)
			},
		},
		{
			name: "transform columns",
			build: func(source *Table) (*Table, error) {
				identity := FunctionValue(&NativeFunction{
					Name:           "Identity",
					Parameters:     []NativeParameter{{Name: "value"}},
					Implementation: func(args []Value) (Value, error) { return args[0], nil },
				})
				return source.TransformColumnsLazy([]TableColumnTransform{{Column: "label", Function: identity}}, NullValue())
			},
		},
		{
			name:  "distinct",
			build: func(source *Table) (*Table, error) { return source.DistinctLazy() },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opened := make([]*lifecycleTestIterator, 0, 2)
			source, err := NewLazyTable(
				[]TableColumn{{Name: "id"}, {Name: "label"}},
				func() (TableRowIterator, error) {
					iterator := &lifecycleTestIterator{rows: append([]Value(nil), originalRows...)}
					opened = append(opened, iterator)
					return iterator, nil
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			pipeline, err := test.build(source)
			if err != nil {
				t.Fatal(err)
			}

			first, err := pipeline.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok, err := first.Next(NewEvaluationContext()); err != nil || !ok {
				t.Fatalf("first traversal Next: ok=%v err=%v", ok, err)
			}
			if err := first.Close(); err != nil {
				t.Fatalf("early Close: %v", err)
			}
			if len(opened) != 1 || opened[0].closeCalls != 1 {
				t.Fatalf("early traversal lifecycle: opened=%d closeCalls=%v", len(opened), closeCounts(opened))
			}

			materialized, err := pipeline.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatalf("second traversal: %v", err)
			}
			if materialized.RowCount() != 2 {
				t.Fatalf("second traversal rows=%d, want 2", materialized.RowCount())
			}
			if len(opened) != 2 {
				t.Fatalf("source factory calls=%d, want 2 independent traversals", len(opened))
			}
			for i, iterator := range opened {
				if iterator.closeCalls != 1 {
					t.Fatalf("source iterator %d close calls=%d, want exactly once", i, iterator.closeCalls)
				}
			}

			for i, sourceRow := range originalRows {
				if got := sourceRow.String(); got != originalSnapshots[i] {
					t.Fatalf("source row %d changed during pipeline consumption: %s, want %s", i, got, originalSnapshots[i])
				}
			}
		})
	}
}

func TestLazyOperatorPropagatesUpstreamCloseFailure(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	inner := &lifecycleTestIterator{rows: []Value{row}, closeErr: closeErr}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:           "KeepRow",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next: ok=%v err=%v", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("exhaustion Next: ok=%v err=%v, want upstream close error", ok, err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream close calls=%d, want exactly once", inner.closeCalls)
	}
}

// TestLazyTableLifecycleMatrixExtended covers blocking and streaming
// adapters that were not part of the initial row-transform lifecycle matrix.
func TestLazyTableLifecycleMatrixExtended(t *testing.T) {
	row := func(id int64, label string) Value {
		return mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(id)},
			RecordField{Name: "label", Value: TextValue(label)},
		)
	}
	originalRows := []Value{row(1, "one"), row(2, "two")}
	tests := []struct {
		name          string
		openOnIterate bool
		build         func(*Table) (*Table, error)
	}{
		{name: "slice window", openOnIterate: true, build: func(source *Table) (*Table, error) { return source.SliceRowsLazy(0, 2) }},
		{name: "remove rows", openOnIterate: true, build: func(source *Table) (*Table, error) { return source.RemoveRowsLazy(0, 0) }},
		{name: "reverse rows", openOnIterate: true, build: func(source *Table) (*Table, error) { return source.ReverseRowsLazy() }},
		{name: "local streaming group", openOnIterate: true, build: func(source *Table) (*Table, error) {
			return source.GroupLocalStreaming([]string{"label"}, nil)
		}},
		{name: "deferred global group", openOnIterate: false, build: func(source *Table) (*Table, error) {
			return source.GroupLazy([]string{"label"}, nil, GroupKindGlobal)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opened := make([]*lifecycleTestIterator, 0, 2)
			source, err := NewLazyTable(
				[]TableColumn{{Name: "id"}, {Name: "label"}},
				func() (TableRowIterator, error) {
					iterator := &lifecycleTestIterator{rows: append([]Value(nil), originalRows...)}
					opened = append(opened, iterator)
					return iterator, nil
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			pipeline, err := test.build(source)
			if err != nil {
				t.Fatal(err)
			}
			if len(opened) != 0 {
				t.Fatalf("pipeline construction opened source %d times", len(opened))
			}
			first, err := pipeline.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			wantOpened := 0
			if test.openOnIterate {
				wantOpened = 1
			}
			if len(opened) != wantOpened {
				t.Fatalf("first Iterate opened source %d times, want %d", len(opened), wantOpened)
			}
			if _, ok, err := first.Next(NewEvaluationContext()); err != nil || !ok {
				t.Fatalf("first traversal Next: ok=%v err=%v", ok, err)
			}
			if len(opened) != 1 {
				t.Fatalf("first traversal Next opened source %d times, want 1", len(opened))
			}
			if err := first.Close(); err != nil {
				t.Fatalf("early Close: %v", err)
			}
			if opened[0].closeCalls != 1 {
				t.Fatalf("early traversal source close calls=%d, want 1", opened[0].closeCalls)
			}
			result, err := pipeline.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatalf("second traversal: %v", err)
			}
			if result.RowCount() != 2 {
				t.Fatalf("second traversal rows=%d, want 2", result.RowCount())
			}
			if len(opened) != 2 {
				t.Fatalf("source factory calls=%d, want 2 independent traversals", len(opened))
			}
			for i, iterator := range opened {
				if iterator.closeCalls != 1 {
					t.Fatalf("source iterator %d close calls=%d, want exactly once", i, iterator.closeCalls)
				}
			}
		})
	}
}

// A close failure during a blocking operator's source scan must be surfaced
// and must not trigger a second upstream Close when the wrapper is closed.
func TestBlockingLazyOperatorsSurfaceSourceCloseFailure(t *testing.T) {
	closeErr := errors.New("blocking source close failed")
	tests := []struct {
		name  string
		build func(*Table) (*Table, error)
	}{
		{name: "reverse", build: func(source *Table) (*Table, error) { return source.ReverseRowsLazy() }},
		{name: "global group", build: func(source *Table) (*Table, error) {
			return source.GroupLazy([]string{"id"}, nil, GroupKindGlobal)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
			inner := &lifecycleTestIterator{rows: []Value{row}, closeErr: closeErr}
			source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return inner, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			pipeline, err := test.build(source)
			if err != nil {
				t.Fatal(err)
			}
			iterator, err := pipeline.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			_, _, nextErr := iterator.Next(NewEvaluationContext())
			if !errors.Is(nextErr, closeErr) {
				t.Fatalf("blocking Next error=%v, want source close failure", nextErr)
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
			}
			_ = iterator.Close()
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls after wrapper Close=%d, want still 1", inner.closeCalls)
			}
		})
	}
}

type terminalFailureTableIterator struct {
	nextErr    error
	closeErr   error
	closeCalls int
}

func (it *terminalFailureTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.nextErr
}

func (it *terminalFailureTableIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *terminalFailureTableIterator) tableIteratorCleanupPending() bool { return false }

func TestNestedLazyIteratorCleanupOnEOFAndReadError(t *testing.T) {
	wrap := func(inner TableRowIterator) TableRowIterator {
		first := &transformTableIterator{
			inner:     inner,
			label:     "nested transform 1",
			transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		}
		second := &transformTableIterator{
			inner:     first,
			label:     "nested transform 2",
			transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		}
		return &transformTableIterator{
			inner:     second,
			label:     "nested transform 3",
			transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		}
	}

	t.Run("EOF", func(t *testing.T) {
		closeErr := errors.New("nested EOF cleanup failed")
		inner := &lifecycleTestIterator{closeErr: closeErr}
		iterator := &validatingTableIterator{inner: wrap(inner), columns: []TableColumn{{Name: "id"}}}
		for attempt := 1; attempt <= 2; attempt++ {
			_, ok, err := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(err, closeErr) {
				t.Fatalf("EOF attempt %d: ok=%v err=%v, want nested cleanup error", attempt, ok, err)
			}
		}
		if inner.closeCalls != 1 {
			t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
		}
	})

	t.Run("source read error", func(t *testing.T) {
		readErr := errors.New("nested source read failed")
		closeErr := errors.New("nested read cleanup failed")
		inner := &lifecycleTestIterator{nextErr: readErr, closeErr: closeErr}
		iterator := &validatingTableIterator{inner: wrap(inner), columns: []TableColumn{{Name: "id"}}}
		for attempt := 1; attempt <= 2; attempt++ {
			_, ok, err := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
				t.Fatalf("read error attempt %d: ok=%v err=%v, want read and cleanup causes", attempt, ok, err)
			}
		}
		if inner.closeCalls != 1 {
			t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
		}
	})
}

func TestValidatingIteratorCancellationRetainsRowAndExplicitCloseJoinsErrors(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closeErr := errors.New("cancelled source cleanup failed")
	inner := &lifecycleTestIterator{
		rows:      []Value{row},
		closeErr:  closeErr,
		afterNext: cancel,
	}
	iterator := &validatingTableIterator{inner: inner, columns: []TableColumn{{Name: "id"}}}
	eval := NewEvaluationContextWithContext(ctx)

	if _, ok, err := iterator.Next(eval); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%v err=%v, want cancellation after source acquisition", ok, err)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 0 {
		t.Fatalf("after cancellation source Next/Close=%d/%d, want 1/0", inner.nextCalls, inner.closeCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%v err=%v, want retained row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "1" {
		t.Fatalf("retry row id=%v found=%t, want 1", id, found)
	}
	if inner.nextCalls != 1 {
		t.Fatalf("source Next calls after retry=%d, want 1", inner.nextCalls)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("Close attempt %d: %v, want cleanup cause", attempt, err)
		}
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
	}
}

func TestValidatingIteratorCachesJoinedTerminalAndCloseErrors(t *testing.T) {
	nextErr := errors.New("source read failed")
	closeErr := errors.New("source close failed")
	inner := &terminalFailureTableIterator{nextErr: nextErr, closeErr: closeErr}
	iterator := &validatingTableIterator{inner: inner, columns: []TableColumn{{Name: "id"}}}

	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, nextErr) || !errors.Is(err, closeErr) {
			t.Fatalf("Next attempt %d: ok=%v err=%v; want both read and close causes", attempt, ok, err)
		}
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want exactly once", inner.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("explicit Close after terminal failure=%v, want cached close error", err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls after repeated Close=%d, want exactly once", inner.closeCalls)
	}
}

func TestValidatingIteratorCachesValidationAndCloseErrors(t *testing.T) {
	invalidRow := mustRecord(t, RecordField{Name: "other", Value: NumberFromInt64(1)})
	closeErr := errors.New("validation source close failed")
	inner := &lifecycleTestIterator{rows: []Value{invalidRow}, closeErr: closeErr}
	iterator := &validatingTableIterator{
		inner:         inner,
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}

	var firstErr error
	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || err == nil || !errors.Is(err, closeErr) {
			t.Fatalf("Next attempt %d: ok=%v err=%v; want validation and close failure", attempt, ok, err)
		}
		if attempt == 1 {
			firstErr = err
		} else if err.Error() != firstErr.Error() {
			t.Fatalf("terminal error changed on replay: first=%v second=%v", firstErr, err)
		}
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want exactly once", inner.closeCalls)
	}
}

// resultTableIterator deliberately exercises the invalid-but-defensive
// iterator case where Next reports both a value and an error.
type resultTableIterator struct {
	row        Value
	ok         bool
	nextErr    error
	closeErr   error
	closeCalls int
}

func (it *resultTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return it.row, it.ok, it.nextErr
}
func (it *resultTableIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *resultTableIterator) tableIteratorCleanupPending() bool { return false }

func TestValidatingIteratorLifecycleProtocolMatrix(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	columns := []TableColumn{{Name: "id"}}

	t.Run("close before first Next", func(t *testing.T) {
		inner := &lifecycleTestIterator{rows: []Value{row}}
		iterator := &validatingTableIterator{inner: inner, columns: columns}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
			t.Fatalf("Next after Close: ok=%v err=%v, want clean closed state", ok, err)
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("Close calls=%d, want 1", inner.closeCalls)
		}
	})

	t.Run("repeated EOF", func(t *testing.T) {
		inner := &lifecycleTestIterator{}
		iterator := &validatingTableIterator{inner: inner, columns: columns}
		for i := 0; i < 3; i++ {
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
				t.Fatalf("EOF attempt %d: ok=%v err=%v", i+1, ok, err)
			}
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("Close calls=%d, want 1", inner.closeCalls)
		}
	})

	t.Run("EOF close error is replayed", func(t *testing.T) {
		closeErr := errors.New("EOF cleanup failed")
		inner := &lifecycleTestIterator{closeErr: closeErr}
		iterator := &validatingTableIterator{inner: inner, columns: columns}
		for i := 0; i < 3; i++ {
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
				t.Fatalf("EOF attempt %d: ok=%v err=%v, want close error", i+1, ok, err)
			}
		}
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("Close=%v, want close error", err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("Close calls=%d, want 1", inner.closeCalls)
		}
	})

	t.Run("explicit close error is stable", func(t *testing.T) {
		closeErr := errors.New("early cleanup failed")
		inner := &lifecycleTestIterator{rows: []Value{row}, closeErr: closeErr}
		iterator := &validatingTableIterator{inner: inner, columns: columns}
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("Close=%v, want close error", err)
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next after failed Close: ok=%v err=%v", ok, err)
		}
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("repeated Close=%v, want same close error", err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("Close calls=%d, want 1", inner.closeCalls)
		}
	})

	t.Run("error never yields a row", func(t *testing.T) {
		sourceErr := errors.New("source returned value with error")
		inner := &resultTableIterator{row: row, ok: true, nextErr: sourceErr}
		iterator := &validatingTableIterator{inner: inner, columns: columns}
		value, ok, err := iterator.Next(NewEvaluationContext())
		if ok || value.kind != 0 || !errors.Is(err, sourceErr) {
			t.Fatalf("Next: value=%v ok=%v err=%v; an errored read must not expose a row", value, ok, err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("Close calls=%d, want 1", inner.closeCalls)
		}
	})
}

func TestFilterTableIteratorRetainsRowAfterTransientPredicateFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(17)})
	source := &lifecycleTestIterator{rows: []Value{row}}
	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "RetryFilter",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return LogicalValue(true), nil
		},
	})
	iterator := &filterTableIterator{inner: source, predicate: predicate}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want retryable byte-budget error", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err)
	}
	id, found := result.Field("id")
	if !found || id.String() != "17" {
		t.Fatalf("retried row id=%v, want 17", id)
	}
	if calls != 2 {
		t.Fatalf("predicate calls=%d, want 2", calls)
	}
	if source.index != 1 {
		t.Fatalf("source advanced %d rows, want exactly 1", source.index)
	}
	if iterator.hasPendingRow {
		t.Fatal("successful retry must clear the pending row")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestFilterTableIteratorCloseReleasesPendingRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source := &lifecycleTestIterator{rows: []Value{row}}
	predicate := FunctionValue(&NativeFunction{
		Name:           "AlwaysRetry",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return Value{}, ErrEvaluationByteLimit },
	})
	iterator := &filterTableIterator{inner: source, predicate: predicate}
	if _, _, err := iterator.Next(NewEvaluationContext()); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next error=%v, want retryable budget error", err)
	}
	if !iterator.hasPendingRow {
		t.Fatal("expected pending row before Close")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.hasPendingRow || iterator.pendingRow.kind != 0 {
		t.Fatal("Close must release the pending row")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestTableMaterializeBudgetsOwnedSchemaAndRowSlots(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	limited := NewEvaluationContextWithLimits(nil, 10, 87)
	if _, err := table.Materialize(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Materialize with 87-byte limit = %v, want byte budget error", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("limited bytes consumed = %d, want 0 after failed materialization rolls back schema reservation", got)
	}

	// Peak usage includes the materialized snapshot schema, validating
	// iterator lookup index, normalized row, and materialized result slot.
	// Normalization staging is refunded before Next publishes the row, so it
	// does not overlap the materialized result-slot reservation. Iterator-owned
	// charges are refunded on Close; only detached schema and result slot remain.
	const (
		materializedSchemaBytes int64 = 64
		iteratorIndexBytes      int64 = 64
		normalizedRowBytes      int64 = 88
		resultRowSlotBytes      int64 = 24
	)
	singleRowPeakBudget := materializedSchemaBytes + iteratorIndexBytes +
		normalizedRowBytes + resultRowSlotBytes
	if got, want := singleRowPeakBudget, int64(240); got != want {
		t.Fatalf("single-row peak budget = %d, want %d", got, want)
	}
	allowed := NewEvaluationContextWithLimits(nil, 10, singleRowPeakBudget)
	materialized, err := table.Materialize(allowed, 0)
	if err != nil {
		t.Fatalf("Materialize with exact %d-byte peak budget: %v", singleRowPeakBudget, err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("materialized rows = %d, want 1", materialized.RowCount())
	}
	if got := allowed.BytesConsumed(); got != materializedSchemaBytes+resultRowSlotBytes {
		t.Fatalf("successful bytes consumed = %d, want %d for detached schema and one retained row slot", got, materializedSchemaBytes+resultRowSlotBytes)
	}

	// One byte below the full traversal peak must fail after intermediate
	// iterator/schema/row reservations have been acquired, and the failed
	// materialization must roll all of them back rather than leave a partial
	// balance in the caller's context.
	underBudget := NewEvaluationContextWithLimits(nil, 10, singleRowPeakBudget-1)
	if partial, err := table.Materialize(underBudget, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Materialize with %d-byte peak budget = (%v, %v), want byte budget error", singleRowPeakBudget-1, partial, err)
	} else if partial != nil {
		t.Fatalf("under-budget Materialize returned partial snapshot %v", partial)
	}
	if got := underBudget.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after peak-budget rollback = %d, want 0", got)
	}

	// Each source row's normalized representation and staging allocation is
	// released before the next row is requested, while every materialized
	// result slot remains retained. The second row therefore raises the peak
	// by exactly one additional 24-byte output slot, not by another complete
	// normalized-row allocation.
	secondRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	multiRowTable, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row, secondRow}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	multiRowPeakBudget := materializedSchemaBytes + iteratorIndexBytes +
		normalizedRowBytes + 2*resultRowSlotBytes
	if got, want := multiRowPeakBudget, int64(264); got != want {
		t.Fatalf("two-row peak budget = %d, want %d", got, want)
	}
	multiRowContext := NewEvaluationContextWithLimits(nil, 10, multiRowPeakBudget)
	multiRowSnapshot, err := multiRowTable.Materialize(multiRowContext, 0)
	if err != nil {
		t.Fatalf("Materialize two rows with exact %d-byte peak budget: %v", multiRowPeakBudget, err)
	}
	if multiRowSnapshot.RowCount() != 2 {
		t.Fatalf("two-row materialized rows = %d, want 2", multiRowSnapshot.RowCount())
	}
	if got, want := multiRowContext.BytesConsumed(), materializedSchemaBytes+2*resultRowSlotBytes; got != want {
		t.Fatalf("two-row retained bytes = %d, want %d for detached schema and two result slots", got, want)
	}

	multiRowUnderBudget := NewEvaluationContextWithLimits(nil, 10, multiRowPeakBudget-1)
	if partial, err := multiRowTable.Materialize(multiRowUnderBudget, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Materialize two rows with %d-byte peak budget = (%v, %v), want byte budget error", multiRowPeakBudget-1, partial, err)
	} else if partial != nil {
		t.Fatalf("under-budget two-row Materialize returned partial snapshot %v", partial)
	}
	if got := multiRowUnderBudget.BytesConsumed(); got != 0 {
		t.Fatalf("two-row bytes consumed after peak-budget rollback = %d, want 0", got)
	}

	value, found, err := materialized.rows[0].FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || value.String() != "1" {
		t.Fatalf("materialized row id = %v found=%t err=%v, want 1", value, found, err)
	}
}

func TestCountRowsDoesNotDuplicateEOFCloseError(t *testing.T) {
	closeErr := errors.New("count rows source close failed")
	inner := &lifecycleTestIterator{closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	count, err := table.CountRows(NewEvaluationContext())
	if count != 0 {
		t.Fatalf("CountRows = %d, want 0", count)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("CountRows error = %v, want close error", err)
	}
	if err.Error() != closeErr.Error() {
		t.Fatalf("CountRows error = %q, want single close error %q", err, closeErr)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", inner.closeCalls)
	}
}

func TestCountRowsCancellationJoinsSourceCloseError(t *testing.T) {
	closeErr := errors.New("cancelled count source close failed")
	inner := &lifecycleTestIterator{closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = table.CountRows(NewEvaluationContextWithContext(hostContext))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("CountRows error = %v, want cancellation", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("CountRows error = %v, want source cleanup error", err)
	}
	if inner.nextCalls != 0 {
		t.Fatalf("source Next calls = %d, want 0 after pre-cancellation", inner.nextCalls)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", inner.closeCalls)
	}
}

func TestDistinctIteratorClosesSourceAtEOFAndReplaysCloseError(t *testing.T) {
	closeErr := errors.New("distinct source close failed")
	source := &lifecycleTestIterator{closeErr: closeErr}
	iterator := &distinctTableIterator{inner: source}

	for attempt := 1; attempt <= 2; attempt++ {
		if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next attempt %d = (ok=%t, err=%v), want EOF cleanup error", attempt, ok, err)
		}
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want exactly 1", source.nextCalls)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close after EOF = %v, want original close error", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after repeated Close = %d, want 1", source.closeCalls)
	}
}

func TestFusedFilterRetainsPredicateCursorAfterTransientFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(23)})
	source := &lifecycleTestIterator{rows: []Value{row}}
	firstCalls := 0
	secondCalls := 0
	first := FunctionValue(&NativeFunction{
		Name:       "FirstPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			firstCalls++
			return LogicalValue(true), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name:       "SecondPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return LogicalValue(true), nil
		},
	})
	iterator := &fusedFilterTableIterator{
		inner:      source,
		predicates: []Value{first, second},
		indexes:    []int{0, 0},
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want retryable byte-budget error", ok, err)
	}
	if !iterator.hasPendingRow || iterator.predicateCursor != 1 {
		t.Fatalf("pending execution state: hasRow=%t cursor=%d, want retained row at predicate 1",
			iterator.hasPendingRow, iterator.predicateCursor)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want retained row", ok, err)
	}
	id, found := result.Field("id")
	if !found || id.String() != "23" {
		t.Fatalf("retried row id=%v, want 23", id)
	}
	if firstCalls != 1 {
		t.Fatalf("first predicate calls=%d, want 1 (committed predicate must not be replayed)", firstCalls)
	}
	if secondCalls != 2 {
		t.Fatalf("second predicate calls=%d, want 2 (one failed attempt and one retry)", secondCalls)
	}
	if source.index != 1 {
		t.Fatalf("source advanced %d rows, want exactly 1", source.index)
	}
	if iterator.hasPendingRow || iterator.predicateCursor != 0 {
		t.Fatalf("successful retry did not clear pending state: hasRow=%t cursor=%d",
			iterator.hasPendingRow, iterator.predicateCursor)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestTableIteratorCloseReleasesOwnedExecutionState(t *testing.T) {
	predicate := FunctionValue(&NativeFunction{
		Name:           "RetainedPredicate",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	transform := func(row Value, _ *EvaluationContext) (Value, error) { return row, nil }
	factories := []struct {
		name  string
		make  func(TableRowIterator) TableRowIterator
		check func(TableRowIterator) bool
	}{
		{
			name: "fused filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{predicate}, indexes: []int{0}, nodeIDs: map[string]string{"Filter": "f"}}
			},
			check: func(value TableRowIterator) bool {
				it := value.(*fusedFilterTableIterator)
				return it.predicates == nil && it.indexes == nil
			},
		},
		{
			name: "project filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0}, nodeIDs: map[string]string{"Filter": "f"}}
			},
			check: func(value TableRowIterator) bool {
				it := value.(*projectFilterTableIterator)
				return it.names == nil && it.predicates == nil && it.indexes == nil
			},
		},
		{
			name: "filter project",
			make: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0}, nodeIDs: map[string]string{"Project": "p"}}
			},
			check: func(value TableRowIterator) bool {
				it := value.(*filterProjectTableIterator)
				return it.names == nil && it.predicates == nil && it.indexes == nil
			},
		},
		{
			name: "transform",
			make: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner, transform: transform}
			},
			check: func(value TableRowIterator) bool { return value.(*transformTableIterator).transform == nil },
		},
		{
			name: "distinct",
			make: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner, keyNames: []string{"id"}, seen: map[string]struct{}{"key": {}}, fallback: []Value{NumberFromInt64(1)}}
			},
			check: func(value TableRowIterator) bool {
				it := value.(*distinctTableIterator)
				return it.keyNames == nil && it.seen == nil && it.fallback == nil
			},
		},
		{
			name: "project distinct",
			make: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: map[string]struct{}{"key": {}}, fallback: []Value{NumberFromInt64(1)}},
				}
			},
			check: func(value TableRowIterator) bool {
				it := value.(*projectDistinctTableIterator)
				return it.names == nil && it.distinct.keyNames == nil && it.distinct.seen == nil && it.distinct.fallback == nil
			},
		},
	}
	for _, factory := range factories {
		t.Run(factory.name, func(t *testing.T) {
			source := &lifecycleTestIterator{}
			iterator := factory.make(source)
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if !factory.check(iterator) {
				t.Fatal("Close retained operator-owned callbacks or working state")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls=%d, want exactly 1", source.closeCalls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("repeated Close: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("repeated Close reached upstream %d times, want 1", source.closeCalls)
			}
		})
	}
}

func TestFusedFilterClosePreservesDeferredNodeTiming(t *testing.T) {
	stats := newTableExecutionStats()
	source := &lifecycleTestIterator{}
	iterator := &fusedFilterTableIterator{
		inner: source,
		predicates: []Value{FunctionValue(&NativeFunction{
			Name:           "NeverCalled",
			Parameters:     []NativeParameter{{Name: "row"}},
			Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
		})},
		indexes: []int{0},
		stats:   stats,
		nodeIDs: map[string]string{"Filter": "filter-node"},
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next at EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	snapshot := stats.Snapshot()
	if snapshot.Nodes["filter-node"].ElapsedNanoseconds == 0 {
		t.Fatalf("deferred Filter timing was not attributed to its node after EOF Close: %+v", snapshot.Nodes)
	}
	if iterator.nodeIDs != nil || iterator.stats != nil {
		t.Fatal("Close retained node routing or diagnostics after attributing deferred timing")
	}
	if iterator.predicates != nil || iterator.indexes != nil {
		t.Fatal("Close retained predicate execution state")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", source.closeCalls)
	}
}

func TestFusedFilterMatchesNestedFiltersForRowsAndSideEffects(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	}
	makePredicates := func(log *[][]string) []Value {
		first := FunctionValue(&NativeFunction{
			Name:       "KeepEven",
			Parameters: []NativeParameter{{Name: "row"}},
			Implementation: func(args []Value) (Value, error) {
				id, _ := args[0].Field("id")
				*log = append(*log, []string{"first", id.String()})
				return LogicalValue(id.String() == "2" || id.String() == "4"), nil
			},
		})
		second := FunctionValue(&NativeFunction{
			Name:       "KeepFour",
			Parameters: []NativeParameter{{Name: "row"}},
			Implementation: func(args []Value) (Value, error) {
				id, _ := args[0].Field("id")
				*log = append(*log, []string{"second", id.String()})
				return LogicalValue(id.String() == "4"), nil
			},
		})
		return []Value{first, second}
	}
	collect := func(iterator TableRowIterator) ([]string, error) {
		defer iterator.Close()
		var ids []string
		for {
			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil {
				return ids, err
			}
			if !ok {
				return ids, nil
			}
			id, _ := row.Field("id")
			ids = append(ids, id.String())
		}
	}
	var nestedLog, fusedLog [][]string
	nestedPredicates := makePredicates(&nestedLog)
	nested := TableRowIterator(&filterTableIterator{
		inner:     &filterTableIterator{inner: &sliceTableIterator{rows: rows}, predicate: nestedPredicates[0]},
		predicate: nestedPredicates[1],
	})
	fusedPredicates := makePredicates(&fusedLog)
	fused := TableRowIterator(&fusedFilterTableIterator{
		inner:      &sliceTableIterator{rows: rows},
		predicates: fusedPredicates,
		indexes:    []int{0, 0},
	})
	nestedRows, nestedErr := collect(nested)
	fusedRows, fusedErr := collect(fused)
	if (nestedErr == nil) != (fusedErr == nil) {
		t.Fatalf("error presence differs: nested=%v fused=%v", nestedErr, fusedErr)
	}
	if strings.Join(nestedRows, ",") != strings.Join(fusedRows, ",") {
		t.Fatalf("rows differ: nested=%v fused=%v", nestedRows, fusedRows)
	}
	if len(nestedLog) != len(fusedLog) {
		t.Fatalf("callback count differs: nested=%v fused=%v", nestedLog, fusedLog)
	}
	for i := range nestedLog {
		if strings.Join(nestedLog[i], ":") != strings.Join(fusedLog[i], ":") {
			t.Fatalf("callback order differs at %d: nested=%v fused=%v", i, nestedLog, fusedLog)
		}
	}
	if got := strings.Join(fusedRows, ","); got != "4" {
		t.Fatalf("fused output = %q, want 4", got)
	}
}

func TestFusedProjectFilterOrdersMatchUnfusedPipelines(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "unused", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "unused", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "unused", Value: TextValue("c")}),
	}
	makeProjection := func(log *[]string) func(Value, *EvaluationContext) (Value, error) {
		return func(row Value, context *EvaluationContext) (Value, error) {
			id, found, err := row.FieldWithContext("id", context)
			if err != nil {
				return Value{}, err
			}
			if !found {
				return Value{}, errors.New("missing id")
			}
			*log = append(*log, id.String())
			return RecordValue(RecordField{Name: "id", Value: id})
		}
	}
	makePredicate := func(log *[]string) Value {
		return FunctionValue(&NativeFunction{
			Name:       "KeepNonFirst",
			Parameters: []NativeParameter{{Name: "row"}},
			Implementation: func(args []Value) (Value, error) {
				id, _ := args[0].Field("id")
				*log = append(*log, id.String())
				return LogicalValue(id.String() != "1"), nil
			},
		})
	}
	collect := func(iterator TableRowIterator) ([]string, error) {
		defer iterator.Close()
		var result []string
		for {
			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil {
				return result, err
			}
			if !ok {
				return result, nil
			}
			id, _ := row.Field("id")
			result = append(result, id.String())
		}
	}

	t.Run("project then filter", func(t *testing.T) {
		var baselineProjection, fusedProjection, baselinePredicate, fusedPredicate []string
		baseline := TableRowIterator(&filterTableIterator{
			inner:     &transformTableIterator{inner: &sliceTableIterator{rows: rows}, transform: makeProjection(&baselineProjection), label: "test projection"},
			predicate: makePredicate(&baselinePredicate),
		})
		fused := TableRowIterator(&projectFilterTableIterator{
			inner: &sliceTableIterator{rows: rows}, names: []string{"id"},
			predicates: []Value{makePredicate(&fusedPredicate)}, indexes: []int{0},
		})
		baselineRows, baselineErr := collect(baseline)
		fusedRows, fusedErr := collect(fused)
		if (baselineErr == nil) != (fusedErr == nil) || strings.Join(baselineRows, ",") != strings.Join(fusedRows, ",") {
			t.Fatalf("baseline=(%v,%v), fused=(%v,%v)", baselineRows, baselineErr, fusedRows, fusedErr)
		}
		if strings.Join(baselineProjection, ",") != "1,2,3" || len(fusedProjection) != 0 {
			t.Fatalf("unexpected projection instrumentation: baseline=%v fused=%v", baselineProjection, fusedProjection)
		}
		if strings.Join(baselinePredicate, ",") != strings.Join(fusedPredicate, ",") {
			t.Fatalf("predicate side effects differ: baseline=%v fused=%v", baselinePredicate, fusedPredicate)
		}
		if got := strings.Join(fusedRows, ","); got != "2,3" {
			t.Fatalf("output = %q, want 2,3", got)
		}
	})

	t.Run("filter then project", func(t *testing.T) {
		var baselineProjection, fusedPredicate []string
		baseline := TableRowIterator(&transformTableIterator{
			inner: &filterTableIterator{inner: &sliceTableIterator{rows: rows}, predicate: makePredicate(&baselineProjection)},
			transform: func(row Value, context *EvaluationContext) (Value, error) {
				id, found, err := row.FieldWithContext("id", context)
				if err != nil {
					return Value{}, err
				}
				if !found {
					return Value{}, errors.New("missing id")
				}
				return RecordValue(RecordField{Name: "id", Value: id})
			},
			label: "test projection",
		})
		fused := TableRowIterator(&filterProjectTableIterator{
			inner: &sliceTableIterator{rows: rows}, names: []string{"id"},
			predicates: []Value{makePredicate(&fusedPredicate)}, indexes: []int{0},
		})
		baselineRows, baselineErr := collect(baseline)
		fusedRows, fusedErr := collect(fused)
		if (baselineErr == nil) != (fusedErr == nil) || strings.Join(baselineRows, ",") != strings.Join(fusedRows, ",") {
			t.Fatalf("baseline=(%v,%v), fused=(%v,%v)", baselineRows, baselineErr, fusedRows, fusedErr)
		}
		if strings.Join(baselineProjection, ",") != strings.Join(fusedPredicate, ",") {
			t.Fatalf("predicate side effects differ: baseline=%v fused=%v", baselineProjection, fusedPredicate)
		}
		if got := strings.Join(fusedRows, ","); got != "2,3" {
			t.Fatalf("output = %q, want 2,3", got)
		}
	})
}

func TestFilterIteratorCloseDetachesSourceAndReplaysCloseError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	closeErr := errors.New("underlying close failed")
	source := &countingTableIterator{rows: []Value{row}, closeErr: closeErr}
	predicate := FunctionValue(&NativeFunction{
		Name:           "RetainedPredicate",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	iterator := &filterTableIterator{inner: source, predicate: predicate}

	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("first Close error=%v, want underlying close error", err)
	}
	if iterator.inner != nil {
		t.Fatal("closed filter iterator still retains its upstream iterator")
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls=%d, want 1", source.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("second Close error=%v, want replayed close error", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls after repeated Close=%d, want 1", source.closeCalls)
	}
}

func TestValidatingIteratorCloseDetachesSourceAndSchema(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source := &countingTableIterator{rows: []Value{row}}
	iterator := &validatingTableIterator{
		inner:         source,
		columns:       []TableColumn{{Name: "id", TypeName: "number"}},
		normalizeRows: true,
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.inner != nil {
		t.Fatal("closed validating iterator still retains its upstream iterator")
	}
	if iterator.columns != nil {
		t.Fatal("closed validating iterator still retains its schema")
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls=%d, want 1", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls after repeated Close=%d, want 1", source.closeCalls)
	}
}

func TestTransformIteratorCloseDetachesSourceAndCallback(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source := &countingTableIterator{rows: []Value{row}}
	transform := func(Value, *EvaluationContext) (Value, error) { return NullValue(), nil }
	iterator := &transformTableIterator{inner: source, transform: transform}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.inner != nil {
		t.Fatal("closed transform iterator still retains its upstream iterator")
	}
	if iterator.transform != nil {
		t.Fatal("closed transform iterator still retains its callback")
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls=%d, want 1", source.closeCalls)
	}
}

func TestEarlyCloseErrorIsReturnedBySubsequentNext(t *testing.T) {
	closeErr := errors.New("early close failed")
	source := &countingTableIterator{closeErr: closeErr}
	predicate := FunctionValue(&NativeFunction{
		Name:           "Predicate",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	filter := &filterTableIterator{inner: source, predicate: predicate}
	if err := filter.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close error=%v, want source close error", err)
	}
	if _, ok, err := filter.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("Next after early Close = (ok=%t, err=%v), want cached close error", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestTransformEarlyCloseErrorIsReturnedBySubsequentNext(t *testing.T) {
	closeErr := errors.New("transform source close failed")
	source := &countingTableIterator{closeErr: closeErr}
	iterator := &transformTableIterator{
		inner:     source,
		transform: func(row Value, context *EvaluationContext) (Value, error) { return row, nil },
		label:     "test transform",
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close error=%v, want source close error", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("Next after early Close = (ok=%t, err=%v), want cached close error", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestNestedIteratorWrappersPreserveCloseErrorAndCloseSourceOnce(t *testing.T) {
	closeErr := errors.New("nested source close failed")
	source := &lifecycleTestIterator{closeErr: closeErr}
	inner := &transformTableIterator{
		inner:     source,
		transform: func(row Value, context *EvaluationContext) (Value, error) { return row, nil },
		label:     "inner transform",
	}
	outer := &filterTableIterator{inner: inner}

	if err := outer.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("outer Close error=%v, want nested source close error", err)
	}
	if inner.inner != nil {
		t.Fatal("inner wrapper retained its source after outer Close")
	}
	if outer.inner != nil {
		t.Fatal("outer wrapper retained inner wrapper after Close")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
	if _, ok, err := outer.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("outer Next after Close=(ok=%v, err=%v), want nested close error", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after Next=%d, want exactly 1", source.closeCalls)
	}
}

type panicCallbackTableIterator struct {
	nextCalls  int
	closeCalls int
	panicNext  bool
	panicClose bool
}

func (it *panicCallbackTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.panicNext {
		panic("source next exploded")
	}
	return Value{}, false, nil
}
func (it *panicCallbackTableIterator) Close() error {
	it.closeCalls++
	if it.panicClose {
		panic("source close exploded")
	}
	return nil
}

func (it *panicCallbackTableIterator) tableIteratorCleanupPending() bool { return false }

func TestLazyTableIteratorNextPanicIsReturnedAsErrorAndClosed(t *testing.T) {
	sourceIterator := &panicCallbackTableIterator{panicNext: true}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return sourceIterator, nil })
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, nextErr := iterator.Next(NewEvaluationContext())
	if ok {
		t.Fatal("Next returned a row after source panic")
	}
	if nextErr == nil || !strings.Contains(nextErr.Error(), "table iterator Next panicked: source next exploded") {
		t.Fatalf("Next error=%v, want recovered source panic", nextErr)
	}
	if sourceIterator.nextCalls != 1 {
		t.Fatalf("source Next calls=%d, want 1", sourceIterator.nextCalls)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", sourceIterator.closeCalls)
	}
	if closeErr := iterator.Close(); closeErr == nil || !strings.Contains(closeErr.Error(), "table iterator Next panicked: source next exploded") {
		t.Fatalf("repeated Close error=%v, want stable terminal panic diagnostic", closeErr)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls after repeated close=%d, want 1", sourceIterator.closeCalls)
	}
}

func TestLazyTableIteratorClosePanicIsReturnedAndNotRetried(t *testing.T) {
	sourceIterator := &panicCallbackTableIterator{panicClose: true}
	table, err := NewLazyTable(nil, func() (TableRowIterator, error) { return sourceIterator, nil })
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	closeErr := iterator.Close()
	if closeErr == nil || !strings.Contains(closeErr.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("Close error=%v, want recovered source close panic", closeErr)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", sourceIterator.closeCalls)
	}
	if repeated := iterator.Close(); repeated == nil || !strings.Contains(repeated.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("repeated Close error=%v, want cached panic error", repeated)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls after repeated close=%d, want 1", sourceIterator.closeCalls)
	}
}

func TestLazyTableIteratorFactoryPanicReturnsError(t *testing.T) {
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		panic("factory initialization exploded")
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if iterator != nil {
		t.Fatal("Iterate returned an iterator after factory panic")
	}
	if err == nil || !strings.Contains(err.Error(), "table iterator factory panicked: factory initialization exploded") {
		t.Fatalf("Iterate error=%v, want recovered factory panic", err)
	}
}

func TestLazyTableFactoryErrorClosesPartialIteratorAndContainsClosePanic(t *testing.T) {
	factoryErr := errors.New("factory initialization failed")
	partial := &panicCallbackTableIterator{panicClose: true}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return partial, factoryErr
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if iterator != nil {
		t.Fatal("Iterate returned an iterator after factory error")
	}
	if !errors.Is(err, factoryErr) {
		t.Fatalf("Iterate error=%v, want original factory error", err)
	}
	if !strings.Contains(err.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("Iterate error=%v, want partial iterator cleanup panic", err)
	}
	if partial.closeCalls != 1 {
		t.Fatalf("partial iterator Close calls=%d, want 1", partial.closeCalls)
	}
}

func TestTableRecordsListStateContainsIteratorClosePanic(t *testing.T) {
	source := &panicCallbackTableIterator{panicClose: true}
	state := &tableRecordsListState{iterator: source}
	err := state.closeIterator()
	if err == nil || !strings.Contains(err.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("closeIterator error=%v, want recovered close panic", err)
	}
	if state.iterator != nil {
		t.Fatal("state retained iterator after close panic")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
	if repeated := state.closeIterator(); repeated == nil ||
		!strings.Contains(repeated.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("repeated closeIterator error=%v, want cached close panic diagnostic", repeated)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after repeat=%d, want 1", source.closeCalls)
	}
}

func TestLazyTableTraversalsOwnIndependentIteratorLifecycles(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	var sources []*countingTableIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source := &countingTableIterator{rows: append([]Value(nil), rows...)}
		sources = append(sources, source)
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("factory calls=%d, want 2", len(sources))
	}
	if sources[0] == sources[1] {
		t.Fatal("factory reused mutable iterator instance")
	}

	for index, iterator := range []TableRowIterator{first, second} {
		row, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil || !ok {
			t.Fatalf("iterator %d first Next: ok=%v err=%v", index, ok, nextErr)
		}
		id, found := row.Field("id")
		if !found || id.String() != "1" {
			t.Fatalf("iterator %d first row id=%v found=%v", index, id, found)
		}
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if sources[0].closeCalls != 1 {
		t.Fatalf("first source Close calls=%d, want 1", sources[0].closeCalls)
	}
	if sources[1].closeCalls != 0 {
		t.Fatalf("closing first traversal closed second source %d times", sources[1].closeCalls)
	}

	row, ok, nextErr := second.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("second traversal after first Close: ok=%v err=%v", ok, nextErr)
	}
	id, found := row.Field("id")
	if !found || id.String() != "2" {
		t.Fatalf("second traversal second row id=%v found=%v", id, found)
	}

	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if sources[0].closeCalls != 1 || sources[1].closeCalls != 1 {
		t.Fatalf("source close calls=(%d,%d), want (1,1)", sources[0].closeCalls, sources[1].closeCalls)
	}
}

func TestNestedLazyFactoriesCanOpenIndependentTraversalsConcurrently(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)}),
	}
	var factoryMu sync.Mutex
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryMu.Lock()
		factoryCalls++
		factoryMu.Unlock()
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	keep := FunctionValue(&NativeFunction{
		Name:           "KeepAll",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := source.SelectRowsLazy(keep)
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name:           "Identity",
		Parameters:     []NativeParameter{{Name: "value"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	transformed, err := filtered.TransformColumnsLazy([]TableColumnTransform{{
		Column: "id", Function: identity, TypeName: "number",
	}}, NullValue())
	if err != nil {
		t.Fatal(err)
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			iterator, openErr := transformed.Iterate()
			if openErr != nil {
				errs <- openErr
				return
			}
			row, ok, nextErr := iterator.Next(NewEvaluationContext())
			closeErr := iterator.Close()
			if nextErr != nil {
				errs <- nextErr
				return
			}
			if closeErr != nil {
				errs <- closeErr
				return
			}
			if !ok {
				errs <- errors.New("concurrent traversal returned no row")
				return
			}
			id, found := row.Field("id")
			if !found || id.String() != "11" {
				errs <- errors.New("concurrent traversal returned incorrect row")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	factoryMu.Lock()
	gotCalls := factoryCalls
	factoryMu.Unlock()
	if gotCalls != workers {
		t.Fatalf("source factory calls=%d, want %d", gotCalls, workers)
	}
}

func TestTableCountRowsContainsIteratorClosePanic(t *testing.T) {
	source := &panicCallbackTableIterator{panicClose: true}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	count, countErr := table.CountRows(NewEvaluationContext())
	if count != 0 {
		t.Fatalf("CountRows count=%d, want 0", count)
	}
	if countErr == nil || !strings.Contains(countErr.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("CountRows error=%v, want recovered Close panic", countErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestValidatingIteratorCancellationCanRetryWithFreshContext(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(21)})
	source := &countingTableIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(cancelled)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%t err=%v", ok, nextErr)
	}
	if source.nextCalls != 0 {
		t.Fatalf("source Next calls after pre-cancel=%d, want 0", source.nextCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	id, _ := got.Field("id")
	if id.String() != "21" {
		t.Fatalf("retry row id=%s, want 21", id)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls=%d, want exactly 1", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestValidatingIteratorRowBudgetFailureRetainsFetchedRowForRetry(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(34)})
	source := &countingTableIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	exhausted := NewEvaluationContextWithRowLimit(context.Background(), 1)
	if err := exhausted.consumeRows(1); err != nil {
		t.Fatal(err)
	}
	if _, ok, nextErr := iterator.Next(exhausted); ok || !errors.Is(nextErr, ErrEvaluationRowLimit) {
		t.Fatalf("budget-limited Next: ok=%t err=%v", ok, nextErr)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after budget failure=%d, want 1", source.nextCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	id, _ := got.Field("id")
	if id.String() != "34" {
		t.Fatalf("retry row id=%s, want 34", id)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after retry=%d, want still 1 (no row loss or duplicate read)", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFusedFilterCancellationAfterCallbackDoesNotRepeatPredicate(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(51)})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstCalls, secondCalls := 0, 0
	first := FunctionValue(&NativeFunction{Name: "CancelAfterFirst", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		firstCalls++
		cancel()
		return LogicalValue(true), nil
	}})
	second := FunctionValue(&NativeFunction{Name: "Second", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		secondCalls++
		return LogicalValue(true), nil
	}})
	filtered, err := source.SelectRowsLazy(first)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err = filtered.SelectRowsLazy(second)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%t err=%v", ok, nextErr)
	}
	if firstCalls != 1 || secondCalls != 0 {
		t.Fatalf("callback calls after cancellation=(%d,%d), want (1,0)", firstCalls, secondCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("callback calls after retry=(%d,%d), want (1,1)", firstCalls, secondCalls)
	}
	id, _ := got.Field("id")
	if id.String() != "51" {
		t.Fatalf("retry row id=%s, want 51", id)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTransformCancellationAfterCallbackDoesNotRepeatTransform(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(63)})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	transform := FunctionValue(&NativeFunction{Name: "CancelAfterTransform", Parameters: []NativeParameter{{Name: "value"}}, Implementation: func(args []Value) (Value, error) {
		calls++
		cancel()
		return NumberFromInt64(126), nil
	}})
	transformed, err := source.TransformColumnsLazy([]TableColumnTransform{{Column: "id", Function: transform, TypeName: "number"}}, NullValue())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := transformed.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%t err=%v", ok, nextErr)
	}
	if calls != 1 {
		t.Fatalf("transform calls after cancellation=%d, want 1", calls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	if calls != 1 {
		t.Fatalf("transform calls after retry=%d, want still 1", calls)
	}
	value, _ := got.Field("id")
	if value.String() != "126" {
		t.Fatalf("transformed value=%s, want 126", value)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFilterCancellationAfterPredicateRetainsProjectedDecision(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(71)},
		RecordField{Name: "label", Value: TextValue("kept")},
	)
	source := &lifecycleTestIterator{rows: []Value{row}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "CancelAfterProjectedPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			calls++
			if _, found := args[0].Field("label"); !found {
				return Value{}, errors.New("predicate did not receive projected row")
			}
			cancel()
			return LogicalValue(true), nil
		},
	})
	iterator := &projectFilterTableIterator{
		inner:      source,
		names:      []string{"label", "id"},
		predicates: []Value{predicate},
		indexes:    []int{0},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(ctx)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%t err=%v", ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after cancellation=%d, want 1", calls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after retry=%d, want still 1", calls)
	}
	label, found := got.Field("label")
	if !found || label.String() != `"kept"` {
		t.Fatalf("projected label=%v, want kept", label)
	}
	if source.index != 1 {
		t.Fatalf("source advanced=%d, want 1", source.index)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestProjectFilterCancellationAfterRejectedPredicateDoesNotRepeatDecision(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("skip")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "label", Value: TextValue("keep")},
		),
	}
	source := &lifecycleTestIterator{rows: rows}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls []string
	predicate := FunctionValue(&NativeFunction{
		Name:       "CancelAfterProjectedReject",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found {
				return Value{}, errors.New("projected predicate did not receive id")
			}
			calls = append(calls, id.String())
			if id.String() == "1" {
				cancel()
				return LogicalValue(false), nil
			}
			return LogicalValue(true), nil
		},
	})
	iterator := &projectFilterTableIterator{
		inner:      source,
		names:      []string{"id", "label"},
		predicates: []Value{predicate},
		indexes:    []int{0},
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Project-Filter Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if got := strings.Join(calls, ","); got != "1" {
		t.Fatalf("predicate calls after cancellation = %q, want 1", got)
	}
	if source.index != 1 {
		t.Fatalf("source index after cancellation = %d, want 1", source.index)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Project-Filter Next = (ok=%t, err=%v), want second row", ok, err)
	}
	id, found := result.Field("id")
	label, labelFound := result.Field("label")
	if !found || id.String() != "2" || !labelFound || label.String() != `"keep"` {
		t.Fatalf("retry result = %v, want projected second row", result)
	}
	if got := strings.Join(calls, ","); got != "1,2" {
		t.Fatalf("predicate calls after retry = %q, want 1,2 (no replay of rejected row)", got)
	}
	if source.index != 2 {
		t.Fatalf("source index after retry = %d, want 2", source.index)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source Close calls before explicit close = %d, want 0", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closeCalls)
	}
}

func TestDistinctComparerCancellationAfterDecisionDoesNotRepeatComparison(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparisons := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelAfterEqual",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func([]Value) (Value, error) {
			comparisons++
			cancel()
			return LogicalValue(true), nil
		},
	})
	distinct, err := source.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first distinct row: ok=%t err=%v", ok, err)
	}
	id, _ := first.Field("id")
	if id.String() != "1" {
		t.Fatalf("first distinct id=%s, want 1", id)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled duplicate comparison: ok=%t err=%v", ok, nextErr)
	}
	if comparisons != 1 {
		t.Fatalf("comparer calls after cancellation=%d, want 1", comparisons)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("retry duplicate decision: ok=%t err=%v, want duplicate skipped and EOF", ok, err)
	}
	if comparisons != 1 {
		t.Fatalf("comparer calls after retry=%d, want still 1", comparisons)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFilterProjectCancellationAfterRejectedPredicateDoesNotRepeatDecision(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "label", Value: TextValue("skip")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "label", Value: TextValue("keep")},
		),
	}
	source := &lifecycleTestIterator{rows: rows}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "CancelAfterReject",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			calls++
			id, found := args[0].Field("id")
			if !found {
				return Value{}, errors.New("filter predicate did not receive source row")
			}
			if id.String() == "1" {
				cancel()
				return LogicalValue(false), nil
			}
			return LogicalValue(true), nil
		},
	})
	iterator := &filterProjectTableIterator{
		inner:      source,
		predicates: []Value{predicate},
		indexes:    []int{0},
		names:      []string{"label"},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(ctx)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next: ok=%t err=%v", ok, err)
	}
	if calls != 1 || source.index != 1 {
		t.Fatalf("after cancellation: predicate calls=%d source index=%d, want 1 and 1", calls, source.index)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	if calls != 2 || source.index != 2 {
		t.Fatalf("after retry: predicate calls=%d source index=%d, want 2 and 2", calls, source.index)
	}
	label, found := got.Field("label")
	if !found || label.String() != `"keep"` {
		t.Fatalf("projected label=%v, want keep", label)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestDistinctReservationTransfersCompleteBalanceBetweenContexts(t *testing.T) {
	firstContext := NewEvaluationContext()
	secondContext := NewEvaluationContext()
	iterator := &distinctTableIterator{}

	const retainedBytes int64 = 256
	if err := iterator.reserveResource(firstContext, tableResourceDistinctHashIndex, retainedBytes); err != nil {
		t.Fatalf("reserve in first context: %v", err)
	}
	reservation := iterator.resourceReservation
	if reservation == nil {
		t.Fatal("first reservation is nil")
	}
	if got := reservation.Bytes(); got != retainedBytes {
		t.Fatalf("first reservation bytes=%d, want %d", got, retainedBytes)
	}
	if reservation.Context() != firstContext {
		t.Fatal("reservation is not owned by first context")
	}

	// A zero-byte reservation still has to transfer the complete retained
	// balance before the iterator can continue under a different context.
	if err := iterator.reserveResource(secondContext, tableResourceDistinctHashIndex, 0); err != nil {
		t.Fatalf("transfer to second context: %v", err)
	}
	// Transfer changes the owner of the retained token in place. Keeping
	// token identity lets every iterator wrapper observe and release the same
	// reservation after a context handoff.
	if iterator.resourceReservation != reservation {
		t.Fatal("transfer replaced the retained reservation token")
	}
	if got := reservation.Bytes(); got != retainedBytes {
		t.Fatalf("transferred reservation bytes=%d, want %d", got, retainedBytes)
	}
	if reservation.Context() != secondContext {
		t.Fatal("transferred reservation is not owned by second context")
	}
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("first context bytes after transfer=%d, want 0", got)
	}
	if got := secondContext.BytesConsumed(); got != retainedBytes {
		t.Fatalf("second context bytes after transfer=%d, want %d", got, retainedBytes)
	}

	// Rebinding repeatedly to the same context must not duplicate the balance.
	current := iterator.resourceReservation
	if err := iterator.reserveResource(secondContext, tableResourceDistinctHashIndex, 0); err != nil {
		t.Fatalf("same-context rebind: %v", err)
	}
	if iterator.resourceReservation != current {
		t.Fatal("same-context rebind unexpectedly replaced reservation")
	}
	if got := current.Bytes(); got != retainedBytes {
		t.Fatalf("same-context rebind bytes=%d, want %d", got, retainedBytes)
	}

	iterator.releaseState()
	if iterator.resourceReservation != nil {
		t.Fatal("releaseState retained the reservation")
	}
	if got := current.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after releaseState=%d, want 0", got)
	}
	iterator.releaseState()
	if got := current.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after repeated releaseState=%d, want 0", got)
	}
}

func TestDistinctReservationTransferFailurePreservesOldOwner(t *testing.T) {
	const retainedBytes int64 = 256

	t.Run("retry after destination budget failure", func(t *testing.T) {
		firstContext := NewEvaluationContext()
		blockedContext := NewEvaluationContextWithLimits(nil, 10, retainedBytes-1)
		iterator := &distinctTableIterator{}
		if err := iterator.reserveResource(firstContext, tableResourceDistinctHashIndex, retainedBytes); err != nil {
			t.Fatalf("initial reservation: %v", err)
		}
		old := iterator.resourceReservation

		if err := iterator.reserveResource(blockedContext, tableResourceDistinctHashIndex, 0); !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("blocked transfer error=%v, want byte limit", err)
		}
		if iterator.resourceReservation != old {
			t.Fatal("failed transfer replaced the old reservation")
		}
		if old.Context() != firstContext || old.Bytes() != retainedBytes {
			t.Fatalf("old reservation after failed transfer: context=%p bytes=%d", old.Context(), old.Bytes())
		}

		retryContext := NewEvaluationContext()
		if err := iterator.reserveResource(retryContext, tableResourceDistinctHashIndex, 0); err != nil {
			t.Fatalf("retry transfer: %v", err)
		}
		current := iterator.resourceReservation
		// A successful retry transfers the existing token in place; unlike
		// the failed attempt above, it changes only the owner context.
		if current != old || current.Context() != retryContext || current.Bytes() != retainedBytes {
			t.Fatalf("retry reservation handoff: same=%t context=%p bytes=%d", current == old, current.Context(), current.Bytes())
		}
		if old.Bytes() != retainedBytes {
			t.Fatalf("original token after successful retry=%d, want %d", old.Bytes(), retainedBytes)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("Close after successful retry: %v", err)
		}
		if current.Bytes() != 0 || iterator.resourceReservation != nil {
			t.Fatalf("Close did not release transferred reservation: bytes=%d reservation=%v", current.Bytes(), iterator.resourceReservation)
		}
	})

	t.Run("close after failed transfer", func(t *testing.T) {
		firstContext := NewEvaluationContext()
		blockedContext := NewEvaluationContextWithLimits(nil, 10, retainedBytes-1)
		iterator := &distinctTableIterator{}
		if err := iterator.reserveResource(firstContext, tableResourceDistinctHashIndex, retainedBytes); err != nil {
			t.Fatalf("initial reservation: %v", err)
		}
		old := iterator.resourceReservation
		if err := iterator.reserveResource(blockedContext, tableResourceDistinctHashIndex, 0); !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("blocked transfer error=%v, want byte limit", err)
		}
		if iterator.resourceReservation != old || old.Bytes() != retainedBytes {
			t.Fatal("failed transfer must leave the original reservation owned and intact")
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("Close after failed transfer: %v", err)
		}
		if old.Bytes() != 0 || iterator.resourceReservation != nil {
			t.Fatalf("Close failed to release original reservation: bytes=%d reservation=%v", old.Bytes(), iterator.resourceReservation)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("repeated Close: %v", err)
		}
		if old.Bytes() != 0 {
			t.Fatalf("repeated Close changed released balance: %d", old.Bytes())
		}
	})
}

func TestDistinctIteratorPreservesRetainedIndexWhenContextTransferFails(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"id"}}

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "1" {
		t.Fatalf("first row id=%s, want 1", firstID)
	}
	if len(iterator.seen) != 1 || iterator.resourceReservation == nil {
		t.Fatalf("after first row: hash entries=%d reservation=%v, want one retained key", len(iterator.seen), iterator.resourceReservation)
	}
	oldReservation := iterator.resourceReservation
	oldBytes := oldReservation.Bytes()
	if oldBytes <= 0 {
		t.Fatalf("retained reservation bytes=%d, want positive", oldBytes)
	}

	blockedContext := NewEvaluationContextWithLimits(nil, 10, oldBytes-1)
	if _, ok, err := iterator.Next(blockedContext); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next with undersized context: ok=%t err=%v, want byte limit", ok, err)
	}
	if iterator.resourceReservation != oldReservation {
		t.Fatal("failed context transfer replaced the active reservation")
	}
	if oldReservation.Context() != firstContext || oldReservation.Bytes() != oldBytes {
		t.Fatalf("old reservation changed after failed transfer: context=%p bytes=%d, want original context and %d", oldReservation.Context(), oldReservation.Bytes(), oldBytes)
	}
	if len(iterator.seen) != 1 {
		t.Fatalf("failed transfer changed hash index size=%d, want 1", len(iterator.seen))
	}
	if source.index != 1 {
		t.Fatalf("source advanced during failed transfer: index=%d, want 1", source.index)
	}

	retryContext := NewEvaluationContext()
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want second distinct row", ok, err)
	}
	secondID, _ := second.Field("id")
	if secondID.String() != "2" {
		t.Fatalf("second row id=%s, want 2", secondID)
	}
	// Reservation handoff preserves the token itself and changes its owner.
	// Keep this contract aligned with the fallback-index transfer regression.
	if iterator.resourceReservation != oldReservation ||
		oldReservation.Context() != retryContext || oldReservation.Bytes() <= 0 {
		t.Fatalf("index reservation handoff: token=%p current=%p owner=%p bytes=%d",
			oldReservation, iterator.resourceReservation, oldReservation.Context(), oldReservation.Bytes())
	}
	if len(iterator.seen) != 2 || source.index != 2 {
		t.Fatalf("after retry: hash entries=%d source index=%d, want 2 and 2", len(iterator.seen), source.index)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.resourceReservation != nil || len(iterator.seen) != 0 {
		t.Fatal("Close retained Distinct index state")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestDistinctFallbackIndexSurvivesContextTransferFailureAndRetry(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	comparisons := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CompareFallbackIDs",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparisons++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("fallback comparer received a value without id")
			}
			return LogicalValue(left.String() == right.String()), nil
		},
	})
	iterator := &distinctTableIterator{inner: source, comparer: comparer}

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "1" {
		t.Fatalf("first row id=%s, want 1", firstID)
	}
	if len(iterator.fallback) != 1 || len(iterator.seen) != 0 {
		t.Fatalf("first fallback state: fallback=%d hash=%d, want 1 and 0", len(iterator.fallback), len(iterator.seen))
	}
	if comparisons != 0 {
		t.Fatalf("comparisons after first row=%d, want 0", comparisons)
	}
	oldReservation := iterator.resourceReservation
	if oldReservation == nil || oldReservation.Bytes() <= 0 {
		t.Fatal("first fallback row did not retain a positive reservation")
	}
	oldBytes := oldReservation.Bytes()

	blockedContext := NewEvaluationContextWithLimits(nil, 10, oldBytes-1)
	if _, ok, err := iterator.Next(blockedContext); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next with undersized context: ok=%t err=%v, want byte limit", ok, err)
	}
	if iterator.resourceReservation != oldReservation || oldReservation.Context() != firstContext || oldReservation.Bytes() != oldBytes {
		t.Fatal("failed transfer changed fallback reservation ownership or balance")
	}
	if len(iterator.fallback) != 1 || comparisons != 0 || source.index != 1 {
		t.Fatalf("failed transfer changed fallback state: entries=%d comparisons=%d source=%d, want 1, 0, 1", len(iterator.fallback), comparisons, source.index)
	}

	retryContext := NewEvaluationContext()
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	secondID, _ := second.Field("id")
	if secondID.String() != "2" {
		t.Fatalf("second row id=%s, want 2", secondID)
	}
	if len(iterator.fallback) != 2 {
		t.Fatalf("fallback entries after second row=%d, want 2", len(iterator.fallback))
	}
	// Reservation handoff preserves the token itself and changes its owner;
	// the old pointer therefore reports the live balance under retryContext.
	if iterator.resourceReservation != oldReservation ||
		oldReservation.Context() != retryContext || oldReservation.Bytes() <= 0 {
		t.Fatalf("fallback reservation handoff: token=%p current=%p owner=%p bytes=%d",
			oldReservation, iterator.resourceReservation, oldReservation.Context(), oldReservation.Bytes())
	}

	if _, ok, err := iterator.Next(retryContext); err != nil || ok {
		t.Fatalf("duplicate third row: ok=%t err=%v, want EOF", ok, err)
	}
	// Row 2 is compared with 1, then duplicate row 1 compares equal with the
	// retained 1 and is rejected without comparing against 2.
	if comparisons != 2 {
		t.Fatalf("comparer calls=%d, want 2 (2 vs 1; 1 vs 1)", comparisons)
	}
	if source.index != 3 {
		t.Fatalf("source index=%d, want 3", source.index)
	}
	if iterator.resourceReservation != nil || iterator.fallback != nil {
		t.Fatal("EOF did not release fallback index reservation and values")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestDistinctFallbackPendingComparerDecisionSurvivesContextTransfer(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparisons := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelAfterFallbackEquality",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparisons++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("fallback comparer received a value without id")
			}
			if comparisons == 1 {
				cancel()
				return LogicalValue(left.String() == right.String()), nil
			}
			return LogicalValue(false), nil
		},
	})
	iterator := &distinctTableIterator{inner: source, comparer: comparer}

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "1" {
		t.Fatalf("first row id=%s, want 1", firstID)
	}
	oldReservation := iterator.resourceReservation
	if oldReservation == nil || len(iterator.fallback) != 1 {
		t.Fatal("first row did not establish retained fallback state")
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(cancelContext)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled duplicate comparison: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if comparisons != 1 || !iterator.hasPendingDecision || !iterator.pendingDuplicate {
		t.Fatalf("pending comparer decision: calls=%d pending=%t duplicate=%t, want 1/true/true", comparisons, iterator.hasPendingDecision, iterator.pendingDuplicate)
	}
	if iterator.fallbackCursor != 1 || source.index != 2 {
		t.Fatalf("after comparer cancellation: fallback cursor=%d source=%d, want 1 and 2", iterator.fallbackCursor, source.index)
	}

	retryContext := NewEvaluationContext()
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want third distinct row", ok, err)
	}
	secondID, _ := second.Field("id")
	if secondID.String() != "2" {
		t.Fatalf("retry row id=%s, want 2", secondID)
	}
	if comparisons != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 (cancelled decision must not repeat)", comparisons)
	}
	// Reservation handoff preserves the token itself and changes its owner;
	// the old pointer therefore reports the live balance under retryContext.
	if iterator.resourceReservation != oldReservation ||
		oldReservation.Context() != retryContext || oldReservation.Bytes() <= 0 {
		t.Fatalf("fallback reservation handoff: token=%p current=%p owner=%p bytes=%d",
			oldReservation, iterator.resourceReservation, oldReservation.Context(), oldReservation.Bytes())
	}
	if len(iterator.fallback) != 2 || source.index != 3 {
		t.Fatalf("after retry: fallback=%d source=%d, want 2 and 3", len(iterator.fallback), source.index)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.resourceReservation != nil || iterator.fallback != nil {
		t.Fatal("Close retained fallback state or reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestProjectDistinctPendingFallbackDecisionSurvivesCancellationAndContextTransfer(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "ignored", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "ignored", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "ignored", Value: TextValue("c")}),
	}
	source := &lifecycleTestIterator{rows: rows}
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparisons := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelProjectedDuplicate",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparisons++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("projected comparer received a value without id")
			}
			if comparisons == 1 {
				cancel()
				return LogicalValue(left.String() == right.String()), nil
			}
			return LogicalValue(false), nil
		},
	})
	iterator := &projectDistinctTableIterator{
		inner:    source,
		names:    []string{"id"},
		distinct: distinctTableIterator{comparer: comparer},
	}

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "1" {
		t.Fatalf("first projected id=%s, want 1", firstID)
	}
	if _, found := first.Field("ignored"); found {
		t.Fatal("Project → Distinct emitted an unselected field")
	}
	oldReservation := iterator.distinct.resourceReservation
	if oldReservation == nil || len(iterator.distinct.fallback) != 1 {
		t.Fatal("first projected row did not establish retained fallback state")
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(cancelContext)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled projected duplicate: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if !iterator.hasPendingRow || !iterator.hasProjected || !iterator.distinct.hasPendingDecision || !iterator.distinct.pendingDuplicate {
		t.Fatalf("fused iterator did not preserve projected row and completed duplicate decision: hasPendingRow=%t hasProjected=%t hasPendingDecision=%t pendingDuplicate=%t fallbackCursor=%d comparisons=%d sourceIndex=%d",
			iterator.hasPendingRow, iterator.hasProjected, iterator.distinct.hasPendingDecision,
			iterator.distinct.pendingDuplicate, iterator.distinct.fallbackCursor, comparisons, source.index)
	}
	if comparisons != 1 || source.index != 2 {
		t.Fatalf("after cancellation: comparer calls=%d source=%d, want 1 and 2", comparisons, source.index)
	}

	retryContext := NewEvaluationContext()
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want next projected distinct row", ok, err)
	}
	secondID, _ := second.Field("id")
	if secondID.String() != "2" {
		t.Fatalf("retry projected id=%s, want 2", secondID)
	}
	if _, found := second.Field("ignored"); found {
		t.Fatal("retry projection emitted an unselected field")
	}
	if comparisons != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 (pending duplicate must not repeat)", comparisons)
	}
	if iterator.distinct.resourceReservation != oldReservation || oldReservation.Context() != retryContext {
		t.Fatal("successful retry did not transfer the existing reservation token to the retry context")
	}
	if firstContext.BytesConsumed() != 0 {
		t.Fatalf("old context after retry retains %d bytes, want 0", firstContext.BytesConsumed())
	}
	if iterator.distinct.resourceReservation == nil || iterator.distinct.resourceReservation.Context() != retryContext {
		t.Fatal("fused distinct reservation was not transferred to retry context")
	}
	if len(iterator.distinct.fallback) != 2 || source.index != 3 {
		t.Fatalf("after retry: fallback=%d source=%d, want 2 and 3", len(iterator.distinct.fallback), source.index)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.distinct.resourceReservation != nil || iterator.distinct.fallback != nil {
		t.Fatal("Close retained fused Distinct resources")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestFilterProjectDistinctPipelineRecoversAcrossCancellationAndContextTransfer(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(0)}, RecordField{Name: "label", Value: TextValue("reject")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("duplicate")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("last")}),
	}
	source := &lifecycleTestIterator{rows: rows}
	filterCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepPositiveID",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			filterCalls++
			id, found := args[0].Field("id")
			if !found {
				return Value{}, errors.New("filter received row without id")
			}
			return LogicalValue(id.String() != "0"), nil
		},
	})
	filterProject := &filterProjectTableIterator{
		inner:      source,
		predicates: []Value{predicate},
		indexes:    []int{0},
		names:      []string{"id", "label"},
	}
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparisons := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelPipelineDuplicate",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparisons++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("pipeline comparer received value without id")
			}
			if comparisons == 1 {
				cancel()
				return LogicalValue(left.String() == right.String()), nil
			}
			return LogicalValue(false), nil
		},
	})
	pipeline := &projectDistinctTableIterator{
		inner:    filterProject,
		names:    []string{"id"},
		distinct: distinctTableIterator{comparer: comparer},
	}

	first, ok, err := pipeline.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first pipeline Next: ok=%t err=%v", ok, err)
	}
	firstID, _ := first.Field("id")
	if firstID.String() != "1" {
		t.Fatalf("first pipeline id=%s, want 1", firstID)
	}
	if _, found := first.Field("label"); found {
		t.Fatal("final Project emitted the intermediate label column")
	}
	if filterCalls != 2 || source.index != 2 {
		t.Fatalf("after first output: filter calls=%d source=%d, want 2 and 2 (one rejected, one accepted)", filterCalls, source.index)
	}
	oldReservation := pipeline.distinct.resourceReservation
	if oldReservation == nil || len(pipeline.distinct.fallback) != 1 {
		t.Fatal("first output did not establish Distinct fallback index")
	}

	if _, ok, err := pipeline.Next(NewEvaluationContextWithContext(cancelContext)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled duplicate: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if comparisons != 1 || filterCalls != 3 || source.index != 3 {
		t.Fatalf("after cancellation: comparisons=%d filter calls=%d source=%d, want 1, 3, 3", comparisons, filterCalls, source.index)
	}
	if !pipeline.hasPendingRow || !pipeline.hasProjected || !pipeline.distinct.hasPendingDecision || !pipeline.distinct.pendingDuplicate {
		t.Fatal("pipeline did not retain the projected row and completed duplicate decision")
	}

	retryContext := NewEvaluationContext()
	last, ok, err := pipeline.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("pipeline retry: ok=%t err=%v", ok, err)
	}
	lastID, _ := last.Field("id")
	if lastID.String() != "2" {
		t.Fatalf("retry output id=%s, want 2", lastID)
	}
	if _, found := last.Field("label"); found {
		t.Fatal("retry output leaked intermediate projection field")
	}
	if comparisons != 2 || filterCalls != 4 || source.index != 4 {
		t.Fatalf("after retry: comparisons=%d filter calls=%d source=%d, want 2, 4, 4", comparisons, filterCalls, source.index)
	}
	// Fused handoff is identity-preserving: the old token pointer is the
	// live token after transfer, now charged to retryContext.
	if pipeline.distinct.resourceReservation != oldReservation ||
		oldReservation.Context() != retryContext || oldReservation.Bytes() <= 0 {
		t.Fatalf("pipeline Distinct reservation handoff: token=%p current=%p owner=%p bytes=%d",
			oldReservation, pipeline.distinct.resourceReservation, oldReservation.Context(), oldReservation.Bytes())
	}
	if len(pipeline.distinct.fallback) != 2 {
		t.Fatalf("Distinct fallback entries=%d, want 2", len(pipeline.distinct.fallback))
	}

	if _, ok, err := pipeline.Next(retryContext); err != nil || ok {
		t.Fatalf("pipeline EOF: ok=%t err=%v", ok, err)
	}
	if pipeline.distinct.resourceReservation != nil || pipeline.distinct.fallback != nil {
		t.Fatal("EOF retained Distinct fallback state or reservation")
	}
	if err := pipeline.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestFilterProjectDistinctTransferFailurePreservesPipelineAndStats(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(0)}, RecordField{Name: "label", Value: TextValue("reject")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("duplicate")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("last")}),
	}
	source := &lifecycleTestIterator{rows: rows}
	stats := newTableExecutionStats()
	filterCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "TransferFailureKeepPositive",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			filterCalls++
			id, found := args[0].Field("id")
			if !found {
				return Value{}, errors.New("filter row missing id")
			}
			return LogicalValue(id.String() != "0"), nil
		},
	})
	filterProject := &filterProjectTableIterator{
		inner: source, predicates: []Value{predicate}, indexes: []int{0},
		names: []string{"id", "label"}, stats: stats,
	}
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparisons := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "TransferFailureComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparisons++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("comparer row missing id")
			}
			if comparisons == 1 {
				cancel()
				return LogicalValue(left.String() == right.String()), nil
			}
			return LogicalValue(false), nil
		},
	})
	pipeline := &projectDistinctTableIterator{
		inner: filterProject, names: []string{"id"}, stats: stats,
		distinct: distinctTableIterator{comparer: comparer, stats: stats},
	}
	first, ok, err := pipeline.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	if id, _ := first.Field("id"); id.String() != "1" {
		t.Fatalf("first id=%s, want 1", id)
	}
	oldReservation := pipeline.distinct.resourceReservation
	if oldReservation == nil || oldReservation.Bytes() <= 0 {
		t.Fatal("missing retained fallback reservation")
	}

	if _, ok, err := pipeline.Next(NewEvaluationContextWithContext(cancelContext)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled duplicate: ok=%t err=%v", ok, err)
	}
	if !pipeline.hasPendingRow || !pipeline.hasProjected || !pipeline.distinct.hasPendingDecision {
		t.Fatal("cancellation did not retain fused pending state")
	}
	// The cancelled attempt transferred the reservation to its own context;
	// capture that token before rejecting migration to an undersized context.
	currentReservation := pipeline.distinct.resourceReservation
	if currentReservation == nil || currentReservation.Bytes() <= 0 {
		t.Fatal("cancelled attempt lost the retained fallback reservation")
	}
	oldReservation = currentReservation
	before := stats.Snapshot()
	filterCallsBefore, comparisonsBefore, sourceBefore := filterCalls, comparisons, source.index
	fallbackBefore, pendingCursorBefore := len(pipeline.distinct.fallback), pipeline.distinct.fallbackCursor
	callbackOwners := make([]*EvaluationContext, len(pipeline.distinct.callbackArgumentReservations))
	for i, reservation := range pipeline.distinct.callbackArgumentReservations {
		callbackOwners[i] = reservation.Context()
	}

	blocked := NewEvaluationContextWithLimits(nil, 10, oldReservation.Bytes()-1)
	if _, ok, err := pipeline.Next(blocked); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized destination context: ok=%t err=%v, want byte limit", ok, err)
	}
	after := stats.Snapshot()
	if pipeline.distinct.resourceReservation != oldReservation || oldReservation.Context() == blocked {
		t.Fatal("failed transfer changed reservation owner")
	}
	if oldReservation.Bytes() <= 0 || len(pipeline.distinct.fallback) != fallbackBefore ||
		pipeline.distinct.fallbackCursor != pendingCursorBefore || !pipeline.hasPendingRow ||
		!pipeline.hasProjected || !pipeline.distinct.hasPendingDecision {
		t.Fatal("failed transfer mutated pending pipeline or fallback state")
	}
	for i, reservation := range pipeline.distinct.callbackArgumentReservations {
		if i >= len(callbackOwners) || reservation.Context() != callbackOwners[i] {
			t.Fatalf("failed transfer changed comparer callback reservation %d owner", i)
		}
	}
	if filterCalls != filterCallsBefore || comparisons != comparisonsBefore || source.index != sourceBefore {
		t.Fatalf("failed transfer replayed work: filter=%d comparer=%d source=%d", filterCalls, comparisons, source.index)
	}
	for _, operation := range []string{"Filter", "Project", "Distinct"} {
		got, want := after.Operators[operation], before.Operators[operation]
		got.ElapsedNanoseconds, want.ElapsedNanoseconds = 0, 0
		if got != want {
			t.Fatalf("%s counters changed on rejected context transfer: before=%+v after=%+v", operation, want, got)
		}
	}

	retryContext := NewEvaluationContext()
	last, ok, err := pipeline.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	if id, _ := last.Field("id"); id.String() != "2" {
		t.Fatalf("retry id=%s, want 2", id)
	}
	if filterCalls != 4 || comparisons != 2 || source.index != 4 {
		t.Fatalf("retry work counts: filter=%d comparer=%d source=%d, want 4, 2, 4", filterCalls, comparisons, source.index)
	}
	if oldReservation.Bytes() <= 0 || pipeline.distinct.resourceReservation != oldReservation ||
		oldReservation.Context() != retryContext {
		t.Fatal("successful retry did not preserve and transfer the retained reservation token")
	}
	for i, reservation := range pipeline.distinct.callbackArgumentReservations {
		if reservation.Context() != retryContext {
			t.Fatalf("successful retry left comparer callback reservation %d with owner %p, want %p",
				i, reservation.Context(), retryContext)
		}
	}
	if _, ok, err := pipeline.Next(retryContext); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v", ok, err)
	}
	finalStats := stats.Snapshot()
	filterStats, projectStats := finalStats.Operators["Filter"], finalStats.Operators["Project"]
	if filterStats.RowsIn != 4 || filterStats.RowsRejected != 1 || filterStats.PredicateEvaluations != 4 {
		t.Fatalf("Filter counters=%+v, want rowsIn=4 rejected=1 predicateEvaluations=4", filterStats)
	}
	if projectStats.RowsIn != 6 || projectStats.RowsOut != 6 {
		t.Fatalf("Project counters=%+v, want fused-stage rowsIn=6 rowsOut=6", projectStats)
	}
	if pipeline.distinct.resourceReservation != nil || pipeline.distinct.fallback != nil {
		t.Fatal("EOF retained Distinct resources")
	}
	if err := pipeline.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestProjectDistinctResumesPartialProjectionAcrossContextSwitch(t *testing.T) {
	firstCalls, secondCalls := 0, 0
	secondFails := true
	row := Value{kind: KindRecord, lazyFields: []LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(7), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondFails {
				secondFails = false
				return Value{}, ErrEvaluationByteLimit
			}
			return NumberFromInt64(9), nil
		})},
	}}
	source := &lifecycleTestIterator{rows: []Value{row}}
	iterator := &projectDistinctTableIterator{
		inner: source,
		names: []string{"first", "second"},
	}
	firstContext := NewEvaluationContext()
	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%t err=%v, want retryable field error", ok, err)
	}
	if !iterator.hasPendingRow || iterator.hasProjected || iterator.projectionCursor != 1 || len(iterator.pendingFields) != 1 {
		t.Fatalf("partial projection state: pending=%t projected=%t cursor=%d fields=%d",
			iterator.hasPendingRow, iterator.hasProjected, iterator.projectionCursor, len(iterator.pendingFields))
	}
	oldReservation := iterator.distinct.resourceReservation
	if oldReservation == nil || oldReservation.Context() != firstContext {
		t.Fatal("first context did not retain the pending projection reservation")
	}

	retryContext := NewEvaluationContext()
	got, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	first, found := got.Field("first")
	if !found || first.String() != "7" {
		t.Fatalf("first field=%v found=%t, want 7", first, found)
	}
	second, found := got.Field("second")
	if !found || second.String() != "9" {
		t.Fatalf("second field=%v found=%t, want 9", second, found)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("field evaluations first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if iterator.distinct.resourceReservation != oldReservation || oldReservation.Context() != retryContext {
		t.Fatal("pending projection reservation token was not transferred to retry context")
	}
	if firstContext.BytesConsumed() != 0 {
		t.Fatalf("first context after retry retains %d bytes, want 0", firstContext.BytesConsumed())
	}
	if source.index != 1 {
		t.Fatalf("source advanced=%d, want 1", source.index)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.distinct.resourceReservation != nil {
		t.Fatal("Close retained projection/distinct reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestFilterProjectDistinctRecoversAcrossRepeatedCancellationAndTransfers(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	filterCalls, comparisons := 0, 0
	var cancelFilter, cancelDistinct context.CancelFunc
	filterPredicate := FunctionValue(&NativeFunction{
		Name:       "RepeatedCancellationKeep",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			filterCalls++
			if filterCalls == 2 && cancelFilter != nil {
				cancelFilter()
			}
			return LogicalValue(true), nil
		},
	})
	filtered := &filterProjectTableIterator{
		inner: source, predicates: []Value{filterPredicate}, indexes: []int{0},
		names: []string{"id"},
	}
	comparer := FunctionValue(&NativeFunction{
		Name:       "RepeatedCancellationComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparisons++
			left, leftOK := args[0].Field("id")
			right, rightOK := args[1].Field("id")
			if !leftOK || !rightOK {
				return Value{}, errors.New("comparer row missing id")
			}
			if comparisons == 1 && cancelDistinct != nil {
				cancelDistinct()
			}
			return LogicalValue(left.String() == right.String()), nil
		},
	})
	pipeline := &projectDistinctTableIterator{
		inner: filtered, names: []string{"id"},
		distinct: distinctTableIterator{comparer: comparer},
	}

	first, ok, err := pipeline.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	if id, _ := first.Field("id"); id.String() != "1" {
		t.Fatalf("first id=%s, want 1", id)
	}
	if filterCalls != 1 || source.index != 1 {
		t.Fatalf("initial progress: filter=%d source=%d, want 1 and 1", filterCalls, source.index)
	}

	filterHost, cancel := context.WithCancel(context.Background())
	cancelFilter = cancel
	if _, ok, err := pipeline.Next(NewEvaluationContextWithContext(filterHost)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("filter cancellation: ok=%t err=%v, want context cancellation", ok, err)
	}
	if !filtered.hasPendingRow || !filtered.hasPendingKeep || !filtered.pendingKeep {
		t.Fatal("filter cancellation did not retain the committed keep decision")
	}

	// Retry the Filter stage under a fresh context. Distinct's comparer then
	// cancels this second context after the duplicate decision is computed.
	distinctHost, cancel := context.WithCancel(context.Background())
	cancelDistinct = cancel
	if _, ok, err := pipeline.Next(NewEvaluationContextWithContext(distinctHost)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("distinct cancellation: ok=%t err=%v, want context cancellation", ok, err)
	}
	if !pipeline.hasPendingRow || !pipeline.hasProjected || !pipeline.distinct.hasPendingDecision {
		t.Fatal("distinct cancellation did not preserve the pending projected row and comparer decision")
	}
	if filterCalls != 2 || comparisons != 1 || source.index != 2 {
		t.Fatalf("after repeated cancellation: filter=%d comparer=%d source=%d, want 2, 1, 2",
			filterCalls, comparisons, source.index)
	}
	reservation := pipeline.distinct.resourceReservation
	if reservation == nil || reservation.Bytes() <= 0 {
		t.Fatal("expected retained Distinct fallback reservation before context transfer")
	}

	blocked := NewEvaluationContextWithLimits(nil, 10, reservation.Bytes()-1)
	if _, ok, err := pipeline.Next(blocked); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("blocked transfer: ok=%t err=%v, want byte limit", ok, err)
	}
	if pipeline.distinct.resourceReservation != reservation || reservation.Bytes() <= 0 ||
		reservation.Context() == blocked || !pipeline.distinct.hasPendingDecision {
		t.Fatal("failed transfer mutated reservation ownership or pending comparer decision")
	}

	retry := NewEvaluationContext()
	last, ok, err := pipeline.Next(retry)
	if err != nil || !ok {
		t.Fatalf("final retry: ok=%t err=%v", ok, err)
	}
	if id, _ := last.Field("id"); id.String() != "2" {
		t.Fatalf("final id=%s, want 2", id)
	}
	if filterCalls != 3 || comparisons != 2 || source.index != 3 {
		t.Fatalf("final progress: filter=%d comparer=%d source=%d, want 3, 2, 3",
			filterCalls, comparisons, source.index)
	}
	if reservation.Bytes() <= 0 || pipeline.distinct.resourceReservation != reservation ||
		reservation.Context() != retry {
		t.Fatal("successful retry did not preserve and transfer the retained reservation token")
	}
	if _, ok, err := pipeline.Next(retry); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v", ok, err)
	}
	if pipeline.distinct.resourceReservation != nil {
		t.Fatal("EOF retained Distinct reservation")
	}
	if err := pipeline.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestSelectColumnsWithContextKeepsLazyInputLazy(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(9)},
		RecordField{Name: "label", Value: TextValue("nine")},
	)
	sourceIterator := &lifecycleTestIterator{rows: []Value{row}}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "label"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	source.columnLineage = []ColumnLineage{
		{OutputName: "id", SourceName: "source_id", SourcePath: []string{"record", "id"}},
		{OutputName: "label", SourceName: "source_label", SourcePath: []string{"record", "label"}},
	}

	projected, err := source.SelectColumnsWithContext(NewEvaluationContext(), []string{"label"})
	if err != nil {
		t.Fatal(err)
	}
	if projected.iteratorFactory == nil {
		t.Fatal("SelectColumnsWithContext materialized lazy input")
	}
	if factoryCalls != 0 {
		t.Fatalf("source factory called %d times during projection construction, want 0", factoryCalls)
	}
	if projected.Plan().Operation != "SelectColumns" {
		t.Fatalf("plan operation = %q, want SelectColumns", projected.Plan().Operation)
	}
	lineage := projected.Plan().ColumnLineage
	if len(lineage) != 1 || lineage[0].OutputName != "label" ||
		lineage[0].SourceName != "source_label" ||
		len(lineage[0].SourcePath) != 2 || lineage[0].SourcePath[0] != "record" ||
		lineage[0].SourcePath[1] != "label" {
		t.Fatalf("projected lineage = %#v", lineage)
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%t, err=%v)", ok, err)
	}
	value, found := result.Field("label")
	if !found || value.String() != `"nine"` {
		t.Fatalf("projected label = %v, found=%t", value, found)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if factoryCalls != 1 {
		t.Fatalf("source factory calls = %d, want 1", factoryCalls)
	}
}

func TestTableSelectRowsBudgetsPredicateArgumentsBeforeCallback(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "BudgetedTablePredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			return LogicalValue(true), nil
		},
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	limit := int64(unsafe.Sizeof(Value{})) - 1
	ctx := NewEvaluationContextWithLimits(nil, 10, limit)
	if _, _, err := iterator.Next(ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("predicate calls after rejected argument tuple = %d, want 0", calls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0", got)
	}

	// Retry must admit the predicate tuple and schema index, plus the
	// normalized one-column row (64-byte record header + 24-byte field slot).
	// Normalization also stages one 24-byte field slot temporarily; that charge
	// is released before Next returns, so the limit must cover the peak while
	// the final retained balance excludes staging.
	const (
		schemaIndexBytes        int64 = 64
		normalizedRowBytes      int64 = 64 + 24
		normalizationStageBytes int64 = 24
	)
	retainedRetryBytes := int64(unsafe.Sizeof(Value{})) + schemaIndexBytes + normalizedRowBytes
	retryLimit := retainedRetryBytes + normalizationStageBytes
	admitted := NewEvaluationContextWithLimits(nil, 10, retryLimit)
	rowValue, ok, err := iterator.Next(admitted)
	if err != nil || !ok {
		t.Fatalf("retry Next = %v, %v, %v", rowValue, ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after retry = %d, want 1", calls)
	}
	if got := admitted.BytesConsumed(); got != retainedRetryBytes {
		t.Fatalf("retry bytes consumed = %d, want %d (predicate tuple + schema index + normalized row; temporary staging refunded)", got, retainedRetryBytes)
	}
	// The callback tuple and iterator schema index are iterator-owned and
	// must be refunded by Close. The normalized row was returned through the
	// public Next boundary, so its 88-byte allocation remains caller-owned.
	if before := admitted.BytesConsumed(); before != retainedRetryBytes {
		t.Fatalf("bytes consumed before Close = %d, want %d (normalized row + callback tuple + schema index)", before, retainedRetryBytes)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := admitted.BytesConsumed(); got != 64+24 {
		t.Fatalf("bytes consumed after Close = %d, want 88 for the published row after callback/schema cleanup", got)
	}
}

type validatingRetryIterator struct {
	row        Value
	nextErr    error
	onFirst    func()
	nextCalls  int
	closeCalls int
	closeErr   error
}

func (it *validatingRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		if it.onFirst != nil {
			it.onFirst()
		}
		if it.nextErr != nil {
			return Value{}, false, it.nextErr
		}
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *validatingRetryIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *validatingRetryIterator) tableIteratorCleanupPending() bool { return false }

func TestValidatingIteratorNormalizesBeforeChargingPublishedRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(91)})
	upstream := &validatingRetryIterator{row: row}
	iterator := &validatingTableIterator{
		inner:         upstream,
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}

	// Normalization can succeed even when the caller cannot admit the outer
	// row. The normalized row must remain pending and the failed turn must not
	// be charged for publishing it.
	short := NewEvaluationContextWithLimits(nil, 0, 10_000)
	if _, ok, err := iterator.Next(short); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("short-budget Next = (ok=%t, err=%v), want row-budget failure", ok, err)
	}
	if got := short.BytesConsumed(); got == 0 {
		t.Fatal("normalization did not run before publication budget admission")
	}
	if got := short.RowsConsumed(); got != 0 {
		t.Fatalf("failed publication consumed %d rows, want 0", got)
	}

	// Retry admits exactly the pending outer row. It must not read the source
	// again or repeat normalization under the new evaluation context.
	retry := NewEvaluationContextWithLimits(nil, 1, 10_000)
	published, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want published row", ok, err)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("retry did not receive the retained normalized row's byte charge")
	}
	if got := short.BytesConsumed(); got != 64 {
		t.Fatalf("original context retained %d bytes after transfer, want only schema index", got)
	}
	if got := retry.RowsConsumed(); got != 1 {
		t.Fatalf("retry consumed %d rows, want exactly one publication", got)
	}
	if upstream.nextCalls != 1 {
		t.Fatalf("source Next calls = %d, want 1", upstream.nextCalls)
	}
	id, found := published.Field("id")
	if !found || id.String() != "91" {
		t.Fatalf("published id = %v found=%t, want 91", id, found)
	}
	publishedBytes := retry.BytesConsumed()
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := short.BytesConsumed(); got != 0 {
		t.Fatalf("original context retained %d bytes after Close, want 0", got)
	}
	if got := retry.BytesConsumed(); got != publishedBytes {
		t.Fatalf("published row charge changed on Close: got %d, want %d", got, publishedBytes)
	}
}

func TestValidatingIteratorRetriesRejectedPendingRowTransfer(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(95)})
	upstream := &validatingRetryIterator{row: row}
	iterator := &validatingTableIterator{
		inner:         upstream,
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}
	origin := NewEvaluationContextWithLimits(nil, 0, 10_000)
	if _, ok, err := iterator.Next(origin); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("origin Next = (ok=%t, err=%v), want publication row-budget failure", ok, err)
	}
	reservation := iterator.pendingRowReservation
	if reservation == nil || reservation.Bytes() == 0 || reservation.Context() != origin {
		t.Fatal("normalized pending row has no origin-owned reservation")
	}

	rejected := NewEvaluationContextWithLimits(nil, 1, 1)
	if _, ok, err := iterator.Next(rejected); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("rejected transfer Next = (ok=%t, err=%v), want byte-budget failure", ok, err)
	}
	if reservation.Context() != origin || reservation.Bytes() == 0 {
		t.Fatal("failed transfer changed the pending row reservation owner or balance")
	}
	if got := origin.BytesConsumed(); got <= 64 {
		t.Fatalf("origin bytes after rejected transfer=%d, want schema index plus pending row", got)
	}
	if got := rejected.BytesConsumed(); got != 0 {
		t.Fatalf("rejected destination consumed %d bytes, want atomic rejection", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 1, 10_000)
	if _, ok, err := iterator.Next(retry); err != nil || !ok {
		t.Fatalf("retry transfer Next = (ok=%t, err=%v), want published row", ok, err)
	}
	if iterator.pendingRowReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("successful retry did not detach the published row reservation")
	}
	if got := origin.BytesConsumed(); got != 64 {
		t.Fatalf("origin bytes after transfer=%d, want only schema index charge", got)
	}
	if got := retry.BytesConsumed(); got == 0 {
		t.Fatal("successful destination has no published row charge")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin bytes after Close=%d, want 0", got)
	}
}

func TestValidatingIteratorRetainsAcquiredRowAcrossCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(42)})
	host, cancel := context.WithCancel(context.Background())
	upstream := &validatingRetryIterator{row: row, onFirst: cancel}
	iterator := &validatingTableIterator{
		inner:         upstream,
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: false,
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want cancellation with pending row retained", ok, err)
	}
	if upstream.nextCalls != 1 || upstream.closeCalls != 0 {
		t.Fatalf("after cancellation upstream Next/Close=%d/%d, want 1/0", upstream.nextCalls, upstream.closeCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want retained row", ok, err)
	}
	id, _ := got.Field("id")
	if id.String() != "42" {
		t.Fatalf("retried row id=%s, want 42", id)
	}
	if upstream.nextCalls != 1 {
		t.Fatalf("upstream Next calls after retry=%d, want 1 (row must not be skipped)", upstream.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want 1", upstream.closeCalls)
	}
}

func TestValidatingIteratorCachesCombinedEvaluationAndCloseErrors(t *testing.T) {
	evaluationFailure := errors.New("validation source failed")
	cleanupFailure := errors.New("validation source cleanup failed")
	upstream := &validatingRetryIterator{nextErr: evaluationFailure, closeErr: cleanupFailure}
	iterator := &validatingTableIterator{
		inner:         upstream,
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: false,
	}
	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, evaluationFailure) || !errors.Is(firstErr, cleanupFailure) {
		t.Fatalf("first Next ok=%t err=%v, want both error causes", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, evaluationFailure) || !errors.Is(secondErr, cleanupFailure) {
		t.Fatalf("repeated Next ok=%t err=%v, want cached error causes", ok, secondErr)
	}
	if firstErr.Error() != secondErr.Error() {
		t.Fatalf("terminal error changed: first=%q second=%q", firstErr, secondErr)
	}
	if upstream.nextCalls != 1 || upstream.closeCalls != 1 {
		t.Fatalf("upstream Next/Close=%d/%d, want 1/1", upstream.nextCalls, upstream.closeCalls)
	}
}

func TestFusedFilterRetainsSourceRowAcrossCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(17)})
	host, cancel := context.WithCancel(context.Background())
	upstream := &validatingRetryIterator{row: row, onFirst: cancel}
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{Name: "Keep", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		predicateCalls++
		return LogicalValue(true), nil
	}})
	iterator := &fusedFilterTableIterator{
		inner:      upstream,
		predicates: []Value{predicate},
		indexes:    []int{0},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want cancellation", ok, err)
	}
	if predicateCalls != 0 || upstream.nextCalls != 1 || upstream.closeCalls != 0 {
		t.Fatalf("after cancellation predicate/source Next/Close=%d/%d/%d, want 0/1/0", predicateCalls, upstream.nextCalls, upstream.closeCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want retained row", ok, err)
	}
	id, _ := got.Field("id")
	if id.String() != "17" || predicateCalls != 1 || upstream.nextCalls != 1 {
		t.Fatalf("retry id=%s predicate calls=%d source Next calls=%d, want 17/1/1", id, predicateCalls, upstream.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFusedFilterRetriesTransientPredicateFailureWithoutAdvancingSource(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(23)})
	upstream := &validatingRetryIterator{row: row}
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{Name: "RetryOnce", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		predicateCalls++
		if predicateCalls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(true), nil
	}})
	iterator := &fusedFilterTableIterator{inner: upstream, predicates: []Value{predicate}, indexes: []int{0}}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want transient cancellation", ok, err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want row", ok, err)
	}
	id, _ := got.Field("id")
	if id.String() != "23" || predicateCalls != 2 || upstream.nextCalls != 1 {
		t.Fatalf("retry id=%s predicate calls=%d source Next calls=%d, want 23/2/1", id, predicateCalls, upstream.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFilterRetainsAcquiredRowAcrossCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(31)})
	host, cancel := context.WithCancel(context.Background())
	upstream := &validatingRetryIterator{row: row, onFirst: cancel}
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{Name: "ProjectedKeep", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		predicateCalls++
		id, _ := args[0].Field("id")
		return LogicalValue(id.String() == "31"), nil
	}})
	iterator := &projectFilterTableIterator{inner: upstream, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0}}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want cancellation", ok, err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want projected row", ok, err)
	}
	id, _ := got.Field("id")
	if id.String() != "31" || predicateCalls != 1 || upstream.nextCalls != 1 {
		t.Fatalf("retry id=%s predicate calls=%d source Next calls=%d, want 31/1/1", id, predicateCalls, upstream.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFilterProjectRetainsAcquiredRowAcrossCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(37)}, RecordField{Name: "extra", Value: TextValue("kept")})
	host, cancel := context.WithCancel(context.Background())
	upstream := &validatingRetryIterator{row: row, onFirst: cancel}
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{Name: "SourceKeep", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func(args []Value) (Value, error) {
		predicateCalls++
		id, _ := args[0].Field("id")
		return LogicalValue(id.String() == "37"), nil
	}})
	iterator := &filterProjectTableIterator{inner: upstream, predicates: []Value{predicate}, indexes: []int{0}, names: []string{"extra"}, outputNames: []string{"label"}}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want cancellation", ok, err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want projected row", ok, err)
	}
	label, found := got.Field("label")
	if !found || label.String() != `"kept"` || predicateCalls != 1 || upstream.nextCalls != 1 {
		t.Fatalf("retry label=%s found=%t predicate calls=%d source Next calls=%d", label, found, predicateCalls, upstream.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTransformIteratorRetainsSourceRowAcrossCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(41)})
	host, cancel := context.WithCancel(context.Background())
	upstream := &validatingRetryIterator{row: row, onFirst: cancel}
	transformCalls := 0
	iterator := &transformTableIterator{inner: upstream, label: "test transform", transform: func(value Value, _ *EvaluationContext) (Value, error) {
		transformCalls++
		id, _ := value.Field("id")
		return id, nil
	}}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next ok=%t err=%v, want cancellation", ok, err)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next ok=%t err=%v, want transformed row", ok, err)
	}
	if got.String() != "41" || transformCalls != 1 || upstream.nextCalls != 1 {
		t.Fatalf("retry result=%s transform calls=%d source Next calls=%d, want 41/1/1", got, transformCalls, upstream.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDistinctComparerDecisionSurvivesPostCallbackCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(51)})
	previous := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(51)})
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	comparer := FunctionValue(&NativeFunction{Name: "CancelAfterCompare", Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}}, Implementation: func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	}})
	it := &distinctTableIterator{
		comparer:               comparer,
		fallback:               []Value{previous},
		pendingCompositeKey:    row,
		hasPendingCompositeKey: true,
		pendingKey:             "",
		hasPendingKey:          true,
	}
	if _, err := it.accept(row, NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("first accept error=%v, want cancellation after comparer", err)
	}
	if calls != 1 || !it.hasPendingDecision || !it.pendingDuplicate || it.fallbackCursor != 1 {
		t.Fatalf("after cancellation calls=%d pending=%t duplicate=%t cursor=%d", calls, it.hasPendingDecision, it.pendingDuplicate, it.fallbackCursor)
	}
	keep, err := it.accept(row, NewEvaluationContext())
	if err != nil || keep {
		t.Fatalf("retry accept keep=%t err=%v, want duplicate rejection", keep, err)
	}
	if calls != 1 || it.index != 1 || it.hasPendingDecision {
		t.Fatalf("after retry calls=%d index=%d pending=%t, want 1/1/false", calls, it.index, it.hasPendingDecision)
	}
}

func TestDistinctComparerRetriesTransientFailureAtSameFallbackEntry(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(61)})
	previous := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(62)})
	calls := 0
	comparer := FunctionValue(&NativeFunction{Name: "RetryComparer", Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}}, Implementation: func([]Value) (Value, error) {
		calls++
		if calls == 1 {
			return Value{}, context.Canceled
		}
		return LogicalValue(false), nil
	}})
	it := &distinctTableIterator{
		comparer:               comparer,
		fallback:               []Value{previous},
		pendingCompositeKey:    row,
		hasPendingCompositeKey: true,
		hasPendingKey:          true,
	}
	if _, err := it.accept(row, NewEvaluationContext()); !errors.Is(err, context.Canceled) {
		t.Fatalf("first accept error=%v, want transient cancellation", err)
	}
	if calls != 1 || it.fallbackCursor != 0 || it.hasPendingDecision {
		t.Fatalf("after failure calls=%d cursor=%d pending=%t", calls, it.fallbackCursor, it.hasPendingDecision)
	}
	keep, err := it.accept(row, NewEvaluationContext())
	if err != nil || !keep {
		t.Fatalf("retry accept keep=%t err=%v, want new distinct row", keep, err)
	}
	if calls != 2 || it.fallbackCursor != 0 || it.index != 1 {
		t.Fatalf("after retry calls=%d cursor=%d index=%d, want 2/0/1", calls, it.fallbackCursor, it.index)
	}
}

type toRecordsLifecycleIterator struct {
	row        Value
	nextErr    error
	closeErr   error
	nextCalls  int
	closeCalls int
}

func (it *toRecordsLifecycleIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextErr != nil {
		return Value{}, false, it.nextErr
	}
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *toRecordsLifecycleIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *toRecordsLifecycleIterator) tableIteratorCleanupPending() bool { return false }

func TestTableToRecordsReleasesTableAfterEOF(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	var source *toRecordsLifecycleIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &toRecordsLifecycleIterator{row: row}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	state := list.listGenerator.records
	if state == nil {
		t.Fatal("ToRecords did not create a lazy list generator")
	}
	first, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok {
		t.Fatalf("first item = (ok=%v, err=%v)", ok, err)
	}
	if !first.IsRecordLike() {
		t.Fatalf("first item kind = %v, want record-like", first.Kind())
	}
	if _, ok, err := state.next(NewEvaluationContext(), 1); err != nil || ok {
		t.Fatalf("EOF item = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if state.table != nil || state.iterator != nil || !state.closed {
		t.Fatal("EOF did not release the retained table and iterator")
	}
	if source == nil || source.closeCalls != 1 {
		t.Fatalf("source close calls = %v, want exactly one", source)
	}
}

func TestTableToRecordsRetainsTableAcrossTransientFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	transientErr := ErrEvaluationByteLimit
	factoryCalls := 0
	var firstSource *toRecordsLifecycleIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			firstSource = &toRecordsLifecycleIterator{nextErr: transientErr}
			return firstSource, nil
		}
		return &toRecordsLifecycleIterator{row: row}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	state := list.listGenerator.records
	if _, ok, err := state.next(NewEvaluationContext(), 0); ok || !errors.Is(err, transientErr) {
		t.Fatalf("first item = (ok=%v, err=%v), want transient failure", ok, err)
	}
	if state.closed || state.table == nil || state.iterator != nil {
		t.Fatal("transient failure must close only the active traversal and retain the repeatable table")
	}
	if firstSource == nil || firstSource.closeCalls != 1 {
		t.Fatal("transient failure did not close the failed traversal exactly once")
	}
	value, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok {
		t.Fatalf("retry item = (ok=%v, err=%v)", ok, err)
	}
	id, found := value.Field("id")
	if !found || id.String() != "9" {
		t.Fatalf("retry item id = %v, found=%v; want 9", id, found)
	}
	if factoryCalls != 2 {
		t.Fatalf("factory calls = %d, want 2", factoryCalls)
	}
}

func TestTableToRecordsReleasesTableAfterTerminalFailure(t *testing.T) {
	terminalErr := errors.New("permanent ToRecords source failure")
	var source *toRecordsLifecycleIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &toRecordsLifecycleIterator{nextErr: terminalErr}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	state := list.listGenerator.records
	if _, ok, err := state.next(NewEvaluationContext(), 0); ok || !errors.Is(err, terminalErr) {
		t.Fatalf("item = (ok=%v, err=%v), want terminal failure", ok, err)
	}
	if !state.closed || state.table != nil || state.iterator != nil {
		t.Fatal("terminal failure retained the table or active iterator")
	}
	if source == nil || source.closeCalls != 1 {
		t.Fatal("terminal failure did not close source exactly once")
	}
}

func TestTableToRecordsCloseFailureMakesAdapterTerminalAndReleasesTable(t *testing.T) {
	terminalErr := errors.New("source read failure")
	closeErr := errors.New("source close failure")
	var source *toRecordsLifecycleIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &toRecordsLifecycleIterator{nextErr: terminalErr, closeErr: closeErr}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	state := list.listGenerator.records
	_, ok, gotErr := state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(gotErr, terminalErr) || !errors.Is(gotErr, closeErr) {
		t.Fatalf("item = (ok=%v, err=%v), want read and close errors", ok, gotErr)
	}
	if !state.closed || state.table != nil || state.iterator != nil {
		t.Fatal("failed cleanup did not make adapter terminal and release retained references")
	}
	if source == nil || source.closeCalls != 1 {
		t.Fatal("failed cleanup did not attempt source Close exactly once")
	}
}

type toRecordsSequenceIterator struct {
	rows       []Value
	failAt     int
	failErr    error
	nextCalls  int
	closeCalls int
}

func (it *toRecordsSequenceIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.failAt > 0 && it.nextCalls == it.failAt {
		return Value{}, false, it.failErr
	}
	index := it.nextCalls - 1
	if index >= len(it.rows) {
		return Value{}, false, nil
	}
	return it.rows[index], true, nil
}

func (it *toRecordsSequenceIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *toRecordsSequenceIterator) tableIteratorCleanupPending() bool { return false }

func TestTableToRecordsRetriesTransientFailureWhileReplayingCachedPrefix(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	second := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	transientErr := ErrEvaluationByteLimit
	factoryCalls := 0
	var replayFailure *toRecordsSequenceIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		switch factoryCalls {
		case 1:
			// Publish the first row, then fail transiently while acquiring the
			// next one so the adapter drops the traversal but keeps the index.
			return &toRecordsSequenceIterator{rows: []Value{first}, failAt: 2, failErr: transientErr}, nil
		case 2:
			// The reopened traversal fails transiently while replaying the
			// already-published prefix.
			replayFailure = &toRecordsSequenceIterator{failAt: 1, failErr: transientErr}
			return replayFailure, nil
		default:
			return &toRecordsSequenceIterator{rows: []Value{first, second}}, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	state := list.listGenerator.records
	value, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok {
		t.Fatalf("first item = (ok=%v, err=%v)", ok, err)
	}
	if id, found := value.Field("id"); !found || id.String() != "1" {
		t.Fatalf("first item id = %v, found=%v; want 1", id, found)
	}

	if _, ok, err := state.next(NewEvaluationContext(), 1); ok || !errors.Is(err, transientErr) {
		t.Fatalf("next row attempt = (ok=%v, err=%v), want transient failure", ok, err)
	}
	if state.closed || state.table == nil || state.iterator != nil || state.index != 1 {
		t.Fatal("transient failure must retain table and committed list index while dropping failed iterator")
	}

	if _, ok, err := state.next(NewEvaluationContext(), 1); ok || !errors.Is(err, transientErr) {
		t.Fatalf("replay attempt = (ok=%v, err=%v), want transient replay failure", ok, err)
	}
	if state.closed || state.table == nil || state.iterator != nil || state.index != 1 {
		t.Fatal("transient replay failure must retain table and committed list index while dropping failed iterator")
	}
	if replayFailure == nil || replayFailure.closeCalls != 1 {
		t.Fatal("failed replay iterator was not closed exactly once")
	}

	value, ok, err = state.next(NewEvaluationContext(), 1)
	if err != nil || !ok {
		t.Fatalf("retry after replay failure = (ok=%v, err=%v)", ok, err)
	}
	if id, found := value.Field("id"); !found || id.String() != "2" {
		t.Fatalf("retried item id = %v, found=%v; want 2", id, found)
	}
	if state.index != 2 || factoryCalls != 3 {
		t.Fatalf("final index=%d factory calls=%d, want index=2 and three traversals", state.index, factoryCalls)
	}
}

func TestTableToRecordsRetriesTransientIteratorFactoryFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(42)})
	transientErr := ErrEvaluationByteLimit
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return nil, transientErr
		}
		return &toRecordsSequenceIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	state := list.listGenerator.records
	if _, ok, err := state.next(NewEvaluationContext(), 0); ok || !errors.Is(err, transientErr) {
		t.Fatalf("first factory attempt = (ok=%v, err=%v), want transient factory failure", ok, err)
	}
	if state.closed || state.table == nil || state.iterator != nil {
		t.Fatal("transient factory failure must leave adapter retryable without retaining an iterator")
	}
	value, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok {
		t.Fatalf("factory retry = (ok=%v, err=%v)", ok, err)
	}
	if id, found := value.Field("id"); !found || id.String() != "42" {
		t.Fatalf("retried item id = %v, found=%v; want 42", id, found)
	}
	if factoryCalls != 2 {
		t.Fatalf("factory calls = %d, want 2", factoryCalls)
	}
}

func TestTableToRecordsSharesImmutableRowsWithoutCopying(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	list := table.ToRecords()
	if list.Kind() != KindList || len(list.list) != 1 {
		t.Fatalf("ToRecords list = %v, want one row", list)
	}
	if &list.list[0] != &table.rows[0] {
		t.Fatal("ToRecords copied immutable table row storage")
	}
	// The public list accessor still returns a detached slice, so callers
	// cannot mutate the table through the returned list storage.
	items, ok := list.List()
	if !ok {
		t.Fatal("ToRecords did not return a materialized list")
	}
	if &items[0] == &table.rows[0] {
		t.Fatal("List exposed the shared backing array")
	}
}

func TestDistinctIteratorCloseRetriesFailedResourceRefund(t *testing.T) {
	for _, test := range []struct {
		name string
		make func(*countingTableIterator, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &distinctTableIterator{inner: source, resourceReservation: reservation}
			},
		},
		{
			name: "project distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &projectDistinctTableIterator{
					inner:    source,
					distinct: distinctTableIterator{resourceReservation: reservation},
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			const retainedBytes int64 = 48
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(retainedBytes); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(retainedBytes) {
				t.Fatal("failed to arrange aggregate-ledger mismatch")
			}
			source := &countingTableIterator{}
			iterator := test.make(source, reservation)

			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "release") {
				t.Fatalf("first Close error=%v, want retained-resource refund failure", firstErr)
			}
			if reservation.Bytes() != retainedBytes || reservation.Context() != ctx {
				t.Fatal("failed Close discarded reservation ownership")
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
			}

			if err := ctx.consumeBytes(retainedBytes); err != nil {
				t.Fatalf("restore aggregate ledger for retry: %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close retry: %v", err)
			}
			if reservation.Bytes() != 0 || reservation.Context() != nil {
				t.Fatal("successful Close retry did not release reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after retry=%d, want still 1", source.closeCalls)
			}
		})
	}
}

type completedDiagnosticCloseIterator struct {
	cause error
	calls int
}

func (it *completedDiagnosticCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}
func (it *completedDiagnosticCloseIterator) Close() error                      { it.calls++; return it.cause }
func (it *completedDiagnosticCloseIterator) tableIteratorCleanupPending() bool { return false }

type wrapperRetryCloseIterator struct {
	calls    int
	failures int
	cause    error
}

func (it *wrapperRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *wrapperRetryCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return it.cause
	}
	return nil
}

func (it *wrapperRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

type recoveredReservationDiagnosticIterator struct {
	diagnostic error
	recovered  error
	calls      int
	closeNil   bool
}

func (it *recoveredReservationDiagnosticIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *recoveredReservationDiagnosticIterator) Close() error {
	it.calls++
	if it.closeNil {
		return nil
	}
	return it.diagnostic
}

func (it *recoveredReservationDiagnosticIterator) tableIteratorCleanupPending() bool {
	return false
}

func (it *recoveredReservationDiagnosticIterator) tableIteratorRecoveredReservationCloseDiagnostic() error {
	if it.recovered != nil {
		return it.recovered
	}
	return it.diagnostic
}

func TestTableIteratorHasIndependentCloseCauseThroughContext(t *testing.T) {
	history := fmt.Errorf("%w: Distinct retained resource release: %w",
		ErrTableRetainedResourceCleanup, errors.New("reservation refund failed"))
	independent := errors.New("completed child close diagnostic")

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "exact history", err: history, want: false},
		{name: "contextual history only", err: fmt.Errorf("outer cleanup context: %w", history), want: false},
		{name: "joined history and independent diagnostic", err: errors.Join(history, independent), want: true},
		{name: "contextual join with independent diagnostic", err: fmt.Errorf("child cleanup: %w", errors.Join(history, independent)), want: true},
		{name: "nested contextual independent diagnostic", err: fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", independent)), want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := tableIteratorHasIndependentCloseCause(test.err, history); got != test.want {
				t.Fatalf("tableIteratorHasIndependentCloseCause(%v)=%t, want %t", test.err, got, test.want)
			}
		})
	}
}

func TestRemoveTableIteratorRetryAttemptCausePreservesIndependentRefund(t *testing.T) {
	completed := errors.New("completed leaf source close")
	refund := errors.New("reservation refund still pending")
	attempt := fmt.Errorf("child cleanup attempt: %w", errors.Join(
		fmt.Errorf("source close handoff: %w", completed),
		fmt.Errorf("reservation release: %w", refund),
	))

	got := removeTableIteratorRetryAttemptCause(attempt, completed)
	if errors.Is(got, completed) {
		t.Fatalf("retry attempt = %v, unexpectedly retains completed leaf close", got)
	}
	if !errors.Is(got, refund) {
		t.Fatalf("retry attempt = %v, lost independent refund failure", got)
	}
	if strings.Contains(got.Error(), completed.Error()) || strings.Contains(got.Error(), "child cleanup attempt") {
		t.Fatalf("retry attempt = %q, retained completed or stale outer attempt context", got)
	}

	// Model the ownership-boundary reconciliation used by
	// closeTableIteratorOnceAttempt: first split completed history out of the
	// contextual handoff, then retire only the pending refund attempt. The
	// completed leaf error must remain available after that retry succeeds.
	pendingOnly := tableIteratorPendingAttemptExcludingDiagnostic(attempt, completed)
	if errors.Is(pendingOnly, completed) {
		t.Fatalf("pending-only snapshot = %v, unexpectedly includes completed leaf close", pendingOnly)
	}
	if !errors.Is(pendingOnly, refund) {
		t.Fatalf("pending-only snapshot = %v, lost independent refund failure", pendingOnly)
	}
	completedAfterRetry := removeTableIteratorRetryAttemptCause(completed, pendingOnly)
	if !errors.Is(completedAfterRetry, completed) {
		t.Fatalf("completed history after retry = %v, lost stable leaf close", completedAfterRetry)
	}
}

func TestLocalGroupPendingCloseAttemptExcludesCompletedHandoffCause(t *testing.T) {
	completed := errors.New("completed source Close failure")
	refund := errors.New("local group reservation refund pending")
	group := &localGroupStreamingIterator{
		completedChildCloseErr: completed,
		pendingCloseHandoffErr: fmt.Errorf("local group cleanup handoff: %w", errors.Join(
			fmt.Errorf("source Close: %w", completed),
			fmt.Errorf("reservation refund: %w", refund),
		)),
	}

	attempt := tableIteratorPendingCloseAttemptDiagnostic(group)
	if errors.Is(attempt, completed) {
		t.Fatalf("LocalGroup pending attempt=%v, unexpectedly includes completed source Close cause", attempt)
	}
	if !errors.Is(attempt, refund) {
		t.Fatalf("LocalGroup pending attempt=%v, lost independent reservation refund", attempt)
	}
}

func TestNestedCloseSuppressesRecoveredReservationDiagnostic(t *testing.T) {
	// Match LocalGroup's contextual multi-error exactly. The parent may drop
	// this complete recovered diagnostic, but must not split it when it is
	// only one component of a larger aggregate.
	history := fmt.Errorf("%w: group retained reservation release: %w",
		ErrTableRetainedResourceCleanup, errors.New("evaluation context byte balance is smaller than retained reservation release"))
	child := &recoveredReservationDiagnosticIterator{diagnostic: history}
	var inner TableRowIterator = child
	var closeErr error

	attemptErr := closeTableIteratorOnceAttemptWithNestedStats(&inner, &closeErr)
	if attemptErr != nil || closeErr != nil {
		t.Fatalf("nested close attempt=(%v), cached close=%v; want recovered reservation history suppressed", attemptErr, closeErr)
	}
	if inner != nil || child.calls != 1 {
		t.Fatalf("nested child state: inner=%v Close calls=%d, want detached/1", inner, child.calls)
	}

	// A later Close may succeed without returning the historical error. The
	// parent can still have cached that error from an earlier attempt, so the
	// shared helper must consult the recovered marker on its nil-error path.
	retriedChild := &recoveredReservationDiagnosticIterator{
		recovered: history,
		closeNil:  true,
	}
	inner = retriedChild
	closeErr = history
	if attemptErr := closeTableIteratorOnceAttempt(&inner, &closeErr); attemptErr != nil {
		t.Fatalf("successful retry close attempt=%v, want nil", attemptErr)
	}
	if closeErr != nil {
		t.Fatalf("successful retry retained recovered parent diagnostic: %v", closeErr)
	}
	if inner != nil || retriedChild.calls != 1 {
		t.Fatalf("successful retry child state: inner=%v Close calls=%d, want detached/1", inner, retriedChild.calls)
	}

	// Filtering a recovered reservation history must not discard an
	// independent diagnostic already cached by the parent.
	permanent := errors.New("independent completed child diagnostic")
	inner = &recoveredReservationDiagnosticIterator{diagnostic: history}
	closeErr = errors.Join(history, permanent)
	if attemptErr := closeTableIteratorOnceAttempt(&inner, &closeErr); attemptErr != nil {
		t.Fatalf("nested close with independent history=%v, want nil", attemptErr)
	}
	if closeErr == nil || closeErr.Error() != permanent.Error() || !errors.Is(closeErr, permanent) {
		t.Fatalf("nested close retained diagnostic=%v, want only %q", closeErr, permanent)
	}
}

func TestNestedFilterWrappersRetryChildCleanupWithoutStaleErrors(t *testing.T) {
	cleanupErr := errors.New("nested source cleanup pending")
	source := &wrapperRetryCloseIterator{failures: 1, cause: cleanupErr}
	validating := &validatingTableIterator{inner: source}
	fused := &fusedFilterTableIterator{inner: validating}
	outer := &filterTableIterator{inner: fused}

	if err := outer.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first outer Close() = %v, want nested cleanup error", err)
	}
	if !outer.tableIteratorCleanupPending() || !fused.tableIteratorCleanupPending() ||
		!validating.tableIteratorCleanupPending() {
		t.Fatal("nested wrappers lost ownership while source cleanup remained pending")
	}

	if err := outer.Close(); err != nil {
		t.Fatalf("second outer Close() = %v, want recovered cleanup without stale errors", err)
	}
	if outer.tableIteratorCleanupPending() || fused.tableIteratorCleanupPending() ||
		validating.tableIteratorCleanupPending() {
		t.Fatal("nested wrappers retained ownership after source cleanup succeeded")
	}
	if source.calls != 2 {
		t.Fatalf("source Close calls = %d, want exactly 2", source.calls)
	}
	if err := outer.Close(); err != nil {
		t.Fatalf("idempotent outer Close() = %v, want nil", err)
	}
	if source.calls != 2 {
		t.Fatalf("idempotent Close replayed source cleanup: calls=%d", source.calls)
	}
}

func TestWrapperPreservesCompletedChildCloseDiagnostic(t *testing.T) {
	closeErr := errors.New("source closed with diagnostic")
	// A completed child may return a diagnostic; it must be detached, while
	// the diagnostic remains visible on every subsequent Close.
	child := &completedDiagnosticCloseIterator{cause: closeErr}
	wrapper := &filterTableIterator{inner: child}
	if err := wrapper.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close() = %v, want completed child diagnostic", err)
	}
	if wrapper.tableIteratorCleanupPending() {
		t.Fatal("wrapper retained a child whose cleanup was already complete")
	}
	if err := wrapper.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("repeated Close() = %v, want preserved historical diagnostic", err)
	}
}

func TestDistinctWrappersRetryNestedChildCleanupWithoutStaleErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "distinct",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner}
			},
		},
		{
			name: "project distinct",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanupErr := errors.New("nested distinct source cleanup pending")
			source := &wrapperRetryCloseIterator{failures: 1, cause: cleanupErr}
			iterator := tc.wrap(source)
			state := iterator.(tableIteratorCleanupState)

			if err := iterator.Close(); !errors.Is(err, cleanupErr) {
				t.Fatalf("first Close() = %v, want retryable child cleanup error", err)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("Distinct wrapper dropped child ownership while cleanup was pending")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close() = %v, want successful recovery without stale error", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("Distinct wrapper retained child ownership after successful cleanup")
			}
			if source.calls != 2 {
				t.Fatalf("source Close calls = %d, want exactly 2", source.calls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("idempotent Close() = %v, want nil", err)
			}
			if source.calls != 2 {
				t.Fatalf("idempotent Close replayed source cleanup: calls=%d", source.calls)
			}
		})
	}
}

func TestFusedIteratorClosePropagatesRetryableChildCleanupErrors(t *testing.T) {
	factories := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project filter",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner}
			},
		},
		{
			name: "filter project",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner}
			},
		},
		{
			name: "transform",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner}
			},
		},
	}
	for _, factory := range factories {
		t.Run(factory.name, func(t *testing.T) {
			cleanupErr := errors.New("child cleanup still pending")
			source := &wrapperRetryCloseIterator{failures: 1, cause: cleanupErr}
			iterator := factory.wrap(source)
			state := iterator.(tableIteratorCleanupState)

			if err := iterator.Close(); !errors.Is(err, cleanupErr) {
				t.Fatalf("first Close() = %v, want retryable child cleanup error", err)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("wrapper lost child ownership while cleanup was pending")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close() = %v, want successful recovery without stale error", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("wrapper retained child ownership after cleanup succeeded")
			}
			if source.calls != 2 {
				t.Fatalf("source Close calls = %d, want 2", source.calls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("idempotent Close() = %v, want nil", err)
			}
		})
	}
}

func TestTableIterateContainsFactoryPanic(t *testing.T) {
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		panic("factory exploded")
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if iterator != nil || err == nil {
		t.Fatalf("Iterate = (%v, %v), want nil iterator and recovered factory error", iterator, err)
	}
	if !strings.Contains(err.Error(), "table iterator factory panicked: factory exploded") {
		t.Fatalf("Iterate error = %v, want factory panic diagnostic", err)
	}
}

type panicCloseFactoryIterator struct {
	closeCalls int
}

func (it *panicCloseFactoryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panicCloseFactoryIterator) Close() error {
	it.closeCalls++
	panic("partial factory close exploded")
}

func (it *panicCloseFactoryIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratePreservesFactoryAndPartialClosePanics(t *testing.T) {
	factoryFailure := errors.New("factory initialization failed")
	source := &panicCloseFactoryIterator{}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, factoryFailure
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if iterator != nil || err == nil {
		t.Fatalf("Iterate = (%v, %v), want nil iterator and joined failures", iterator, err)
	}
	if !errors.Is(err, factoryFailure) {
		t.Fatalf("Iterate error = %v, want factory failure", err)
	}
	if !strings.Contains(err.Error(), "table iterator Close panicked: partial factory close exploded") {
		t.Fatalf("Iterate error = %v, want partial iterator Close panic diagnostic", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("partial iterator Close calls = %d, want exactly once", source.closeCalls)
	}
}

func TestValidatingIteratorCloseDiscardsCancelledPendingRowAndPreservesCleanupError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(73)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	cleanupErr := errors.New("pending-row source cleanup failed")
	upstream := &validatingRetryIterator{
		row:      row,
		onFirst:  cancel,
		closeErr: cleanupErr,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return upstream, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	cancelledContext := NewEvaluationContextWithContext(host)
	if _, ok, nextErr := iterator.Next(cancelledContext); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled Next = (ok=%t, err=%v), want cancellation after source acquired a row", ok, nextErr)
	}
	if got := cancelledContext.RowsConsumed(); got != 0 {
		t.Fatalf("cancelled pending row consumed %d rows, want 0 before publication", got)
	}
	if upstream.nextCalls != 1 || upstream.closeCalls != 0 {
		t.Fatalf("before Close source Next/Close = %d/%d, want 1/0", upstream.nextCalls, upstream.closeCalls)
	}

	if closeErr := iterator.Close(); !errors.Is(closeErr, cleanupErr) {
		t.Fatalf("Close error = %v, want source cleanup failure", closeErr)
	}
	if upstream.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", upstream.closeCalls)
	}
	if _, more, nextErr := iterator.Next(NewEvaluationContext()); more || !errors.Is(nextErr, cleanupErr) {
		t.Fatalf("Next after failed Close = (more=%t, err=%v), want cached cleanup failure and no pending row", more, nextErr)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, cleanupErr) {
		t.Fatalf("repeated Close error = %v, want cached cleanup failure", closeErr)
	}
	if upstream.nextCalls != 1 || upstream.closeCalls != 1 {
		t.Fatalf("after repeated Close source Next/Close = %d/%d, want 1/1", upstream.nextCalls, upstream.closeCalls)
	}
}

// ---- runtime/table_iterator_working_set_retry_test.go ----
func injectWorkingSetReleaseFailure(t *testing.T, context *EvaluationContext) *tableWorkingSet {
	t.Helper()
	workingSet := newTableWorkingSet(context)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	return workingSet
}

func repairWorkingSetReleaseFailure(t *testing.T, context *EvaluationContext) {
	t.Helper()
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
}

func TestFilterProjectRetriesWorkingSetCleanupBeforeSourceAdvance(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	iterator := &filterProjectTableIterator{
		inner:      inner,
		names:      []string{"id"},
		workingSet: workingSet,
	}

	if _, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("first Next() = (ok=%v, err=%v), want cleanup retry error", ok, err)
	}
	if iterator.workingSet != workingSet || inner.index != 0 {
		t.Fatal("failed cleanup lost owner or advanced source")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	got, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next() after repair = (ok=%v, err=%v), want row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "9" {
		t.Fatalf("projected id = %v, found=%v, want 9", id, found)
	}
	if iterator.workingSet != nil {
		t.Fatal("working-set owner remains after successful retry")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTransformIteratorRetriesWorkingSetCleanupBeforeSourceAdvance(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	iterator := &transformTableIterator{
		inner:      inner,
		label:      "test transform",
		transform:  func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		workingSet: workingSet,
	}

	if _, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("first Next() = (ok=%v, err=%v), want cleanup retry error", ok, err)
	}
	if iterator.workingSet != workingSet || inner.index != 0 {
		t.Fatal("failed cleanup lost owner or advanced source")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	got, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next() after repair = (ok=%v, err=%v), want transformed row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "11" {
		t.Fatalf("transformed id = %v, found=%v, want 11", id, found)
	}
	if iterator.workingSet != nil {
		t.Fatal("working-set owner remains after successful retry")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestValidatingIteratorReusesSchemaIndexAndReleasesItOnClose(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "label", Value: TextValue("first")}, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("second")}),
	}
	source := &sliceTableIterator{rows: rows}
	iterator := &validatingTableIterator{
		inner:         source,
		columns:       []TableColumn{{Name: "id"}, {Name: "label"}},
		normalizeRows: true,
	}
	ctx := NewEvaluationContext()
	first, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v)", ok, err)
	}
	indexes := iterator.columnIndexes
	if len(indexes) != 2 || indexes["id"] != 0 || indexes["label"] != 1 {
		t.Fatalf("schema index = %#v, want id=0 label=1", indexes)
	}
	if iterator.indexReservation == nil || iterator.indexReservation.Bytes() != 128 {
		t.Fatalf("schema index reservation = %#v, want 128 bytes", iterator.indexReservation)
	}
	second, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("second Next = (ok=%t, err=%v)", ok, err)
	}
	if iterator.columnIndexes["id"] != 0 || len(iterator.columnIndexes) != 2 {
		t.Fatalf("schema index changed after second row: %#v", iterator.columnIndexes)
	}
	for _, item := range []struct {
		value Value
		want  string
	}{{value: first, want: "1"}, {value: second, want: "2"}} {
		id, found := item.value.Field("id")
		if !found || id.String() != item.want {
			t.Fatalf("normalized row id=%v found=%t, want %s", id, found, item.want)
		}
	}
	beforeClose := ctx.BytesConsumed()
	if beforeClose < 128 {
		t.Fatalf("bytes before Close=%d, want retained schema index charge", beforeClose)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.columnIndexes != nil || iterator.indexReservation != nil {
		t.Fatal("Close retained schema index or reservation")
	}
	if got, want := ctx.BytesConsumed(), beforeClose-128; got != want {
		t.Fatalf("bytes after Close=%d, want %d after releasing schema index", got, want)
	}
}

func TestValidatingIteratorTransfersCachedSchemaReservationAcrossContexts(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "label", Value: TextValue("first")}, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("second")}),
	}
	iterator := &validatingTableIterator{
		inner:         &sliceTableIterator{rows: rows},
		columns:       []TableColumn{{Name: "id"}, {Name: "label"}},
		normalizeRows: true,
	}
	origin := NewEvaluationContext()
	if _, ok, err := iterator.Next(origin); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v)", ok, err)
	}
	reservation := iterator.indexReservation
	if reservation == nil || reservation.Context() != origin {
		t.Fatalf("schema reservation owner = %#v, want origin context", reservation)
	}
	originRowBytes := origin.BytesConsumed()
	if originRowBytes <= reservation.Bytes() {
		t.Fatalf("origin bytes=%d, want schema reservation %d plus published row", originRowBytes, reservation.Bytes())
	}

	destination := NewEvaluationContext()
	if _, ok, err := iterator.Next(destination); err != nil || !ok {
		t.Fatalf("second Next = (ok=%t, err=%v), want successful cross-context resume", ok, err)
	}
	if reservation.Context() != destination {
		t.Fatal("cached schema reservation did not transfer to destination context")
	}
	if got := origin.BytesConsumed(); got != originRowBytes-reservation.Bytes() {
		t.Fatalf("origin bytes after schema transfer=%d, want only its published row charge %d", got, originRowBytes-reservation.Bytes())
	}
	if got := destination.BytesConsumed(); got <= reservation.Bytes() {
		t.Fatalf("destination bytes=%d, want schema reservation %d plus published row", got, reservation.Bytes())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.indexReservation != nil {
		t.Fatal("Close retained transferred schema reservation")
	}
	if got := destination.BytesConsumed(); got == 0 {
		t.Fatal("Close unexpectedly released the published row charge with the schema reservation")
	}
	if got := origin.BytesConsumed(); got == 0 {
		t.Fatal("origin published row charge was not retained")
	}
}

func TestValidatingIteratorKeepsSchemaOnNormalizedRowRetry(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	iterator := &validatingTableIterator{
		inner:         &sliceTableIterator{rows: []Value{row}},
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}
	origin := NewEvaluationContextWithLimits(nil, 1, 4096)
	if err := origin.consumeRows(1); err != nil {
		t.Fatalf("consume row budget before normalization: %v", err)
	}
	if _, ok, err := iterator.Next(origin); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want row-budget pause after normalization", ok, err)
	}
	if !iterator.pendingRowNormalized || iterator.indexReservation == nil || iterator.pendingRowReservation == nil {
		t.Fatal("row-budget pause did not retain normalized row and both reservation owners")
	}
	destination := NewEvaluationContext()
	published, ok, err := iterator.Next(destination)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want successful publication", ok, err)
	}
	id, found := published.Field("id")
	if !found || id.String() != "7" {
		t.Fatalf("published row id=%v found=%t, want 7", id, found)
	}
	if iterator.indexReservation.Context() != origin {
		t.Fatal("schema reservation moved away from the context that built the reusable schema cache")
	}
	if iterator.pendingRowReservation != nil {
		t.Fatal("published row retained iterator ownership of its row reservation")
	}
	if got := origin.BytesConsumed(); got != iterator.indexReservation.Bytes() {
		t.Fatalf("origin bytes after row handoff=%d, want only retained schema index %d", got, iterator.indexReservation.Bytes())
	}
	if got := destination.BytesConsumed(); got == 0 {
		t.Fatal("destination has no published normalized-row charge")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.indexReservation != nil {
		t.Fatal("Close retained schema reservation after normalized-row retry")
	}
}

func TestValidatingIteratorSparseLazyRowsChargeOnlyRetainedFields(t *testing.T) {
	const columnCount = 128
	const rowCount = 8
	columns := make([]TableColumn, columnCount)
	for index := range columns {
		columns[index] = TableColumn{Name: fmt.Sprintf("column_%03d", index), Optional: true}
	}
	rows := make([]Value, rowCount)
	for index := range rows {
		rows[index] = lazyRecordValue([]LazyRecordField{
			{Name: "column_096", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(96), nil
			})},
			{Name: "column_001", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(1), nil
			})},
		})
	}
	iterator := &validatingTableIterator{
		inner:         &sliceTableIterator{rows: rows},
		columns:       columns,
		normalizeRows: true,
	}
	context := NewEvaluationContext()
	defer func() {
		if err := iterator.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	var previousBytes int64
	for index := 0; index < rowCount; index++ {
		row, ok, err := iterator.Next(context)
		if err != nil || !ok {
			t.Fatalf("Next(%d) = (ok=%t, err=%v)", index, ok, err)
		}
		if got := len(row.lazyFields); got != 2 {
			t.Fatalf("row %d retained %d lazy fields, want 2", index, got)
		}
		if index == 0 {
			previousBytes = context.BytesConsumed()
			if iterator.indexReservation == nil {
				t.Fatal("iterator did not retain its shared schema reservation")
			}
			continue
		}
		delta := context.BytesConsumed() - previousBytes
		want := int64(64 + 2*24)
		if delta != want {
			t.Fatalf("row %d incremental retained bytes=%d, want %d for two retained fields (not %d schema columns)", index, delta, want, columnCount)
		}
		previousBytes = context.BytesConsumed()
	}
	if _, ok, err := iterator.Next(context); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	// EOF closes the iterator and releases its shared schema index. Only the
	// eight published sparse rows remain charged to this context.
	if got, want := context.BytesConsumed(), int64(rowCount)*(64+2*24); got != want {
		t.Fatalf("bytes after EOF=%d, want %d retained row bytes without schema/index metadata", got, want)
	}

	// Materialized tables have already normalized their rows at construction;
	// iterating that snapshot must not add per-row normalization charges.
	materialized, err := NewTable(columns, rows)
	if err != nil {
		t.Fatalf("NewTable materialized comparison: %v", err)
	}
	materializedIterator, err := materialized.Iterate()
	if err != nil {
		t.Fatalf("materialized Iterate: %v", err)
	}
	materializedContext := NewEvaluationContext()
	materializedRows := 0
	for {
		_, ok, nextErr := materializedIterator.Next(materializedContext)
		if nextErr != nil {
			t.Fatalf("materialized Next: %v", nextErr)
		}
		if !ok {
			break
		}
		materializedRows++
	}
	if materializedRows != rowCount {
		t.Fatalf("materialized rows=%d, want %d", materializedRows, rowCount)
	}
	if got := materializedContext.BytesConsumed(); got != 0 {
		t.Fatalf("materialized iteration added %d bytes, want no normalization charge", got)
	}
	if err := materializedIterator.Close(); err != nil {
		t.Fatalf("materialized Close: %v", err)
	}
}

func TestValidatingIteratorSparseLazyRowBudgetFailureRetriesWithoutDoubleCharge(t *testing.T) {
	row := lazyRecordValue([]LazyRecordField{
		{Name: "column_03", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(3), nil
		})},
		{Name: "column_01", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
	})
	source := &validatingRetryIterator{row: row}
	columns := []TableColumn{
		{Name: "column_00", Optional: true},
		{Name: "column_01", Optional: true},
		{Name: "column_02", Optional: true},
		{Name: "column_03", Optional: true},
	}
	iterator := &validatingTableIterator{inner: source, columns: columns, normalizeRows: true}

	// Four schema entries consume 256 bytes. Leave no room for the 112-byte
	// retained sparse row, so normalization must fail without publishing it.
	limited := NewEvaluationContextWithLimits(nil, 1, 4*64)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%t, err=%v), want sparse-row byte-budget failure", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after budget failure=%d, want 1", source.nextCalls)
	}
	if got := limited.BytesConsumed(); got != 4*64 {
		t.Fatalf("limited context retained %d bytes, want only its cached schema index", got)
	}

	// The retry context must accommodate the transferred schema, retained row,
	// and temporary two-field staging buffer (released before publication).
	retry := NewEvaluationContextWithLimits(nil, 1, 4*64+112+2*24)
	published, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want sparse row publication", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after retry=%d, want 1 (pending row must not be reread)", source.nextCalls)
	}
	if got, want := len(published.lazyFields), 2; got != want {
		t.Fatalf("published sparse field count=%d, want %d", got, want)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("limited context retained %d bytes after schema transfer, want 0", got)
	}
	if got, want := retry.BytesConsumed(), int64(4*64+112); got != want {
		t.Fatalf("retry bytes=%d, want %d schema plus one retained sparse row", got, want)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if got := retry.BytesConsumed(); got != 112 {
		t.Fatalf("retry bytes after EOF=%d, want only the published sparse row charge", got)
	}
}

func TestValidatingIteratorSparseLazyRowCancellationRetryDoesNotReread(t *testing.T) {
	row := lazyRecordValue([]LazyRecordField{
		{Name: "column_02", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		})},
		{Name: "column_00", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(0), nil
		})},
	})
	host, cancel := context.WithCancel(context.Background())
	source := &validatingRetryIterator{row: row, onFirst: cancel}
	iterator := &validatingTableIterator{
		inner: source,
		columns: []TableColumn{
			{Name: "column_00", Optional: true},
			{Name: "column_01", Optional: true},
			{Name: "column_02", Optional: true},
		},
		normalizeRows: true,
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next = (ok=%t, err=%v), want cancellation with source row retained", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after cancellation=%d, want 1", source.nextCalls)
	}

	retry := NewEvaluationContext()
	published, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained sparse row", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after retry=%d, want 1 (cancelled row must not be skipped or reread)", source.nextCalls)
	}
	if got := len(published.lazyFields); got != 2 {
		t.Fatalf("published sparse field count=%d, want 2", got)
	}
	if got, want := retry.BytesConsumed(), int64(3*64+64+2*24); got != want {
		t.Fatalf("retry bytes=%d, want %d schema index plus sparse row", got, want)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if got := retry.BytesConsumed(); got != 64+2*24 {
		t.Fatalf("retry bytes after EOF=%d, want only the published sparse row charge", got)
	}
}

func TestValidatingIteratorNormalizesLazyRecordWithoutForcingFields(t *testing.T) {
	forced := 0
	idThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		forced++
		return NumberFromInt64(17), nil
	})
	labelThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		forced++
		return TextValue("deferred"), nil
	})
	row := lazyRecordValue([]LazyRecordField{
		{Name: "label", Thunk: labelThunk},
		{Name: "id", Thunk: idThunk},
	})
	iterator := &validatingTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		columns: []TableColumn{
			{Name: "id"},
			{Name: "label"},
			{Name: "optional", Optional: true},
		},
		normalizeRows: true,
	}
	published, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%t, err=%v), want normalized lazy row", ok, err)
	}
	if forced != 0 || idThunk.Status() != ThunkPending || labelThunk.Status() != ThunkPending {
		t.Fatalf("normalization forced lazy fields: forced=%d id=%v label=%v", forced, idThunk.Status(), labelThunk.Status())
	}
	if len(published.lazyFields) != 2 || published.lazyFields[0].Name != "id" || published.lazyFields[1].Name != "label" {
		t.Fatalf("normalized lazy field order = %#v, want [id label]", published.lazyFields)
	}
	value, found, err := published.FieldWithContext("label", NewEvaluationContext())
	if err != nil || !found || value.String() != "\"deferred\"" {
		t.Fatalf("FieldWithContext(label) = (%v, %t, %v), want deferred", value, found, err)
	}
	if forced != 1 || idThunk.Status() != ThunkPending || labelThunk.Status() != ThunkCompleted {
		t.Fatalf("field access forced unexpected thunks: forced=%d id=%v label=%v", forced, idThunk.Status(), labelThunk.Status())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestValidatingIteratorRejectsDuplicateLazyRecordColumns(t *testing.T) {
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil })},
	})
	iterator := &validatingTableIterator{
		inner:         &sliceTableIterator{rows: []Value{row}},
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil || !strings.Contains(err.Error(), "duplicate column") {
		t.Fatalf("Next = (ok=%t, err=%v), want duplicate lazy column error", ok, err)
	}
	if err := iterator.Close(); err == nil || !strings.Contains(err.Error(), "duplicate column") {
		t.Fatalf("Close = %v, want preserved duplicate-column terminal error", err)
	}
}

func TestValidatingIteratorMaterializesLazyRecordForTypedColumns(t *testing.T) {
	forced := 0
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return TextValue("not-a-number"), nil
		}),
	}})
	iterator := &validatingTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		columns: []TableColumn{{
			Name: "id",
			Type: &numberType,
		}},
		normalizeRows: true,
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Next = (ok=%t, err=%v), want typed lazy value mismatch", ok, err)
	}
	if forced != 1 {
		t.Fatalf("typed lazy field forced %d times, want exactly once", forced)
	}
	if err := iterator.Close(); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Close = %v, want preserved typed validation error", err)
	}
}

func TestValidatingIteratorLazyNormalizationRetainsAndReleasesReservation(t *testing.T) {
	forced := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "label", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return TextValue("deferred"), nil
		})},
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return NumberFromInt64(18), nil
		})},
	})
	iterator := &validatingTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		columns: []TableColumn{
			{Name: "id"},
			{Name: "label"},
		},
		normalizeRows: true,
	}
	context := NewEvaluationContextWithLimits(nil, 0, 10_000)
	if _, ok, err := iterator.Next(context); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Next = (ok=%t, err=%v), want publication row-budget failure", ok, err)
	}
	if forced != 0 {
		t.Fatalf("lazy normalization forced %d fields, want none", forced)
	}
	if iterator.pendingRowReservation == nil || iterator.pendingRowReservation.Bytes() <= 0 {
		t.Fatal("pending lazy row has no retained allocation reservation")
	}
	if got := context.BytesConsumed(); got <= 64 {
		t.Fatalf("bytes before Close=%d, want schema index plus lazy row allocation", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.pendingRowReservation != nil || iterator.indexReservation != nil {
		t.Fatal("Close retained lazy row or schema reservation")
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close=%d, want 0", got)
	}
	if forced != 0 {
		t.Fatalf("Close forced %d lazy fields, want none", forced)
	}
}

func BenchmarkNormalizeLazyTableRowSparseSchema(b *testing.B) {
	const columnCount = 4096
	columns := make([]TableColumn, columnCount)
	indexes := make(map[string]int, columnCount)
	for index := range columns {
		name := fmt.Sprintf("column_%04d", index)
		columns[index] = TableColumn{Name: name, Optional: true}
		indexes[name] = index
	}
	row := lazyRecordValue([]LazyRecordField{
		{Name: "column_3072", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })},
		{Name: "column_0010", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil })},
	})
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		if _, err := normalizeLazyTableRowWithIndexes(columns, indexes, row, 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkValidatingIteratorNormalizeRows(b *testing.B) {
	const rowCount = 1024
	rows := make([]Value, rowCount)
	for index := range rows {
		row, err := RecordValue(
			RecordField{Name: "label", Value: TextValue("benchmark-row")},
			RecordField{Name: "id", Value: NumberFromInt64(int64(index))},
		)
		if err != nil {
			b.Fatal(err)
		}
		rows[index] = row
	}
	columns := []TableColumn{{Name: "id"}, {Name: "label"}}
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		iterator := &validatingTableIterator{
			inner:         &sliceTableIterator{rows: rows},
			columns:       columns,
			normalizeRows: true,
		}
		context := NewEvaluationContext()
		for {
			_, ok, err := iterator.Next(context)
			if err != nil {
				b.Fatal(err)
			}
			if !ok {
				break
			}
		}
		if err := iterator.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestValidatingIteratorCloseReleasesUnpublishedNormalizedRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(92)})
	iterator := &validatingTableIterator{
		inner:         &validatingRetryIterator{row: row},
		columns:       []TableColumn{{Name: "id"}},
		normalizeRows: true,
	}
	context := NewEvaluationContextWithLimits(nil, 0, 10_000)
	if _, ok, err := iterator.Next(context); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Next = (ok=%t, err=%v), want publication row-budget failure", ok, err)
	}
	if got := context.BytesConsumed(); got <= 64 {
		t.Fatalf("bytes before Close=%d, want schema index plus retained normalized row", got)
	}
	if iterator.pendingRowReservation == nil || iterator.pendingRowReservation.Bytes() == 0 {
		t.Fatal("unpublished normalized row has no retained reservation")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.pendingRowReservation != nil || iterator.indexReservation != nil {
		t.Fatal("Close retained pending row or schema reservation")
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close=%d, want 0 after releasing unpublished output and schema", got)
	}
}

func TestValidatingIteratorRetriesPendingNormalizationReservationRelease(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 4096)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(93)})
	iterator := &validatingTableIterator{
		inner:                 &sliceTableIterator{},
		columns:               []TableColumn{{Name: "id"}},
		normalizeRows:         true,
		pendingRow:            row,
		hasPendingRow:         true,
		pendingRowReservation: reservation,
	}
	if !context.releaseBytes(64) {
		t.Fatal("test setup could not invalidate aggregate byte balance")
	}
	if _, ok, err := iterator.Next(context); ok || err == nil {
		t.Fatalf("Next with inconsistent rollback balance = (ok=%t, err=%v), want cleanup failure", ok, err)
	}
	if iterator.pendingRowReservation != reservation || reservation.Bytes() != 64 {
		t.Fatal("failed rollback discarded its retained reservation owner")
	}
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate byte balance: %v", err)
	}
	if _, ok, err := iterator.Next(context); err != nil || !ok {
		t.Fatalf("Next after restoring balance = (ok=%t, err=%v), want successful retry", ok, err)
	}
	if iterator.pendingRowReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("successful rollback retry did not release the old reservation")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestDistinctIteratorReportsPendingEqualityCleanupOwnership(t *testing.T) {
	equality := newValueEqualityState(NumberFromInt64(1), NumberFromInt64(1))
	iterator := &distinctTableIterator{pendingEquality: equality}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Distinct iterator did not report pending equality cleanup ownership")
	}
	if err := iterator.releaseState(); err != nil {
		t.Fatalf("releaseState: %v", err)
	}
	if iterator.pendingEquality != nil {
		t.Fatal("Distinct iterator retained equality state after successful cleanup")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("Distinct iterator still reports cleanup pending after successful cleanup")
	}

	projectedEquality := newValueEqualityState(NumberFromInt64(2), NumberFromInt64(2))
	projected := &projectDistinctTableIterator{
		distinct: distinctTableIterator{pendingEquality: projectedEquality},
	}
	if !projected.tableIteratorCleanupPending() {
		t.Fatal("Project-Distinct iterator did not report pending equality cleanup ownership")
	}
	if err := projected.distinct.releaseState(); err != nil {
		t.Fatalf("projected releaseState: %v", err)
	}
	if projected.tableIteratorCleanupPending() {
		t.Fatal("Project-Distinct iterator still reports cleanup pending after successful cleanup")
	}

	fusedBuilders := []struct {
		name  string
		build func(*valueEqualityState) TableRowIterator
	}{
		{
			name: "filter-project-distinct",
			build: func(equality *valueEqualityState) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					distinct: distinctTableIterator{pendingEquality: equality},
				}
			},
		},
		{
			name: "filter-then-project-distinct",
			build: func(equality *valueEqualityState) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					distinct: distinctTableIterator{pendingEquality: equality},
				}
			},
		},
	}
	for _, builder := range fusedBuilders {
		t.Run(builder.name, func(t *testing.T) {
			equality := newValueEqualityState(NumberFromInt64(3), NumberFromInt64(3))
			iterator := builder.build(equality)
			if !iterator.(interface{ tableIteratorCleanupPending() bool }).tableIteratorCleanupPending() {
				t.Fatal("fused iterator did not report pending nested equality ownership")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if iterator.(interface{ tableIteratorCleanupPending() bool }).tableIteratorCleanupPending() {
				t.Fatal("fused iterator still reports pending ownership after cleanup")
			}
		})
	}
}

func TestFilterIteratorRetainsValidatingChildWithPendingReservationCleanup(t *testing.T) {
	builders := []struct {
		name        string
		build       func(TableRowIterator) TableRowIterator
		markOwned   func(TableRowIterator)
		ownsMarkers func(TableRowIterator) bool
	}{
		{
			name: "ordinary-filter",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterTableIterator{inner: child}
			},
			markOwned: func(iterator TableRowIterator) {
				filter := iterator.(*filterTableIterator)
				filter.pendingSourceRowOwned = true
				filter.publishedRowOwned = true
			},
			ownsMarkers: func(iterator TableRowIterator) bool {
				filter := iterator.(*filterTableIterator)
				return filter.pendingSourceRowOwned && filter.publishedRowOwned
			},
		},
		{
			name: "fused-filter",
			build: func(child TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: child}
			},
			markOwned: func(iterator TableRowIterator) {
				filter := iterator.(*fusedFilterTableIterator)
				filter.pendingSourceRowOwned = true
				filter.publishedRowOwned = true
			},
			ownsMarkers: func(iterator TableRowIterator) bool {
				filter := iterator.(*fusedFilterTableIterator)
				return filter.pendingSourceRowOwned && filter.publishedRowOwned
			},
		},
		{
			name: "fused-filter-project",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: child}
			},
			markOwned: func(iterator TableRowIterator) {
				iterator.(*filterProjectTableIterator).pendingSourceRowOwned = true
			},
			ownsMarkers: func(iterator TableRowIterator) bool {
				return iterator.(*filterProjectTableIterator).pendingSourceRowOwned
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			context := NewEvaluationContextWithLimits(nil, 10, 1024)
			reservation := newRetainedByteReservation(context)
			if err := reservation.Reserve(64); err != nil {
				t.Fatal(err)
			}
			child := &validatingTableIterator{
				inner:                 &sliceTableIterator{},
				pendingRow:            mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(95)}),
				hasPendingRow:         true,
				pendingRowNormalized:  true,
				pendingRowReservation: reservation,
			}
			parent := builder.build(child)
			builder.markOwned(parent)

			// Simulate an accounting inconsistency so the child's local
			// reservation cannot be released on the first Close attempt.
			if !context.releaseBytes(64) {
				t.Fatal("test setup could not invalidate aggregate byte balance")
			}
			if err := parent.Close(); err == nil {
				t.Fatal("parent Close unexpectedly succeeded with pending child reservation")
			}
			if !parent.(tableIteratorCleanupState).tableIteratorCleanupPending() {
				t.Fatal("parent stopped reporting cleanup while child reservation remained pending")
			}
			if child.inner != nil || child.pendingRowReservation != reservation {
				t.Fatal("expected child iterator closed while retaining its failed reservation")
			}
			if !builder.ownsMarkers(parent) {
				t.Fatal("parent cleared owned-row markers while child cleanup was still pending")
			}

			if err := context.consumeBytes(64); err != nil {
				t.Fatalf("restore aggregate byte balance: %v", err)
			}
			if err := parent.Close(); err != nil {
				t.Fatalf("parent Close retry: %v", err)
			}
			if parent.(tableIteratorCleanupState).tableIteratorCleanupPending() {
				t.Fatal("parent still reports cleanup after successful child retry")
			}
			if child.pendingRowReservation != nil || reservation.Bytes() != 0 {
				t.Fatal("successful parent Close retry retained child reservation")
			}
			if builder.ownsMarkers(parent) {
				t.Fatal("parent retained owned-row markers after child cleanup completed")
			}
			if got := context.BytesConsumed(); got != 0 {
				t.Fatalf("bytes after cleanup retry=%d, want 0", got)
			}
		})
	}
}

func TestValidatingIteratorCloseReportsAndRetriesPendingRowRelease(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	iterator := &validatingTableIterator{
		inner:                 &sliceTableIterator{},
		pendingRow:            mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(94)}),
		hasPendingRow:         true,
		pendingRowNormalized:  true,
		pendingRowReservation: reservation,
	}
	if !context.releaseBytes(64) {
		t.Fatal("test setup could not invalidate aggregate byte balance")
	}
	firstCloseErr := iterator.Close()
	if firstCloseErr == nil {
		t.Fatal("Close unexpectedly succeeded with an inconsistent retained-byte balance")
	}
	if _, ok, err := iterator.Next(context); ok || err == nil || !errors.Is(err, firstCloseErr) {
		t.Fatalf("Next after failed Close = (ok=%t, err=%v), want the same retained cleanup diagnostic %v", ok, err, firstCloseErr)
	}
	if reservation.Bytes() != 64 || iterator.pendingRowReservation != reservation {
		t.Fatal("failed Close discarded pending row reservation ownership")
	}
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate byte balance: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry after restoring balance: %v", err)
	}
	if iterator.pendingRowReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("successful Close retry retained pending row reservation")
	}
	if _, ok, err := iterator.Next(context); ok || err != nil {
		t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want clean EOF", ok, err)
	}
}

func TestNormalizedRowConstructorChargesDeferredValidationStaging(t *testing.T) {
	columns := []TableColumn{{Name: "id"}, {Name: "label"}}
	baseline := NewEvaluationContext()
	if _, err := newTableFromNormalizedRowsWithContext(columns, nil, baseline); err != nil {
		t.Fatalf("baseline constructor: %v", err)
	}
	schemaBytes := baseline.BytesConsumed()
	if schemaBytes <= 0 {
		t.Fatalf("baseline schema reservation = %d, want positive", schemaBytes)
	}

	row := lazyRecordValue([]LazyRecordField{
		{Name: "label", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return TextValue("deferred"), nil })},
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(7), nil })},
	})
	limited := NewEvaluationContextWithLimits(nil, 0, schemaBytes)
	if _, err := newTableFromNormalizedRowsWithContext(columns, []Value{row}, limited); err == nil {
		t.Fatal("constructor accepted deferred-row staging without available byte budget")
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after rejected deferred validation = %d, want 0 after constructor rollback", got)
	}
	for _, field := range row.lazyFields {
		if field.Thunk.Status() != ThunkPending {
			t.Fatalf("deferred field %q was forced by rejected validation: %v", field.Name, field.Thunk.Status())
		}
	}

	context := NewEvaluationContext()
	if _, err := newTableFromNormalizedRowsWithContext(columns, []Value{row}, context); err != nil {
		t.Fatalf("constructor with deferred row: %v", err)
	}
	if got := context.BytesConsumed(); got != schemaBytes {
		t.Fatalf("bytes after deferred validation = %d, want schema-only %d after staging release", got, schemaBytes)
	}
	for _, field := range row.lazyFields {
		if field.Thunk.Status() != ThunkPending {
			t.Fatalf("deferred field %q was forced during validation: %v", field.Name, field.Thunk.Status())
		}
	}

	invalidThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		return TextValue("must stay deferred"), nil
	})
	invalidRow := lazyRecordValue([]LazyRecordField{{Name: "unknown", Thunk: invalidThunk}})
	invalidContext := NewEvaluationContext()
	if _, err := newTableFromNormalizedRowsWithContext(columns, []Value{invalidRow}, invalidContext); err == nil {
		t.Fatal("constructor accepted a deferred row with an unknown field")
	}
	if got := invalidContext.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after rejected deferred row normalization = %d, want 0", got)
	}
	if invalidThunk.Status() != ThunkPending {
		t.Fatalf("invalid deferred field thunk was forced: %v", invalidThunk.Status())
	}
}

func TestValidatingIteratorTransfersSchemaReservationAcrossContexts(t *testing.T) {
	columns := []TableColumn{{Name: "id"}}
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	table, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// Normalization retains 64 bytes of record overhead and one 24-byte
	// field slot. The iterator additionally owns one 64-byte schema/index
	// reservation until Close.
	const rowBytes = int64(64 + 24)
	firstContext := NewEvaluationContext()
	if _, ok, err := iterator.Next(firstContext); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v)", ok, err)
	}
	rootValidator, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("iterator type=%T, want validatingTableIterator", iterator)
	}
	if got := firstContext.BytesConsumed(); got != rowBytes+64 {
		schemaBytes := int64(0)
		schemaOwner := false
		if rootValidator.indexReservation != nil {
			schemaBytes = rootValidator.indexReservation.Bytes()
			schemaOwner = rootValidator.indexReservation.Context() == firstContext
		}
		t.Fatalf("first context bytes=%d, want published row %d + schema reservation 64; schema reservation=%d ownerIsFirst=%t indexReady=%t",
			got, rowBytes, schemaBytes, schemaOwner, rootValidator.columnIndexes != nil)
	}
	schemaReservation := rootValidator.indexReservation
	if schemaReservation == nil || schemaReservation.Bytes() != 64 || schemaReservation.Context() != firstContext {
		var schemaBytes int64
		var schemaOwner *EvaluationContext
		if schemaReservation != nil {
			schemaBytes = schemaReservation.Bytes()
			schemaOwner = schemaReservation.Context()
		}
		t.Fatalf("initial schema reservation=%p bytes=%d owner=%p, want 64 bytes owned by first context",
			schemaReservation, schemaBytes, schemaOwner)
	}

	secondContext := NewEvaluationContext()
	if _, ok, err := iterator.Next(secondContext); err != nil || !ok {
		t.Fatalf("second Next = (ok=%t, err=%v)", ok, err)
	}
	// Transferring the iterator-owned schema token must refund the old
	// context before the second normalized row is published, preserving the
	// same token identity rather than silently rebuilding a new schema cache.
	if schemaReservation.Context() != secondContext || schemaReservation.Bytes() != 64 ||
		rootValidator.indexReservation != schemaReservation {
		t.Fatalf("schema reservation after handoff: token=%p current=%p owner=%p bytes=%d; want same 64-byte token owned by second context",
			schemaReservation, rootValidator.indexReservation, schemaReservation.Context(), schemaReservation.Bytes())
	}
	if got := firstContext.BytesConsumed(); got != rowBytes {
		t.Fatalf("first context retained %d bytes after transfer, want only its published row (%d); schema owner=%p token=%p",
			got, rowBytes, schemaReservation.Context(), schemaReservation)
	}
	if got := secondContext.BytesConsumed(); got != rowBytes+64 {
		t.Fatalf("second context retained %d bytes after transfer, want published row %d + schema reservation 64; schema owner=%p token=%p",
			got, rowBytes, schemaReservation.Context(), schemaReservation)
	}

	if _, ok, err := iterator.Next(secondContext); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if got := secondContext.BytesConsumed(); got != rowBytes {
		t.Fatalf("second context retained %d bytes after EOF, want only its published row (%d)", got, rowBytes)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
}

type p2453ValidatingCloseRetryChild struct {
	calls int
}

func (it *p2453ValidatingCloseRetryChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2453ValidatingCloseRetryChild) Close() error {
	it.calls++
	if it.calls == 1 {
		return errors.New("P10-2453 validating child cleanup pending")
	}
	return nil
}

func (it *p2453ValidatingCloseRetryChild) tableIteratorCleanupPending() bool {
	return it.calls == 1
}

// P10-2453 verifies that the validating iterator retries its child, schema
// index, and unpublished normalized-row reservations independently.
func TestValidatingIteratorRetriesChildAndBothLocalReservationsIndependently(t *testing.T) {
	indexOwner := NewEvaluationContext()
	rowOwner := NewEvaluationContext()
	indexReservation := newRetainedByteReservation(indexOwner)
	rowReservation := newRetainedByteReservation(rowOwner)
	if err := indexReservation.Reserve(24); err != nil {
		t.Fatalf("reserve schema index: %v", err)
	}
	if err := rowReservation.Reserve(40); err != nil {
		t.Fatalf("reserve normalized row: %v", err)
	}
	if !indexOwner.releaseBytes(24) || !rowOwner.releaseBytes(40) {
		t.Fatal("failed to inject independent validating reservation refund faults")
	}
	child := &p2453ValidatingCloseRetryChild{}
	iterator := &validatingTableIterator{
		inner:                 child,
		indexReservation:      indexReservation,
		pendingRowReservation: rowReservation,
		pendingRow:            TextValue("unpublished normalized row"),
		hasPendingRow:         true,
		pendingRowNormalized:  true,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "P10-2453 validating child cleanup pending") ||
		!strings.Contains(firstErr.Error(), "schema index release") ||
		!strings.Contains(firstErr.Error(), "pending row release") {
		t.Fatalf("first Close=%v, want child, schema-index and pending-row cleanup failures", firstErr)
	}
	if child.calls != 1 || iterator.inner != child ||
		iterator.indexReservation != indexReservation || iterator.pendingRowReservation != rowReservation {
		t.Fatal("first Close lost one of the three independent cleanup owners")
	}

	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "schema index release") ||
		!strings.Contains(secondErr.Error(), "pending row release") ||
		strings.Contains(secondErr.Error(), "P10-2453 validating child cleanup pending") {
		t.Fatalf("second Close=%v, want only remaining local reservation failures", secondErr)
	}
	if child.calls != 2 || iterator.inner != nil {
		t.Fatalf("child retry calls=%d inner=%p, want 2/nil", child.calls, iterator.inner)
	}

	if err := indexOwner.consumeBytes(24); err != nil {
		t.Fatalf("repair schema index ledger: %v", err)
	}
	thirdErr := iterator.Close()
	if thirdErr == nil || strings.Contains(thirdErr.Error(), "schema index release") ||
		!strings.Contains(thirdErr.Error(), "pending row release") {
		t.Fatalf("third Close=%v, want only remaining normalized-row refund failure", thirdErr)
	}
	if iterator.indexReservation != nil || indexOwner.BytesConsumed() != 0 ||
		iterator.pendingRowReservation != rowReservation {
		t.Fatal("schema index retry did not complete independently of pending row")
	}

	if err := rowOwner.consumeBytes(40); err != nil {
		t.Fatalf("repair normalized-row ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close=%v, want all three cleanup owners released", err)
	}
	if iterator.pendingRowReservation != nil || rowReservation.Bytes() != 0 ||
		rowOwner.BytesConsumed() != 0 || iterator.tableIteratorCleanupPending() {
		t.Fatal("final retry retained normalized-row cleanup ownership")
	}
	if child.calls != 2 {
		t.Fatalf("completed child Close replayed %d times, want 2", child.calls)
	}
}

type transientCacheReleaseRetryTableIterator struct {
	cacheReleaseCalls int
	rowReleaseCalls   int
	closeCalls        int
}

func (it *transientCacheReleaseRetryTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *transientCacheReleaseRetryTableIterator) releasePublishedRowReservation() error {
	it.rowReleaseCalls++
	return nil
}

func (it *transientCacheReleaseRetryTableIterator) releaseTransientCaches() error {
	it.cacheReleaseCalls++
	if it.cacheReleaseCalls == 1 {
		return errors.New("transient source cache release failure")
	}
	return nil
}

func (it *transientCacheReleaseRetryTableIterator) Close() error {
	it.closeCalls++
	return nil
}

func (*transientCacheReleaseRetryTableIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestTransformIteratorCloseClearsResolvedSourceCacheReleaseError(t *testing.T) {
	inner := &transientCacheReleaseRetryTableIterator{}
	iterator := &transformTableIterator{
		inner: inner, label: "Table.TransformColumns", pendingSourceRowOwned: true,
	}
	if err := iterator.Close(); err == nil || !strings.Contains(err.Error(), "transient source cache release failure") {
		t.Fatalf("first Close=%v, want transient source cache release failure", err)
	}
	if iterator.inner != nil || iterator.pendingSourceRowOwned {
		t.Fatal("successful child Close did not complete source-row cleanup")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close=%v, want resolved cleanup error cleared", err)
	}
	if iterator.pendingSourceRowReleaseErr != nil {
		t.Fatalf("stale source-row release error retained: %v", iterator.pendingSourceRowReleaseErr)
	}
	if inner.rowReleaseCalls != 1 || inner.cacheReleaseCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("child cleanup calls: row=%d cache=%d close=%d, want 1 each", inner.rowReleaseCalls, inner.cacheReleaseCalls, inner.closeCalls)
	}
}

type failingPublishedRowReleaseTableIterator struct {
	releaseErr error
	releases   int
	closeCalls int
}

func (it *failingPublishedRowReleaseTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *failingPublishedRowReleaseTableIterator) releasePublishedRowReservation() error {
	it.releases++
	return it.releaseErr
}

func (it *failingPublishedRowReleaseTableIterator) Close() error {
	it.closeCalls++
	return nil
}

func TestValidatingIteratorClosePreservesIndependentRowReleaseErrors(t *testing.T) {
	publishedErr := errors.New("published source row refund failed")
	inner := &failingPublishedRowReleaseTableIterator{releaseErr: publishedErr}
	rowOwner := NewEvaluationContext()
	pendingRow := newRetainedByteReservation(rowOwner)
	if err := pendingRow.Reserve(24); err != nil {
		t.Fatalf("reserve pending normalized row: %v", err)
	}
	if !rowOwner.releaseBytes(24) {
		t.Fatal("failed to inject pending normalized-row refund fault")
	}
	iterator := &validatingTableIterator{
		inner: inner, pendingRowReservation: pendingRow,
	}

	err := iterator.Close()
	if !errors.Is(err, publishedErr) || !strings.Contains(err.Error(), "byte balance is smaller than retained reservation release") {
		t.Fatalf("Close=%v, want both published-source and pending-row refund errors", err)
	}
	if !strings.Contains(err.Error(), "published row release") ||
		!strings.Contains(err.Error(), "pending row release") {
		t.Fatalf("Close=%v, want both cleanup diagnostics", err)
	}
	if iterator.pendingRowReservation != pendingRow || pendingRow.Bytes() != 24 {
		t.Fatal("failed pending-row refund lost its retry owner")
	}
	if inner.releases != 1 || inner.closeCalls != 1 {
		t.Fatalf("child cleanup calls: release=%d close=%d, want 1 each", inner.releases, inner.closeCalls)
	}
}

type ownedRowTrackingTableIterator struct {
	row      Value
	calls    int
	releases int
}

func (it *ownedRowTrackingTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls > 1 {
		return Value{}, false, nil
	}
	return it.row, true, nil
}

func (it *ownedRowTrackingTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.Next(context)
}

func (it *ownedRowTrackingTableIterator) releasePublishedRowReservation() error {
	it.releases++
	return nil
}

func (it *ownedRowTrackingTableIterator) Close() error { return nil }

func assertFusedProjectionFilterOwnedSourceRow(t *testing.T, parent TableRowIterator, child *ownedRowTrackingTableIterator) {
	t.Helper()
	got, ok, err := invokeTableIteratorNextOwned(parent, NewEvaluationContext())
	if err != nil || !ok || !got.IsValid() {
		t.Fatalf("owned Next = (%v, %t, %v), want one row", got, ok, err)
	}
	if child.releases != 0 {
		t.Fatalf("source row released before consumer finished: releases=%d", child.releases)
	}
	if err := releaseOwnedTableIteratorRow(parent); err != nil {
		t.Fatalf("release published row: %v", err)
	}
	if child.releases != 1 {
		t.Fatalf("source row release count = %d, want 1", child.releases)
	}
	if err := releaseOwnedTableIteratorRow(parent); err != nil {
		t.Fatalf("idempotent release: %v", err)
	}
	if child.releases != 1 {
		t.Fatalf("repeated release count = %d, want 1", child.releases)
	}
}

func TestFusedProjectionFilterPropagatesOwnedSourceRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	predicate := FunctionValue(&NativeFunction{
		Name:       "predicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			return LogicalValue(true), nil
		},
	})

	projectThenFilterChild := &ownedRowTrackingTableIterator{row: row}
	projectThenFilter := &projectFilterTableIterator{
		inner: projectThenFilterChild, names: []string{"id"},
		predicates: []Value{predicate}, indexes: []int{0},
	}
	assertFusedProjectionFilterOwnedSourceRow(t, projectThenFilter, projectThenFilterChild)

	filterThenProjectChild := &ownedRowTrackingTableIterator{row: row}
	filterThenProject := &filterProjectTableIterator{
		inner: filterThenProjectChild, names: []string{"id"},
		predicates: []Value{predicate}, indexes: []int{0},
	}
	assertFusedProjectionFilterOwnedSourceRow(t, filterThenProject, filterThenProjectChild)
}

type cleanCleanupStateIterator struct{}

func (*cleanCleanupStateIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (*cleanCleanupStateIterator) Close() error { return nil }

func (*cleanCleanupStateIterator) tableIteratorCleanupPending() bool { return false }

// TestFusedDistinctIteratorsExposeRetryablePendingRows verifies that both
// Project/Filter/Distinct fusion orders advertise their saved row checkpoint
// through an outer validating iterator.
func TestFusedDistinctIteratorsExposeRetryablePendingRows(t *testing.T) {
	builders := []struct {
		name        string
		build       func() TableRowIterator
		markPending func(TableRowIterator)
	}{
		{
			name: "project-filter-distinct",
			build: func() TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: &cleanCleanupStateIterator{}}
			},
			markPending: func(iterator TableRowIterator) {
				it := iterator.(*filterProjectDistinctTableIterator)
				it.hasPendingRow = true
				it.pendingSourceRowOwned = true
			},
		},
		{
			name: "filter-project-distinct",
			build: func() TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: &cleanCleanupStateIterator{}}
			},
			markPending: func(iterator TableRowIterator) {
				it := iterator.(*filterThenProjectDistinctTableIterator)
				it.hasPendingRow = true
				it.pendingSourceRowOwned = true
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			iterator := builder.build()
			builder.markPending(iterator)
			if !tableIteratorHasRetryableNextError(iterator) {
				t.Fatal("fusion iterator did not expose its pending row as retryable")
			}
			outer := &validatingTableIterator{inner: iterator}
			if !outer.tableIteratorNextErrorIsRetryable() {
				t.Fatal("outer validating iterator did not preserve the fusion retry checkpoint")
			}
			if err := outer.Close(); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
			if pending := iterator.(tableIteratorCleanupState).tableIteratorCleanupPending(); pending {
				t.Fatal("fusion iterator retained its source-row checkpoint after successful Close")
			}
		})
	}
}

func TestDeferredTableIteratorPropagatesRetryableChildState(t *testing.T) {
	child := &filterThenProjectDistinctTableIterator{hasPendingRow: true}
	deferred := &deferredTableIterator{inner: child}
	if !tableIteratorHasRetryableNextError(deferred) {
		t.Fatal("deferred iterator did not expose its child's retry checkpoint")
	}
	outer := &validatingTableIterator{inner: deferred}
	if !outer.tableIteratorNextErrorIsRetryable() {
		t.Fatal("outer validating iterator did not preserve deferred child's retry checkpoint")
	}
	if err := outer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

// P10-3489: a published-row refund and the validator's schema-index refund
// are independent cleanup owners. A failed row refund must remain reachable;
// once it succeeds, a later index refund failure must also remain retryable.
func TestValidatingIteratorCloseRetriesPublishedRowAndSchemaIndexReservationsIndependently(t *testing.T) {
	rowOwner := NewEvaluationContext()
	indexOwner := NewEvaluationContext()
	publishedRow := newRetainedByteReservation(rowOwner)
	index := newRetainedByteReservation(indexOwner)
	if err := publishedRow.Reserve(40); err != nil {
		t.Fatalf("reserve published row: %v", err)
	}
	if err := index.Reserve(24); err != nil {
		t.Fatalf("reserve schema index: %v", err)
	}
	if !rowOwner.releaseBytes(40) {
		t.Fatal("failed to inject published-row refund fault")
	}
	// Do not combine these injections with ||: short-circuit evaluation would
	// skip the schema-index fault whenever the published-row fault succeeds.
	if !indexOwner.releaseBytes(24) {
		t.Fatal("failed to inject schema-index refund fault")
	}
	child := &lifecycleTestIterator{}
	iterator := &validatingTableIterator{
		inner:                   child,
		publishedRowReservation: publishedRow,
		indexReservation:        index,
	}

	firstErr := iterator.Close()
	if firstErr == nil ||
		!strings.Contains(firstErr.Error(), "published row release") ||
		!strings.Contains(firstErr.Error(), "schema index release") {
		t.Fatalf("first Close=%v, want both published-row and schema-index refund failures", firstErr)
	}
	if iterator.publishedRowReservation != publishedRow || iterator.indexReservation != index ||
		publishedRow.Bytes() != 40 || index.Bytes() != 24 || child.closeCalls != 1 {
		t.Fatal("first Close lost a reservation owner or failed to close the independent child")
	}

	secondErr := iterator.Close()
	if secondErr == nil ||
		!strings.Contains(secondErr.Error(), "published row release") ||
		!strings.Contains(secondErr.Error(), "schema index release") {
		t.Fatalf("second Close=%v, want both independent reservation retries to remain pending", secondErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("completed child Close replayed %d times, want once", child.closeCalls)
	}

	if err := rowOwner.consumeBytes(40); err != nil {
		t.Fatalf("repair published-row ledger: %v", err)
	}
	thirdErr := iterator.Close()
	if thirdErr == nil || !strings.Contains(thirdErr.Error(), "schema index release") {
		t.Fatalf("third Close=%v, want schema-index refund failure after published-row refund", thirdErr)
	}
	if iterator.publishedRowReservation != nil || rowOwner.BytesConsumed() != 0 ||
		iterator.indexReservation != index || index.Bytes() != 24 {
		t.Fatal("published-row refund did not complete independently of the schema index")
	}

	if err := indexOwner.consumeBytes(24); err != nil {
		t.Fatalf("repair schema-index ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close=%v, want successful schema-index refund", err)
	}
	if iterator.indexReservation != nil || index.Bytes() != 0 ||
		indexOwner.BytesConsumed() != 0 || iterator.tableIteratorCleanupPending() {
		t.Fatal("final retry retained validator cleanup ownership")
	}
	if child.closeCalls != 1 {
		t.Fatalf("completed child Close replayed %d times, want once", child.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if rowOwner.BytesConsumed() != 0 || indexOwner.BytesConsumed() != 0 || child.closeCalls != 1 {
		t.Fatal("idempotent Close changed completed reservation or child ownership")
	}
}

func TestNestedCloseSuppressesOnlyRecoveredReservationDiagnostic(t *testing.T) {
	history := fmt.Errorf("%w: group retained reservation release: %w",
		ErrTableRetainedResourceCleanup, errors.New("evaluation context byte balance is smaller than retained reservation release"))
	permanent := errors.New("independent completed child cleanup diagnostic")
	child := &recoveredReservationDiagnosticIterator{
		diagnostic: errors.Join(history, permanent),
		recovered:  history,
	}
	// The child marks only the refund history as recovered. Its independent
	// completed diagnostic must remain visible to the parent.
	var inner TableRowIterator = child
	var closeErr error

	attemptErr := closeTableIteratorOnceAttemptWithNestedStats(&inner, &closeErr)
	if attemptErr != nil {
		t.Fatalf("nested close attempt=%v, want nil because completed diagnostics are cached, not attempt-local", attemptErr)
	}
	if !errors.Is(closeErr, permanent) || errors.Is(closeErr, history) {
		t.Fatalf("cached close=%v, want only independent completed diagnostic %v", closeErr, permanent)
	}
	if inner != nil || child.calls != 1 {
		t.Fatalf("nested child state: inner=%v Close calls=%d, want detached/1", inner, child.calls)
	}
}

// P10-3660: a validator that defers an EOF-triggered child Close must keep
// returning a cleanup-pending diagnostic until a later explicit Close retries
// the child. Returning nil at the deferral boundary lets the parent detach it.
type p103660DeferredCloseChild struct {
	calls   int
	pending bool
}

func (it *p103660DeferredCloseChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p103660DeferredCloseChild) Close() error {
	it.calls++
	it.pending = false
	return nil
}

func (it *p103660DeferredCloseChild) tableIteratorCleanupPending() bool {
	return it.pending
}

func (*p103660DeferredCloseChild) tableIteratorCloseAttempted() bool {
	return true
}

type p103660UnmarkedDeferredCloseChild struct {
	calls   int
	pending bool
}

func (it *p103660UnmarkedDeferredCloseChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p103660UnmarkedDeferredCloseChild) Close() error {
	it.calls++
	it.pending = false
	return nil
}

func (it *p103660UnmarkedDeferredCloseChild) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestValidatingIteratorRetainsEOFChildWithoutCloseAttemptMarker(t *testing.T) {
	child := &p103660UnmarkedDeferredCloseChild{calls: 1, pending: true}
	iterator := &validatingTableIterator{inner: child}

	pendingBefore, stateErrBefore := tableIteratorCleanupPendingSafely(child)
	attemptedBefore, knownAttemptBefore := tableIteratorCloseAttemptState(child)
	if !pendingBefore || stateErrBefore != nil || attemptedBefore || knownAttemptBefore {
		t.Fatalf("invalid EOF fixture state before finish: pending=%t stateErr=%v attempted=%t knownAttempt=%t",
			pendingBefore, stateErrBefore, attemptedBefore, knownAttemptBefore)
	}

	firstErr := iterator.finish(nil)
	if !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		pendingAfter, stateErrAfter := tableIteratorCleanupPendingSafely(child)
		attemptedAfter, knownAttemptAfter := tableIteratorCloseAttemptState(child)
		t.Fatalf("EOF finish=%v, want retained-cleanup diagnostic (calls=%d pending=%t stateErr=%v attempted=%t knownAttempt=%t pendingOutput=%t inner=%T pendingChildErr=%v)",
			firstErr, child.calls, pendingAfter, stateErrAfter, attemptedAfter, knownAttemptAfter,
			tableIteratorHasPendingOutput(child), iterator.inner, iterator.pendingChildErr)
	}
	if child.calls != 1 || iterator.inner != child || !iterator.tableIteratorCleanupPending() {
		t.Fatalf("deferred child state: calls=%d inner=%T pending=%t, want retained without another Close",
			child.calls, iterator.inner, iterator.tableIteratorCleanupPending())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit retry Close=%v, want successful cleanup", err)
	}
	if child.calls != 2 || child.pending || iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatalf("retried child state: calls=%d pending=%t inner=%T cleanupPending=%t, want closed/detached",
			child.calls, child.pending, iterator.inner, iterator.tableIteratorCleanupPending())
	}
}

func TestValidatingIteratorDefersNextTriggeredChildCloseWithoutDetaching(t *testing.T) {
	child := &p103660DeferredCloseChild{calls: 1, pending: true}
	iterator := &validatingTableIterator{inner: child}

	firstErr := iterator.finish(nil)
	if !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("EOF finish=%v, want explicit deferred-cleanup diagnostic", firstErr)
	}
	if child.calls != 1 || iterator.inner != child || !iterator.tableIteratorCleanupPending() {
		t.Fatalf("deferred child state: calls=%d inner=%T pending=%t, want retained without another Close",
			child.calls, iterator.inner, iterator.tableIteratorCleanupPending())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit retry Close=%v, want successful cleanup", err)
	}
	if child.calls != 2 || child.pending || iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatalf("retried child state: calls=%d pending=%t inner=%T cleanupPending=%t, want closed/detached",
			child.calls, child.pending, iterator.inner, iterator.tableIteratorCleanupPending())
	}
}

func TestStableTerminalErrorTraversesGroupIteratorOwners(t *testing.T) {
	terminalErr := errors.New("group terminal operation failure")
	cleanupErr := errors.New("group cleanup attempt failure")

	local := &localGroupStreamingIterator{
		terminalErr: errors.Join(terminalErr, cleanupErr),
		closeErr:    cleanupErr,
	}
	if got := tableIteratorStableTerminalError(local); !errors.Is(got, terminalErr) || errors.Is(got, cleanupErr) {
		t.Fatalf("LocalGroup stable terminal error=%v, want terminal cause only", got)
	}

	lazy := &groupLazyIterator{
		terminalErr: errors.Join(terminalErr, cleanupErr),
		closeErr:    cleanupErr,
	}
	if got := tableIteratorStableTerminalError(lazy); !errors.Is(got, terminalErr) || errors.Is(got, cleanupErr) {
		t.Fatalf("GroupLazy stable terminal error=%v, want terminal cause only", got)
	}

	child := &validatingTableIterator{terminalErr: errors.Join(terminalErr, cleanupErr), closeErr: cleanupErr}
	local.inner = child
	if got := tableIteratorStableTerminalError(local); !errors.Is(got, terminalErr) || errors.Is(got, cleanupErr) {
		t.Fatalf("LocalGroup nested stable terminal error=%v, want innermost terminal cause only", got)
	}
	lazy.sourceIterator = child
	if got := tableIteratorStableTerminalError(lazy); !errors.Is(got, terminalErr) || errors.Is(got, cleanupErr) {
		t.Fatalf("GroupLazy nested stable terminal error=%v, want innermost terminal cause only", got)
	}
}

// cleanupOnlyEOFIterator models a child whose Next reached EOF but whose
// Next-triggered Close was deferred by a nested owner. Its cleanup can be
// completed only by the next explicit Close boundary.
type cleanupOnlyEOFIterator struct {
	closeCalls int
	pending    bool
}

func (it *cleanupOnlyEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, joinCleanupOnlyError{err: ErrTableRetainedResourceCleanup}
}

func (it *cleanupOnlyEOFIterator) Close() error {
	it.closeCalls++
	it.pending = false
	return nil
}

func (it *cleanupOnlyEOFIterator) tableIteratorCleanupPending() bool { return it.pending }
func (*cleanupOnlyEOFIterator) tableIteratorCloseAttempted() bool    { return true }

func TestTransformIteratorsKeepCleanupOnlyEOFRetryable(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "transform",
			build: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner, transform: func(row Value, _ *EvaluationContext) (Value, error) {
					return row, nil
				}}
			},
		},
		{
			name: "transform-columns",
			build: func(inner TableRowIterator) TableRowIterator {
				return &transformColumnsTableIterator{inner: inner}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &cleanupOnlyEOFIterator{pending: true}
			iterator := builder.build(child)
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrTableRetainedResourceCleanup) {
				t.Fatalf("Next = (ok=%t, err=%v), want cleanup-only EOF", ok, err)
			}
			switch it := iterator.(type) {
			case *transformTableIterator:
				if it.terminalErr != nil {
					t.Fatalf("transform terminalErr=%v, want nil for cleanup-only EOF", it.terminalErr)
				}
			case *transformColumnsTableIterator:
				if it.terminalErr != nil {
					t.Fatalf("transform-columns terminalErr=%v, want nil for cleanup-only EOF", it.terminalErr)
				}
			}
			if child.closeCalls != 0 || !child.pending {
				t.Fatalf("child after Next: Close calls=%d pending=%t, want retained for explicit retry", child.closeCalls, child.pending)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("explicit Close retry=%v, want successful cleanup", err)
			}
			if child.closeCalls != 1 || child.pending {
				t.Fatalf("child after Close: calls=%d pending=%t, want closed exactly once", child.closeCalls, child.pending)
			}
		})
	}
}

type materializeNestedEOFReleaseIterator struct {
	closeCalls int
	pending    bool
}

func (*materializeNestedEOFReleaseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *materializeNestedEOFReleaseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls < 3 {
		it.pending = true
		return fmt.Errorf("%w: nested EOF cleanup attempt %d deferred", ErrTableRetainedResourceCleanup, it.closeCalls)
	}
	it.pending = false
	return nil
}

func (it *materializeNestedEOFReleaseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestTableIteratorCleanupPendingSafelyTreatsNilAsComplete(t *testing.T) {
	pending, err := tableIteratorCleanupPendingSafely(nil)
	if err != nil {
		t.Fatalf("nil iterator cleanup-state probe: %v", err)
	}
	if pending {
		t.Fatal("nil iterator reported cleanup pending; detached ownership must be complete")
	}
}

func TestValidatingIteratorCleanEOFAfterChildDetach(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "value", TypeName: "any"}}, nil)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("empty table EOF=(%t,%v), want clean EOF after child detaches", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after clean EOF: %v", err)
	}
}

func TestValidatingIteratorRetriesDeferredChildCleanupAtEOF(t *testing.T) {
	leaf := &p3699NestedEOFCleanupIterator{closeFailures: 2}
	child := &validatingTableIterator{inner: leaf}
	parent := &validatingTableIterator{inner: child}

	_, ok, err := parent.Next(NewEvaluationContext())
	if ok || err != nil {
		t.Fatalf("nested validating iterator EOF=(%t,%v), want clean EOF after deferred child cleanup retry; leaf Close calls=%d parent pending=%t child pending=%t parent skip=%t parent next-close=%t child skip=%t child next-close=%t parent pendingErr=%v child pendingErr=%v parent closeErr=%v child closeErr=%v",
			ok, err, leaf.closeCalls, parent.tableIteratorCleanupPending(), child.tableIteratorCleanupPending(),
			parent.skipChildCloseOnce, parent.closeAttemptedFromNext, child.skipChildCloseOnce, child.closeAttemptedFromNext,
			parent.pendingChildErr, child.pendingChildErr, parent.closeErr, child.closeErr)
	}
	if leaf.closeCalls != 3 {
		t.Fatalf("leaf Close calls=%d, want 3 (initial attempt, failed retry, successful retry)", leaf.closeCalls)
	}
	if parent.tableIteratorCleanupPending() {
		t.Fatal("parent retained cleanup ownership after clean EOF")
	}
	if parent.inner != nil || child.inner != nil {
		t.Fatalf("nested validating ownership after clean EOF: parent child=%T, nested child=%T; want both detached", parent.inner, child.inner)
	}
}

func TestMaterializeRetriesNestedEOFCleanupUntilOwnershipSettles(t *testing.T) {
	child := &materializeNestedEOFReleaseIterator{}
	source, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		validating := &validatingTableIterator{inner: child}
		return &transformTableIterator{
			inner:     validating,
			label:     "test nested EOF cleanup",
			transform: func(row Value, _ *EvaluationContext) (Value, error) { return row, nil },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	materialized, err := source.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("Materialize() error = %v, want nested cleanup retries to settle", err)
	}
	if materialized == nil || len(materialized.rows) != 0 {
		t.Fatalf("Materialize() = %#v, want a complete empty snapshot", materialized)
	}
	if child.closeCalls != 3 || child.pending {
		t.Fatalf("nested child cleanup: Close calls=%d pending=%t, want 3/false", child.closeCalls, child.pending)
	}
}

// P10-3698: materialized slice iterators must expose when their row storage
// has been released; otherwise parent wrappers conservatively retain them.
func TestSliceTableIteratorReportsCleanupOwnership(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})

	t.Run("pending until final row is consumed", func(t *testing.T) {
		iterator := &sliceTableIterator{rows: []Value{row}}
		if !iterator.tableIteratorCleanupPending() {
			t.Fatal("fresh slice iterator reports no cleanup ownership")
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
			t.Fatalf("Next = (ok:%t, err:%v), want one row", ok, err)
		}
		if iterator.tableIteratorCleanupPending() {
			t.Fatal("slice iterator retains cleanup ownership after final row")
		}
	})

	t.Run("close releases unconsumed rows", func(t *testing.T) {
		iterator := &sliceTableIterator{rows: []Value{row}}
		if err := iterator.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if iterator.tableIteratorCleanupPending() {
			t.Fatal("slice iterator retains cleanup ownership after Close")
		}
	})

	t.Run("empty iterator", func(t *testing.T) {
		iterator := &sliceTableIterator{}
		if iterator.tableIteratorCleanupPending() {
			t.Fatal("empty slice iterator reports cleanup ownership")
		}
	})
}

func TestFusedDistinctCloseAttemptStateIncludesDeferredChildBoundary(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true}
		}},
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child, skipChildCloseOnce: true}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p103704NilClosePendingIterator{pending: true}
			iterator := builder.build(child)
			if attempted, known := tableIteratorCloseAttemptState(iterator); !attempted || !known {
				t.Fatalf("close attempt state=(%t,%t), want authoritative attempted state", attempted, known)
			}
			if !hasTableIteratorCloseAttempted(iterator) {
				t.Fatal("fused owner hid its deferred child-close boundary")
			}
			clearTableIteratorCloseAttemptedFromNext(iterator)
			if attempted, known := tableIteratorCloseAttemptState(iterator); attempted || !known {
				t.Fatalf("cleared close attempt state=(%t,%t), want explicit no-attempt state", attempted, known)
			}
		})
	}
}

func TestValidatingCloseAttemptStateIncludesDeferredChildBoundary(t *testing.T) {
	validator := &validatingTableIterator{
		inner:              &p103704NilClosePendingIterator{pending: true},
		skipChildCloseOnce: true,
	}
	if attempted, known := tableIteratorCloseAttemptState(validator); !attempted || !known {
		t.Fatalf("close attempt state=(%t,%t), want authoritative attempted state", attempted, known)
	}
	if !hasTableIteratorCloseAttempted(validator) {
		t.Fatal("validating owner hid its deferred child-close boundary")
	}

	clearTableIteratorCloseAttemptedFromNext(validator)
	if attempted, known := tableIteratorCloseAttemptState(validator); attempted || !known {
		t.Fatalf("cleared close attempt state=(%t,%t), want explicit no-attempt state", attempted, known)
	}
	if hasTableIteratorCloseAttempted(validator) {
		t.Fatal("validating owner still reports a close attempt after clearing its deferred boundary")
	}
}

func TestHeaderWrappersForwardCloseAttemptProvenance(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"rename-headers", func(child TableRowIterator) TableRowIterator {
			return &renameTableRowsIterator{inner: child}
		}},
		{"demote-headers", func(child TableRowIterator) TableRowIterator {
			return &demoteHeadersIterator{inner: child}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			validator := &validatingTableIterator{
				inner:              &p103704NilClosePendingIterator{pending: true},
				skipChildCloseOnce: true,
			}
			iterator := builder.build(validator)
			if attempted, known := tableIteratorCloseAttemptState(iterator); !attempted || !known {
				t.Fatalf("close attempt state=(%t,%t), want authoritative attempted state", attempted, known)
			}
			if !hasTableIteratorCloseAttempted(iterator) {
				t.Fatal("header wrapper hid nested validating deferred-close boundary")
			}

			clearTableIteratorCloseAttemptedFromNext(iterator)
			if attempted, known := tableIteratorCloseAttemptState(iterator); attempted || !known {
				t.Fatalf("cleared close attempt state=(%t,%t), want explicit no-attempt state", attempted, known)
			}
			if hasTableIteratorCloseAttempted(iterator) {
				t.Fatal("header wrapper still reports close attempt after clearing nested boundary")
			}
		})
	}
}

func TestWindowCleanEOFRetainsPendingChildAsCleanupOnly(t *testing.T) {
	child := &p103704NilClosePendingIterator{pending: true}
	window := &windowTableIterator{inner: child}

	firstErr := window.finish(nil)
	var cleanupOnly joinCleanupOnlyError
	if !errors.As(firstErr, &cleanupOnly) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("clean EOF finish=%v, want retryable cleanup-only diagnostic", firstErr)
	}
	if child.calls != 1 || !child.pending || window.inner != child {
		t.Fatalf("after clean EOF: child Close calls=%d pending=%t inner=%T, want 1/true/retained",
			child.calls, child.pending, window.inner)
	}
	if err := window.Close(); err != nil {
		t.Fatalf("explicit cleanup retry=%v, want nil", err)
	}
	if child.calls != 2 || child.pending || window.inner != nil || window.tableIteratorCleanupPending() {
		t.Fatalf("after retry: child Close calls=%d pending=%t inner=%T cleanupPending=%t, want 2/false/detached",
			child.calls, child.pending, window.inner, window.tableIteratorCleanupPending())
	}
}

func TestClosedValidatingNextPreservesCleanupOnlyForPendingDeferredChild(t *testing.T) {
	// The nested validator has already detached its leaf, but the deferred
	// wrapper still owns that closed validator until its own Close boundary
	// is advanced. This is the state that a closed Next must classify as
	// cleanup-only so Materialize can invoke retryTableIteratorEOFCleanup.
	nested := &validatingTableIterator{closed: true}
	deferred := &deferredTableIterator{inner: nested}
	cleanupErr := fmt.Errorf("%w: child cleanup remains pending", ErrTableRetainedResourceCleanup)
	fused := &filterThenProjectDistinctTableIterator{
		inner:           deferred,
		closed:          true,
		pendingChildErr: cleanupErr,
	}
	root := &validatingTableIterator{
		inner:           fused,
		closed:          true,
		pendingChildErr: cleanupErr,
	}

	_, ok, err := root.Next(NewEvaluationContext())
	var cleanupOnly joinCleanupOnlyError
	if ok || !errors.As(err, &cleanupOnly) || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("closed Next()=(ok=%t, err=%v), want cleanup-only retained-resource diagnostic", ok, err)
	}

	if err := retryTableIteratorEOFCleanup(root, err); err != nil {
		t.Fatalf("retryTableIteratorEOFCleanup()=%v, want deferred ownership to settle", err)
	}
	if deferred.inner != nil || root.tableIteratorCleanupPending() {
		t.Fatalf("cleanup ownership remains: deferred child attached=%t root pending=%t, want false/false",
			deferred.inner != nil, root.tableIteratorCleanupPending())
	}
}

func TestClosedValidatingNextDoesNotReclassifyOrdinaryCloseFailure(t *testing.T) {
	closeFailure := errors.New("ordinary child close failure")
	root := &validatingTableIterator{
		inner:           &deferredTableIterator{inner: &validatingTableIterator{closed: true}},
		closed:          true,
		pendingChildErr: closeFailure,
	}
	_, ok, err := root.Next(NewEvaluationContext())
	var cleanupOnly joinCleanupOnlyError
	if ok || !errors.Is(err, closeFailure) {
		t.Fatalf("closed Next()=(ok=%t, err=%v), want original close failure", ok, err)
	}
	if errors.As(err, &cleanupOnly) {
		t.Fatalf("closed Next() reclassified ordinary close failure as cleanup-only: %v", err)
	}
}

func TestTableIteratorPendingCloseDiagnosticTraversesTransparentWrappers(t *testing.T) {
	wrapperCloseErr := errors.New("transparent wrapper close attempt failed")
	closeErr := errors.New("nested source close attempt failed")
	pendingErr := errors.New("nested source cleanup remains pending")
	leafOwner := &validatingTableIterator{
		closeErr:        closeErr,
		pendingChildErr: pendingErr,
	}
	wrapped := &filterTableIterator{
		inner:    leafOwner,
		closeErr: wrapperCloseErr,
	}

	got := tableIteratorPendingCloseDiagnostic(wrapped)
	for _, want := range []error{wrapperCloseErr, closeErr, pendingErr} {
		if !errors.Is(got, want) {
			t.Errorf("pending close diagnostic=%v, want cause %v", got, want)
		}
	}
}

func TestLocalGroupCloseAttemptProvenanceIsVisibleToParents(t *testing.T) {
	iterator := &localGroupStreamingIterator{closeAttemptedFromNext: true}
	if !hasTableIteratorCloseAttempted(iterator) {
		t.Fatal("parent did not observe LocalGroup's Next-triggered Close attempt")
	}
	if attempted, known := tableIteratorCloseAttemptState(iterator); !attempted || !known {
		t.Fatalf("Close attempt state=(%t,%t), want (true,true)", attempted, known)
	}
	clearTableIteratorCloseAttemptedFromNext(iterator)
	if hasTableIteratorCloseAttempted(iterator) {
		t.Fatal("explicit retry boundary did not clear LocalGroup Close provenance")
	}
}

// A transient child Next error is useful while the same failing call is
// classified, but must not survive a successful retry and be promoted by the
// later EOF finish boundary. Both direct and wrapped cancellation are transient.
func TestValidatingIteratorDoesNotPromoteRecoveredTransientNextErrorAtEOF(t *testing.T) {
	for _, wrappedCancellation := range []bool{false, true} {
		name := "direct cancellation"
		if wrappedCancellation {
			name = "wrapped cancellation"
		}
		t.Run(name, func(t *testing.T) {
			rows := []Value{retryTestRow(1)}
			var sourceIterator *retryOnceTableIterator
			source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				sourceIterator = &retryOnceTableIterator{rows: rows, wrappedCancellation: wrappedCancellation}
				return sourceIterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			iterator, err := source.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%t, err=%v), want transient cancellation", ok, err)
			}

			// A canceled consumer can arrive after the source's transient failure but
			// before a healthy retry. This call is rejected by the validator's
			// preflight check and must not cause the old child error to be replayed
			// later as though it belonged to the healthy retry.
			canceledHost, cancel := context.WithCancel(context.Background())
			cancel()
			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(canceledHost)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("intervening canceled Next = (ok=%t, err=%v), want caller cancellation", ok, err)
			}
			if sourceIterator.index != 0 {
				t.Fatalf("intervening canceled Next advanced source index to %d, want 0", sourceIterator.index)
			}

			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want row", ok, err)
			}
			value, found := row.Field("id")
			if !found || value.String() != "1" {
				t.Fatalf("retried row id = %v, found=%t; want 1", value, found)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("EOF Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
			}
			if sourceIterator.closeCalls != 1 {
				t.Fatalf("source Close calls = %d, want exactly one", sourceIterator.closeCalls)
			}
		})
	}
}
