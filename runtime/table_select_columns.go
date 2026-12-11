package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableSelectColumns implements Table.SelectColumns with MissingField semantics.
// It preserves the requested order and keeps row production lazy.
func tableSelectColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.SelectColumns: %w", ErrTypeMismatch)
	}
	table := args[0].table
	if table == nil { return Value{}, fmt.Errorf("Table.SelectColumns: %w", ErrTypeMismatch) }
	if ctx == nil { ctx = NewEvaluationContext() }
	requested, err := tableColumnNamesArgument(args[1], ctx, "Table.SelectColumns")
	if err != nil {
		return Value{}, fmt.Errorf("Table.SelectColumns columns: %w", err)
	}
	mode := int64(0)
	if len(args) > 2 {
		mode, err = tableMissingFieldMode(args[2], "Table.SelectColumns missingField")
		if err != nil {
			return Value{}, err
		}
	}

	if err := reserveTableColumnWorkspace(ctx, "Table.SelectColumns", int64(len(table.columns)), 64, int64(len(requested)), 64); err != nil {
		return Value{}, err
	}
	sourceColumns := make(map[string]TableColumn, len(table.columns))
	for _, column := range table.columns {
		sourceColumns[column.Name] = column
	}
	seen := make(map[string]struct{}, len(requested))
	outputColumns := make([]TableColumn, 0, len(requested))
	outputNames := make([]string, 0, len(requested))
	missing := make(map[string]struct{})
	for _, name := range requested {
		if name == "" {
			return Value{}, fmt.Errorf("Table.SelectColumns column name must not be empty")
		}
		if _, duplicate := seen[name]; duplicate {
			return Value{}, fmt.Errorf("Table.SelectColumns duplicate column %q", name)
		}
		seen[name] = struct{}{}
		column, found := sourceColumns[name]
		if !found {
			switch mode {
			case 0:
				return Value{}, fmt.Errorf("Table.SelectColumns: column %q not found", name)
			case 1:
				continue
			case 2:
				column = TableColumn{Name: name, TypeName: semantic.AnyType().String(), Type: typePointer(semantic.AnyType()), Optional: true}
				missing[name] = struct{}{}
			}
		}
		outputColumns = append(outputColumns, column)
		outputNames = append(outputNames, name)
	}

	if err := reserveLazyProjectionSchema(ctx, len(outputColumns), "Table.SelectColumns"); err != nil {
		return Value{}, err
	}
	result, err := NewLazyTable(outputColumns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		return newLazyRecordProjectionIterator(inner, "Table.SelectColumns", len(outputNames), func(row Value, rowContext *EvaluationContext) ([]RecordField, error) {
			fields := make([]RecordField, 0, len(outputNames))
			for _, name := range outputNames {
				if _, synthesizeNull := missing[name]; synthesizeNull {
					fields = append(fields, RecordField{Name: name, Value: NullValue()})
					continue
				}
				value, found, fieldErr := row.FieldWithContext(name, rowContext)
				if fieldErr != nil { return nil, fieldErr }
				if !found { return nil, fmt.Errorf("source row is missing column %q", name) }
				fields = append(fields, RecordField{Name: name, Value: value})
			}
			return fields, nil
		}), nil
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "SelectColumns"
	result.planDetails = "columns=" + fmt.Sprint(outputNames)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, outputColumns, nil)

	// MissingField.UseNull requires local synthesis of absent columns. For the
	// other modes, expose only columns that exist in the current schema to the
	// connector handler; the local result supplies the expected output schema.
	if mode != 2 {
		existing := make([]Value, 0, len(outputNames))
		for _, name := range outputNames { existing = append(existing, TextValue(name)) }
		argument := ListValue(existing...)
		if handled, ok, handlerErr := tableViewTryOperation(table, tableViewHandlerValue(table, "OnSelectColumns"), argument, result.columns, ctx); handlerErr != nil {
			return Value{}, handlerErr
		} else if ok {
			return TableValue(handled), nil
		}
	}
	return tableValueOwned(result), nil
}
