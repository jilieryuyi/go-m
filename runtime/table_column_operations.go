package runtime

import "fmt"

// directColumnLineage builds deterministic pass-through mappings for output
// columns that retain a source column identity (possibly under a new name).
func directColumnLineage(outputName, sourceName, sourceOperation string) ColumnLineage {
	return ColumnLineage{OutputName: outputName, SourceName: sourceName, SourceOperation: sourceOperation}
}


// tableIdentityColumnLineage records direct value provenance for output fields
// that are copied from an input field. Overrides maps renamed/generated output
// names to the input field whose value they are derived from.
//
// An upstream mapping is folded only when the source operator passed every
// column through unchanged: then the copied column keeps its original
// provenance instead of inheriting one hop per identity operator. An operator
// that computed at least one column is not transparent, so its copied columns
// keep naming it as the producer.
func tableIdentityColumnLineage(source *Table, outputColumns []TableColumn, overrides map[string]string) []ColumnLineage {
	if source == nil { return nil }
	sourceNames := make(map[string]struct{}, len(source.columns))
	for _, column := range source.columns { sourceNames[column.Name] = struct{}{} }
	upstream := make(map[string]ColumnLineage, len(source.columnLineage))
	for _, item := range source.columnLineage { upstream[item.OutputName] = item }
	foldUpstream := columnLineageAllPassThrough(source.columnLineage)
	sourceOperation := source.planNode().Operation
	lineage := make([]ColumnLineage, 0, len(outputColumns))
	for _, column := range outputColumns {
		sourceName, overridden := overrides[column.Name]
		if !overridden {
			sourceName = column.Name
		}
		if _, exists := sourceNames[sourceName]; !exists { continue }
		if foldUpstream {
			if item, exists := upstream[sourceName]; exists {
				item = cloneColumnLineage([]ColumnLineage{item})[0]
				item.OutputName = column.Name
				lineage = append(lineage, item)
				continue
			}
		}
		lineage = append(lineage, directColumnLineage(column.Name, sourceName, sourceOperation))
	}
	return lineage
}

// columnLineageAllPassThrough reports whether every recorded mapping only
// renames or copies a single input column, which is what makes an operator
// transparent for the columns it copies.
func columnLineageAllPassThrough(lineage []ColumnLineage) bool {
	if len(lineage) == 0 { return false }
	for _, item := range lineage {
		if item.SourceName == "" || len(item.SourceColumns) > 0 || len(item.Sources) > 0 || len(item.References) > 0 {
			return false
		}
	}
	return true
}


 // tableGeneratedColumnLineage combines identity mappings for copied fields
 // with statically proven dependencies for one expression-derived output.
 // Unsupported or opaque generators deliberately leave that output unresolved.
 func tableGeneratedColumnLineage(source *Table, outputColumns []TableColumn, outputName string, generator Value) []ColumnLineage {
 	if source == nil { return nil }
 	lineage := tableIdentityColumnLineage(source, outputColumns, nil)
 	analysis := AnalyzeColumnDependencies(generator, source)
 	if !analysis.Complete { return lineage }
 	lineage = append(lineage, ColumnLineage{
 		OutputName: outputName,
 		SourceOperation: source.planNode().Operation,
 		SourceInputIndex: 0,
 		SourceColumns: append([]string(nil), analysis.Columns...),
 		References: append([]ColumnDependencyReference(nil), analysis.References...),
 	})
 	return lineage
 }
 

 // newLazyRecordProjectionIterator centralizes cancellation, row-budget
 // reservation, and Record construction for schema-only table operators.
 // The reservation happens before the output field slice is allocated.
 // newLazyRecordProjectionIterator centralizes cancellation, row-budget
 // reservation, and Record construction for schema-only table operators.
 // The transform iterator owns the temporary row reservation so transient
 // callback failures can refund it before retrying the retained source row.
 func newLazyRecordProjectionIterator(inner TableRowIterator, operation string, outputFieldCount int, build func(Value, *EvaluationContext) ([]RecordField, error)) TableRowIterator {
 	return &transformTableIterator{
 		inner: inner,
 		label: operation,
 		transformWithWorkingSet: func(row Value, context *EvaluationContext, workingSet *tableWorkingSet) (Value, error) {
 			if context == nil { context = NewEvaluationContext() }
 			if err := context.HostContext().Err(); err != nil { return Value{}, err }
 			if err := reserveLazyProjectionRowInWorkingSet(workingSet, outputFieldCount, operation); err != nil { return Value{}, err }
 			fields, err := build(row, context)
 			if err != nil { return Value{}, err }
 			if len(fields) != outputFieldCount {
 				return Value{}, fmt.Errorf("%s produced %d fields; schema declares %d", operation, len(fields), outputFieldCount)
 			}
 			return RecordValue(fields...)
 		},
 	}
 }

func reserveLazyProjectionSchema(context *EvaluationContext, columnCount int, operation string) error {
	if context == nil { return nil }
	if int64(columnCount) > int64(^uint64(0)>>1)/48 {
		return fmt.Errorf("%s schema size overflow", operation)
	}
	if err := context.consumeBytes(int64(columnCount) * 48); err != nil {
		return fmt.Errorf("%s schema allocation: %w", operation, err)
	}
	return nil
}

func reserveLazyProjectionRow(context *EvaluationContext, fieldCount int, operation string) error {
	if context == nil { return nil }
	if int64(fieldCount) > (int64(^uint64(0)>>1)-24)/24 {
		return fmt.Errorf("%s row size overflow", operation)
	}
	if err := context.consumeBytes(24 + int64(fieldCount)*24); err != nil {
		return fmt.Errorf("%s row allocation: %w", operation, err)
	}
	return nil
}

// reserveLazyProjectionRowInWorkingSet keeps the temporary row allocation
 // owned by the transform iterator so a failed projection can refund it when
 // the iterator retries or closes.
func reserveLazyProjectionRowInWorkingSet(workingSet *tableWorkingSet, fieldCount int, operation string) error {
	if int64(fieldCount) > (int64(^uint64(0)>>1)-24)/24 {
		return fmt.Errorf("%s row size overflow", operation)
	}
	if workingSet == nil {
		return fmt.Errorf("%s row allocation has no working-set owner", operation)
	}
	if err := workingSet.Reserve(24 + int64(fieldCount)*24); err != nil {
		return fmt.Errorf("%s row allocation: %w", operation, err)
	}
	return nil
}

func tableMissingFieldMode(value Value, label string) (int64, error) {
	if value.Kind() == KindNull || value.Kind() == KindInvalid { return 0, nil }
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() { return 0, fmt.Errorf("%s must be a MissingField value", label) }
	mode := number.Num().Int64()
	if mode < 0 || mode > 2 { return 0, fmt.Errorf("%s must be MissingField.Error, Ignore or UseNull", label) }
	return mode, nil
}

func reserveTableColumnWorkspace(context *EvaluationContext, operation string, counts ...int64) error {
	const maxInt64 = int64(^uint64(0) >> 1)
	if len(counts)%2 != 0 { return fmt.Errorf("%s invalid workspace reservation", operation) }
	var total int64
	for i := 0; i < len(counts); i += 2 {
		count, bytesPerItem := counts[i], counts[i+1]
		if count < 0 || bytesPerItem < 0 || (bytesPerItem != 0 && count > maxInt64/bytesPerItem) {
			return fmt.Errorf("%s workspace size overflow", operation)
		}
		amount := count * bytesPerItem
		if total > maxInt64-amount { return fmt.Errorf("%s workspace size overflow", operation) }
		total += amount
	}
	if context == nil { context = NewEvaluationContext() }
	if err := context.consumeBytes(total); err != nil { return fmt.Errorf("%s workspace: %w", operation, err) }
	return nil
}

func tableColumnNamesArgument(value Value, context *EvaluationContext, operation string) ([]string, error) {
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return nil, err }
	if value.Kind() == KindText {
		name, _ := value.Text()
		if err := context.consumeBytes(48); err != nil { return nil, fmt.Errorf("%s column names: %w", operation, err) }
		return []string{name}, nil
	}
	if value.Kind() != KindList { return nil, fmt.Errorf("%s columns: %w", operation, ErrTypeMismatch) }
	length, err := value.ListLengthWithContext(context)
	if err != nil { return nil, fmt.Errorf("%s columns: %w", operation, err) }
	if length > int64(int(^uint(0)>>1)) { return nil, ErrListTooLarge }
	if length > int64(^uint64(0)>>1)/48 { return nil, fmt.Errorf("%s column-name storage overflow", operation) }
	if err := context.consumeBytes(length * 48); err != nil { return nil, fmt.Errorf("%s column-name storage: %w", operation, err) }
	items, err := value.ListWithContext(context)
	if err != nil { return nil, fmt.Errorf("%s columns: %w", operation, err) }
	names := make([]string, len(items))
	for i, item := range items {
		name, ok := item.Text()
		if !ok { return nil, fmt.Errorf("%s column %d must be text", operation, i) }
		names[i] = name
	}
	return names, nil
}

func tableRemoveColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.RemoveColumns: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	if ctx == nil { ctx = NewEvaluationContext() }
	names, err := tableColumnNamesArgument(args[1], ctx, "Table.RemoveColumns"); if err != nil { return Value{}, err }
	mode := int64(0)
	if len(args) > 2 { mode, err = tableMissingFieldMode(args[2], "Table.RemoveColumns missingField"); if err != nil { return Value{}, err } }
	if err := reserveTableColumnWorkspace(ctx, "Table.RemoveColumns", int64(len(names)), 48, int64(len(table.columns)), 48); err != nil { return Value{}, err }
	remove := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" { return Value{}, fmt.Errorf("Table.RemoveColumns column name must not be empty") }
		if _, duplicate := remove[name]; duplicate { return Value{}, fmt.Errorf("Table.RemoveColumns duplicate column %q", name) }
		remove[name] = struct{}{}
	}
	columns := make([]TableColumn, 0, len(table.columns))
	for _, column := range table.columns { if _, found := remove[column.Name]; !found { columns = append(columns, column) } }
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.RemoveColumns"); err != nil { return Value{}, err }
	if mode == 0 {
		// Validate in caller-supplied order so the first reported missing
		// column is deterministic across Go map iteration orders.
		for _, name := range names {
			if tableColumnIndex(table.columns, name) < 0 {
				return Value{}, fmt.Errorf("Table.RemoveColumns: column %q not found", name)
			}
		}
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate(); if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner:inner, label:"Table.RemoveColumns", transformWithWorkingSet:func(row Value, rowContext *EvaluationContext, workingSet *tableWorkingSet)(Value,error){
			if fieldErr := reserveLazyProjectionRowInWorkingSet(workingSet, len(columns), "Table.RemoveColumns"); fieldErr != nil { return Value{}, fieldErr }
			fields, fieldErr := row.FieldsWithContext(rowContext); if fieldErr != nil { return Value{}, fieldErr }
			out := make([]RecordField, 0, len(columns))
			for _, field := range fields { if _, found := remove[field.Name]; !found { out = append(out, field) } }
			return RecordValue(out...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "RemoveColumns"; result.planDetails = fmt.Sprint(names); result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, columns, nil)
	return TableValue(result), nil
}

func tableRenameColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.RenameColumns: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	if ctx == nil { ctx = NewEvaluationContext() }
	pairCount, err := args[1].ListLengthWithContext(ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.RenameColumns renames: %w", err) }
	if pairCount > int64(int(^uint(0)>>1)) { return Value{}, ErrListTooLarge }
	if err := reserveTableColumnWorkspace(ctx, "Table.RenameColumns", pairCount, 64, int64(len(table.columns)), 64); err != nil { return Value{}, err }
	pairs, err := args[1].ListWithContext(ctx); if err != nil { return Value{}, err }
	mode := int64(0)
	if len(args) > 2 { mode, err = tableMissingFieldMode(args[2], "Table.RenameColumns missingField"); if err != nil { return Value{}, err } }
	if err := reserveTableColumnWorkspace(ctx, "Table.RenameColumns parsed pairs", int64(len(pairs)), 48); err != nil { return Value{}, err }
	renamePairs := make([][2]string, len(pairs))
	renames := make(map[string]string, len(pairs))
	targets := make(map[string]string, len(pairs))
	for i, pair := range pairs {
		pairLength, pairErr := pair.ListLengthWithContext(ctx)
		if pairErr != nil || pairLength != 2 { return Value{}, fmt.Errorf("Table.RenameColumns pair %d must contain old and new names", i) }
		if pairErr = ctx.consumeBytes(32); pairErr != nil { return Value{}, fmt.Errorf("Table.RenameColumns pair %d: %w", i, pairErr) }
		items, pairErr := pair.ListWithContext(ctx)
		if pairErr != nil || len(items) != 2 { return Value{}, fmt.Errorf("Table.RenameColumns pair %d must contain old and new names", i) }
		oldName, oldOK := items[0].Text(); newName, newOK := items[1].Text()
		if !oldOK || !newOK || oldName == "" || newName == "" { return Value{}, fmt.Errorf("Table.RenameColumns pair %d names must be non-empty text", i) }
		if _, duplicate := renames[oldName]; duplicate { return Value{}, fmt.Errorf("Table.RenameColumns duplicate source %q", oldName) }
		if previous, duplicate := targets[newName]; duplicate { return Value{}, fmt.Errorf("Table.RenameColumns sources %q and %q target the same name %q", previous, oldName, newName) }
		renames[oldName] = newName; targets[newName] = oldName
		renamePairs[i] = [2]string{oldName, newName}
	}
	existing := make(map[string]struct{}, len(table.columns))
	for _, column := range table.columns { existing[column.Name] = struct{}{} }
	active := make(map[string]string, len(renames))
	// Preserve the order of the M rename-pair list when validating missing
	// source columns. Iterating the Go map made diagnostics nondeterministic.
	for _, pair := range renamePairs {
		oldName, newName := pair[0], pair[1]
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
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.RenameColumns"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate(); if openErr != nil { return nil, openErr }
		return newLazyRecordProjectionIterator(inner, "Table.RenameColumns", len(columns), func(row Value, rowContext *EvaluationContext) ([]RecordField, error) {
			fields, fieldErr := row.FieldsWithContext(rowContext)
			if fieldErr != nil { return nil, fieldErr }
			for i := range fields {
				if renamed, found := active[fields[i].Name]; found { fields[i].Name = renamed }
			}
			return fields, nil
		}), nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "RenameColumns"; result.planDetails = fmt.Sprint(active); result.planSources = []*Table{table}
	lineageOverrides := make(map[string]string, len(active))
	for sourceName, outputName := range active {
		lineageOverrides[outputName] = sourceName
	}
	result.columnLineage = tableIdentityColumnLineage(table, columns, lineageOverrides)
	return TableValue(result), nil
}

func tableDuplicateColumn(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) != 3 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.DuplicateColumn: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	if ctx == nil { ctx = NewEvaluationContext() }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	sourceName, sourceOK := args[1].Text(); newName, newOK := args[2].Text()
	if !newOK || !sourceOK || newName == "" || sourceName == "" { return Value{}, fmt.Errorf("Table.DuplicateColumn requires non-empty column names") }
	if tableColumnIndex(table.columns, sourceName) < 0 { return Value{}, fmt.Errorf("Table.DuplicateColumn: source column %q not found", sourceName) }
	if tableColumnIndex(table.columns, newName) >= 0 { return Value{}, fmt.Errorf("Table.DuplicateColumn: output column %q already exists", newName) }
	staging := newRetainedByteReservation(ctx)
	defer releaseReservationAndInvalidate(staging, "Table.DuplicateColumn staging cleanup", &resultErr, func() { result = Value{} })
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.DuplicateColumn input schema snapshot"); err != nil { return Value{}, err }
	columns := table.Columns()
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	sourceColumn := columns[tableColumnIndex(columns, sourceName)]
	sourceColumn.Name = newName
	if err := reserveLazyProjectionSchema(ctx, len(columns)+1, "Table.DuplicateColumn"); err != nil { return Value{}, err }
	// Allocate the exact output schema length. append could grow capacity
	// geometrically beyond the schema slots admitted by the reservation.
	outputColumns := make([]TableColumn, len(columns)+1)
	copy(outputColumns, columns)
	outputColumns[len(columns)] = sourceColumn
	columns = outputColumns
	lazy, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate(); if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner:inner, label:"Table.DuplicateColumn", transformWithWorkingSet:func(row Value, rowContext *EvaluationContext, workingSet *tableWorkingSet)(Value,error){
			if fieldErr := reserveLazyProjectionRowInWorkingSet(workingSet, len(table.columns)+1, "Table.DuplicateColumn"); fieldErr != nil { return Value{}, fieldErr }
			fields, fieldErr := row.FieldsWithContext(rowContext); if fieldErr != nil { return Value{}, fieldErr }
			var value Value
			found := false
			for _, field := range fields { if field.Name == sourceName { value, found = field.Value, true; break } }
			if !found { return Value{}, fmt.Errorf("source row is missing column %q", sourceName) }
			fields = append(fields, RecordField{Name:newName, Value:value})
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	lazy.planOperation = "DuplicateColumn"; lazy.planDetails = sourceName+" -> "+newName; lazy.planSources = []*Table{table}
	lazy.columnLineage = tableIdentityColumnLineage(table, columns, map[string]string{newName: sourceName})
	return TableValue(lazy), nil
}
