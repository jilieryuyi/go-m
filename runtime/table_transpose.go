package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableIsEmpty reports whether a table has no rows. It consumes at most one
// row, so it remains useful for large or infinite lazy sources.
func tableIsEmpty(args []Value, context *EvaluationContext) (Value, error) {
	table, ok := args[0].Table()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	empty, err := table.IsEmpty(context)
	if err != nil {
		return Value{}, err
	}
	return LogicalValue(empty), nil
}

// tableTranspose swaps rows and columns. The optional columns argument accepts
// a column count, a list of output names, or a closed table type.
func tableTranspose(args []Value, context *EvaluationContext) (Value, error) {
	table, ok := args[0].Table()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	materialized, err := table.Materialize(context, 0)
	if err != nil {
		return Value{}, err
	}

	var outputColumns []TableColumn
	if len(args) > 1 && args[1].Kind() != KindNull {
		specification := args[1]
		switch specification.Kind() {
		case KindNumber:
			count, countErr := textIndexArgument(specification, "Table.Transpose columns")
			if countErr != nil {
				return Value{}, countErr
			}
			if count != len(materialized.rows) {
				return Value{}, fmt.Errorf("Table.Transpose columns count %d does not match transposed column count %d", count, len(materialized.rows))
			}
		case KindList:
			names, namesErr := textList(specification, context)
			if namesErr != nil {
				return Value{}, fmt.Errorf("Table.Transpose columns: %w", namesErr)
			}
			if len(names) != len(materialized.rows) {
				return Value{}, fmt.Errorf("Table.Transpose received %d column names for %d transposed columns", len(names), len(materialized.rows))
			}
			outputColumns = make([]TableColumn, len(names))
			for i, name := range names {
				outputColumns[i] = TableColumn{Name: name, TypeName: "any"}
			}
		default:
			typeInfo, typeOK := specification.TypeInfo()
			if !typeOK || typeInfo.Kind != semantic.TypeTable || typeInfo.Row == nil || typeInfo.Row.Kind != semantic.TypeRecord || typeInfo.Row.Open {
				return Value{}, fmt.Errorf("Table.Transpose columns must be a non-negative count, a list of names, a closed table type, or null")
			}
			if len(typeInfo.Row.Fields) != len(materialized.rows) {
				return Value{}, fmt.Errorf("Table.Transpose table type has %d columns; expected %d", len(typeInfo.Row.Fields), len(materialized.rows))
			}
			outputColumns = make([]TableColumn, len(typeInfo.Row.Fields))
			for i, field := range typeInfo.Row.Fields {
				fieldType := cloneType(field.Type)
				outputColumns[i] = TableColumn{
					Name:     field.Name,
					TypeName: field.Type.String(),
					Type:     &fieldType,
					Optional: field.Optional,
				}
			}
		}
	}

	if len(materialized.rows) == 0 {
		// A transpose of a table with no rows has no output columns or rows;
		// original column headers are intentionally not retained.
		result, tableErr := NewTable(nil, nil)
		if tableErr != nil {
			return Value{}, tableErr
		}
		result.planOperation = "Transpose"
		result.planDetails = "empty input"
		result.planSources = []*Table{table}
		return TableValue(result), nil
	}

	if err := context.consumeBytes(64 + int64(len(materialized.rows))*128); err != nil {
		return Value{}, err
	}
	if outputColumns == nil {
		outputColumns = make([]TableColumn, len(materialized.rows))
		for i := range outputColumns {
			outputColumns[i] = TableColumn{Name: fmt.Sprintf("Column%d", i+1), TypeName: "any"}
		}
	}
	if len(outputColumns) != len(materialized.rows) {
		return Value{}, fmt.Errorf("Table.Transpose output schema has %d columns; expected %d", len(outputColumns), len(materialized.rows))
	}
	if _, err := NewTable(outputColumns, nil); err != nil {
		return Value{}, fmt.Errorf("Table.Transpose output schema: %w", err)
	}

	if err := context.consumeBytes(24 + int64(len(materialized.columns))*24); err != nil {
		return Value{}, err
	}
	outputRows := make([]Value, len(materialized.columns))
	for sourceColumnIndex, sourceColumn := range materialized.columns {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		if err := context.consumeRows(1); err != nil {
			return Value{}, err
		}
		retainedBytes := int64(64) + int64(len(outputColumns))*32
		if err := context.consumeBytes(retainedBytes); err != nil {
			return Value{}, err
		}
		fields := make([]RecordField, len(outputColumns))
		for outputColumnIndex, outputColumn := range outputColumns {
			sourceRow := materialized.rows[outputColumnIndex]
			value, found, fieldErr := sourceRow.FieldWithContext(sourceColumn.Name, context)
			if fieldErr != nil {
				return Value{}, fmt.Errorf("Table.Transpose source row %d column %q: %w", outputColumnIndex, sourceColumn.Name, fieldErr)
			}
			if !found {
				return Value{}, fmt.Errorf("Table.Transpose source row %d is missing column %q", outputColumnIndex, sourceColumn.Name)
			}
			fields[outputColumnIndex] = RecordField{Name: outputColumn.Name, Value: value}
		}
		row, recordErr := RecordValue(fields...)
		if recordErr != nil {
			return Value{}, recordErr
		}
		outputRows[sourceColumnIndex] = row
	}
	result, err := newTableWithContext(outputColumns, outputRows, context)
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "Transpose"
	result.planDetails = fmt.Sprintf("rows=%d, columns=%d", len(outputRows), len(outputColumns))
	result.planSources = []*Table{table}
	return TableValue(result), nil
}

// ColumnCount returns the declared schema width without consuming table rows.
func (t *Table) ColumnCount() int {
	if t == nil {
		return 0
	}
	return len(t.columns)
}

// IsEmpty checks only the first row and closes the iterator immediately.
func (t *Table) IsEmpty(context *EvaluationContext) (bool, error) {
	if t == nil {
		return false, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := t.Iterate()
	if err != nil {
		return false, err
	}
	_, hasRow, nextErr := iterator.Next(context)
	closeErr := iterator.Close()
	if nextErr != nil {
		if closeErr != nil {
			return false, errors.Join(nextErr, fmt.Errorf("table iterator close: %w", closeErr))
		}
		return false, nextErr
	}
	if closeErr != nil {
		return false, fmt.Errorf("table iterator close: %w", closeErr)
	}
	return !hasRow, nil
}
