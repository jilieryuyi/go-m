package runtime

import "fmt"

func tableMissingFieldMode(value Value, label string) (int64, error) {
	if value.Kind() == KindNull || value.Kind() == KindInvalid { return 0, nil }
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() { return 0, fmt.Errorf("%s must be a MissingField value", label) }
	mode := number.Num().Int64()
	if mode < 0 || mode > 2 { return 0, fmt.Errorf("%s must be MissingField.Error, Ignore or UseNull", label) }
	return mode, nil
}

func tableRemoveColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.RemoveColumns: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	names, err := textListOrSingle(args[1], ctx); if err != nil { return Value{}, err }
	mode := int64(0)
	if len(args) > 2 { mode, err = tableMissingFieldMode(args[2], "Table.RemoveColumns missingField"); if err != nil { return Value{}, err } }
	remove := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" { return Value{}, fmt.Errorf("Table.RemoveColumns column name must not be empty") }
		if _, duplicate := remove[name]; duplicate { return Value{}, fmt.Errorf("Table.RemoveColumns duplicate column %q", name) }
		remove[name] = struct{}{}
	}
	columns := make([]TableColumn, 0, len(table.columns))
	for _, column := range table.columns { if _, found := remove[column.Name]; !found { columns = append(columns, column) } }
	if mode == 0 {
		for name := range remove { if tableColumnIndex(table.columns, name) < 0 { return Value{}, fmt.Errorf("Table.RemoveColumns: column %q not found", name) } }
	}
	if len(columns) == len(table.columns) && len(names) > 0 && mode != 1 {
		// Removing no columns is valid only when Ignore explicitly permits missing names.
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate(); if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner:inner, label:"Table.RemoveColumns", transform:func(row Value, rowContext *EvaluationContext)(Value,error){
			fields, fieldErr := row.FieldsWithContext(rowContext); if fieldErr != nil { return Value{}, fieldErr }
			out := make([]RecordField, 0, len(columns))
			for _, field := range fields { if _, found := remove[field.Name]; !found { out = append(out, field) } }
			return RecordValue(out...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "RemoveColumns"; result.planDetails = fmt.Sprint(names); result.planSources = []*Table{table}
	return TableValue(result), nil
}

func tableRenameColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.RenameColumns: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	pairs, err := args[1].ListWithContext(ctx); if err != nil { return Value{}, err }
	mode := int64(0)
	if len(args) > 2 { mode, err = tableMissingFieldMode(args[2], "Table.RenameColumns missingField"); if err != nil { return Value{}, err } }
	renames := make(map[string]string, len(pairs))
	targets := make(map[string]string, len(pairs))
	for i, pair := range pairs {
		items, pairErr := pair.ListWithContext(ctx)
		if pairErr != nil || len(items) != 2 { return Value{}, fmt.Errorf("Table.RenameColumns pair %d must contain old and new names", i) }
		oldName, oldOK := items[0].Text(); newName, newOK := items[1].Text()
		if !oldOK || !newOK || oldName == "" || newName == "" { return Value{}, fmt.Errorf("Table.RenameColumns pair %d names must be non-empty text", i) }
		if _, duplicate := renames[oldName]; duplicate { return Value{}, fmt.Errorf("Table.RenameColumns duplicate source %q", oldName) }
		if previous, duplicate := targets[newName]; duplicate { return Value{}, fmt.Errorf("Table.RenameColumns sources %q and %q target the same name %q", previous, oldName, newName) }
		renames[oldName] = newName; targets[newName] = oldName
	}
	existing := make(map[string]struct{}, len(table.columns))
	for _, column := range table.columns { existing[column.Name] = struct{}{} }
	active := make(map[string]string, len(renames))
	for oldName, newName := range renames {
		if _, found := existing[oldName]; !found {
			if mode == 0 { return Value{}, fmt.Errorf("Table.RenameColumns: column %q not found", oldName) }
			continue
		}
		active[oldName] = newName
	}
	finalNames := make(map[string]string, len(table.columns))
	for _, column := range table.columns {
		name := column.Name
		if renamed, found := active[column.Name]; found { name = renamed }
		if previous, duplicate := finalNames[name]; duplicate { return Value{}, fmt.Errorf("Table.RenameColumns: output name %q conflicts between %q and %q", name, previous, column.Name) }
		finalNames[name] = column.Name
	}
	columns := make([]TableColumn, len(table.columns))
	for i, column := range table.columns { columns[i] = column; if renamed, found := active[column.Name]; found { columns[i].Name = renamed } }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate(); if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner:inner, label:"Table.RenameColumns", transform:func(row Value, rowContext *EvaluationContext)(Value,error){
			fields, fieldErr := row.FieldsWithContext(rowContext); if fieldErr != nil { return Value{}, fieldErr }
			for i := range fields { if renamed, found := active[fields[i].Name]; found { fields[i].Name = renamed } }
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "RenameColumns"; result.planDetails = fmt.Sprint(active); result.planSources = []*Table{table}
	return TableValue(result), nil
}

func tableDuplicateColumn(args []Value, _ *EvaluationContext) (Value, error) {
	if len(args) != 3 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.DuplicateColumn: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	newName, newOK := args[1].Text(); sourceName, sourceOK := args[2].Text()
	if !newOK || !sourceOK || newName == "" || sourceName == "" { return Value{}, fmt.Errorf("Table.DuplicateColumn requires non-empty column names") }
	if tableColumnIndex(table.columns, sourceName) < 0 { return Value{}, fmt.Errorf("Table.DuplicateColumn: source column %q not found", sourceName) }
	if tableColumnIndex(table.columns, newName) >= 0 { return Value{}, fmt.Errorf("Table.DuplicateColumn: output column %q already exists", newName) }
	columns := table.Columns(); sourceColumn := columns[tableColumnIndex(columns, sourceName)]
	sourceColumn.Name = newName; columns = append(columns, sourceColumn)
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate(); if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner:inner, label:"Table.DuplicateColumn", transform:func(row Value, rowContext *EvaluationContext)(Value,error){
			value, found, fieldErr := row.FieldWithContext(sourceName, rowContext); if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, fmt.Errorf("source row is missing column %q", sourceName) }
			fields, fieldErr := row.FieldsWithContext(rowContext); if fieldErr != nil { return Value{}, fieldErr }
			fields = append(fields, RecordField{Name:newName, Value:value})
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "DuplicateColumn"; result.planDetails = sourceName+" -> "+newName; result.planSources = []*Table{table}
	return TableValue(result), nil
}
