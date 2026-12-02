package runtime

import "fmt"

// RemoveRows removes count rows beginning at the zero-based offset. A nil
// count is interpreted by the standard-library wrapper as one row. The
// operation is blocking and preserves the source schema.
func (t *Table) RemoveRows(context *EvaluationContext, offset, count int) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("Table.RemoveRows requires a table")
	}
	if offset < 0 {
		return nil, fmt.Errorf("Table.RemoveRows offset must be non-negative")
	}
	if count < 0 {
		return nil, fmt.Errorf("Table.RemoveRows count must be non-negative")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	source, err := t.Materialize(context, 0)
	if err != nil {
		return nil, err
	}
	if offset > len(source.rows) {
		offset = len(source.rows)
	}
	if count > len(source.rows)-offset {
		count = len(source.rows)-offset
	}
	rows := make([]Value, 0, len(source.rows)-count)
	rows = append(rows, source.rows[:offset]...)
	rows = append(rows, source.rows[offset+count:]...)
	if err := context.consumeRows(int64(len(rows))); err != nil {
		return nil, err
	}
	result, err := newTableWithContext(source.columns, rows, context)
	if err != nil {
		return nil, fmt.Errorf("Table.RemoveRows: %w", err)
	}
	result.planOperation = "RemoveRows"
	result.planDetails = fmt.Sprintf("offset=%d, removed=%d", offset, count)
	result.planSources = []*Table{t}
	return result, nil
}

func tableRemoveRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 2 && len(args) != 3 {
		return Value{}, fmt.Errorf("Table.RemoveRows expects 2 or 3 arguments")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, ErrTypeMismatch
	}
	offset, err := tableWindowCount(args[1], "Table.RemoveRows offset")
	if err != nil {
		return Value{}, err
	}
	count := 1
	if len(args) == 3 && args[2].Kind() != KindNull {
		count, err = tableWindowCount(args[2], "Table.RemoveRows count")
		if err != nil {
			return Value{}, err
		}
	}
	result, err := table.RemoveRows(context, offset, count)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}
