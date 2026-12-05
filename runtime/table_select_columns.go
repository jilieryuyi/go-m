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
	table, _ := args[0].Table()
	requested, err := textListOrSingle(args[1], ctx)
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
		return &transformTableIterator{
			inner: inner,
			label: "Table.SelectColumns",
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				if fieldErr := reserveLazyProjectionRow(rowContext, len(outputNames), "Table.SelectColumns"); fieldErr != nil {
					return Value{}, fieldErr
				}
				fields := make([]RecordField, 0, len(outputNames))
				for _, name := range outputNames {
					if _, synthesizeNull := missing[name]; synthesizeNull {
						fields = append(fields, RecordField{Name: name, Value: NullValue()})
						continue
					}
					value, found, fieldErr := row.FieldWithContext(name, rowContext)
					if fieldErr != nil {
						return Value{}, fieldErr
					}
					if !found {
						return Value{}, fmt.Errorf("source row is missing column %q", name)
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
	result.planOperation = "SelectColumns"
	result.planDetails = "columns=" + fmt.Sprint(outputNames)
	result.planSources = []*Table{table}
	// Preserve complete upstream provenance for projected fields. Synthesized
	// MissingField.UseNull columns have no physical source and remain unresolved.
	lineageByOutput := make(map[string]ColumnLineage, len(table.columnLineage))
	for _, item := range table.columnLineage {
		lineageByOutput[item.OutputName] = item
	}
	for _, name := range outputNames {
		if _, synthesized := missing[name]; synthesized {
			continue
		}
		if item, exists := lineageByOutput[name]; exists {
			result.columnLineage = append(result.columnLineage, cloneColumnLineage([]ColumnLineage{item})[0])
			continue
		}
		result.columnLineage = append(result.columnLineage,
			directColumnLineage(name, name, table.planNode().Operation))
	}
	return TableValue(result), nil
}
