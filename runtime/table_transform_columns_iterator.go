package runtime

import (
	"errors"
	"fmt"
)

type transformColumnsTableIterator struct {
	inner            TableRowIterator
	operations       map[string]TableColumnTransform
	defaultTransform Value
	missingNames     []string

	index            int
	pendingRow       Value
	hasPendingRow    bool
	fields           []RecordField
	fieldsReady      bool
	fieldIndex       int
	pendingResult    Value
	hasPendingResult bool

	closed               bool
	closeErr             error
	terminalErr          error
	pendingChildErr      error
	closedResultErr      error
	workingSet                *tableWorkingSet
	workingSetReleaseErr      error
	pendingResultReservation  *retainedByteReservation
	pendingResultReleaseErr   error
}

func (it *transformColumnsTableIterator) Next(context *EvaluationContext) (result Value, resultOK bool, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, errors.Join(it.workingSetReleaseErr, it.pendingResultReleaseErr), &it.closedResultErr)
		return Value{}, false, err
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	// A previous call may have failed to refund its temporary working set.
	// Retry that exact owner before admitting another row or allocating a new one.
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			return Value{}, false, fmt.Errorf("%w: Table.TransformColumns row %d working set cleanup retry: %w", ErrTableWorkingSetCleanup, it.index, err)
		}
		it.workingSet = nil
		it.workingSetReleaseErr = nil
	}
	// A completed row can be waiting only for its temporary working-set
	// refund. Publish that exact result after the owner is successfully
	// released; do not rerun transforms or reconstruct the row.
	if it.hasPendingResult {
		if it.pendingResultReservation != nil {
			if err := it.pendingResultReservation.Transfer(context); err != nil {
				return Value{}, false, err
			}
			// The outer validating iterator accounts for the normalized row
			// when it publishes this result. Refund this smaller staging
			// reservation instead of detaching a duplicate output charge.
			if err := it.pendingResultReservation.Release(); err != nil {
				return Value{}, false, fmt.Errorf("Table.TransformColumns pending output record release: %w", err)
			}
			it.pendingResultReservation = nil
		}
		result := it.pendingResult
		it.pendingResult = Value{}
		it.hasPendingResult = false
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.fields = nil
		it.fieldsReady = false
		it.fieldIndex = 0
		it.index++
		return result, true, nil
	}

	if !it.hasPendingRow {
		row, ok, err := invokeTableIteratorNext(it.inner, context)
		if err != nil {
			// A cleanup-only EOF is not a failed transform operation. Preserve
			// the child owner for the caller's next explicit Close retry rather
			// than snapshotting this attempt-local marker in terminalErr.
			var cleanupOnlyErr joinCleanupOnlyError
			if errors.As(err, &cleanupOnlyErr) {
				return Value{}, false, err
			}
			// Match callback error handling: cancellation that races with an
			// ordinary source error must remain retryable, not close the pipeline.
			if contextErr := context.HostContext().Err(); contextErr != nil {
				return Value{}, false, contextErr
			}
			if isTransientTableIteratorError(err) {
				return Value{}, false, err
			}
			return Value{}, false, it.finish(err)
		}
		if !ok {
			return Value{}, false, it.Close()
		}
		it.pendingRow = row
		it.hasPendingRow = true
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}

	rowIndex := it.index
	workingSet := newTableWorkingSet(context)
	if err := workingSet.Reserve(64); err != nil {
		if contextErr := context.HostContext().Err(); contextErr != nil {
			return Value{}, false, contextErr
		}
		return Value{}, false, it.fail(context, fmt.Errorf("Table.TransformColumns row %d working set: %w", it.index, err))
	}
	it.workingSet = workingSet
	defer func() {
		// The owner may already have been released and cleared by Close during
		// this call; only refund the reservation we still own here.
		if it.workingSet != workingSet {
			return
		}
		if releaseErr := workingSet.Release(); releaseErr != nil {
			cleanupErr := fmt.Errorf("%w: Table.TransformColumns row %d working set cleanup: %w", ErrTableWorkingSetCleanup, rowIndex, releaseErr)
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
			if resultErr == nil {
				resultErr = cleanupErr
			} else {
				resultErr = errors.Join(resultErr, cleanupErr)
			}
			// Do not publish a row whose temporary working-set accounting
			// could not be reconciled. The reservation owner remains live so
			// callers can diagnose and retry cleanup through the owner.
			if resultOK {
				// The row itself is complete. Keep it as the pending result and
				// roll back the logical row index until its working-set owner is
				// refunded, so retry publishes it without repeating callbacks.
				it.pendingResult = result
				it.hasPendingResult = true
				it.index = rowIndex
			}
			result = Value{}
			resultOK = false
		} else {
			it.workingSet = nil
			it.workingSetReleaseErr = nil
		}
	}()

	if !it.fieldsReady {
		// Commit each successfully completed field thunk before observing
		// post-callback cancellation. If the final field cancels the caller,
		// the complete snapshot remains available for the next demand and no
		// already-materialized field is forced a second time.
		fields, err := it.pendingRow.fieldsWithContextCommitCallbackResults(context)
		if err != nil {
			if contextErr := context.HostContext().Err(); contextErr != nil {
				return Value{}, false, contextErr
			}
			wrapped := fmt.Errorf("Table.TransformColumns row %d fields: %w", it.index, err)
			if isTransientTableIteratorError(err) {
				return Value{}, false, wrapped
			}
			return Value{}, false, it.finish(wrapped)
		}
		for _, name := range it.missingNames {
			fields = append(fields, RecordField{Name: name, Value: NullValue()})
		}
		it.fields = fields
		it.fieldsReady = true
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}

	for it.fieldIndex < len(it.fields) {
		field := &it.fields[it.fieldIndex]
		operation, selected := it.operations[field.Name]
		transform := it.defaultTransform
		if selected {
			transform = operation.Function
		}
		if transform.Kind() == KindInvalid || transform.Kind() == KindNull {
			it.fieldIndex++
			continue
		}

		// Keep the completion deferral active through the iterator-state
		// commit, not merely through user callback return. The callback may
		// complete while cancellation is racing; its value and advanced field
		// cursor must become durable together before cancellation is observed.
		restoreCompletion := context.deferPostCancellationForCallback()
		value, err := invokeMFunctionWithScopedBudgetedArg(transform, field.Value, context, "Table.TransformColumns")
		if err != nil {
			restoreCompletion()
			// Cancellation wins over a simultaneous ordinary callback error.
			// Keep this cell uncommitted so a fresh-context retry can decide it.
			if contextErr := context.HostContext().Err(); contextErr != nil {
				return Value{}, false, contextErr
			}
			wrapped := fmt.Errorf("Table.TransformColumns row %d column %q: %w", it.index, field.Name, err)
			if isTransientTableIteratorError(err) {
				return Value{}, false, wrapped
			}
			return Value{}, false, it.finish(wrapped)
		}
		field.Value = value
		it.fieldIndex++
		restoreCompletion()
		if err := context.HostContext().Err(); err != nil {
			// The source row has already crossed its validating boundary and
			// remains the transform's retry checkpoint. Its schema lookup
			// index is only a transient cache: refund it in the canceled
			// context so that only the normalized source row remains charged.
			if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
				return Value{}, false, errors.Join(err, cacheErr)
			}
			return Value{}, false, err
		}
	}

	// MissingField.UseNull creates a real input cell, not an omitted
	// optional field. Validate its transformed output against the declared
	// operation type here: the table normalizer intentionally accepts the
	// canonical null sentinel used for absent optional fields, but that
	// exception must not make an explicitly produced null satisfy a
	// non-nullable output annotation.
	for _, name := range it.missingNames {
		operation, ok := it.operations[name]
		if !ok || operation.Type == nil {
			continue
		}
		for _, field := range it.fields {
			if field.Name != name {
				continue
			}
			matches, typeErr := valueMatchesType(field.Value, *operation.Type, context)
			if typeErr != nil {
				if contextErr := context.HostContext().Err(); contextErr != nil {
					return Value{}, false, contextErr
				}
				if isTransientTableIteratorError(typeErr) {
					return Value{}, false, typeErr
				}
				return Value{}, false, it.finish(fmt.Errorf("Table.TransformColumns row %d column %q output validation: %w", it.index, name, typeErr))
			}
			if !matches {
				return Value{}, false, it.finish(fmt.Errorf("Table.TransformColumns row %d column %q: value does not conform to %s: %w", it.index, name, operation.Type.String(), ErrTypeMismatch))
			}
			break
		}
	}

	if !it.hasPendingResult {
		// RecordValue retains both the field slice and its name index. Keep
		// that allocation distinct from the later normalized table-row
		// reservation, and transfer it with a pending result if publication
		// is interrupted by cancellation.
		const recordValueBaseBytes int64 = 232
		const recordFieldBytes int64 = 24
		if int64(len(it.fields)) > (int64(^uint64(0)>>1)-recordValueBaseBytes)/recordFieldBytes {
			return Value{}, false, fmt.Errorf("Table.TransformColumns row %d output record size overflow", it.index)
		}
		outputBytes := recordValueBaseBytes + int64(len(it.fields))*recordFieldBytes
		reservation := newRetainedByteReservation(context)
		if err := reservation.Reserve(outputBytes); err != nil {
			if contextErr := context.HostContext().Err(); contextErr != nil {
				return Value{}, false, contextErr
			}
			return Value{}, false, err
		}
		result, err := RecordValue(it.fields...)
		if err != nil {
			if releaseErr := reservation.Release(); releaseErr != nil {
				err = errors.Join(err, releaseErr)
			}
			if contextErr := context.HostContext().Err(); contextErr != nil {
				return Value{}, false, contextErr
			}
			return Value{}, false, it.finish(err)
		}
		it.pendingResult = result
		it.hasPendingResult = true
		it.pendingResultReservation = reservation
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}

	if it.pendingResultReservation != nil {
		if err := it.pendingResultReservation.Transfer(context); err != nil {
			return Value{}, false, err
		}
		// The enclosing validating iterator will reserve the published row.
		// Release the temporary record-staging charge before handing it off.
		if err := it.pendingResultReservation.Release(); err != nil {
			return Value{}, false, fmt.Errorf("Table.TransformColumns output record release: %w", err)
		}
		it.pendingResultReservation = nil
	}
	result = it.pendingResult
	it.pendingResult = Value{}
	it.hasPendingResult = false
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.fields = nil
	it.fieldsReady = false
	it.fieldIndex = 0
	it.index++
	return result, true, nil
}

func (it *transformColumnsTableIterator) fail(context *EvaluationContext, err error) error {
	if context != nil && context.HostContext().Err() != nil {
		return context.HostContext().Err()
	}
	if isTransientTableIteratorError(err) {
		return err
	}
	return it.finish(err)
}

func (it *transformColumnsTableIterator) finish(err error) error {
	// Keep the source's stable read cause separate from the child Close
	// aggregate. Close may detach the child immediately, so capture the
	// innermost terminal cause before that ownership edge disappears.
	it.terminalErr = tableIteratorStableTerminalError(it.inner)
	if it.terminalErr == nil {
		it.terminalErr = err
	}
	return it.Close()
}

func (it *transformColumnsTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.workingSet != nil || it.pendingResultReservation != nil
}

func (it *transformColumnsTableIterator) Close() error {
	// Once terminal propagation has closed and detached the child, there is
	// no remaining cleanup owner to retry. Replay the exact first diagnostic
	// instead of rebuilding an equivalent aggregate with a different error
	// identity on every explicit Close.
	if it.closed && it.closedResultErr != nil && it.inner == nil &&
		it.workingSet == nil && it.pendingResultReservation == nil {
		return it.closedResultErr
	}
	if !it.closed {
		it.closed = true
		it.pendingRow = Value{}
		it.hasPendingRow = false
		it.fields = nil
		it.fieldsReady = false
		it.fieldIndex = 0
		it.pendingResult = Value{}
		it.hasPendingResult = false
		it.operations = nil
		it.defaultTransform = Value{}
		it.missingNames = nil
	}
	if it.pendingResultReservation != nil {
		if err := it.pendingResultReservation.Release(); err != nil {
			it.pendingResultReleaseErr = fmt.Errorf("Table.TransformColumns pending output record release: %w", err)
		} else {
			it.pendingResultReservation = nil
			it.pendingResultReleaseErr = nil
		}
	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			it.workingSetReleaseErr = appendTableIteratorCloseError(
				it.workingSetReleaseErr,
				fmt.Errorf("%w: Table.TransformColumns working set close cleanup: %w", ErrTableWorkingSetCleanup, err),
			)
		} else {
			it.workingSet = nil
			it.workingSetReleaseErr = nil
		}
	}
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, it.pendingChildErr, errors.Join(it.workingSetReleaseErr, it.pendingResultReleaseErr))
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}
