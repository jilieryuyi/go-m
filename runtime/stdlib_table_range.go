package runtime

import "fmt"

// alternateRowsTableIterator streams the repeating take/skip pattern used by
// Table.AlternateRows. The iterator retains only counters and its source.
type alternateRowsTableIterator struct {
	inner TableRowIterator
	skip int
	take int
	repeatSkip int
	closed bool
	closeErr error
	terminalErr error
}

func (it *alternateRowsTableIterator) finish(err error) error {
	if err != nil { it.terminalErr = err }
	closeErr := it.Close()
	if err != nil && closeErr != nil { return fmt.Errorf("%w; Table.AlternateRows close: %v", err, closeErr) }
	if err != nil { return err }
	return closeErr
}

func (it *alternateRowsTableIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, it.closeErr
	}
	for {
		if it.skip > 0 {
			_, ok, err := it.inner.Next(ctx)
			if err != nil {
				if isTransientEvaluationError(err) { return Value{}, false, err }
				return Value{}, false, it.finish(err)
			}
			if !ok { return Value{}, false, it.finish(nil) }
			it.skip--
			continue
		}
		row, ok, err := it.inner.Next(ctx)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok { return Value{}, false, it.finish(nil) }
		it.take--
		if it.take == 0 {
			it.skip = it.repeatSkip
			it.take = -1
		}
		if it.take == -1 {
			// The current row belongs to the selected block. Re-arm the
			// next block only after returning this row.
			it.take = -2
		} else if it.take == -2 {
			it.take = 0
		}
		return row, true, nil
	}
}

func (it *alternateRowsTableIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	if it.inner != nil {
		it.closeErr = it.inner.Close()
		it.inner = nil
	}
	return it.closeErr
}

// RangeRowsLazy exposes a bounded row range without materializing its source.
// A negative count means all rows from offset onward.
func (t *Table) RangeRowsLazy(offset, count int) (*Table, error) {
	if count < -1 { return nil, fmt.Errorf("table range count must be -1 or non-negative") }
	return t.SliceRowsLazy(offset, count)
}

// AlternateRowsLazy selects count rows, skips repeatInterval rows, and repeats
// that pattern after skipping the initial offset. Source traversal is lazy.
func (t *Table) AlternateRowsLazy(offset, count, repeatInterval int) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if offset < 0 || count < 1 || repeatInterval < 0 {
		return nil, fmt.Errorf("Table.AlternateRows requires offset >= 0, count > 0 and repeatInterval >= 0")
	}
	source := t
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &alternateRowsTableIterator{inner: inner, skip: offset, take: count, repeatSkip: repeatInterval}, nil
	})
	if err != nil { return nil, err }
	result.planOperation = "AlternateRows"
	result.planDetails = fmt.Sprintf("offset=%d, count=%d, repeatInterval=%d", offset, count, repeatInterval)
	result.planSources = []*Table{source}
	return result, nil
}
