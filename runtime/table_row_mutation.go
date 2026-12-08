package runtime

import "fmt"

// InsertRows inserts record rows at a zero-based position. The operation is
// blocking because the result is materialized; all inserted records are
// validated against the existing schema and the caller's evaluation budget.
func (t *Table) InsertRows(context *EvaluationContext, offset int, rows []Value) (*Table, error) {
	return t.replaceRows(context, offset, 0, rows, "InsertRows")
}

// ReplaceRows replaces up to count rows beginning at offset with record rows.
// A count extending beyond the source end replaces the remaining source rows.
func (t *Table) ReplaceRows(context *EvaluationContext, offset, count int, rows []Value) (*Table, error) {
	return t.replaceRows(context, offset, count, rows, "ReplaceRows")
}

func (t *Table) replaceRows(context *EvaluationContext, offset, count int, inserted []Value, operation string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("Table.%s requires a table", operation)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	baseVersion := t.Version()
	if offset < 0 || offset > int(^uint(0)>>1)-len(inserted) {
		return nil, fmt.Errorf("Table.%s offset is out of range", operation)
	}
	if count < 0 {
		return nil, fmt.Errorf("Table.%s count must be non-negative", operation)
	}
	if operation == "InsertRows" {
		count = 0
	}
	source, err := t.Materialize(context, 0)
	if err != nil {
		return nil, err
	}
	if offset > len(source.rows) {
		return nil, fmt.Errorf("Table.%s offset %d exceeds row count %d", operation, offset, len(source.rows))
	}
	if count > len(source.rows)-offset {
		count = len(source.rows)-offset
	}
	if len(inserted) > int(^uint(0)>>1)-(len(source.rows)-count) {
		return nil, fmt.Errorf("Table.%s result is too large", operation)
	}
	removedRows := append([]Value(nil), source.rows[offset:offset+count]...)
	resultRows := make([]Value, 0, len(source.rows)-count+len(inserted))
	resultRows = append(resultRows, source.rows[:offset]...)
	resultRows = append(resultRows, inserted...)
	resultRows = append(resultRows, source.rows[offset+count:]...)
	if err := context.consumeRows(int64(len(resultRows))); err != nil {
		return nil, err
	}
	result, err := newTableWithContext(source.columns, resultRows, context)
	if err != nil {
		return nil, fmt.Errorf("Table.%s: %w", operation, err)
	}
	result.columnLineage = cloneColumnLineage(source.columnLineage)
	result.planOperation = operation
	result.planDetails = fmt.Sprintf("offset=%d, replaced=%d, inserted=%d", offset, count, len(inserted))
	result.planSources = []*Table{t}
	result.setChangeSet(baseVersion, operation, result.rows[offset:offset+len(inserted)], removedRows)
	return result, nil
}

func tableInsertRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 3 {
		return Value{}, fmt.Errorf("Table.InsertRows expects 3 arguments")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, ErrTypeMismatch
	}
	offset, err := tableWindowCount(args[1], "Table.InsertRows offset")
	if err != nil {
		return Value{}, err
	}
	rows, err := args[2].ListWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Table.InsertRows rows: %w", err)
	}
	result, err := table.InsertRows(context, offset, rows)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}

func tableReplaceRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 4 {
		return Value{}, fmt.Errorf("Table.ReplaceRows expects 4 arguments")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, ErrTypeMismatch
	}
	offset, err := tableWindowCount(args[1], "Table.ReplaceRows offset")
	if err != nil {
		return Value{}, err
	}
	count, err := tableWindowCount(args[2], "Table.ReplaceRows count")
	if err != nil {
		return Value{}, err
	}
	rows, err := args[3].ListWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("Table.ReplaceRows rows: %w", err)
	}
	result, err := table.ReplaceRows(context, offset, count, rows)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}
