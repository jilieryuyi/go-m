package runtime

import (
	"errors"
	"fmt"
	"time"
)

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Pending state keeps the current row and stage position across transient errors.
type filterProjectDistinctTableIterator struct {
	inner TableRowIterator
	names []string
	predicates []Value
	indexes []int
	distinct distinctTableIterator
	stats *TableExecutionStats
	nodeIDs map[string]string
	closed bool
	closeErr error
	terminalErr error
	cleanupTerminal bool
	pendingRow Value
	hasPendingRow bool
	pendingProjected Value
	hasProjected bool
	pendingProjectionFields []RecordField
	projectionCursor int
	predicateCursor int
}
func (it *filterProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil { it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta) }
}
func (it *filterProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil { it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed) }
}
func (it *filterProjectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingProjectionFields = nil
	it.projectionCursor = 0
	it.predicateCursor = 0
}
func (it *filterProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed { return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.distinct.resourceReleaseErr) }
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.addElapsed("Project", elapsed)
			it.addElapsed("Filter", elapsed)
			it.addElapsed("Distinct", elapsed)
		}
	}()
	// A retry may arrive with a different EvaluationContext while Distinct
	// still owns retained index bytes. Rebind that balance even when accept
	// only commits an already-computed decision and performs no new reserve.
	if err := it.distinct.reserveResource(context, tableResourceDistinctHashIndex, 0); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.fail(err)
	}
	if err := it.distinct.initialize(context); err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNext(it.inner, context)
			if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }; if !ok { closeErr := it.Close(); if closeErr != nil { it.terminalErr = closeErr; return Value{}, false, it.terminalErr }; return Value{}, false, nil }
			it.pendingRow = row
			it.hasPendingRow = true
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsIn: 1})
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		if !it.hasProjected {
			projected, err := projectLazyRecord(it.pendingRow, it.names, it.names)
			if err != nil { return Value{}, false, it.fail(err) }
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsOut: 1}) }
		}
		keep := true
		for i := it.predicateCursor; i < len(it.predicates); i++ {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1}) }
			result, invokeErr := invokeHostFunctionWithBudgetedArg(it.predicates[i], it.pendingProjected, context, "Table.SelectRows projected predicate")
			if invokeErr != nil { wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr); if isTransientEvaluationError(invokeErr) { return Value{}, false, wrapped }; return Value{}, false, it.fail(wrapped) }
			value, valid := result.Logical()
			if !valid { return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch)) }
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value { keep = false; break }
			// A predicate may cancel the host context as a side effect. Commit
			// its successful result, but do not invoke the next predicate until
			// the caller retries with a live context.
			if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		}
		if !keep {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsRejected: 1}) }
			it.resetPending()
			continue
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
		if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsOut: 1}) }
		projected := it.pendingProjected
		it.resetPending()
		if unique { return projected, true, nil }
	}
}
func (it *filterProjectDistinctTableIterator) fail(err error) error {
	// Close may report a retryable child cleanup failure while deliberately
	// retaining ownership for a later Close attempt. Preserve that attempt's
	// error in the operation result instead of silently dropping it.
	cleanupErr := it.Close()
	it.terminalErr = err
	it.cleanupTerminal = false
	return errors.Join(err, cleanupErr, it.distinct.resourceReleaseErr)
}

func (it *filterProjectDistinctTableIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || it.distinct.resourceReservation != nil
}

func (it *filterProjectDistinctTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.resetPending()
		it.predicates = nil
		it.indexes = nil
		it.names = nil
		it.nodeIDs = nil
		it.distinct.closed = true

	}
	var childCleanupErr error
	if it.inner != nil {
		if err := invokeTableIteratorClose(it.inner); err != nil {
			if state, ok := it.inner.(tableIteratorCleanupState); ok && state.tableIteratorCleanupPending() {
				// Pending child cleanup failures are attempt-local. Keep ownership
				// without permanently caching a diagnostic that may later recover.
				childCleanupErr = err
			} else {
				it.closeErr = appendTableIteratorCloseError(it.closeErr, err)
				it.inner = nil
			}
		} else {
			it.inner = nil
		}
	}
	// Retry the nested Distinct reservation refund without closing upstream twice.
	resourceErr := it.distinct.releaseState()
	baseErr := tableIteratorClosedError(it.terminalErr, it.closeErr)
	if resourceErr != nil {
		// Keep retryable reservation-refund errors separate from permanent
		// operation/child diagnostics. A later successful refund must clear
		// the cleanup error without rewriting terminalErr.
		it.cleanupTerminal = it.cleanupTerminal || baseErr == nil
		return errors.Join(baseErr, childCleanupErr, resourceErr)
	}
	if it.cleanupTerminal {
		// Clear only the terminal marker created by a failed local refund.
		// Permanent source/predicate errors installed by fail must survive.
		it.terminalErr = it.closeErr
		it.cleanupTerminal = false
	}
	return errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), childCleanupErr)
}

// filterThenProjectDistinctTableIterator fuses Filter -> Project -> Distinct.
// Predicates see the complete source row; distinct keys use projected output.
type filterThenProjectDistinctTableIterator struct {
	inner TableRowIterator
	predicates []Value
	indexes []int
	names []string
	distinct distinctTableIterator
	stats *TableExecutionStats
	nodeIDs map[string]string
	closed bool
	closeErr error
	terminalErr error
	cleanupTerminal bool
	pendingRow Value
	hasPendingRow bool
	pendingProjected Value
	hasProjected bool
	pendingProjectionFields []RecordField
	projectionCursor int
	pendingProjectCounted bool
	predicateCursor int
}
func (it *filterThenProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil { it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta) }
}
func (it *filterThenProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil { it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed) }
}
func (it *filterThenProjectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingProjectionFields = nil
	it.projectionCursor = 0
	it.pendingProjectCounted = false
	it.predicateCursor = 0
}
func (it *filterThenProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed { return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.distinct.resourceReleaseErr) }
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.addElapsed("Filter", elapsed)
			it.addElapsed("Project", elapsed)
			it.addElapsed("Distinct", elapsed)
		}
	}()
	// A retry may arrive with a different EvaluationContext while Distinct
	// still owns retained index bytes. Rebind that balance even when accept
	// only commits an already-computed decision and performs no new reserve.
	if err := it.distinct.reserveResource(context, tableResourceDistinctHashIndex, 0); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.fail(err)
	}
	if err := it.distinct.initialize(context); err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNext(it.inner, context)
			if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }; if !ok { closeErr := it.Close(); if closeErr != nil { it.terminalErr = closeErr; return Value{}, false, it.terminalErr }; return Value{}, false, nil }
			it.pendingRow = row
			it.hasPendingRow = true
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsIn: 1}) }
		}
		keep := true
		for i := it.predicateCursor; i < len(it.predicates); i++ {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1}) }
			result, invokeErr := invokeHostFunctionWithBudgetedArg(it.predicates[i], it.pendingRow, context, "Table.SelectRows predicate")
			if invokeErr != nil { wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr); if isTransientEvaluationError(invokeErr) { return Value{}, false, wrapped }; return Value{}, false, it.fail(wrapped) }
			value, valid := result.Logical()
			if !valid { return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch)) }
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value { keep = false; break }
			// A predicate may cancel the host context as a side effect. Commit
			// its successful result, but do not invoke the next predicate until
			// the caller retries with a live context.
			if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		}
		if !keep {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsRejected: 1}) }
			it.resetPending()
			continue
		}
		if !it.hasProjected {
			if !it.pendingProjectCounted {
				if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsIn: 1}) }
				it.pendingProjectCounted = true
			}
			projected, err := projectLazyRecord(it.pendingRow, it.names, it.names)
			if err != nil { return Value{}, false, it.fail(err) }
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsOut: 1}) }
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
		if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsOut: 1}) }
		projected := it.pendingProjected
		it.resetPending()
		if unique { return projected, true, nil }
	}
}
func (it *filterThenProjectDistinctTableIterator) fail(err error) error {
	// Close may report a retryable child cleanup failure while deliberately
	// retaining ownership for a later Close attempt. Preserve that attempt's
	// error in the operation result instead of silently dropping it.
	cleanupErr := it.Close()
	it.terminalErr = err
	it.cleanupTerminal = false
	return errors.Join(err, cleanupErr, it.distinct.resourceReleaseErr)
}

func (it *filterThenProjectDistinctTableIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || it.distinct.resourceReservation != nil
}

func (it *filterThenProjectDistinctTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.resetPending()
		it.predicates = nil
		it.indexes = nil
		it.names = nil
		it.nodeIDs = nil
		it.distinct.closed = true

	}
	var childCleanupErr error
	if it.inner != nil {
		if err := invokeTableIteratorClose(it.inner); err != nil {
			if state, ok := it.inner.(tableIteratorCleanupState); ok && state.tableIteratorCleanupPending() {
				childCleanupErr = err
			} else {
				it.closeErr = appendTableIteratorCloseError(it.closeErr, err)
				it.inner = nil
			}
		} else {
			it.inner = nil
		}
	}
	// Retry the nested Distinct reservation refund without closing upstream twice.
	resourceErr := it.distinct.releaseState()
	baseErr := tableIteratorClosedError(it.terminalErr, it.closeErr)
	if resourceErr != nil {
		// Keep retryable reservation-refund errors separate from permanent
		// operation/child diagnostics. A later successful refund must clear
		// the cleanup error without rewriting terminalErr.
		it.cleanupTerminal = it.cleanupTerminal || baseErr == nil
		return errors.Join(baseErr, childCleanupErr, resourceErr)
	}
	if it.cleanupTerminal {
		// Clear only the terminal marker created by a failed local refund.
		// Permanent source/predicate errors installed by fail must survive.
		it.terminalErr = it.closeErr
		it.cleanupTerminal = false
	}
	return errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), childCleanupErr)
}
