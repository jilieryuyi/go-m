package runtime

import (
	"errors"
	"fmt"
)

// RemoveRows removes count rows beginning at the zero-based offset. The Go
// API remains eager for compatibility; M's standard-library wrapper uses the
// lazy variant below.
func (t *Table) RemoveRows(context *EvaluationContext, offset, count int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("Table.RemoveRows requires a table") }
	if offset < 0 { return nil, fmt.Errorf("Table.RemoveRows offset must be non-negative") }
	if count < 0 { return nil, fmt.Errorf("Table.RemoveRows count must be non-negative") }
	if context == nil { context = NewEvaluationContext() }
	baseVersion := t.Version()
	sourceSnapshot, err := t.Materialize(context, 0)
	if err != nil { return nil, err }
	start := offset
	if start > len(sourceSnapshot.rows) { start = len(sourceSnapshot.rows) }
	end := start
	if count > len(sourceSnapshot.rows)-start { end = len(sourceSnapshot.rows) } else { end = start + count }
	removedRows := append([]Value(nil), sourceSnapshot.rows[start:end]...)
	resultRows := make([]Value, 0, len(sourceSnapshot.rows)-len(removedRows))
	resultRows = append(resultRows, sourceSnapshot.rows[:start]...)
	resultRows = append(resultRows, sourceSnapshot.rows[end:]...)
	result, err := newTableWithContext(sourceSnapshot.columns, resultRows, context)
	if err != nil { return nil, fmt.Errorf("Table.RemoveRows: %w", err) }
	result.columnLineage = cloneColumnLineage(sourceSnapshot.columnLineage)
	result.planOperation = "RemoveRows"
	result.planDetails = fmt.Sprintf("offset=%d, count=%d", offset, count)
	result.planSources = []*Table{t}
	result.setChangeSet(baseVersion, "RemoveRows", nil, removedRows)
	return result, nil
}

type removeRowsTableIterator struct {
	inner TableRowIterator
	offset int
	count int
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
	pendingRow Value
	hasPendingRow bool
}

func (it *removeRowsTableIterator) finish(err error) error {
	if err != nil { it.terminalErr = err }
	closeErr := it.Close()
	if err != nil && closeErr != nil { return errors.Join(err, fmt.Errorf("Table.RemoveRows source close: %w", closeErr)) }
	if err != nil { return err }
	return closeErr
}

func (it *removeRowsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed {
		return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.pendingChildErr)
	}
	// A row may be consumed by the source immediately before the host context
	// is cancelled. Keep prefix rows pending until they can be published.
	if err := context.HostContext().Err(); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	if it.hasPendingRow {
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		row := it.pendingRow
		it.pendingRow = Value{}
		it.hasPendingRow = false
		return row, true, nil
	}
	// Rows before offset belong to the result, not to the removal window.
	if it.offset > 0 {
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		row, ok, err := it.inner.Next(context)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok { return Value{}, false, it.finish(nil) }
		it.offset--
		it.pendingRow = row
		it.hasPendingRow = true
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		it.pendingRow = Value{}
		it.hasPendingRow = false
		return row, true, nil
	}
	for it.count > 0 {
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
		// The row is consumed even if cancellation is raised by the source
		// after returning it, so commit the removal counter before checking.
		it.count--
		if err := context.HostContext().Err(); err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
	}
	if err := context.HostContext().Err(); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	row, ok, err := it.inner.Next(context)
	if err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	if !ok { return Value{}, false, it.finish(nil) }
	if err := context.HostContext().Err(); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		it.pendingRow = row
		it.hasPendingRow = true
		return Value{}, false, err
	}
	return row, true, nil
}

func (it *removeRowsTableIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil
}

func (it *removeRowsTableIterator) Close() error {
	it.closed = true
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	return joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
}

// RemoveRowsLazy returns a repeatable pipeline that preserves the prefix
// before offset, discards count rows, and streams the remaining rows.
func (t *Table) RemoveRowsLazy(offset, count int) (*Table, error) {
	return t.RemoveRowsLazyWithContext(NewEvaluationContext(), offset, count)
}

// RemoveRowsLazyWithContext accounts for the detached input schema and the
// retained output schema while preserving the context-free legacy API.
func (t *Table) RemoveRowsLazyWithContext(context *EvaluationContext, offset, count int) (resultTable *Table, resultErr error) {
	if t == nil { return nil, fmt.Errorf("Table.RemoveRows requires a table") }
	if offset < 0 { return nil, fmt.Errorf("Table.RemoveRows offset must be non-negative") }
	if count < 0 { return nil, fmt.Errorf("Table.RemoveRows count must be non-negative") }
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return nil, err }
	staging := newRetainedByteReservation(context)
	defer releaseReservationAndInvalidate(staging, "Table.RemoveRows staging cleanup", &resultErr, func() { resultTable = nil })
	if err := reserveTableColumnsSchema(staging, t.columns, "Table.RemoveRows input schema snapshot"); err != nil { return nil, err }
	columns := t.Columns()
	if err := context.HostContext().Err(); err != nil { return nil, err }
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.RemoveRows"); err != nil { return nil, err }
	source := t
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		if offset == 0 && count == 0 { return source.Iterate() }
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &removeRowsTableIterator{inner: inner, offset: offset, count: count}, nil
	})
	if err != nil { return nil, err }
	result.planOperation = "RemoveRows"
	result.planDetails = fmt.Sprintf("offset=%d, count=%d", offset, count)
	result.planSources = []*Table{source}
	return result, nil
}

func tableRemoveRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 2 && len(args) != 3 { return Value{}, fmt.Errorf("Table.RemoveRows expects 2 or 3 arguments") }
	if args[0].Kind() != KindTable || args[0].table == nil { return Value{}, ErrTypeMismatch }
	table := args[0].table
	offset, err := tableWindowCount(args[1], "Table.RemoveRows offset")
	if err != nil { return Value{}, err }
	count := 1
	if len(args) == 3 && args[2].Kind() != KindNull {
		count, err = tableWindowCount(args[2], "Table.RemoveRows count")
		if err != nil { return Value{}, err }
	}
	result, err := table.RemoveRowsLazyWithContext(context, offset, count)
	if err != nil { return Value{}, err }
	return tableValueOwned(result), nil
}
