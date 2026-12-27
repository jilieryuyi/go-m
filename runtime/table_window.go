package runtime

import (
	"errors"
	"fmt"
	"time"
)

// windowTableIterator applies a row offset and optional row limit without
// materializing the source. It retains only counters and the source iterator.
type windowTableIterator struct {
	inner TableRowIterator
	skip int
	remaining int
	limited bool
	pendingRow Value
	hasPendingRow bool
	stats *TableExecutionStats
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
	closedResultErr error
}

func (it *windowTableIterator) finish(err error) error {
	var cleanupOnlyErr joinCleanupOnlyError
	cleanupOnly := errors.As(err, &cleanupOnlyErr)
	// Snapshot the child's independent cleanup and read diagnostics before
	// Close detaches completed wrappers. A validating source can return a
	// joined Next+Close error while still retaining the two causes separately.
	terminalErr := tableIteratorStableTerminalError(it.inner)
	if cleanupOnly {
		// A cleanup-only result means the child already reached EOF and deferred
		// an outstanding Close attempt. Window owns the next cleanup boundary:
		// retry it below, but never promote that attempt-local diagnostic into
		// a permanent terminal read error.
		terminalErr = nil
	}
	childCloseErr := tableIteratorNestedStatsCloseError(it.inner)
	// The nested snapshot can include a wrapper's cached terminal aggregate
	// alongside its independent Close diagnostic. Strip only the stable read
	// cause, not the aggregate: the source Close cause must remain observable.
	childCloseErr = removeTableIteratorCloseCause(childCloseErr, terminalErr)
	// A Window is an owner boundary around a validating source. Its first
	// Close can merely consume the source validator's Next-triggered deferral
	// without reaching the leaf Close. Drain that handoff at this EOF boundary;
	// retryTableIteratorEOFCleanup clears stale Next provenance and advances
	// distinct Close attempts, while retaining genuinely pending cleanup.
	var closeAttemptErr error
	if cleanupOnly && isTableIteratorDeferredCleanupError(err) {
		closeAttemptErr = retryTableIteratorEOFCleanup(it, err)
	} else {
		closeAttemptErr = it.Close()
	}
	// Close may leave a retryable child attached and report its terminal
	// Next+Close aggregate as an attempt-local pending error. Remove the same
	// stable read cause here as from the completed nested snapshot; the
	// independent child Close diagnostic remains in childCloseErr.
	pendingChildErr := removeTableIteratorCloseCause(it.pendingChildErr, terminalErr)
	// The nested stats snapshot and the immediate Close attempt can expose
	// the same source error. Deduplicate equivalent causes so a single source
	// failure keeps its original error identity for direct Next callers.
	// A nested stats snapshot may expose the same nil-but-pending marker
	// before the immediate Close attempt. That marker describes this retryable
	// attempt, not a completed historical Close failure; keep it only in the
	// pending/attempt result so a later successful explicit Close can clear it.
	if isTableIteratorDeferredCleanupError(pendingChildErr) {
		var deferred tableIteratorDeferredCleanupError
		if errors.As(pendingChildErr, &deferred) {
			childCloseErr = removeTableIteratorCloseCause(childCloseErr, deferred)
		}
	}
	closeErr := appendTableIteratorCloseError(childCloseErr, pendingChildErr)
	if closeErr == nil {
		closeErr = removeTableIteratorCloseCause(it.closeErr, terminalErr)
	}
	if cleanupOnly {
		// Keep attempt-local failures out of closeErr: a later explicit Close
		// can repair them, and the successful retry must not replay stale
		// history. A completed retry has no pendingChildErr; an unfinished
		// chain remains attached and is reported as cleanup-only.
		durableCloseErr := joinTableIteratorCloseErrors(
			childCloseErr,
			removeTableIteratorCloseCause(it.closeErr, terminalErr),
		)
		it.closeErr = durableCloseErr
		cleanupErr := joinTableIteratorCloseErrors(durableCloseErr, pendingChildErr, closeAttemptErr)
		if cleanupErr != nil {
			return joinCleanupOnlyError{err: cleanupErr}
		}
		return nil
	}
	// A nil-but-incomplete Close is an attempt-local deferral, not a
	// completed historical Close failure. Do not cache its synthetic marker
	// in closeErr: the next explicit Close may complete cleanup and must then
	// be able to return nil rather than replaying this stale diagnostic.
	durableCloseErr := closeErr
	if isTableIteratorDeferredCleanupError(pendingChildErr) {
		durableCloseErr = removeTableIteratorCloseCause(durableCloseErr, pendingChildErr)
	}
	it.closeErr = durableCloseErr
	if err != nil {
		it.terminalErr = terminalErr
		if it.terminalErr == nil {
			it.terminalErr = removeTableIteratorCloseCause(err, closeErr)
		}
		if it.terminalErr == nil {
			it.terminalErr = err
		}
		return appendTableIteratorCloseError(err, errors.Join(closeErr, closeAttemptErr))
	}
	if closeErr != nil || closeAttemptErr != nil {
		if it.pendingChildErr != nil && !isTableIteratorDeferredCleanupError(it.pendingChildErr) {
			// A concrete child Close failure is the direct EOF result even when
			// the child remains attached for a later retry. Do not replace that
			// error object with a cleanup-only wrapper merely because ownership
			// is retained.
			return it.pendingChildErr
		}
		if it.inner == nil {
			// The child has been detached: its Close attempt is complete.
			// Prefer the exact result cached by the shared child-close helper;
			// nested stats snapshots may contain a different aggregate shape
			// even when they describe the same underlying failure.
			if it.closeErr != nil {
				return it.closeErr
			}
			return errors.Join(closeErr, closeAttemptErr)
		}
		// A clean source EOF followed by a nil-but-incomplete child Close is
		// durable EOF with a retryable cleanup diagnostic. Preserve that
		// distinction for every parent pipeline wrapper.
		return joinCleanupOnlyError{err: errors.Join(closeErr, closeAttemptErr)}
	}
	return nil
}

func (it *windowTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		result := joinTableIteratorCloseErrors(tableIteratorClosedError(it.terminalErr, it.closeErr), it.pendingChildErr)
		// A single stored close cause is already the stable diagnostic object.
		// Avoid rebuilding/caching an equivalent wrapper: callers rely on the
		// exact source Close error identity after Window has detached its child.
		if result == it.closeErr || result == it.pendingChildErr || result == it.terminalErr {
			return Value{}, false, result
		}
		return Value{}, false, cacheTableIteratorResult(&it.closedResultErr, result)
	}
	if it.inner == nil { return Value{}, false, nil }
	if context == nil { context = NewEvaluationContext() }
	if it.stats != nil { started := time.Now(); defer func() { it.stats.addOperatorElapsed("Window", time.Since(started)) }() }
	for it.skip > 0 {
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		_, ok, err := it.inner.Next(context)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok { return Value{}, false, it.finish(nil) }
		// The source row has been consumed even if cancellation is raised
		// immediately after Next returns. Commit skip progress before returning.
		if it.stats != nil { it.stats.addOperator("Window", TableOperatorStats{RowsIn: 1, RowsSkipped: 1}) }
		it.skip--
	}
	if it.limited && it.remaining == 0 {
		return Value{}, false, it.finish(nil)
	}
	if err := context.HostContext().Err(); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	var row Value
	if it.hasPendingRow {
		row = it.pendingRow
	} else {
		var ok bool
		var err error
		row, ok, err = it.inner.Next(context)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok { return Value{}, false, it.finish(nil) }
		it.pendingRow = row
		it.hasPendingRow = true
	}
	// A host iterator may return a row and cancel in the same call. Retain
	// the row until a live context can publish it to the downstream consumer.
	if err := context.HostContext().Err(); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	it.pendingRow = Value{}
	it.hasPendingRow = false
	if it.stats != nil { it.stats.addOperator("Window", TableOperatorStats{RowsIn: 1, RowsOut: 1}) }
	if it.limited { it.remaining-- }
	return row, true, nil
}

func (it *windowTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil
}

func (it *windowTableIterator) Close() error {
	it.closed = true
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	if it.inner == nil && it.pendingChildErr == nil {
		// A successful retry completes the synthetic nil-but-pending
		// handoff. It must not remain cached as a permanent Close failure.
		var deferred tableIteratorDeferredCleanupError
		if errors.As(it.closeErr, &deferred) {
			it.closeErr = removeTableIteratorCloseCause(it.closeErr, deferred)
		}
	}
	result := joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
	// Preserve the original error object when exactly one close cause is
	// retained. cacheTableIteratorResult is only needed for a multi-cause
	// aggregate whose wrapper must remain stable across repeated calls.
	if result == it.closeErr || result == it.pendingChildErr {
		return result
	}
	return cacheTableIteratorResult(&it.closedResultErr, result)
}


type lastNTableIterator struct {
	inner TableRowIterator
	count int
	rows []Value
	cursor int
	emit int
	loaded bool
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
	context *EvaluationContext
	retainedBytes int64
	retryableNextErr bool
	pendingRow Value
	hasPendingRow bool
}

func (it *lastNTableIterator) load(context *EvaluationContext) error {
	if it.loaded {
		// EOF can be reached before the source's Close succeeds. Keep that
		// cleanup owner attached and retry it on later demand instead of
		// treating the first Close failure as a terminal read error. Cleanup
		// diagnostics are reported by Close/stats, never as a repeated read
		// result from an already exhausted LastN iterator.
		if it.inner != nil {
			it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
		}
		return it.terminalErr
	}
	if context == nil { context = NewEvaluationContext() }
	if it.context != context {
		// A transient budget/cancellation failure may be retried with another
		// evaluation context. Transfer the retained ring reservation before
		// changing ownership so the old context never leaks its reservation.
		if it.retainedBytes > 0 {
			if err := context.consumeBytes(it.retainedBytes); err != nil { return err }
			it.context.releaseBytes(it.retainedBytes)
		}
		it.context = context
	}
	if it.count == 0 {
		it.loaded = true
		it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
		// Source Close is a cleanup diagnostic, not a read failure. Let Next
		// reach its ordinary EOF/finish path so Close() and stats can report
		// closeErr independently from LastN's terminal read result.
		return it.terminalErr
	}
	for rowIndex := 0; ; rowIndex++ {
		// Do not rely on every host-provided iterator to observe cancellation.
		// Cancellation is transient: preserve the ring and upstream iterator so
		// the caller can retry with a live context.
		if err := context.HostContext().Err(); err != nil {
			if isTransientTableIteratorError(err) { return err }
			it.terminalErr = err
			break
		}
		var row Value
		if it.hasPendingRow {
			row = it.pendingRow
		} else {
			var ok bool
			var err error
			row, ok, err = it.inner.Next(context)
			if err != nil {
				// A transient failure must not discard the rows already retained
				// in the ring or close the upstream iterator.
				if isTransientTableIteratorError(err) { return err }
				// A validating source can report EOF together with a retryable
				// child-Close diagnostic. That is cleanup-only, not a failed
				// read: keep the source attached and let the Close attempt below
				// either complete it or preserve its pending cleanup owner.
				var cleanupOnly joinCleanupOnlyError
				if errors.As(err, &cleanupOnly) { break }
				// A validating source can publish a completed Close diagnostic
				// directly from Next at EOF. It is observable at this LastN
				// boundary, but it is not a source-read failure: retain it in
				// closeErr/pendingChildErr so explicit Close and execution stats
				// continue to report it independently.
				stableReadErr := tableIteratorStableTerminalError(it.inner)
				completedCloseErr := tableIteratorNestedStatsCloseError(it.inner)
				if stableReadErr == nil && completedCloseErr != nil &&
					sameTableIteratorCloseCauses(err, completedCloseErr) {
					break
				}
				it.terminalErr = err
				break
			}
			if !ok { break }
		}
		if len(it.rows) < it.count {
			if err := context.consumeBytes(24); err != nil {
				// The source has already advanced. Keep this row as well as the
				// partially retained ring so a larger caller budget can resume
				// without silently skipping the rejected row.
				if isTransientTableIteratorError(err) || errors.Is(err, ErrEvaluationByteLimit) {
					it.pendingRow = row
					it.hasPendingRow = true
					it.retryableNextErr = true
					return err
				}
				it.terminalErr = fmt.Errorf("Table.LastN row %d buffer: %w", rowIndex, err)
				break
			}
			it.retainedBytes += 24
			it.rows = append(it.rows, row)
			it.pendingRow = Value{}
			it.hasPendingRow = false
			continue
		}
		it.rows[it.cursor] = row
		it.cursor++
		if it.cursor == it.count { it.cursor = 0 }
	}
	if it.terminalErr != nil {
		// Preserve the read failure as terminalErr while keeping any source
		// cleanup failure in LastN's dedicated close/pending-child fields.
		_ = it.Close()
		it.loaded = true
		it.releaseRows()
		return it.terminalErr
	}
	if it.inner != nil {
		it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	}
	it.loaded = true
	if it.terminalErr != nil { it.releaseRows() }
	// A failed source Close must not turn a successfully exhausted read into
	// a Next error. Keep it in closeErr/pendingChildErr for Close and stats.
	return it.terminalErr
}

func (it *lastNTableIterator) releaseRows() {
	if it.context != nil && it.retainedBytes > 0 {
		it.context.releaseBytes(it.retainedBytes)
	}
	it.retainedBytes = 0
	clear(it.rows)
	it.rows = nil
}

func (it *lastNTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.retryableNextErr = false
	if it.closed {
		return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.pendingChildErr)
	}
	if err := it.load(context); err != nil {
		if isTransientTableIteratorError(err) || it.retryableNextErr { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	if it.emit >= len(it.rows) { return Value{}, false, it.finish(nil) }
	index := it.emit
	if len(it.rows) == it.count && it.count > 0 {
		// When the ring wrapped, cursor identifies its oldest element.
		index = (it.cursor + it.emit) % len(it.rows)
	}
	row := it.rows[index]
	it.rows[index] = Value{}
	it.emit++
	if it.emit == len(it.rows) {
		// The backing array remains allocated until the final row is emitted,
		// so release its reservation only when the complete buffer is dropped.
		it.releaseRows()
	}
	return row, true, nil
}

func (it *lastNTableIterator) finish(err error) error {
	if err != nil {
		it.terminalErr = tableIteratorStableTerminalError(it.inner)
		if it.terminalErr == nil {
			it.terminalErr = err
		}
	}
	closeErr := it.Close()
	if err != nil {
		// Keep the primary read error as Next's result. Close diagnostics are
		// retained independently and surfaced by explicit Close/stats.
		return err
	}
	// EOF is a successful read outcome only when source cleanup also
	// succeeds. A failed source Close is observable at the EOF boundary so
	// callers do not mistake an incompletely finalized traversal for clean EOF.
	return closeErr
}

func (it *lastNTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.retainedBytes > 0 || len(it.rows) > 0
}

func (it *lastNTableIterator) Close() error {
	it.closed = true
	it.releaseRows()
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingChildErr = closeTableIteratorOnceAttemptWithNestedStats(&it.inner, &it.closeErr)
	// CloseError is cleanup-only for LastN. A child may replay its joined
	// terminal Next + Close result from Close(); strip the already-published
	// stable read cause here as a final boundary, independently of the stats
	// walker, while retaining any distinct cleanup failure.
	it.closeErr = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
	it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr)
	return joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
}

// Rows retained by LastN have already crossed the source table's validating
// iterator (or came from an eagerly validated table). Revalidating them at the
// output boundary would allocate a second schema index while the bounded ring
// is still retained, needlessly charging the same immutable schema twice.
func (it *lastNTableIterator) tableRowsAlreadyNormalized() {}

// tableIteratorNextErrorIsRetryable preserves the ring after a caller's byte
// budget rejects another retained slot. The outer validating wrapper must not
// terminalize and close this iterator for that retryable admission failure.
func (it *lastNTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it.retryableNextErr
}

// SliceRowsLazy returns a repeatable lazy window over the table. offset rows
// are discarded and, when limit is non-negative, at most limit rows are
// exposed. A negative limit means no upper bound. No source rows are consumed
// until the returned table is iterated.
func (t *Table) SliceRowsLazy(offset, limit int) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if offset < 0 {
		return nil, fmt.Errorf("table row offset must not be negative")
	}
	if limit < -1 {
		return nil, fmt.Errorf("table row limit must be -1 or non-negative")
	}
	source := t
	combinedOffset := offset
	combinedLimit := limit
	if t.windowSource != nil {
		source = t.windowSource
		maxInt := int(^uint(0) >> 1)
		if t.windowOffset > maxInt-offset {
			return nil, fmt.Errorf("combined table row offset overflows int")
		}
		combinedOffset = t.windowOffset + offset
		if t.windowLimit >= 0 {
			remaining := t.windowLimit - offset
			if remaining < 0 {
				remaining = 0
			}
			if combinedLimit < 0 || remaining < combinedLimit {
				combinedLimit = remaining
			}
		}
	}

	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		// Avoid opening an upstream source for an empty window.
		if combinedLimit == 0 {
			return &sliceTableIterator{}, nil
		}
		inner, err := source.Iterate()
		if err != nil {
			return nil, err
		}
		return &windowTableIterator{
			inner:     inner,
			skip:      combinedOffset,
			remaining: combinedLimit,
			limited:   combinedLimit >= 0,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	result.windowSource = source
	result.windowOffset = combinedOffset
	result.windowLimit = combinedLimit
	return result, nil
}

// TakeRowsLazy exposes at most count rows without consuming the remainder.
func (t *Table) TakeRowsLazy(count int) (*Table, error) {
	if count < 0 {
		return nil, fmt.Errorf("table row count must not be negative")
	}
	return t.SliceRowsLazy(0, count)
}

// SkipRowsLazy discards count rows on demand and then exposes the remainder.
func (t *Table) SkipRowsLazy(count int) (*Table, error) {
	if count < 0 {
		return nil, fmt.Errorf("table row count must not be negative")
	}
	return t.SliceRowsLazy(count, -1)
}



// ErrTablePredicateInterrupted reports that a table predicate began executing
// but its outcome could not be observed. Retrying could repeat host side effects,
// so the condition iterator is terminated rather than resumed ambiguously.
var ErrTablePredicateInterrupted = errors.New("table predicate interrupted with unknown outcome")

type conditionTableIterator struct {
	inner TableRowIterator
	predicate Value
	takeWhile bool
	passed bool
	index int
	pendingRow Value
	hasPendingRow bool
	pendingPredicateResult Value
	hasPendingPredicateResult bool
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
}

func (it *conditionTableIterator) finish(err error) error {
	var cleanupOnlyErr joinCleanupOnlyError
	cleanupOnly := errors.As(err, &cleanupOnlyErr)
	if err != nil && !cleanupOnly {
		it.terminalErr = err
	}
	deferredCleanup := cleanupOnly && isTableIteratorDeferredCleanupError(err)
	var closeErr error
	if deferredCleanup {
		// A nested source can reach EOF while carrying a Next-triggered Close
		// deferral. Drain that synthetic handoff at the Condition owner boundary
		// rather than publishing it as a terminal read failure.
		closeErr = retryTableIteratorEOFCleanup(it, err)
	} else {
		closeErr = it.Close()
	}
	if deferredCleanup {
		return closeErr
	}
	if cleanupOnly {
		if closeErr != nil {
			return errors.Join(err, fmt.Errorf("table condition iterator close: %w", closeErr))
		}
		return err
	}
	if err != nil && closeErr != nil {
		return errors.Join(err, fmt.Errorf("table condition iterator close: %w", closeErr))
	}
	if err != nil {
		return err
	}
	return closeErr
}

func (it *conditionTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.pendingChildErr)
	}
	if context == nil { context = NewEvaluationContext() }
	for {
		// Check before reading even when the upstream iterator is supplied by a
		// host and does not observe the evaluation context itself.
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}

		var row Value
		if it.hasPendingRow {
			row = it.pendingRow
		} else {
			var ok bool
			var err error
			row, ok, err = it.inner.Next(context)
			if err != nil {
				if isTransientEvaluationError(err) { return Value{}, false, err }
				return Value{}, false, it.finish(err)
			}
			if !ok { return Value{}, false, it.finish(nil) }
			it.pendingRow = row
			it.hasPendingRow = true
		}

		// A host iterator may return a row and cancel the context as part of
		// the same read. Keep that row pending so a later call can resume
		// without advancing the source or losing data.
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if it.passed {
			it.pendingRow = Value{}
			it.hasPendingRow = false
			return row, true, nil
		}
		var result Value
		if it.hasPendingPredicateResult {
			// The callback returned a result, but the host context was canceled
			// before the iterator could publish the row. Reuse the known result
			// rather than invoking a potentially side-effecting predicate again.
			result = it.pendingPredicateResult
		} else {
			// Once invocation begins, a transient error has an ambiguous outcome:
			// a native predicate may have performed host side effects before its
			// post-call cancellation check. Replaying it would violate at-most-once
			// invocation. Treat this boundary as terminal instead of retryable.
			var invokeErr error
			result, invokeErr = invokeHostFunction(it.predicate, []Value{row}, context)
			if invokeErr != nil {
				if isTransientEvaluationError(invokeErr) {
					// A predicate may explicitly return a retryable error without
					// canceling the evaluation context. In that case its invocation
					// completed with a known error outcome: retain the current row
					// and retry the predicate on the next Next call. Only cancellation
					// of the host context while the callback is running makes the
					// callback outcome ambiguous and must remain terminal.
					if context.HostContext().Err() == nil {
						return Value{}, false, invokeErr
					}
					unknown := fmt.Errorf("%w at row %d", ErrTablePredicateInterrupted, it.index)
					return Value{}, false, it.finish(unknown)
				}
				wrapped := fmt.Errorf("table condition row %d: %w", it.index, invokeErr)
				return Value{}, false, it.finish(wrapped)
			}
			if err := context.HostContext().Err(); err != nil {
				if isTransientEvaluationError(err) {
					it.pendingPredicateResult = result
					it.hasPendingPredicateResult = true
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
		}
		keep, valid := result.Logical()
		if !valid { return Value{}, false, it.finish(fmt.Errorf("table condition row %d: %w: predicate must return logical", it.index, ErrTypeMismatch)) }
		it.index++
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.pendingPredicateResult = Value{}
		it.hasPendingPredicateResult = false
		if it.takeWhile {
			if !keep { return Value{}, false, it.finish(nil) }
			return row, true, nil
		}
		if !keep {
			it.passed = true
			return row, true, nil
		}
	}
}

func (it *conditionTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil
}

func (it *conditionTableIterator) Close() error {
	it.closed = true
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingPredicateResult = Value{}
	it.hasPendingPredicateResult = false
	it.predicate = Value{}
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	return joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
}

// FirstNRowsByCondition is the eager Go API counterpart to FirstNRowsByConditionLazy.
func (t *Table) FirstNRowsByCondition(context *EvaluationContext, predicate Value) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	lazy, err := t.FirstNRowsByConditionLazy(predicate)
	if err != nil { return nil, err }
	if context == nil { context = NewEvaluationContext() }
	result, err := lazy.Materialize(context, 0)
	if err != nil { return nil, err }
	result.planOperation = "FirstNByCondition"
	result.planDetails = "predicate boundary; materialized"
	result.planSources = []*Table{t}
	return result, nil
}

// SkipRowsByCondition is the eager Go API counterpart to SkipRowsByConditionLazy.
func (t *Table) SkipRowsByCondition(context *EvaluationContext, predicate Value) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	lazy, err := t.SkipRowsByConditionLazy(predicate)
	if err != nil { return nil, err }
	if context == nil { context = NewEvaluationContext() }
	result, err := lazy.Materialize(context, 0)
	if err != nil { return nil, err }
	result.planOperation = "SkipByCondition"
	result.planDetails = "predicate boundary; materialized"
	result.planSources = []*Table{t}
	return result, nil
}

// FirstNRowsByConditionLazy returns the leading rows for which predicate is true.
func (t *Table) FirstNRowsByConditionLazy(predicate Value) (*Table, error) {
	return t.conditionRowsLazy(predicate, true, "FirstN")
}

// SkipRowsByConditionLazy discards leading rows while predicate is true.
func (t *Table) SkipRowsByConditionLazy(predicate Value) (*Table, error) {
	return t.conditionRowsLazy(predicate, false, "Skip")
}

func (t *Table) conditionRowsLazy(predicate Value, takeWhile bool, operation string) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if predicate.Kind() != KindFunction { return nil, fmt.Errorf("%s condition must be a function", operation) }
	source := t
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &conditionTableIterator{inner:inner, predicate:predicate, takeWhile:takeWhile}, nil
	})
	if err != nil { return nil, err }
	result.planOperation = operation + "ByCondition"
	result.planDetails = "lazy predicate boundary"
	result.planSources = []*Table{source}
	return result, nil
}

// LastNRows is the eager Go API counterpart to LastNRowsLazy.
func (t *Table) LastNRows(context *EvaluationContext, count int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	lazy, err := t.LastNRowsLazy(count)
	if err != nil { return nil, err }
	if context == nil { context = NewEvaluationContext() }
	result, err := lazy.Materialize(context, 0)
	if err != nil { return nil, err }
	result.planOperation = "LastN"
	result.planDetails = fmt.Sprintf("count=%d; bounded ring buffer", count)
	result.planSources = []*Table{t}
	return result, nil
}

// LastNRowsLazy returns the final count rows. The source is consumed only
// when the result is first iterated; a ring buffer retains at most count rows.
func (t *Table) LastNRowsLazy(count int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if count < 0 { return nil, fmt.Errorf("table row count must not be negative") }
	source := t
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		if count == 0 { return &sliceTableIterator{}, nil }
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &lastNTableIterator{inner: inner, count: count}, nil
	})
	if err != nil { return nil, err }
	result.planOperation = "LastN"
	result.planDetails = fmt.Sprintf("count=%d; bounded ring buffer", count)
	result.planSources = []*Table{source}
	return result, nil
}
