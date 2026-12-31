package runtime

import (
	"errors"
	"fmt"
)

// tableColumnListState adapts a table column to a lazy, memoized M list.
// Only requested rows are read; iterator failures and close failures are
// surfaced at the list item that reaches the failing boundary.
type tableColumnListState struct {
	table *Table
	column string
	iterator TableRowIterator
	index int64
	closed bool
	terminalErr error
}

func (s *tableColumnListState) closeIterator() error {
	if s.iterator == nil {
		return nil
	}
	err := invokeTableIteratorClose(s.iterator)
	if err != nil {
		pending, stateErr := retainTableIteratorAfterCloseFailure(s.iterator, err)
		if pending {
			// Keep ownership attached so a later list read can retry cleanup.
			return joinTableIteratorCloseErrors(err, stateErr)
		}
		err = joinTableIteratorCloseErrors(err, stateErr)
	}
	s.iterator = nil
	return err
}

func (s *tableColumnListState) fail(err error) error {
	closeErr := s.closeIterator()
	if closeErr != nil {
		err = errors.Join(err, closeErr)
		// If the child remains attached, its Close reported pending cleanup.
		// Do not resume Next on an iterator that is still being torn down.
		// The terminal read path will retry Close without reopening the source.
		if s.iterator != nil {
			s.closed = true
			s.terminalErr = err
			return err
		}
	}
	if closeErr == nil && isTransientEvaluationError(err) {
		// The cached list prefix is still valid. A later consumer context can
		// reopen the repeatable table and replay that prefix before continuing.
		return err
	}
	s.closed = true
	s.terminalErr = err
	return err
}

func (s *tableColumnListState) next(context *EvaluationContext, requested int64) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// A terminal adapter performs no more work. Preserve its stable terminal
	// result even when a later caller supplies a canceled context; this also
	// matches recordsTableIterator's closed-before-context ordering.
	if s.closed {
		// A terminal list read never reopens or advances the table. It may,
		// however, retry a child Close that previously reported pending cleanup.
		cleanupErr := s.closeIterator()
		if s.terminalErr != nil || cleanupErr != nil {
			return Value{}, false, joinTableIteratorCloseErrors(s.terminalErr, cleanupErr)
		}
		return Value{}, false, nil
	}
	// Do not open a table iterator for a consumer that is already canceled.
	// Cancellation remains local to this read and leaves a live adapter ready
	// for a later retry.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if requested != s.index {
		return Value{}, false, fmt.Errorf("Table.Column list cursor mismatch: requested %d, current %d", requested, s.index)
	}
	if s.iterator == nil {
		iterator, err := s.table.Iterate()
		if err != nil {
			return Value{}, false, s.fail(err)
		}
		s.iterator = iterator
		// The list generator caches already-returned values. Recreate the
		// source cursor and skip that prefix when recovering from a transient
		// context/budget failure.
		for replayed := int64(0); replayed < s.index; replayed++ {
			_, ok, replayErr := invokeTableIteratorNextOwned(s.iterator, context)
			if replayErr != nil {
				return Value{}, false, s.fail(replayErr)
			}
			if !ok {
				return Value{}, false, s.fail(fmt.Errorf("Table.Column source ended while replaying cached row %d", replayed))
			}
			if releaseErr := releaseOwnedTableIteratorRow(s.iterator); releaseErr != nil {
				return Value{}, false, s.fail(fmt.Errorf("Table.Column replay row %d release: %w", replayed, releaseErr))
			}
		}
	}
	row, ok, err := invokeTableIteratorNextOwned(s.iterator, context)
	if err != nil {
		return Value{}, false, s.fail(err)
	}
	if !ok {
		closeErr := s.closeIterator()
		s.closed = true
		if closeErr != nil {
			s.terminalErr = closeErr
			return Value{}, false, closeErr
		}
		return Value{}, false, nil
	}
	value, found, err := row.FieldWithContext(s.column, context)
	if err != nil {
		return Value{}, false, s.fail(err)
	}
	if !found {
		return Value{}, false, s.fail(fmt.Errorf("Table.Column row %d is missing column %q", s.index, s.column))
	}
	if err := releaseOwnedTableIteratorRow(s.iterator); err != nil {
		return Value{}, false, s.fail(fmt.Errorf("Table.Column row %d release: %w", s.index, err))
	}
	s.index++
	return value, true, nil
}

// ColumnValues returns a lazy, repeatable M list containing one column's
// values in source order. Constructing the list does not open or consume the
// table iterator.
func (t *Table) ColumnValues(column string) (Value, error) {
	if t == nil {
		return Value{}, fmt.Errorf("nil table")
	}
	if column == "" {
		return Value{}, fmt.Errorf("Table.Column column name must not be empty")
	}
	if tableColumnIndex(t.columns, column) < 0 {
		return Value{}, fmt.Errorf("Table.Column: unknown column %q", column)
	}
	state := &tableColumnListState{table: t, column: column}
	return Value{kind: KindList, listGenerator: &listGeneratorData{next: state.next}}, nil
}
