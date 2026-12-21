package runtime

import (
	"fmt"
)

// tableFillDown implements Table.FillDown as a repeatable, stateful lazy
// operator. The previous non-null values belong to each iterator instance,
// never to the table or to another traversal.
func tableFillDown(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.FillDown: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	names, err := textListOrSingle(args[1], ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.FillDown columns: %w", err)
	}
	if len(names) == 0 {
		return Value{}, fmt.Errorf("Table.FillDown requires at least one column")
	}
	selected := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" {
			return Value{}, fmt.Errorf("Table.FillDown column name must not be empty")
		}
		if _, duplicate := selected[name]; duplicate {
			return Value{}, fmt.Errorf("Table.FillDown duplicate column %q", name)
		}
		selected[name] = struct{}{}
	}
	available := make(map[string]struct{}, len(table.columns))
	for _, column := range table.columns {
		available[column.Name] = struct{}{}
	}
	for name := range selected {
		if _, ok := available[name]; !ok {
			return Value{}, fmt.Errorf("Table.FillDown: column %q not found", name)
		}
	}
	if ctx == nil { ctx = NewEvaluationContext() }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(ctx)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.FillDown input schema snapshot"); err != nil { return Value{}, err }
	columns := table.Columns()
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.FillDown"); err != nil { return Value{}, err }

	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		previous := make(map[string]Value, len(selected))
		return &transformTableIterator{
			inner: inner,
			label: "Table.FillDown",
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				fields, fieldErr := row.FieldsWithContext(rowContext)
				if fieldErr != nil {
					return Value{}, fieldErr
				}
				updates := make(map[string]Value, len(selected))
				for i := range fields {
					if _, fill := selected[fields[i].Name]; !fill {
						continue
					}
					if fields[i].Value.Kind() == KindNull {
						if value, exists := previous[fields[i].Name]; exists {
							fields[i].Value = value
						}
					} else {
						updates[fields[i].Name] = fields[i].Value
					}
				}
				normalized, recordErr := RecordValue(fields...)
				if recordErr != nil {
					return Value{}, recordErr
				}
				// Commit state only after the complete output row was built.
				for name, value := range updates {
					previous[name] = value
				}
				return normalized, nil
			},
		}, nil
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "FillDown"
	result.planDetails = fmt.Sprintf("columns=%v", names)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return TableValue(result), nil
}
