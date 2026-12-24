package runtime

import (
	"errors"
	"fmt"
)

// ReverseRows returns a table with rows in reverse source order. The Go API
// remains eager for compatibility; M's standard-library wrapper uses the
// lazy variant so source consumption is deferred until the result is read.
func (t *Table) ReverseRows(context *EvaluationContext) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("Table.ReverseRows requires a table") }
	if context == nil { context = NewEvaluationContext() }
	lazy, err := t.ReverseRowsLazyWithContext(context)
	if err != nil { return nil, err }
	result, err := lazy.Materialize(context, 0)
	if err != nil { return nil, err }
	result.planOperation = "ReverseRows"
	result.planDetails = "blocking; reverses source row order"
	result.planSources = []*Table{t}
	return result, nil
}

type reverseRowsTableIterator struct {
	inner TableRowIterator
	rows []Value
	loaded bool
	emit int
	closed bool
	closeErr error
	terminalErr error
	reservation *retainedByteReservation
	pendingSourceRowOwned bool
	pendingSourceRowReleaseErr error
}

func (it *reverseRowsTableIterator) load(context *EvaluationContext) error {
	if it.loaded { return it.terminalErr }
	if context == nil { context = NewEvaluationContext() }
	if it.reservation == nil { it.reservation = newRetainedByteReservation(context) }
	if err := it.reservation.Transfer(context); err != nil { return err }
	for {
		// A source row has already moved into the reverse buffer. Retry its
		// upstream reservation refund before asking the source for another row.
		if it.pendingSourceRowOwned {
			if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
				it.pendingSourceRowReleaseErr = fmt.Errorf("Table.ReverseRows source row reservation release: %w", err)
				return it.pendingSourceRowReleaseErr
			}
			it.pendingSourceRowOwned = false
			it.pendingSourceRowReleaseErr = nil
		}
		// Admit the next retained slot before advancing the source. If the
		// budget rejects this slot, the source row remains unread and the
		// context retains charges for only the rows already buffered.
		if err := it.reservation.Reserve(distinctFallbackEntryBytes); err != nil {
			if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
				return errors.Join(err, cacheErr)
			}
			return err
		}
		row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
		if err != nil {
			if refundErr := it.reservation.ReleaseBytes(distinctFallbackEntryBytes); refundErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: Table.ReverseRows tentative row reservation release: %w", ErrTableRetainedResourceCleanup, refundErr))
			}
			if isTransientEvaluationError(err) || errors.Is(err, ErrTableRetainedResourceCleanup) {
				if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
					return errors.Join(err, cacheErr)
				}
				return err
			}
			it.terminalErr = err
			break
		}
		if !ok {
			if err := it.reservation.ReleaseBytes(distinctFallbackEntryBytes); err != nil {
				return fmt.Errorf("%w: Table.ReverseRows EOF reservation release: %w", ErrTableRetainedResourceCleanup, err)
			}
			break
		}
		it.rows = append(it.rows, row)
		it.pendingSourceRowOwned = true
	}
	if it.inner != nil {
		closeErr := it.inner.Close()
		it.inner = nil
		if it.terminalErr != nil && closeErr != nil {
			it.terminalErr = errors.Join(it.terminalErr, fmt.Errorf("Table.ReverseRows source close: %w", closeErr))
		} else if it.terminalErr == nil { it.terminalErr = closeErr }
	}
	it.loaded = true
	if it.terminalErr != nil { it.rows = nil }
	return it.terminalErr
}

func (it *reverseRowsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, it.closeErr
	}
	if err := it.load(context); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	if it.emit >= len(it.rows) { return Value{}, false, it.finish(nil) }
	index := len(it.rows)-1-it.emit
	row := it.rows[index]
	it.emit++
	return row, true, nil
}

func (it *reverseRowsTableIterator) finish(err error) error {
	if err != nil { it.terminalErr = err }
	it.closeErr = it.Close()
	if err != nil && it.closeErr != nil { return errors.Join(err, fmt.Errorf("Table.ReverseRows iterator close: %w", it.closeErr)) }
	if err != nil { return err }
	return it.closeErr
}

func (it *reverseRowsTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.rows = nil
	}
	if it.reservation != nil {
		if err := it.reservation.Release(); err != nil {
			it.closeErr = appendTableIteratorCloseError(it.closeErr, fmt.Errorf("Table.ReverseRows retained rows release: %w", err))
		} else {
			it.reservation = nil
		}
	}
	if it.inner != nil {
		if it.pendingSourceRowOwned {
			if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
				it.closeErr = appendTableIteratorCloseError(it.closeErr, fmt.Errorf("Table.ReverseRows source row reservation release: %w", err))
			} else {
				it.pendingSourceRowOwned = false
			}
		}
		childErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
		if childErr != nil {
			it.closeErr = appendTableIteratorCloseError(it.closeErr, childErr)
		}
		if it.inner == nil {
			it.pendingSourceRowOwned = false
		}
	}
	return it.closeErr
}

// ReverseRowsLazy defers its blocking source scan until the first Next call.
// It retains rows across transient failures and emits them in reverse order.
func (t *Table) ReverseRowsLazy() (*Table, error) {
	return t.ReverseRowsLazyWithContext(NewEvaluationContext())
}

// ReverseRowsLazyWithContext budgets the detached input schema and retained
// output schema while keeping ReverseRowsLazy source-compatible.
func (t *Table) ReverseRowsLazyWithContext(context *EvaluationContext) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("Table.ReverseRows requires a table") }
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return nil, err }
	staging := newRetainedByteReservation(context)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, t.columns, "Table.ReverseRows input schema snapshot"); err != nil { return nil, err }
	columns := t.Columns()
	if err := context.HostContext().Err(); err != nil { return nil, err }
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.ReverseRows"); err != nil { return nil, err }
	source := t
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &reverseRowsTableIterator{inner: inner}, nil
	})
	if err != nil { return nil, err }
	result.planOperation = "ReverseRows"
	result.planDetails = "blocking; deferred source scan; reverse output"
	result.planSources = []*Table{source}
	return result, nil
}

func tableReverseRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 1 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.ReverseRows: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	result, err := table.ReverseRowsLazyWithContext(context)
	if err != nil { return Value{}, err }
	return TableValue(result), nil
}
