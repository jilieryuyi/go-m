package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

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
	requested, err := textListOrSingle(args[1], ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.ReorderColumns columnOrder: %w", err)
	}
	missingMode := int64(0) // MissingField.Error
	if len(args) > 2 && args[2].Kind() != KindNull {
		value, ok := args[2].Number()
		if !ok || !value.IsInt() || !value.Num().IsInt64() {
			return Value{}, fmt.Errorf("Table.ReorderColumns missingField must be a MissingField value")
		}
		missingMode = value.Num().Int64()
	}
	if missingMode < 0 || missingMode > 2 {
		return Value{}, fmt.Errorf("Table.ReorderColumns missingField must be Error, Ignore or UseNull")
	}

	columns := table.Columns()
	byName := make(map[string]TableColumn, len(columns))
	for _, column := range columns {
		byName[column.Name] = column
	}
	seen := make(map[string]struct{}, len(requested))
	outputColumns := make([]TableColumn, 0, len(columns)+len(requested))
	outputNames := make([]string, 0, len(columns)+len(requested))
	for _, name := range requested {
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
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				if err := rowContext.HostContext().Err(); err != nil {
					return Value{}, err
				}
				if err := reserveLazyProjectionRow(rowContext, len(outputNames), "Table.ReorderColumns"); err != nil {
					return Value{}, err
				}
				fields := make([]RecordField, 0, len(outputNames))
				for _, name := range outputNames {
					value, found, fieldErr := row.FieldWithContext(name, rowContext)
					if fieldErr != nil {
						return Value{}, fieldErr
					}
					if !found {
						if _, existed := byName[name]; existed {
							return Value{}, fmt.Errorf("source row is missing column %q", name)
						}
						fields = append(fields, RecordField{Name: name, Value: NullValue()})
						continue
					}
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
	result.columnLineage = make([]ColumnLineage, 0, len(outputColumns))
	lineageByOutput := make(map[string]ColumnLineage, len(table.columnLineage))
	for _, item := range table.columnLineage {
		lineageByOutput[item.OutputName] = item
	}
	for _, column := range outputColumns {
		// MissingField.UseNull creates a new output field; it has no source
		// column and must remain explicitly unresolved in lineage queries.
		if _, exists := byName[column.Name]; !exists {
			continue
		}
		if item, exists := lineageByOutput[column.Name]; exists {
			result.columnLineage = append(result.columnLineage, cloneColumnLineage([]ColumnLineage{item})[0])
			continue
		}
		result.columnLineage = append(result.columnLineage,
			directColumnLineage(column.Name, column.Name, table.planNode().Operation))
	}
	return TableValue(result), nil
}
