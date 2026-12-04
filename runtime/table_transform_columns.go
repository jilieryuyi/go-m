package runtime

import "fmt"

// tableTransformColumns implements the M Table.TransformColumns signature,
// including its optional default transformation and missing-field policy.
func tableTransformColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.TransformColumns: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	items, err := args[1].ListWithContext(ctx); if err != nil { return Value{}, err }
	operations := make([]TableColumnTransform, len(items))
	for i, item := range items {
		pair, pairErr := item.ListWithContext(ctx)
		if pairErr != nil || len(pair) < 2 || len(pair) > 3 { return Value{}, fmt.Errorf("Table.TransformColumns operation %d must contain two or three values", i) }
		name, nameOK := pair[0].Text()
		if !nameOK || pair[1].Kind() != KindFunction { return Value{}, fmt.Errorf("Table.TransformColumns operation %d requires a text column and function", i) }
		operations[i] = TableColumnTransform{Column:name, Function:pair[1]}
		if len(pair) == 3 {
			typeInfo, typeOK := pair[2].TypeInfo()
			if !typeOK { return Value{}, fmt.Errorf("Table.TransformColumns operation %d output type must be a type value", i) }
			operations[i].Type = &typeInfo
			operations[i].TypeName = typeInfo.String()
		}
	}
	defaultTransform := Value{}
	if len(args) > 2 { defaultTransform = args[2] }
	missingMode := int64(0)
	if len(args) > 3 { missingMode, err = tableMissingFieldMode(args[3], "Table.TransformColumns missingField"); if err != nil { return Value{}, err } }
	result, err := table.TransformColumnsWithMissingFieldLazy(operations, defaultTransform, missingMode)
	if err != nil { return Value{}, err }

	// TransformColumns changes cell values, not the identity or order of
	// existing columns. Record that direct dependency for query-plan consumers.
	// MissingField.UseNull may append optional columns with no source column;
	// those intentionally have no source lineage entry.
	sourceNames := make(map[string]struct{}, len(table.columns))
	for _, column := range table.columns {
		sourceNames[column.Name] = struct{}{}
	}
	sourceOperation := table.planNode().Operation
	lineage := make([]ColumnLineage, 0, len(result.columns))
	for _, column := range result.columns {
		if _, exists := sourceNames[column.Name]; !exists {
			continue
		}
		lineage = append(lineage, ColumnLineage{
			OutputName: column.Name,
			SourceName: column.Name,
			SourceOperation: sourceOperation,
		})
	}
	result.columnLineage = lineage
	return TableValue(result), nil
}
