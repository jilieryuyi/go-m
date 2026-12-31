package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)


func tableReorderColumnNamesArgument(value Value, context *EvaluationContext) ([]string, error) {
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return nil, err }
	if value.Kind() == KindText {
		name, _ := value.Text()
		if err := context.consumeBytes(48); err != nil { return nil, fmt.Errorf("column order storage: %w", err) }
		return []string{name}, nil
	}
	if value.Kind() != KindList { return nil, fmt.Errorf("columns: %w", ErrTypeMismatch) }
	length, known := value.ListLength()
	if !known {
		var err error
		length, err = value.ListLengthWithContext(context)
		if err != nil { return nil, fmt.Errorf("columns: %w", err) }
	}
	if length > int64(int(^uint(0)>>1)) { return nil, ErrListTooLarge }
	if length > int64(^uint64(0)>>1)/48 { return nil, fmt.Errorf("column-order storage overflow") }
	if err := context.consumeBytes(length * 48); err != nil { return nil, fmt.Errorf("column-order storage: %w", err) }
	names := make([]string, int(length))
	for index := int64(0); index < length; index++ {
		item, err := value.ListItem(context, index)
		if err != nil { return nil, fmt.Errorf("column %d: %w", index, err) }
		name, ok := item.Text()
		if !ok { return nil, fmt.Errorf("column %d must be text", index) }
		names[int(index)] = name
	}
	return names, nil
}

// tableReorderColumns implements Table.ReorderColumns as a lazy schema and
// record-field ordering operation. Columns omitted from columnOrder retain
// their relative order after the requested columns.
func tableReorderColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ReorderColumns: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	requested, err := tableReorderColumnNamesArgument(args[1], ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.ReorderColumns columnOrder: %w", err)
	}
	missingMode := int64(0) // MissingField.Error
	if len(args) > 2 {
		missingMode, err = tableMissingFieldMode(args[2], "Table.ReorderColumns missingField")
		if err != nil { return Value{}, err }
	}

	// Table columns are immutable after construction; read the internal slice
	// directly and reserve all reorder workspaces before allocating maps/slices.
	columns := table.columns
	if len(columns) > int(^uint(0)>>1)-len(requested) {
		return Value{}, fmt.Errorf("Table.ReorderColumns output column count overflow")
	}
	if err := reserveTableColumnWorkspace(ctx, "Table.ReorderColumns", int64(len(columns)), 64, int64(len(requested)), 64); err != nil {
		return Value{}, err
	}
	byName := make(map[string]TableColumn, len(columns))
	for _, column := range columns {
		byName[column.Name] = column
	}
	seen := make(map[string]struct{}, len(requested))
	outputColumns := make([]TableColumn, 0, len(columns)+len(requested))
	outputNames := make([]string, 0, len(columns)+len(requested))
	for _, name := range requested {
		if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
		if name == "" {
			return Value{}, fmt.Errorf("Table.ReorderColumns column name must not be empty")
		}
		if _, duplicate := seen[name]; duplicate {
			return Value{}, fmt.Errorf("Table.ReorderColumns duplicate column %q", name)
		}
		seen[name] = struct{}{}
		column, found := byName[name]
		if !found {
			switch missingMode {
			case 0:
				return Value{}, fmt.Errorf("Table.ReorderColumns: column %q not found", name)
			case 1:
				continue
			case 2:
				column = TableColumn{Name: name, TypeName: semantic.AnyType().String(), Type: typePointer(semantic.AnyType()), Optional: true}
			}
		}
		outputColumns = append(outputColumns, column)
		outputNames = append(outputNames, name)
	}
	for _, column := range columns {
		if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
		if _, alreadyOrdered := seen[column.Name]; alreadyOrdered {
			continue
		}
		outputColumns = append(outputColumns, column)
		outputNames = append(outputNames, column.Name)
	}

	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	if err := reserveLazyProjectionSchema(ctx, len(outputColumns), "Table.ReorderColumns"); err != nil {
		return Value{}, err
	}
	result, err := NewLazyTable(outputColumns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		return &transformTableIterator{
			inner: inner,
			label: "Table.ReorderColumns",
			preserveSparseOptionalFields: tableIteratorPreservesSparseOptionalFields(inner),
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				if err := reserveLazyProjectionRow(rowContext, len(outputNames), "Table.ReorderColumns"); err != nil { return Value{}, err }
				// Reordering only changes field positions: a deferred row keeps its
				// thunks so fields the caller never asked for stay unevaluated.
				if deferred := row.lazyFields; deferred != nil {
					byName := make(map[string]int, len(deferred))
					for index, field := range deferred { byName[field.Name] = index }
					reordered := make([]LazyRecordField, 0, len(outputNames))
					for _, name := range outputNames {
						index, exists := byName[name]
						if !exists {
							outputIndex := tableColumnIndex(outputColumns, name)
							if outputIndex >= 0 && outputColumns[outputIndex].Optional {
								continue
							}
							return Value{}, fmt.Errorf("source row is missing column %q", name)
						}
						reordered = append(reordered, LazyRecordField{Name: name, Thunk: deferred[index].Thunk})
					}
					return lazyRecordValue(reordered), nil
				}
				fields := make([]RecordField, 0, len(outputNames))
				for _, name := range outputNames {
					column, known := byName[name]
					value, found, fieldErr := row.FieldWithContext(name, rowContext)
					if fieldErr != nil { return Value{}, fieldErr }
					if !found {
						if known && column.Optional {
							continue
						}
						if known { return Value{}, fmt.Errorf("source row is missing column %q", name) }
						fields = append(fields, RecordField{Name: name, Value: NullValue()})
						continue
					}
					// A materialized row records an omitted optional column as a
					// null, which is this runtime's absence marker. Keep that
					// representation instead of re-supplying an explicit null that
					// an optional non-nullable column rejects.
					if known && column.Optional && !tableColumnAcceptsNull(column) && value.Kind() == KindNull { continue }
					fields = append(fields, RecordField{Name: name, Value: value})
				}
				return RecordValue(fields...)
			},
		}, nil
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "ReorderColumns"
	result.planDetails = "columns=" + fmt.Sprint(outputNames)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, outputColumns, nil)
	return TableValue(result), nil
}
