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
	stats *TableExecutionStats
	closed bool
	closeErr error
	terminalErr error
}

func (it *windowTableIterator) finish(err error) error {
	if err != nil { it.terminalErr = err }
	closeErr := it.Close()
	if err != nil {
		if closeErr != nil { return errors.Join(err, fmt.Errorf("window iterator close: %w", closeErr)) }
		return err
	}
	return closeErr
}

func (it *windowTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, it.closeErr
	}
	if it.inner == nil { return Value{}, false, nil }
	if it.stats != nil { started := time.Now(); defer func() { it.stats.addOperatorElapsed("Window", time.Since(started)) }() }
	for it.skip > 0 {
		_, ok, err := it.inner.Next(context)
		if err != nil || !ok { return Value{}, false, it.finish(err) }
		if it.stats != nil { it.stats.addOperator("Window", TableOperatorStats{RowsIn: 1, RowsSkipped: 1}) }
		it.skip--
	}
	if it.limited && it.remaining == 0 {
		return Value{}, false, it.finish(nil)
	}
	row, ok, err := it.inner.Next(context)
	if err != nil || !ok { return Value{}, false, it.finish(err) }
	if it.stats != nil { it.stats.addOperator("Window", TableOperatorStats{RowsIn: 1, RowsOut: 1}) }
	if it.limited { it.remaining-- }
	return row, true, nil
}

func (it *windowTableIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	if it.inner != nil {
		it.closeErr = it.inner.Close()
		it.inner = nil
	}
	return it.closeErr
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
