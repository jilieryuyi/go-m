package runtime

import (
	"errors"
	"fmt"
	"sync"
)

func tableIteratorCloseAlreadyAttempted(iterator TableRowIterator) bool {
	// The public iterator can be a fused/operator wrapper rather than the
	// validating owner that performed the terminal Next-triggered Close.
	// Inspect the complete owned-child chain so TransformRows does not issue
	// a second Close in the same demand merely because the root hides the
	// descendant's attempt marker.
	return hasTableIteratorCloseAttempted(iterator)
}

func tableTransformRowsIteratorCloseDiagnostic(iterator TableRowIterator) error {
	validator, ok := iterator.(*validatingTableIterator)
	if !ok || validator == nil {
		return nil
	}
	// closedResultErr is the exact snapshot published by the first
	// Close boundary. It can be the only surviving copy of an attempt-local
	// child failure after nested wrappers have updated their own fields.
	return aggregateTableIteratorClosedResult(
		validator.closedResultErr,
		validator.closeErr,
		validator.pendingChildErr,
		errors.Join(validator.indexReleaseErr, validator.pendingRowReleaseErr),
	)
}

// tableTransformRows implements Table.TransformRows as a memoized lazy list.
// The source iterator is opened on first demand, not when the expression is
// evaluated. Generator memoization makes indexed reads repeatable.
func tableTransformRows(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable || args[1].Kind() != KindFunction {
		return Value{}, fmt.Errorf("Table.TransformRows expects a table and a function: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	generator := &listGeneratorData{}
	var iterator TableRowIterator
	var closeErr error
	var closeMu sync.Mutex
	var terminalErr error
	var exhausted bool
	transform := args[1]
	var pendingRow *Value
	pendingRowCharged := false
	var pendingResult Value
	hasPendingResult := false

	openIterator := func() error {
		if iterator != nil {
			return nil
		}
		opened, err := table.Iterate()
		if err != nil {
			return err
		}
		iterator = opened
		return nil
	}
	closeIterator := func() error {
		closeMu.Lock()
		defer closeMu.Unlock()
		attemptErr := closeTableIteratorOnceAttempt(&iterator, &closeErr)
		// The terminal callback error already retains the first close failure.
		// Cleanup retries report only their own attempt: replaying closeErr here
		// would leak a recovered, attempt-local diagnostic into concurrent readers.
		return attemptErr
	}
	// The generator invokes this only after a terminal callback result has
	// been memoized and after releasing its own mutex. Multiple failed readers
	// may arrive concurrently, so closeIterator serializes attempts and retains
	// the source until its cleanup state reports completion.
	generator.retryCleanup = func() error {
		closeMu.Lock()
		defer closeMu.Unlock()
		// The first Close may have been initiated while propagating Next's
		// terminal error. A generator retry is a new cleanup attempt, not the
		// caller-facing first Close boundary: clear the stale Next provenance
		// throughout the owned chain so validators reach the retained source.
		clearTableIteratorCloseAttemptedFromNext(iterator)
		return closeTableIteratorOnceAttempt(&iterator, &closeErr)
	}

	generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
		if callCtx == nil {
			callCtx = NewEvaluationContext()
		}
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if exhausted { return Value{}, false, nil }
		if err := callCtx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if err := openIterator(); err != nil {
			if contextErr := callCtx.HostContext().Err(); contextErr != nil {
				return Value{}, false, contextErr
			}
			wrapped := fmt.Errorf("Table.TransformRows open: %w", err)
			if isTransientEvaluationError(err) { return Value{}, false, wrapped }
			terminalErr = wrapped
			return Value{}, false, terminalErr
		}
		// Iterator factories may acquire resources and cancel the caller while
		// returning a usable cursor. Keep that cursor for the next demand, but
		// do not advance it under the canceled context.
		if err := callCtx.HostContext().Err(); err != nil { return Value{}, false, err }

		if pendingRow == nil {
			row, ok, nextErr := invokeTableIteratorNext(iterator, callCtx)
			if nextErr != nil {
				if contextErr := callCtx.HostContext().Err(); contextErr != nil {
					return Value{}, false, contextErr
				}
				wrapped := fmt.Errorf("Table.TransformRows row %d: %w", index, nextErr)
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, wrapped
				}
				// validatingTableIterator terminalizes itself on a permanent
				// child Next error and performs the first Close attempt before
				// returning that error. Do not retry the same cleanup in this
				// demand; listGenerator.retryCleanup owns the later retry.
				// Capture the stable source/read cause before adding any Close
				// diagnostic. If an adapter does not expose a stable-terminal
				// hook, the raw Next error is still the correct fallback; the
				// mutable aggregate below may gain an attempt-local Close failure.
				stableSourceCause := tableIteratorStableTerminalError(iterator)
				if stableSourceCause == nil {
					stableSourceCause = nextErr
				}
				// Snapshot a Close diagnostic already retained by the iterator
				// before a second boundary can recover and clear that attempt-local
				// failure. The Next-attempt marker is useful for avoiding a
				// duplicate Close, but is not the diagnostic source of truth.
				initialCloseDiagnostic := tableTransformRowsIteratorCloseDiagnostic(iterator)
				if !tableIteratorCloseAlreadyAttempted(iterator) {
					nextErr = appendTableIteratorCloseError(nextErr, initialCloseDiagnostic)
					nextErr = appendTableIteratorCloseError(nextErr, closeIterator())
				} else {
					nextErr = appendTableIteratorCloseError(nextErr, initialCloseDiagnostic)
				}
				wrapped = fmt.Errorf("Table.TransformRows row %d: %w", index, nextErr)
				terminalErr = wrapped
				generator.retryCleanupStableError = fmt.Errorf("Table.TransformRows row %d: %w", index, stableSourceCause)
				return Value{}, false, terminalErr
			}
			if !ok {
				exhausted = true
				if err := closeIterator(); err != nil {
					terminalErr = fmt.Errorf("Table.TransformRows close: %w", err)
					return Value{}, false, terminalErr
				}
				return Value{}, false, nil
			}
			pendingRow = &row
		}
		// Next may successfully yield a row while canceling the consumer.
		// Attempt row-budget admission before checking cancellation: if both
		// fail, the host cancellation below takes precedence and the yielded
		// row remains pending for a fresh-context retry.
		if !pendingRowCharged {
			if err := callCtx.consumeRows(1); err != nil {
				// Cancellation may race with row-budget admission. Do not turn
				// that canceled demand into a terminal generator failure.
				if contextErr := callCtx.HostContext().Err(); contextErr != nil {
					return Value{}, false, contextErr
				}
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				pendingRow = nil
				terminalErr = errors.Join(fmt.Errorf("Table.TransformRows row %d budget: %w", index, err), closeIterator())
				return Value{}, false, terminalErr
			}
			pendingRowCharged = true
		}
		if !hasPendingResult {
			// A row transformation is a stateful decision point: the caller
			// commits its result into pendingResult immediately and only then
			// observes cancellation. Defer the post-callback cancellation check
			// so a completed transformation is not replayed on retry, the same
			// way List.Generate publishes its computed state.
			// Keep cancellation deferred through publication into pendingResult;
			// the callback may return a lazy row whose inner iterator has already
			// committed work that must not be replayed on the next ListItem.
			restoreCompletion := callCtx.deferPostCancellationForCallback()
			result, transformErr := invokeMFunctionWithBudgetedArg(transform, *pendingRow, callCtx, "Table.TransformRows")
			if transformErr != nil {
				restoreCompletion()
				// Host cancellation takes precedence over a simultaneous ordinary
				// callback error. Keep the pending row for a fresh-context retry.
				if contextErr := callCtx.HostContext().Err(); contextErr != nil {
					return Value{}, false, contextErr
				}
				wrapped := fmt.Errorf("Table.TransformRows row %d transformation: %w", index, transformErr)
				if isTransientEvaluationError(transformErr) {
					return Value{}, false, wrapped
				}
				pendingRow = nil
				pendingRowCharged = false
				terminalErr = errors.Join(wrapped, closeIterator())
				return Value{}, false, terminalErr
			}
			pendingResult = result
			hasPendingResult = true
			restoreCompletion()
		}
		// A callback may return a valid value while canceling its caller.
		// Retain the completed result so retry publishes it without invoking
		// user code twice.
		if err := callCtx.HostContext().Err(); err != nil { return Value{}, false, err }
		result := pendingResult
		pendingResult = Value{}
		hasPendingResult = false
		pendingRow = nil
		pendingRowCharged = false
		return result, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}
