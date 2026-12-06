package runtime

import "fmt"

// tableSplitColumn implements the lazy Table.SplitColumn transformation.
// The source column is replaced in-place by the generated columns.
func tableSplitColumn(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 3 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.SplitColumn: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	sourceName, ok := args[1].Text()
	if !ok || sourceName == "" {
		return Value{}, fmt.Errorf("Table.SplitColumn sourceColumn must be non-empty text")
	}
	sourceIndex := tableColumnIndex(table.columns, sourceName)
	if sourceIndex < 0 {
		return Value{}, fmt.Errorf("Table.SplitColumn: unknown source column %q", sourceName)
	}
	if args[2].Kind() != KindFunction {
		return Value{}, fmt.Errorf("Table.SplitColumn splitter must be a function")
	}

	var outputNames []string
	if len(args) > 3 && args[3].Kind() != KindNull {
		var err error
		outputNames, err = textListOrSingle(args[3], ctx)
		if err != nil { return Value{}, fmt.Errorf("Table.SplitColumn columnNames: %w", err) }
	}
	if len(outputNames) == 0 {
		outputNames = []string{sourceName + ".1", sourceName + ".2"}
	}
	for i, name := range outputNames {
		if name == "" { return Value{}, fmt.Errorf("Table.SplitColumn column name %d must not be empty", i) }
		for j := 0; j < i; j++ {
			if outputNames[j] == name { return Value{}, fmt.Errorf("Table.SplitColumn duplicate output column %q", name) }
		}
	}

	defaultValue := NullValue()
	if len(args) > 4 { defaultValue = args[4] }
	extraMode := int64(1) // ExtraValues.Error
	if len(args) > 5 && args[5].Kind() != KindNull {
		value, valid := args[5].Number()
		if !valid || !value.IsInt() || !value.Num().IsInt64() {
			return Value{}, fmt.Errorf("Table.SplitColumn extraValues must be an ExtraValues value")
		}
		extraMode = value.Num().Int64()
	}
	if extraMode < 0 || extraMode > 2 {
		return Value{}, fmt.Errorf("Table.SplitColumn extraValues must be ExtraValues.List, Error or Ignore")
	}

	columns := make([]TableColumn, 0, len(table.columns)-1+len(outputNames))
	for i, column := range table.columns {
		if i == sourceIndex {
			for _, name := range outputNames {
				columns = append(columns, TableColumn{Name: name, TypeName: "any"})
			}
			continue
		}
		columns = append(columns, column)
	}
	seen := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		if _, exists := seen[column.Name]; exists {
			return Value{}, fmt.Errorf("Table.SplitColumn output column %q conflicts with an existing column", column.Name)
		}
		seen[column.Name] = struct{}{}
	}

	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner: inner, label: "Table.SplitColumn", transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
			source, found, fieldErr := row.FieldWithContext(sourceName, rowContext)
			if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, fmt.Errorf("source row is missing column %q", sourceName) }
			split, callErr := invokeHostFunction(args[2], []Value{source}, rowContext)
			if callErr != nil { return Value{}, fmt.Errorf("splitter: %w", callErr) }
			values, listErr := split.ListWithContext(rowContext)
			if listErr != nil { return Value{}, fmt.Errorf("splitter must return a list: %w", listErr) }
			if len(values) > len(outputNames) {
				switch extraMode {
				case 1:
					return Value{}, fmt.Errorf("splitter returned %d values for %d output columns", len(values), len(outputNames))
				case 2:
					values = values[:len(outputNames)]
				case 0:
					combined := append([]Value(nil), values[:len(outputNames)-1]...)
					combined = append(combined, ListValue(values[len(outputNames)-1:]...))
					values = combined
				}
			}
			if len(values) < len(outputNames) {
				padded := make([]Value, len(outputNames))
				copy(padded, values)
				for i := len(values); i < len(outputNames); i++ { padded[i] = defaultValue }
				values = padded
			}
			fields, fieldsErr := row.FieldsWithContext(rowContext)
			if fieldsErr != nil { return Value{}, fieldsErr }
			out := make([]RecordField, 0, len(columns))
			for _, field := range fields {
				if field.Name != sourceName { out = append(out, field); continue }
				for i, name := range outputNames { out = append(out, RecordField{Name: name, Value: values[i]}) }
			}
			return RecordValue(out...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "SplitColumn"
	result.planDetails = "column=" + sourceName
	result.planSources = []*Table{table}
	overrides := make(map[string]string, len(outputNames))
	for _, name := range outputNames { overrides[name] = sourceName }
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, overrides)
	return TableValue(result), nil
}
