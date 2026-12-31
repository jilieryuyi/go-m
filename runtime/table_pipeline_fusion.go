package runtime

import (
	"errors"
	"fmt"
	"time"
)

// deferredTableIterator postpones opening a lazy Table until the first Next.
// Closing an iterator that has never been advanced therefore never invokes
// the source factory. Owned-row publication is forwarded to the opened child.
type deferredTableIterator struct {
	table *Table
	inner TableRowIterator
	// semanticLocalGroup retains the owner discovered immediately after lazy opening,
	// before the first child Next can detach its fused iterator chain.
	semanticLocalGroup *localGroupStreamingIterator
	closed             bool
	closeErr           error
	pendingChildErr    error
	closedResultErr    error
}

func (it *deferredTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, false)
}

func (it *deferredTableIterator) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.next(context, true)
}

func (it *deferredTableIterator) next(context *EvaluationContext, owned bool) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, nil, it.closeErr, it.pendingChildErr, nil, &it.closedResultErr)
		return Value{}, false, err
	}
	if it.inner == nil {
		if it.table == nil {
			return Value{}, false, nil
		}
		inner, err := it.table.Iterate()
		if err != nil {
			return Value{}, false, err
		}
		it.inner = inner
		it.table = nil
		it.semanticLocalGroup = tableIteratorLocalGroupFromTransparentChain(inner)
		if it.semanticLocalGroup == nil {
			it.semanticLocalGroup, _ = tableIteratorLocalGroupFromDeferredPipeline(inner)
		}
	}
	if owned {
		return invokeTableIteratorNextOwned(it.inner, context)
	}
	return invokeTableIteratorNext(it.inner, context)
}

func (it *deferredTableIterator) releasePublishedRowReservation() error {
	if it == nil || it.inner == nil {
		return nil
	}
	return releaseOwnedTableIteratorRow(it.inner)
}

func (it *deferredTableIterator) releaseTransientCaches() error {
	if it == nil || it.inner == nil {
		return nil
	}
	return releaseTableIteratorTransientCaches(it.inner)
}

func (it *deferredTableIterator) tableIteratorCleanupPending() bool {
	if it == nil {
		return false
	}
	// Retaining an already-completed child pointer is not itself pending
	// cleanup. This wrapper forwards the child's actual cleanup state; its
	// Close path remains responsible for detaching the ownership reference.
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil
}

// tableIteratorNextErrorIsRetryable forwards a pending checkpoint from the
// lazily opened child without forcing the deferred table to open early.
func (it *deferredTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && it.inner != nil && tableIteratorHasRetryableNextError(it.inner)
}

func (it *deferredTableIterator) Close() error {
	// A repeated explicit Close is a fresh cleanup attempt. Do not replay
	// the cached result from an earlier pending-child diagnostic after the
	// child has successfully released its retained resources.
	it.closedResultErr = nil
	if !it.closed {
		it.closed = true
		it.table = nil
	}
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, nil)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

// tableIteratorLocalGroupFromDeferredPipeline finds the semantic LocalGroup
// owner through transparent lazy-open and validation wrappers. Production
// ownership reconciliation must not depend on helpers declared only in tests.
func tableIteratorLocalGroupFromDeferredPipeline(iterator TableRowIterator) (*localGroupStreamingIterator, bool) {
	for iterator != nil {
		switch child := iterator.(type) {
		case *localGroupStreamingIterator:
			return child, true
		case *deferredTableIterator:
			if child.semanticLocalGroup != nil {
				return child.semanticLocalGroup, true
			}
			iterator = child.inner
		case *validatingTableIterator:
			if child.semanticLocalGroupAtTerminal != nil {
				return child.semanticLocalGroupAtTerminal, true
			}
			iterator = child.inner
		case *filterThenProjectDistinctTableIterator:
			iterator = child.inner
		case *filterProjectDistinctTableIterator:
			iterator = child.inner
		case *filterProjectTableIterator:
			if child.semanticLocalGroup != nil {
				return child.semanticLocalGroup, true
			}
			iterator = child.inner
		case *filterTableIterator:
			iterator = child.inner
		case *projectFilterTableIterator:
			iterator = child.inner
		case *streamJoinIterator:
			iterator = child.left
		case *groupLazyIterator:
			if group, ok := tableIteratorLocalGroupFromDeferredPipeline(child.sourceIterator); ok {
				return group, true
			}
			iterator = child.inner
		default:
			return nil, false
		}
	}
	return nil, false
}

// tableIteratorNestedValidatingChild finds a validating owner hidden only
// behind deferred lazy-open wrappers. Those wrappers preserve cleanup
// ownership, but direct type assertions would miss the child's published
// Next/Close handoff.
func tableIteratorNestedValidatingChild(iterator TableRowIterator) *validatingTableIterator {
	for iterator != nil {
		switch child := iterator.(type) {
		case *validatingTableIterator:
			return child
		case *deferredTableIterator:
			iterator = child.inner
		default:
			return nil
		}
	}
	return nil
}

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Pending state keeps the current row and stage position across transient errors.
type filterProjectDistinctTableIterator struct {
	inner                        TableRowIterator
	names                        []string
	predicates                   []Value
	indexes                      []int
	distinct                     distinctTableIterator
	stats                        *TableExecutionStats
	nodeIDs                      map[string]string
	closed                       bool
	closeErr                     error
	terminalErr                  error
	pendingChildErr              error
	skipChildCloseOnce           bool
	closeCallFromNext            bool
	closedResultErr              error
	pendingRow                   Value
	hasPendingRow                bool
	pendingSourceRowOwned        bool
	pendingProjected             Value
	hasProjected                 bool
	pendingProjectionFields      []RecordField
	projectionCursor             int
	predicateCursor              int
	pendingKeep                  bool
	hasPendingKeep               bool
	callbackArgumentReservations []*retainedByteReservation
}

func (it *filterProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil {
		it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta)
	}
}
func (it *filterProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil {
		it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed)
	}
}
func (it *filterProjectDistinctTableIterator) releasePendingSourceRow() error {
	if !it.pendingSourceRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.pendingSourceRowOwned = false
	return nil
}

func (it *filterProjectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingProjectionFields = nil
	it.projectionCursor = 0
	it.predicateCursor = 0
	it.pendingKeep = false
	it.hasPendingKeep = false
}
func (it *filterProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		return Value{}, false, it.closedNextResult(context)
	}
	// A parent can retain this fused row while the upstream Join owns
	// reservations in the previous context. Transfer the complete child
	// subtree before any pending-row path skips child.Next.
	if err := transferTableIteratorRetainedReservations(it.inner, context, it.distinct.resourceReservation); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// Predicate callback tuples are temporary: once the predicate decision
	// is committed they must be refunded before projection/Distinct can retain
	// state or a later EvaluationContext takes ownership of the iterator.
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
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// Preserve the handoff even when the incoming host context is already
	// canceled: ownership transfer is part of resuming the retained iterator
	// state and must precede observing cancellation.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if err := it.distinct.initialize(context); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				// Cleanup-only EOF is a lifecycle handoff, not a transient
				// evaluation failure. Classify it before the broad retained-resource
				// transient check so the fused owner publishes its one-shot Close
				// boundary instead of returning with no handoff state.
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) || errors.Is(err, ErrTableRetainedResourceCleanup) {
					// The child has already returned its cleanup-only EOF diagnostic.
					// Its Next-triggered Close attempt, if any, is therefore complete;
					// the caller's first explicit Close must advance that retry rather
					// than consume another synthetic one-shot boundary.
					// A nested validating iterator owns its own published EOF
					// handoff. Preserve one boundary for that wrapper; semantic
					// owners that already returned the failed Close diagnostic
					// must be retried on the caller's first explicit Close.
					// Cleanup-only EOF reports a Next-owned Close attempt already made
					// by the child. Consume the direct LocalGroup handoff so the first
					// caller Close reaches its retry; a nested validator keeps its
					// independent caller-visible boundary.
					// Capture descendant provenance before consuming LocalGroup's
					// semantic handoff. Consumption clears the LocalGroup marker;
					// reading it afterwards loses the evidence that Next already
					// attempted Close and makes the first public Close repeat it.
					descendantCloseAttempted := hasTableIteratorCloseAttempted(it.inner)
					// Snapshot the operation channel before consuming the
					// LocalGroup's one-shot Next/Close handoff. Some semantic
					// owners retire diagnostic provenance while that marker is
					// consumed, but the source-read failure must still cross this
					// fused boundary alongside the retryable cleanup sentinel.
					stableChildErr := tableIteratorStableTerminalError(it.inner)
					semanticCleanupErr := error(nil)
					if group, ok := tableIteratorLocalGroupFromDeferredPipeline(it.inner); ok {
						stableChildErr = appendTableIteratorCloseError(stableChildErr, group.terminalErr)
						semanticCleanupErr = joinTableIteratorCloseErrors(
							group.closeErr, group.completedChildCloseErr,
							group.completedEqualityCloseErr,
							tableIteratorCompletedCloseDiagnostic(group.inner),
							tableIteratorPendingCloseDiagnostic(group.inner),
						)
						semanticCleanupErr = removeTableIteratorCloseCause(semanticCleanupErr, group.terminalErr)
					}
					nestedValidator := tableIteratorNestedValidatingChild(it.inner)
					if nestedValidator == nil {
						consumeLocalGroupNextCloseHandoff(it.inner)
					}
					nestedPendingDiagnostic := nestedValidator != nil && nestedValidator.pendingChildErr != nil
					// Close-attempt provenance may belong to a LocalGroup hidden
					// behind deferred and other transparent adapters, not only to
					// a nested validating wrapper. Preserve the fused caller boundary
					// whenever any descendant already attempted Close and still owns
					// cleanup; otherwise the first public Close repeats that attempt.
					it.skipChildCloseOnce = descendantCloseAttempted || nestedPendingDiagnostic
					it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, err)
					// The descendant may have a stable source/read failure in
					// its operation channel while returning only a cleanup-only
					// handoff from Next. Publish both at this boundary without
					// moving the retryable cleanup diagnostic into terminalErr.
					publishedErr := err
					if stableChildErr != nil && !errors.Is(publishedErr, stableChildErr) {
						publishedErr = errors.Join(stableChildErr, publishedErr)
					}
					if semanticCleanupErr != nil && !errors.Is(publishedErr, semanticCleanupErr) {
						publishedErr = errors.Join(publishedErr, semanticCleanupErr)
					}
					return Value{}, false, publishedErr
				}
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				// Remaining errors are operation failures; cleanup-only EOF
				// diagnostics have already been returned through the handoff above.
				return Value{}, false, it.fail(err)
			}
			if !ok {
				// EOF can be clean at the Next boundary while a descendant
				// still reports owned cleanup state. That state is authoritative
				// even when the iterator does not expose Close-attempt provenance:
				// preserve the handoff for the caller's explicit Close.
				pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
				if pending || stateErr != nil {
					// Publish this fused owner's distinct cleanup boundary
					// independently of descendant Close provenance. The first
					// explicit caller Close consumes this handoff; the following
					// Close advances the retained child cleanup attempt.
					diagnostic := error(tableIteratorDeferredCleanupError{})
					if stateErr != nil {
						diagnostic = errors.Join(diagnostic, stateErr)
					}
					it.skipChildCloseOnce = true
					it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, diagnostic)
					return Value{}, false, joinCleanupOnlyError{err: diagnostic}
				}
				// No descendant cleanup handoff is outstanding. Drain ordinary
				// EOF cleanup before publishing clean EOF.
				if cleanupErr := retryTableIteratorEOFCleanup(it, nil); cleanupErr != nil {
					return Value{}, false, joinCleanupOnlyError{err: cleanupErr}
				}
				return Value{}, false, nil
			}
			// LocalGroup may finish its source while publishing this final row.
			// Capture that Next-owned cleanup boundary at the fused owner now:
			// an intervening validating/deferred wrapper must not be able to
			// consume or hide it before the caller's first explicit Close.
			if hasLocalGroupNextCloseHandoff(it.inner) {
				pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
				if pending || stateErr != nil {
					diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
					it.skipChildCloseOnce = true
					it.pendingChildErr = errors.Join(
						it.pendingChildErr,
						diagnostic,
						stateErr,
						tableIteratorDeferredCleanupError{},
					)
				}
			}
			it.pendingRow = row
			it.hasPendingRow = true
			it.pendingSourceRowOwned = true
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsIn: 1})
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		if !it.hasProjected {
			// Materialize one field at a time and keep the cursor: a later field
			// that fails transiently must not replay the fields already computed
			// for this row. Predicates observe the projected record, so the whole
			// projection has to be complete before Filter runs.
			if it.pendingProjectionFields == nil {
				it.pendingProjectionFields = make([]RecordField, 0, len(it.names))
				it.projectionCursor = 0
			}
			for it.projectionCursor < len(it.names) {
				name := it.names[it.projectionCursor]
				value, found, fieldErr := it.pendingRow.FieldWithContext(name, context)
				if fieldErr != nil {
					if isTransientEvaluationError(fieldErr) {
						return Value{}, false, fieldErr
					}
					return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: %w", fieldErr))
				}
				if !found {
					return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: missing column %q", name))
				}
				it.pendingProjectionFields = append(it.pendingProjectionFields, RecordField{Name: name, Value: value})
				it.projectionCursor++
			}
			projected, err := RecordValue(it.pendingProjectionFields...)
			if err != nil {
				return Value{}, false, it.fail(err)
			}
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsOut: 1})
			}
		}
		keep := true
		if it.hasPendingKeep {
			keep = it.pendingKeep
		}
		for i := it.predicateCursor; !it.hasPendingKeep && i < len(it.predicates); i++ {
			result, entered, invokeErr := invokeTableIteratorCallbackWithEntryOwned(it.predicates[i], it.pendingProjected, context, "Table.SelectRows projected predicate", &it.callbackArgumentReservations)
			if entered && it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			if invokeErr != nil {
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
				if isTransientEvaluationError(invokeErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, it.fail(wrapped)
			}
			value, valid := result.Logical()
			if !valid {
				return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch))
			}
			it.indexes[i]++
			it.predicateCursor = i + 1
			// The successful predicate decision is committed. Refund its
			// temporary argument tuple before observing cancellation or moving
			// to another stage; retry must not replay this predicate.
			if err := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); err != nil {
				return Value{}, false, fmt.Errorf("Table.SelectRows callback argument release: %w", err)
			}
			if !value {
				keep = false
				it.pendingKeep = false
				it.hasPendingKeep = true
				break
			}
			// A predicate may cancel the host context as a side effect. Commit
			// its successful result, but do not invoke the next predicate until
			// the caller retries with a live context.
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
		if !keep {
			if err := it.releasePendingSourceRow(); err != nil {
				return Value{}, false, err
			}
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsRejected: 1})
			}
			it.resetPending()
			continue
		}
		if err := it.releasePendingSourceRow(); err != nil {
			return Value{}, false, err
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			return Value{}, false, it.fail(err)
		}
		if it.stats != nil {
			it.addOperator("Filter", TableOperatorStats{RowsOut: 1})
		}
		projected := it.pendingProjected
		it.resetPending()
		if unique {
			return projected, true, nil
		}
	}
}
func (it *filterProjectDistinctTableIterator) fail(err error) error {
	// A child Next can return its stable operation failure joined with a
	// cleanup failure produced while unwinding that same call. Keep only the
	// stable operation cause in terminalErr; otherwise Close's terminal-cause
	// filtering can erase the independent cleanup diagnostic as well.
	stableChildErr := tableIteratorStableTerminalError(it.inner)
	it.terminalErr = stableChildErr
	// At EOF, LocalGroup can return its source Close failure directly from
	// Next after the source has already attempted Close. That error is a
	// cleanup diagnostic even when the source proves cleanup complete: it
	// must remain visible from explicit Close, not be reclassified as a
	// terminal read error and stripped by Close's terminal-cause filter.
	closeAttempted := hasTableIteratorCloseAttempted(it.inner)
	pendingChildCleanup := false
	if closeAttempted {
		pendingChildCleanup, _ = tableIteratorCleanupPendingSafely(it.inner)
	}
	if it.terminalErr == nil && !closeAttempted {
		it.terminalErr = err
	}
	if closeAttempted {
		it.pendingChildErr = removeTableIteratorCloseCause(err, stableChildErr)
		if pendingChildCleanup {
			it.skipChildCloseOnce = true
			if it.pendingChildErr == nil {
				it.pendingChildErr = tableIteratorDeferredCleanupError{}
			}
		}
		// Run this owner's local cleanup, but leave the descendant's
		// Next-owned Close handoff intact for the caller's explicit Close.
		it.closeCallFromNext = true
		return joinTableIteratorCloseErrors(err, it.Close())
	}
	return joinTableIteratorCloseErrors(err, it.Close())
}

func (it *filterProjectDistinctTableIterator) closedNextResult(context *EvaluationContext) error {
	// Preserve a cleanup failure observed while reaching EOF or during an
	// explicit Close. A terminal execution failure is replayed together with
	// that cleanup result, but is never itself reported by Close.
	if it.terminalErr != nil {
		return joinTableIteratorCloseErrors(it.terminalErr, it.closedResultErr)
	}
	if it.closedResultErr != nil {
		return it.closedResultErr
	}
	if context != nil {
		return context.HostContext().Err()
	}
	return nil
}

func (it *filterProjectDistinctTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.pendingSourceRowOwned || it.hasPendingRow ||
		it.hasProjected || it.hasPendingKeep || it.distinct.resourceReservation != nil ||
		it.distinct.pendingEquality != nil || len(it.callbackArgumentReservations) > 0 ||
		len(it.distinct.callbackArgumentReservations) > 0
}

// tableIteratorNextErrorIsRetryable preserves this fusion's row checkpoint when
// an outer validating iterator decides whether a transient Next error can retry.
func (it *filterProjectDistinctTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && (it.hasPendingRow || it.hasProjected || it.hasPendingKeep || it.pendingSourceRowOwned || it.distinct.pendingEquality != nil || tableIteratorHasRetryableNextError(it.inner))
}

func (it *filterProjectDistinctTableIterator) Close() error {
	sourceOwner := it.inner
	if sourceOwner == nil {
		sourceOwner = it.distinct.inner
	}
	wasCloseCallFromNext := it.closeCallFromNext
	it.closeCallFromNext = false
	// Each explicit Close is a fresh retry boundary; do not replay a
	// cached nil result from the EOF-triggered deferral.
	it.closedResultErr = nil
	// Release the source row checkpoint before closing/detaching its owner.
	// If the refund fails, keep the child attached so a later Close can retry.
	sourceRowErr := it.releasePendingSourceRow()
	if !it.closed {
		it.closed = true
		it.resetPending()
		it.predicates = nil
		it.indexes = nil
		it.names = nil
		it.nodeIDs = nil
		it.distinct.closed = true

	}
	if sourceRowErr != nil {
		// The source row remains owned after a failed refund. Do not detach
		// its iterator; retry the row release before child Close next time.
		it.skipChildCloseOnce = false
		it.pendingChildErr = sourceRowErr
	} else if wasCloseCallFromNext && hasTableIteratorCloseAttempted(it.inner) &&
		!hasLocalGroupNextCloseHandoff(it.inner) {
		// A descendant (often a validating wrapper immediately above the
		// source) already spent its one cleanup attempt while this fused
		// iterator's Next was unwinding. Do not enter that child again from
		// this same Next stack, even when the semantic LocalGroup marker is
		// hidden behind the validator. Publish a fused handoff for the caller.
		_, stateErr := tableIteratorCleanupPendingSafely(it.inner)
		diagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
		it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, diagnostic)
		it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, stateErr)
		if it.pendingChildErr == nil {
			it.pendingChildErr = tableIteratorDeferredCleanupError{}
		}
		// Even when cleanup has completed, this Next stack must not spend a
		// second Close call merely to rediscover the completed diagnostic.
		// The caller's first explicit Close consumes this publication boundary.
		it.skipChildCloseOnce = true
	} else if hasLocalGroupNextCloseHandoff(it.inner) {
		// LocalGroup already spent a Close attempt while its Next stack was
		// unwinding. Both a Next-owned Close and the first caller-issued Close
		// must publish that attempt without entering the child again. Only the
		// caller-issued boundary consumes the semantic marker; the Next-owned
		// boundary leaves it for the caller's first explicit Close.
		pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
		diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
		if pending || stateErr != nil {
			it.pendingChildErr = errors.Join(
				it.pendingChildErr,
				diagnostic,
				stateErr,
				tableIteratorDeferredCleanupError{},
			)
		} else {
			// The descendant may have completed its Next-owned Close while
			// retaining a concrete failure as durable history. No cleanup is
			// pending, but the first public Close must still report that
			// independent diagnostic instead of treating the handoff as empty.
			it.closeErr = appendTableIteratorCloseError(it.closeErr, diagnostic)
		}
		if wasCloseCallFromNext {
			// Keep the LocalGroup handoff intact while this Next-owned Close
			// unwinds. The first caller-issued Close is the retry boundary.
		} else {
			// The Next-owned Close was already the first source attempt. This
			// first caller-issued Close publishes that attempt's diagnostic and
			// consumes the handoff, but must not retry the source in the same
			// public Close call. The following explicit Close is the retry.
			consumeLocalGroupNextCloseHandoff(it.inner)
			// This explicit Close consumes the fused snapshot of the same
			// LocalGroup boundary. Do not leave a second synthetic skip for the
			// next caller Close; that next call must perform the actual retry.
			it.skipChildCloseOnce = false
			if pending || stateErr != nil {
				it.pendingChildErr = errors.Join(
					diagnostic,
					stateErr,
					tableIteratorDeferredCleanupError{},
				)
			} else {
				it.pendingChildErr = diagnostic
			}
		}
	} else if it.skipChildCloseOnce {
		if wasCloseCallFromNext {
			// A Close invoked by fail while Next is unwinding performs this
			// owner's local resource release but must leave the descendant marker
			// intact for the caller's next, distinct Close boundary.
		} else {
			// Clean EOF already published a distinct fused-owner handoff.
			// The first caller-issued Close consumes that boundary only; it must
			// not enter the child. Preserve a concrete or synthetic diagnostic
			// so this boundary is observable even when the marker was installed
			// by an adapter without populating pendingChildErr.
			if it.pendingChildErr == nil {
				it.pendingChildErr = tableIteratorDeferredCleanupError{}
			}
			it.skipChildCloseOnce = false
		}
	} else {
		// No fused-owner handoff remains. This caller Close advances the
		// descendant cleanup boundary.
		// A prior fused Close may have consumed only this owner's published
		// EOF handoff. The next caller Close is a new retry boundary: clear
		// descendant one-shot markers so the retained child can advance its
		// own Close retry in this call.
		// Every caller-issued Close is a new cleanup boundary. Clear
		// descendant Next-close provenance even when this wrapper has no
		// cached pendingChildErr: a child may still own retryable cleanup
		// after an intermediate wrapper normalized or omitted its diagnostic.
		if !hasLocalGroupNextCloseHandoff(it.inner) {
			clearTableIteratorCloseAttemptedFromNext(it.inner)
		}
		if it.inner != nil && it.pendingChildErr != nil {
			// A retained child diagnostic is attempt-local until its cleanup
			// owner is retried. Do not require a joinCleanupOnlyError wrapper:
			// closed descendants can publish the retained-resource sentinel
			// directly while the fused owner keeps it in pendingChildErr.
			// Retry from a clean boundary so a settled child does not replay
			// that earlier diagnostic as a completed Close failure.
			// One explicit fused Close advances exactly one child cleanup
			// boundary. The EOF drain helper intentionally retries until
			// ownership settles, which would hide an attempt-local failure
			// from this caller when a later retry succeeds.
			// Capture the concrete diagnostic before retry: an intermediate
			// adapter may return nil while its descendant still owns the failed
			// Close, so the post-retry state probe cannot reconstruct that cause.
			diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
			attemptErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			if !pending && stateErr == nil {
				it.pendingChildErr = nil
			} else {
				it.pendingChildErr = errors.Join(diagnostic, attemptErr, stateErr)
				// A Close initiated by Next may itself be the first attempt
				// that discovers pending cleanup. Publish that attempt as a
				// fused-owner handoff so the first public Close reports it
				// instead of immediately retrying the same child.
				if wasCloseCallFromNext {
					it.skipChildCloseOnce = true
				}
			}
		} else {
			attemptErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			it.pendingChildErr = errors.Join(attemptErr, stateErr)
			if wasCloseCallFromNext && (pending || stateErr != nil) {
				it.skipChildCloseOnce = true
			}
		}
	}

	// The operation failure is returned by fail and replayed by closed Next;
	// Close reports only cleanup diagnostics so callers never receive it twice.
	if it.terminalErr != nil {
		it.closeErr = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr)
	}
	// Retry the nested Distinct reservation refund without closing upstream twice.
	callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations)
	resourceErr := errors.Join(it.distinct.releaseState(), callbackErr)
	// Keep a non-closing source alias reachable while nested Equality still
	// owns retryable cleanup. The source has already received its Close attempt.
	if it.inner == nil && it.distinct.pendingEquality != nil {
		if it.distinct.inner == nil {
			it.distinct.inner = sourceOwner
		}
	} else if it.inner == nil && it.distinct.pendingEquality == nil &&
		it.distinct.resourceReservation == nil && len(it.distinct.callbackArgumentReservations) == 0 {
		it.distinct.inner = nil
	}
	// The fused wrapper and embedded Distinct intentionally keep separate
	// references to the same source. If source Close completed while nested
	// Equality cleanup is still pending, retain Distinct's reference as the
	// cleanup owner until that retry succeeds. Detach the alias only after the
	// complete local cleanup state has settled.
	if resourceErr == nil && it.inner == nil && it.distinct.pendingEquality == nil &&
		it.distinct.resourceReservation == nil && len(it.distinct.callbackArgumentReservations) == 0 {
		it.distinct.inner = nil
	}
	// The operation failure was already returned by fail and remains
	// replayable from closed Next. Explicit Close reports cleanup diagnostics
	// only, including after a successful retry settles the child ownership.
	aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, resourceErr)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

func (it *filterProjectDistinctTableIterator) tableIteratorRecoveredReservationCloseDiagnostic() error {
	if it == nil || it.inner != nil {
		return nil
	}
	completed := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, nil)
	return it.distinct.recoveredReservationCloseDiagnostic(completed)
}

// filterThenProjectDistinctTableIterator fuses Filter -> Project -> Distinct.
// Predicates see the complete source row; distinct keys use projected output.
type filterThenProjectDistinctTableIterator struct {
	inner                        TableRowIterator
	predicates                   []Value
	indexes                      []int
	names                        []string
	outputNames                  []string
	distinct                     distinctTableIterator
	stats                        *TableExecutionStats
	nodeIDs                      map[string]string
	closed                       bool
	closeErr                     error
	terminalErr                  error
	pendingChildErr              error
	skipChildCloseOnce           bool
	closeCallFromNext            bool
	closedResultErr              error
	pendingRow                   Value
	hasPendingRow                bool
	pendingSourceRowOwned        bool
	pendingProjected             Value
	hasProjected                 bool
	pendingProjectionFields      []RecordField
	projectionCursor             int
	pendingProjectCounted        bool
	predicateCursor              int
	pendingKeep                  bool
	hasPendingKeep               bool
	callbackArgumentReservations []*retainedByteReservation
}

// tableRowsAlreadyNormalized reports that this fused iterator emits complete
// records assembled only from fields of its already schema-validated input.
// The projection is a subset/reordering of that input schema, so the outer
// Table.Iterate validator must not normalize and charge the same row again.
func (it *filterThenProjectDistinctTableIterator) tableRowsAlreadyNormalized() {}

func (it *filterThenProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil {
		it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta)
	}
}
func (it *filterThenProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil {
		it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed)
	}
}
func (it *filterThenProjectDistinctTableIterator) releasePendingSourceRow() error {
	if !it.pendingSourceRowOwned {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
		return err
	}
	it.pendingSourceRowOwned = false
	return nil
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
	it.pendingKeep = false
	it.hasPendingKeep = false
}
func (it *filterThenProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		return Value{}, false, it.closedNextResult(context)
	}
	// A parent can retain this fused row while the upstream Join owns
	// reservations in the previous context. Transfer the complete child
	// subtree before any pending-row path skips child.Next.
	if err := transferTableIteratorRetainedReservations(it.inner, context, it.distinct.resourceReservation); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// The Filter predicate's temporary callback tuple is refunded as soon
	// as its decision is committed. Only the Distinct index and pending
	// equality state follow the iterator across EvaluationContext handoffs.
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
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// Preserve the handoff even when the incoming host context is already
	// canceled: ownership transfer is part of resuming the retained iterator
	// state and must precede observing cancellation.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if err := it.distinct.initialize(context); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				// Cleanup-only EOF takes precedence over the broad transient
				// retained-resource classification, just as in the opposite fusion
				// order. It must publish this owner's one-shot Close handoff.
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) || errors.Is(err, ErrTableRetainedResourceCleanup) {
					// The child has already returned its cleanup-only EOF diagnostic.
					// Its Next-triggered Close attempt, if any, is therefore complete;
					// the caller's first explicit Close must advance that retry rather
					// than consume another synthetic one-shot boundary.
					// A nested validating iterator owns its own published EOF
					// handoff. Preserve one boundary for that wrapper; semantic
					// owners that already returned the failed Close diagnostic
					// must be retried on the caller's first explicit Close.
					// Cleanup-only EOF reports a Next-owned Close attempt already made
					// by the child. Consume the direct LocalGroup handoff so the first
					// caller Close reaches its retry; a nested validator keeps its
					// independent caller-visible boundary.
					// Capture descendant provenance before consuming LocalGroup's
					// semantic handoff. Consumption clears the LocalGroup marker;
					// reading it afterwards loses the evidence that Next already
					// attempted Close and makes the first public Close repeat it.
					descendantCloseAttempted := hasTableIteratorCloseAttempted(it.inner)
					// Snapshot the operation channel before consuming the
					// LocalGroup's one-shot Next/Close handoff. Some semantic
					// owners retire diagnostic provenance while that marker is
					// consumed, but the source-read failure must still cross this
					// fused boundary alongside the retryable cleanup sentinel.
					stableChildErr := tableIteratorStableTerminalError(it.inner)
					nestedValidator := tableIteratorNestedValidatingChild(it.inner)
					if nestedValidator == nil {
						consumeLocalGroupNextCloseHandoff(it.inner)
					}
					nestedPendingDiagnostic := nestedValidator != nil && nestedValidator.pendingChildErr != nil
					// Close-attempt provenance may belong to a LocalGroup hidden
					// behind deferred and other transparent adapters, not only to
					// a nested validating wrapper. Preserve the fused caller boundary
					// whenever any descendant already attempted Close and still owns
					// cleanup; otherwise the first public Close repeats that attempt.
					it.skipChildCloseOnce = descendantCloseAttempted || nestedPendingDiagnostic
					it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, err)
					// The descendant may have a stable source/read failure in
					// its operation channel while returning only a cleanup-only
					// handoff from Next. Publish both at this boundary without
					// moving the retryable cleanup diagnostic into terminalErr.
					publishedErr := err
					if stableChildErr != nil && !errors.Is(err, stableChildErr) {
						publishedErr = errors.Join(stableChildErr, err)
					}
					return Value{}, false, publishedErr
				}
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				// Remaining errors are operation failures; cleanup-only EOF
				// diagnostics have already been returned through the handoff above.
				return Value{}, false, it.fail(err)
			}
			if !ok {
				// EOF can be clean at the Next boundary while a descendant
				// still reports owned cleanup state. That state is authoritative
				// even when the iterator does not expose Close-attempt provenance:
				// preserve the handoff for the caller's explicit Close.
				pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
				if pending || stateErr != nil {
					diagnostic := error(tableIteratorDeferredCleanupError{})
					if stateErr != nil {
						diagnostic = errors.Join(diagnostic, stateErr)
					}
					// Publish this fused owner's distinct cleanup boundary
					// independently of descendant Close provenance. The first
					// explicit caller Close consumes this handoff; the following
					// Close advances the retained child cleanup attempt.
					it.skipChildCloseOnce = true
					it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, diagnostic)
					return Value{}, false, joinCleanupOnlyError{err: diagnostic}
				}
				// No descendant cleanup handoff is outstanding. Drain ordinary
				// EOF cleanup before publishing clean EOF.
				if cleanupErr := retryTableIteratorEOFCleanup(it, nil); cleanupErr != nil {
					return Value{}, false, joinCleanupOnlyError{err: cleanupErr}
				}
				return Value{}, false, nil
			}
			// LocalGroup may finish its source while publishing this final row.
			// Capture that Next-owned cleanup boundary at the fused owner now:
			// an intervening validating/deferred wrapper must not be able to
			// consume or hide it before the caller's first explicit Close.
			if hasLocalGroupNextCloseHandoff(it.inner) {
				pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
				if pending || stateErr != nil {
					diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
					it.skipChildCloseOnce = true
					it.pendingChildErr = errors.Join(
						it.pendingChildErr,
						diagnostic,
						stateErr,
						tableIteratorDeferredCleanupError{},
					)
				}
			}
			it.pendingRow = row
			it.hasPendingRow = true
			it.pendingSourceRowOwned = true
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		keep := true
		if it.hasPendingKeep {
			keep = it.pendingKeep
		}
		for i := it.predicateCursor; !it.hasPendingKeep && i < len(it.predicates); i++ {
			result, entered, invokeErr := invokeTableIteratorCallbackWithEntryOwned(it.predicates[i], it.pendingRow, context, "Table.SelectRows predicate", &it.callbackArgumentReservations)
			if entered && it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			if invokeErr != nil {
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
				if isTransientEvaluationError(invokeErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, it.fail(wrapped)
			}
			value, valid := result.Logical()
			if !valid {
				return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch))
			}
			it.indexes[i]++
			it.predicateCursor = i + 1
			// The successful predicate decision is committed. Refund its
			// temporary argument tuple before observing cancellation or moving
			// to another stage; retry must not replay this predicate.
			if err := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); err != nil {
				return Value{}, false, fmt.Errorf("Table.SelectRows callback argument release: %w", err)
			}
			if !value {
				keep = false
				it.pendingKeep = false
				it.hasPendingKeep = true
				break
			}
			// A predicate may cancel the host context as a side effect. Commit
			// its successful result, but do not invoke the next predicate until
			// the caller retries with a live context.
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
	}
}

func (it *filterThenProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		return Value{}, false, it.closedNextResult(context)
	}
	// A parent can retain this fused row while the upstream Join owns
	// reservations in the previous context. Transfer the complete child
	// subtree before any pending-row path skips child.Next.
	if err := transferTableIteratorRetainedReservations(it.inner, context, it.distinct.resourceReservation); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// The Filter predicate's temporary callback tuple is refunded as soon
	// as its decision is committed. Only the Distinct index and pending
	// equality state follow the iterator across EvaluationContext handoffs.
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
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	// Preserve the handoff even when the incoming host context is already
	// canceled: ownership transfer is part of resuming the retained iterator
	// state and must precede observing cancellation.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if err := it.distinct.initialize(context); err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.fail(err)
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !it.hasPendingRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				// Cleanup-only EOF takes precedence over the broad transient
				// retained-resource classification, just as in the opposite fusion
				// order. It must publish this owner's one-shot Close handoff.
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) || errors.Is(err, ErrTableRetainedResourceCleanup) {
					// The child has already returned its cleanup-only EOF diagnostic.
					// Its Next-triggered Close attempt, if any, is therefore complete;
					// the caller's first explicit Close must advance that retry rather
					// than consume another synthetic one-shot boundary.
					// A nested validating iterator owns its own published EOF
					// handoff. Preserve one boundary for that wrapper; semantic
					// owners that already returned the failed Close diagnostic
					// must be retried on the caller's first explicit Close.
					// Cleanup-only EOF reports a Next-owned Close attempt already made
					// by the child. Consume the direct LocalGroup handoff so the first
					// caller Close reaches its retry; a nested validator keeps its
					// independent caller-visible boundary.
					// Capture descendant provenance before consuming LocalGroup's
					// semantic handoff. Consumption clears the LocalGroup marker;
					// reading it afterwards loses the evidence that Next already
					// attempted Close and makes the first public Close repeat it.
					descendantCloseAttempted := hasTableIteratorCloseAttempted(it.inner)
					// Snapshot the operation channel before consuming the
					// LocalGroup's one-shot Next/Close handoff. Some semantic
					// owners retire diagnostic provenance while that marker is
					// consumed, but the source-read failure must still cross this
					// fused boundary alongside the retryable cleanup sentinel.
					stableChildErr := tableIteratorStableTerminalError(it.inner)
					nestedValidator := tableIteratorNestedValidatingChild(it.inner)
					if nestedValidator == nil {
						consumeLocalGroupNextCloseHandoff(it.inner)
					}
					nestedPendingDiagnostic := nestedValidator != nil && nestedValidator.pendingChildErr != nil
					// Close-attempt provenance may belong to a LocalGroup hidden
					// behind deferred and other transparent adapters, not only to
					// a nested validating wrapper. Preserve the fused caller boundary
					// whenever any descendant already attempted Close and still owns
					// cleanup; otherwise the first public Close repeats that attempt.
					it.skipChildCloseOnce = descendantCloseAttempted || nestedPendingDiagnostic
					it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, err)
					// The descendant may have a stable source/read failure in
					// its operation channel while returning only a cleanup-only
					// handoff from Next. Publish both at this boundary without
					// moving the retryable cleanup diagnostic into terminalErr.
					publishedErr := err
					if stableChildErr != nil && !errors.Is(err, stableChildErr) {
						publishedErr = errors.Join(stableChildErr, err)
					}
					return Value{}, false, publishedErr
				}
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				// Remaining errors are operation failures; cleanup-only EOF
				// diagnostics have already been returned through the handoff above.
				return Value{}, false, it.fail(err)
			}
			if !ok {
				// EOF can be clean at the Next boundary while a descendant
				// still reports owned cleanup state. That state is authoritative
				// even when the iterator does not expose Close-attempt provenance:
				// preserve the handoff for the caller's explicit Close.
				pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
				if pending || stateErr != nil {
					diagnostic := error(tableIteratorDeferredCleanupError{})
					if stateErr != nil {
						diagnostic = errors.Join(diagnostic, stateErr)
					}
					// Publish this fused owner's distinct cleanup boundary
					// independently of descendant Close provenance. The first
					// explicit caller Close consumes this handoff; the following
					// Close advances the retained child cleanup attempt.
					it.skipChildCloseOnce = true
					it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, diagnostic)
					return Value{}, false, joinCleanupOnlyError{err: diagnostic}
				}
				// No descendant cleanup handoff is outstanding. Drain ordinary
				// EOF cleanup before publishing clean EOF.
				if cleanupErr := retryTableIteratorEOFCleanup(it, nil); cleanupErr != nil {
					return Value{}, false, joinCleanupOnlyError{err: cleanupErr}
				}
				return Value{}, false, nil
			}
			// LocalGroup may finish its source while publishing this final row.
			// Capture that Next-owned cleanup boundary at the fused owner now:
			// an intervening validating/deferred wrapper must not be able to
			// consume or hide it before the caller's first explicit Close.
			if hasLocalGroupNextCloseHandoff(it.inner) {
				pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
				if pending || stateErr != nil {
					diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
					it.skipChildCloseOnce = true
					it.pendingChildErr = errors.Join(
						it.pendingChildErr,
						diagnostic,
						stateErr,
						tableIteratorDeferredCleanupError{},
					)
				}
			}
			it.pendingRow = row
			it.hasPendingRow = true
			it.pendingSourceRowOwned = true
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		keep := true
		if it.hasPendingKeep {
			keep = it.pendingKeep
		}
		for i := it.predicateCursor; !it.hasPendingKeep && i < len(it.predicates); i++ {
			result, entered, invokeErr := invokeTableIteratorCallbackWithEntryOwned(it.predicates[i], it.pendingRow, context, "Table.SelectRows predicate", &it.callbackArgumentReservations)
			if entered && it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			if invokeErr != nil {
				wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
				if isTransientEvaluationError(invokeErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, it.fail(wrapped)
			}
			value, valid := result.Logical()
			if !valid {
				return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch))
			}
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value {
				keep = false
				it.pendingKeep = false
				it.hasPendingKeep = true
				break
			}
			// A predicate may cancel the host context as a side effect. Commit
			// its successful result, but do not invoke the next predicate until
			// the caller retries with a live context.
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
		// The predicate decision is now durable. Refund its temporary
		// argument tuple before projection or Distinct retains further state.
		// If refund fails, predicateCursor/hasPendingKeep preserve the decision
		// so retry does not invoke the callback again.
		if err := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations); err != nil {
			return Value{}, false, fmt.Errorf("Table.SelectRows callback argument release: %w", err)
		}
		if !keep {
			if err := it.releasePendingSourceRow(); err != nil {
				return Value{}, false, err
			}
			if it.stats != nil {
				it.addOperator("Filter", TableOperatorStats{RowsRejected: 1})
			}
			it.resetPending()
			continue
		}
		if !it.hasProjected {
			if !it.pendingProjectCounted {
				if it.stats != nil {
					it.addOperator("Project", TableOperatorStats{RowsIn: 1})
				}
				it.pendingProjectCounted = true
			}
			// Resume a partially materialized projection after a transient field
			// failure instead of replaying fields that already succeeded.
			if it.pendingProjectionFields == nil {
				it.pendingProjectionFields = make([]RecordField, 0, len(it.names))
				it.projectionCursor = 0
			}
			for it.projectionCursor < len(it.names) {
				name := it.names[it.projectionCursor]
				value, found, fieldErr := it.pendingRow.FieldWithContext(name, context)
				if fieldErr != nil {
					if isTransientEvaluationError(fieldErr) {
						return Value{}, false, fieldErr
					}
					return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: %w", fieldErr))
				}
				if !found {
					return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: missing column %q", name))
				}
				it.pendingProjectionFields = append(it.pendingProjectionFields, RecordField{Name: name, Value: value})
				it.projectionCursor++
			}
			projected, err := RecordValue(it.pendingProjectionFields...)
			if err != nil {
				return Value{}, false, it.fail(err)
			}
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsOut: 1})
			}
		}
		if err := it.releasePendingSourceRow(); err != nil {
			return Value{}, false, err
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			return Value{}, false, it.fail(err)
		}
		if it.stats != nil {
			it.addOperator("Filter", TableOperatorStats{RowsOut: 1})
		}
		projected := it.pendingProjected
		it.resetPending()
		if unique {
			return projected, true, nil
		}
	}
}
func (it *filterThenProjectDistinctTableIterator) fail(err error) error {
	// A child Next can return its stable operation failure joined with a
	// cleanup failure produced while unwinding that same call. Keep only the
	// stable operation cause in terminalErr; otherwise Close's terminal-cause
	// filtering can erase the independent cleanup diagnostic as well.
	stableChildErr := tableIteratorStableTerminalError(it.inner)
	it.terminalErr = stableChildErr
	// At EOF, LocalGroup can return its source Close failure directly from
	// Next after the source has already attempted Close. That error is a
	// cleanup diagnostic even when the source proves cleanup complete: it
	// must remain visible from explicit Close, not be reclassified as a
	// terminal read error and stripped by Close's terminal-cause filter.
	closeAttempted := hasTableIteratorCloseAttempted(it.inner)
	pendingChildCleanup := false
	if closeAttempted {
		pendingChildCleanup, _ = tableIteratorCleanupPendingSafely(it.inner)
	}
	if it.terminalErr == nil && !closeAttempted {
		it.terminalErr = err
	}
	if closeAttempted {
		it.pendingChildErr = removeTableIteratorCloseCause(err, stableChildErr)
		// A deferred pipeline can publish only the generic cleanup-pending
		// sentinel from its Next boundary while LocalGroup retains the concrete
		// source Close failure in completedChildCloseErr. Recover that
		// independently-owned Close diagnostic here; otherwise the public
		// Next result loses the actual cleanup cause even though the semantic
		// LocalGroup handoff and its retry state remain reachable.
		if group, ok := tableIteratorLocalGroupFromDeferredPipeline(it.inner); ok {
			it.pendingChildErr = appendTableIteratorCloseError(
				it.pendingChildErr, group.completedChildCloseErr,
			)
			it.pendingChildErr = appendTableIteratorCloseError(
				it.pendingChildErr, group.completedEqualityCloseErr,
			)
		}
		if pendingChildCleanup {
			it.skipChildCloseOnce = true
			if it.pendingChildErr == nil {
				it.pendingChildErr = tableIteratorDeferredCleanupError{}
			}
		}
		// Run this owner's local cleanup, but leave the descendant's
		// Next-owned Close handoff intact for the caller's explicit Close.
		it.closeCallFromNext = true
		return joinTableIteratorCloseErrors(err, it.Close())
	}
	return joinTableIteratorCloseErrors(err, it.Close())
}

func (it *filterThenProjectDistinctTableIterator) closedNextResult(context *EvaluationContext) error {
	// Preserve a cleanup failure observed while reaching EOF or during an
	// explicit Close. A terminal execution failure is replayed together with
	// that cleanup result, but is never itself reported by Close.
	if it.terminalErr != nil {
		return joinTableIteratorCloseErrors(it.terminalErr, it.closedResultErr)
	}
	if it.closedResultErr != nil {
		return it.closedResultErr
	}
	if context != nil {
		return context.HostContext().Err()
	}
	return nil
}

func (it *filterThenProjectDistinctTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.pendingSourceRowOwned || it.hasPendingRow ||
		it.hasProjected || it.hasPendingKeep || it.distinct.resourceReservation != nil ||
		it.distinct.pendingEquality != nil || len(it.callbackArgumentReservations) > 0 ||
		len(it.distinct.callbackArgumentReservations) > 0
}

// tableIteratorNextErrorIsRetryable preserves this fusion's row checkpoint when
// an outer validating iterator decides whether a transient Next error can retry.
func (it *filterThenProjectDistinctTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && (it.hasPendingRow || it.hasProjected || it.hasPendingKeep || it.pendingSourceRowOwned || it.distinct.pendingEquality != nil || tableIteratorHasRetryableNextError(it.inner))
}

func (it *filterThenProjectDistinctTableIterator) Close() error {
	sourceOwner := it.inner
	if sourceOwner == nil {
		sourceOwner = it.distinct.inner
	}
	wasCloseCallFromNext := it.closeCallFromNext
	it.closeCallFromNext = false
	// Each explicit Close is a fresh retry boundary; do not replay a
	// cached nil result from the EOF-triggered deferral.
	it.closedResultErr = nil
	// Release the source row checkpoint before closing/detaching its owner.
	// If the refund fails, keep the child attached so a later Close can retry.
	sourceRowErr := it.releasePendingSourceRow()
	if !it.closed {
		it.closed = true
		it.resetPending()
		it.predicates = nil
		it.indexes = nil
		it.names = nil
		it.outputNames = nil
		it.nodeIDs = nil
		it.distinct.closed = true

	}
	if sourceRowErr != nil {
		// The source row remains owned after a failed refund. Do not detach
		// its iterator; retry the row release before child Close next time.
		it.skipChildCloseOnce = false
		it.pendingChildErr = sourceRowErr
	} else if wasCloseCallFromNext && hasTableIteratorCloseAttempted(it.inner) &&
		!hasLocalGroupNextCloseHandoff(it.inner) {
		// A descendant (often a validating wrapper immediately above the
		// source) already spent its one cleanup attempt while this fused
		// iterator's Next was unwinding. Do not enter that child again from
		// this same Next stack, even when the semantic LocalGroup marker is
		// hidden behind the validator. Publish a fused handoff for the caller.
		_, stateErr := tableIteratorCleanupPendingSafely(it.inner)
		diagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
		it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, diagnostic)
		it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, stateErr)
		if it.pendingChildErr == nil {
			it.pendingChildErr = tableIteratorDeferredCleanupError{}
		}
		// Even when cleanup has completed, this Next stack must not spend a
		// second Close call merely to rediscover the completed diagnostic.
		// The caller's first explicit Close consumes this publication boundary.
		it.skipChildCloseOnce = true
	} else if hasLocalGroupNextCloseHandoff(it.inner) {
		// LocalGroup already spent a Close attempt while its Next stack was
		// unwinding. Both a Next-owned Close and the first caller-issued Close
		// must publish that attempt without entering the child again. Only the
		// caller-issued boundary consumes the semantic marker; the Next-owned
		// boundary leaves it for the caller's first explicit Close.
		pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
		diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
		if pending || stateErr != nil {
			it.pendingChildErr = errors.Join(
				it.pendingChildErr,
				diagnostic,
				stateErr,
				tableIteratorDeferredCleanupError{},
			)
		} else {
			// The descendant may have completed its Next-owned Close while
			// retaining a concrete failure as durable history. No cleanup is
			// pending, but the first public Close must still report that
			// independent diagnostic instead of treating the handoff as empty.
			it.closeErr = appendTableIteratorCloseError(it.closeErr, diagnostic)
		}
		if wasCloseCallFromNext {
			// Keep the LocalGroup handoff intact while this Next-owned Close
			// unwinds. The first caller-issued Close is the retry boundary.
		} else {
			// The Next-owned Close was already the first source attempt. This
			// first caller-issued Close publishes that attempt's diagnostic and
			// consumes the handoff, but must not retry the source in the same
			// public Close call. The following explicit Close is the retry.
			consumeLocalGroupNextCloseHandoff(it.inner)
			// This explicit Close consumes the fused snapshot of the same
			// LocalGroup boundary. Do not leave a second synthetic skip for the
			// next caller Close; that next call must perform the actual retry.
			it.skipChildCloseOnce = false
			if pending || stateErr != nil {
				it.pendingChildErr = errors.Join(
					diagnostic,
					stateErr,
					tableIteratorDeferredCleanupError{},
				)
			} else {
				it.pendingChildErr = diagnostic
			}
		}
	} else if it.skipChildCloseOnce {
		if wasCloseCallFromNext {
			// A Close invoked by fail while Next is unwinding performs this
			// owner's local resource release but must leave the descendant marker
			// intact for the caller's next, distinct Close boundary.
		} else {
			// Clean EOF already published a distinct fused-owner handoff.
			// The first caller-issued Close consumes that boundary only; it must
			// not enter the child. Preserve a concrete or synthetic diagnostic
			// so this boundary is observable even when the marker was installed
			// by an adapter without populating pendingChildErr.
			if it.pendingChildErr == nil {
				it.pendingChildErr = tableIteratorDeferredCleanupError{}
			}
			it.skipChildCloseOnce = false
		}
	} else {
		// No fused-owner handoff remains. This caller Close advances the
		// descendant cleanup boundary.
		// A prior fused Close may have consumed only this owner's published
		// EOF handoff. The next caller Close is a new retry boundary: clear
		// descendant one-shot markers so the retained child can advance its
		// own Close retry in this call.
		// Every caller-issued Close is a new cleanup boundary. Clear
		// descendant Next-close provenance even when this wrapper has no
		// cached pendingChildErr: a child may still own retryable cleanup
		// after an intermediate wrapper normalized or omitted its diagnostic.
		if !hasLocalGroupNextCloseHandoff(it.inner) {
			clearTableIteratorCloseAttemptedFromNext(it.inner)
		}
		if it.inner != nil && it.pendingChildErr != nil {
			// A retained child diagnostic is attempt-local until its cleanup
			// owner is retried. Do not require a joinCleanupOnlyError wrapper:
			// closed descendants can publish the retained-resource sentinel
			// directly while the fused owner keeps it in pendingChildErr.
			// Retry from a clean boundary so a settled child does not replay
			// that earlier diagnostic as a completed Close failure.
			// One explicit fused Close advances exactly one child cleanup
			// boundary. The EOF drain helper intentionally retries until
			// ownership settles, which would hide an attempt-local failure
			// from this caller when a later retry succeeds.
			// Capture the concrete diagnostic before retry: an intermediate
			// adapter may return nil while its descendant still owns the failed
			// Close, so the post-retry state probe cannot reconstruct that cause.
			diagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
			attemptErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			if !pending && stateErr == nil {
				it.pendingChildErr = nil
			} else {
				it.pendingChildErr = errors.Join(diagnostic, attemptErr, stateErr)
				// A Close initiated by Next may itself be the first attempt
				// that discovers pending cleanup. Publish that attempt as a
				// fused-owner handoff so the first public Close reports it
				// instead of immediately retrying the same child.
				if wasCloseCallFromNext {
					it.skipChildCloseOnce = true
				}
			}
		} else {
			attemptErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			it.pendingChildErr = errors.Join(attemptErr, stateErr)
			if wasCloseCallFromNext && (pending || stateErr != nil) {
				it.skipChildCloseOnce = true
			}
		}
	}

	// The operation failure is returned by fail and replayed by closed Next;
	// Close reports only cleanup diagnostics so callers never receive it twice.
	if it.terminalErr != nil {
		it.closeErr = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		it.pendingChildErr = removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr)
	}
	// Retry the nested Distinct reservation refund without closing upstream twice.
	callbackErr := releaseTableIteratorCallbackReservations(&it.callbackArgumentReservations)
	resourceErr := errors.Join(it.distinct.releaseState(), callbackErr)
	// Keep a non-closing source alias reachable while nested Equality still
	// owns retryable cleanup. The source has already received its Close attempt.
	if it.inner == nil && it.distinct.pendingEquality != nil {
		if it.distinct.inner == nil {
			it.distinct.inner = sourceOwner
		}
	} else if it.inner == nil && it.distinct.pendingEquality == nil &&
		it.distinct.resourceReservation == nil && len(it.distinct.callbackArgumentReservations) == 0 {
		it.distinct.inner = nil
	}
	// The fused wrapper and embedded Distinct intentionally keep separate
	// references to the same source. If source Close completed while nested
	// Equality cleanup is still pending, retain Distinct's reference as the
	// cleanup owner until that retry succeeds. Detach the alias only after the
	// complete local cleanup state has settled.
	if resourceErr == nil && it.inner == nil && it.distinct.pendingEquality == nil &&
		it.distinct.resourceReservation == nil && len(it.distinct.callbackArgumentReservations) == 0 {
		it.distinct.inner = nil
	}
	// The operation failure was already returned by fail and remains
	// replayable from closed Next. Explicit Close reports cleanup diagnostics
	// only, including after a successful retry settles the child ownership.
	aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, resourceErr)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

func (it *filterThenProjectDistinctTableIterator) tableIteratorRecoveredReservationCloseDiagnostic() error {
	if it == nil || it.inner != nil {
		return nil
	}
	completed := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, nil)
	return it.distinct.recoveredReservationCloseDiagnostic(completed)
}
