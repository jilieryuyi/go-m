package runtime

import (
	"errors"
	"fmt"
)

// removeLastNTableIterator delays each row by N positions. Once the queue is
// full, reading one new source row releases exactly the oldest queued row.
// The final N rows are discarded at EOF. Memory use is bounded by N rows.
type removeLastNTableIterator struct {
	inner TableRowIterator
	count int
	rows []Value
	cursor int
	ready int
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
}

func (it *removeLastNTableIterator) finish(err error) error {
	if err != nil { it.terminalErr = err }
	closeErr := it.Close()
	if err != nil && closeErr != nil {
		return errors.Join(err, fmt.Errorf("Table.RemoveLastN source close: %w", closeErr))
	}
	if err != nil { return err }
	return closeErr
}

func (it *removeLastNTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, errors.Join(it.closeErr, it.pendingChildErr)
	}
	for {
		row, ok, err := it.inner.Next(context)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok {
			return Value{}, false, it.finish(nil)
		}
		if it.count == 0 { return row, true, nil }
		if it.ready < it.count {
			it.rows = append(it.rows, row)
			it.ready++
			continue
		}
		released := it.rows[it.cursor]
		it.rows[it.cursor] = row
		it.cursor++
		if it.cursor == it.count { it.cursor = 0 }
		return released, true, nil
	}
}

func (it *removeLastNTableIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || len(it.rows) > 0
}

func (it *removeLastNTableIterator) Close() error {
	it.closed = true
	it.rows = nil
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	return joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
}

// RemoveLastNRows preserves the eager Go API style used by the other
// row-window methods. M's standard library uses RemoveLastNRowsLazy directly.
func (t *Table) RemoveLastNRows(context *EvaluationContext, count int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	lazy, err := t.RemoveLastNRowsLazy(count)
	if err != nil { return nil, err }
	if context == nil { context = NewEvaluationContext() }
	result, err := lazy.Materialize(context, 0)
	if err != nil { return nil, err }
	result.planOperation = "RemoveLastN"
	result.planDetails = fmt.Sprintf("count=%d; bounded look-behind buffer", count)
	result.planSources = []*Table{t}
	return result, nil
}

// RemoveLastNRowsLazy returns all rows except the final count rows. It is
// streaming with a bounded look-behind buffer and preserves source order.
func (t *Table) RemoveLastNRowsLazy(count int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if count < 0 { return nil, fmt.Errorf("table row count must not be negative") }
	source := t
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		if count == 0 {
			inner, openErr := source.Iterate()
			if openErr != nil { return nil, openErr }
			return &removeLastNTableIterator{inner: inner}, nil
		}
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &removeLastNTableIterator{inner: inner, count: count}, nil
	})
	if err != nil { return nil, err }
	result.planOperation = "RemoveLastN"
	result.planDetails = fmt.Sprintf("count=%d; bounded look-behind buffer", count)
	result.planSources = []*Table{source}
	return result, nil
}

// RemoveFirstNRows is the eager Go API counterpart to RemoveFirstNRowsLazy.
func (t *Table) RemoveFirstNRows(context *EvaluationContext, count int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	lazy, err := t.RemoveFirstNRowsLazy(count)
	if err != nil { return nil, err }
	if context == nil { context = NewEvaluationContext() }
	result, err := lazy.Materialize(context, 0)
	if err != nil { return nil, err }
	result.planOperation = "RemoveFirstN"
	result.planDetails = fmt.Sprintf("count=%d", count)
	result.planSources = []*Table{t}
	return result, nil
}

// RemoveFirstNRowsLazy is equivalent to skipping count leading rows.
func (t *Table) RemoveFirstNRowsLazy(count int) (*Table, error) {
	return t.SkipRowsLazy(count)
}
