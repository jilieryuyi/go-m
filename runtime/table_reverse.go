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
	pendingSourceRow Value
	hasPendingSourceRow bool
	pendingSourceRowOwned bool
	pendingSourceRowReleaseErr error
}


func tableIteratorKnownExhausted(iterator TableRowIterator) bool {
	switch current := iterator.(type) {
	case *sliceTableIterator:
		return len(current.rows) == 0
	case *validatingTableIterator:
		if current.closed || current.terminalErr != nil || current.closeErr != nil ||
			current.pendingChildErr != nil || current.skipChildCloseOnce ||
			current.hasPendingRow || current.pendingRowNormalized {
			return false
		}
		return tableIteratorKnownExhausted(current.inner)
	case *transformTableIterator:
		if current.closed || current.terminalErr != nil || current.closeErr != nil ||
			current.pendingChildErr != nil || current.hasPendingRow ||
			current.hasPendingResult || current.pendingSourceRowOwned {
			return false
		}
		return tableIteratorKnownExhausted(current.inner)
	default:
		return false
	}
}

func (it *reverseRowsTableIterator) load(context *EvaluationContext) error {
	if it.loaded { return it.terminalErr }
	if context == nil { context = NewEvaluationContext() }
	if it.reservation == nil { it.reservation = newRetainedByteReservation(context) }
	if err := it.reservation.Transfer(context); err != nil { return err }
	for {
		// Read first, then refund the source iterator's temporary row and
		// schema-index charges before admitting the reverse buffer slot. This
		// leaves enough room for a fresh-context retry at an exact row budget.
		// If slot admission fails, keep the row pending without its source
		// reservation; the reverse slot reservation will own it on retry.
		if !it.hasPendingSourceRow {
			row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
			if err != nil {
				if isTransientEvaluationError(err) {
					if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
						return errors.Join(err, cacheErr)
					}
					return err
				}
				it.terminalErr = err
				break
			}
			if !ok { break }
			it.pendingSourceRow = row
			it.hasPendingSourceRow = true
			it.pendingSourceRowOwned = true
		}
		if it.pendingSourceRowOwned {
			if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
				it.pendingSourceRowReleaseErr = fmt.Errorf("Table.ReverseRows source row reservation release: %w", err)
				return it.pendingSourceRowReleaseErr
			}
			it.pendingSourceRowOwned = false
			it.pendingSourceRowReleaseErr = nil
		}
		if cacheErr := releaseTableIteratorTransientCaches(it.inner); cacheErr != nil {
			return cacheErr
		}
		if err := it.reservation.Reserve(distinctFallbackEntryBytes); err != nil {
			return err
		}
		it.rows = append(it.rows, it.pendingSourceRow)
		it.pendingSourceRow = Value{}
		it.hasPendingSourceRow = false
		// A materialized slice source clears its row slice when it returns
		// the final row. Avoid a second Next solely to discover EOF: that
		// would rebuild a schema cache after the reverse buffer has consumed
		// the entire byte budget.
		if tableIteratorKnownExhausted(it.inner) {
			if it.inner != nil {
				if closeErr := it.inner.Close(); closeErr != nil {
					it.terminalErr = closeErr
					break
				}
				it.inner = nil
			}
			break
		}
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

func (it *reverseRowsTableIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || it.reservation != nil || it.pendingSourceRowOwned || len(it.rows) > 0
}

func (it *reverseRowsTableIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.rows = nil
		it.pendingSourceRow = Value{}
		it.hasPendingSourceRow = false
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
