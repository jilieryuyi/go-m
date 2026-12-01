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
}

func (s *tableColumnListState) close() error {
	if s.closed || s.iterator == nil {
		s.closed = true
		return nil
	}
	s.closed = true
	err := s.iterator.Close()
	s.iterator = nil
	return err
}

func (s *tableColumnListState) next(context *EvaluationContext, requested int64) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if requested != s.index {
		return Value{}, false, fmt.Errorf("Table.Column list cursor mismatch: requested %d, current %d", requested, s.index)
	}
	if s.closed {
		return Value{}, false, nil
	}
	if s.iterator == nil {
		iterator, err := s.table.Iterate()
		if err != nil {
			return Value{}, false, err
		}
		s.iterator = iterator
	}
	row, ok, err := s.iterator.Next(context)
	if err != nil {
		return Value{}, false, errors.Join(err, s.close())
	}
	if !ok {
		if closeErr := s.close(); closeErr != nil {
			return Value{}, false, closeErr
		}
		return Value{}, false, nil
	}
	value, found, err := row.FieldWithContext(s.column, context)
	if err != nil {
		return Value{}, false, errors.Join(err, s.close())
	}
	if !found {
		return Value{}, false, errors.Join(fmt.Errorf("Table.Column row %d is missing column %q", s.index, s.column), s.close())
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
