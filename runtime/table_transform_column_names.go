package runtime

import (
	"fmt"
	"strings"
)

// tableTransformColumnNames applies the M name-generator function to the
// existing schema before creating a lazy row adapter. Schema metadata is
// transformed eagerly; source rows remain unopened until consumption.
func tableTransformColumnNames(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.TransformColumnNames: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	if args[1].Kind() != KindFunction { return Value{}, fmt.Errorf("Table.TransformColumnNames nameGenerator must be a function") }
	if len(args) > 2 && args[2].Kind() != KindNull { return Value{}, fmt.Errorf("Table.TransformColumnNames options are not supported yet") }
	if context == nil { context = NewEvaluationContext() }

	columns := table.Columns()
	renames := make(map[string]string, len(columns))
	outputNames := make(map[string]string, len(columns))
	for i := range columns {
		oldName := columns[i].Name
		generated, err := invokeHostFunction(args[1], []Value{TextValue(oldName)}, context)
		if err != nil { return Value{}, fmt.Errorf("Table.TransformColumnNames column %q: %w", oldName, err) }
		newName, ok := generated.Text()
		if !ok { return Value{}, fmt.Errorf("Table.TransformColumnNames column %q: %w: name generator must return text", oldName, ErrTypeMismatch) }
		if strings.TrimSpace(newName) == "" { return Value{}, fmt.Errorf("Table.TransformColumnNames column %q: generated name must not be empty", oldName) }
		if previous, duplicate := outputNames[newName]; duplicate { return Value{}, fmt.Errorf("Table.TransformColumnNames: columns %q and %q both generate %q", previous, oldName, newName) }
		renames[oldName] = newName
		outputNames[newName] = oldName
		columns[i].Name = newName
	}

	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil { return nil, openErr }
		return &transformTableIterator{
			inner: inner,
			label: "Table.TransformColumnNames",
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				fields, fieldErr := row.FieldsWithContext(rowContext)
				if fieldErr != nil { return Value{}, fieldErr }
				for i := range fields {
					if renamed, found := renames[fields[i].Name]; found { fields[i].Name = renamed }
				}
				return RecordValue(fields...)
			},
		}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "TransformColumnNames"
	result.planDetails = fmt.Sprint(renames)
	result.planSources = []*Table{table}
	return TableValue(result), nil
}
