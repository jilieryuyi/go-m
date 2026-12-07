package runtime

import "fmt"

// tableTransformColumns implements the M Table.TransformColumns signature,
// including its optional default transformation and missing-field policy.
func tableTransformColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.TransformColumns: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	if ctx == nil { ctx = NewEvaluationContext() }
	// Do not inspect or materialize caller-owned operation arguments after
	// cancellation has already been requested.
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	operationCount, err := args[1].ListLengthWithContext(ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.TransformColumns operations: %w", err) }
	if operationCount > int64(int(^uint(0)>>1)) { return Value{}, ErrListTooLarge }
	if err := reserveTableColumnWorkspace(ctx, "Table.TransformColumns operations", operationCount, 72, int64(len(table.columns)), 64); err != nil { return Value{}, err }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	items, err := args[1].ListWithContext(ctx)
	if err != nil { return Value{}, err }
	operations := make([]TableColumnTransform, len(items))
	for i, item := range items {
		if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
		pairLength, pairErr := item.ListLengthWithContext(ctx)
		if pairErr != nil || pairLength < 2 || pairLength > 3 { return Value{}, fmt.Errorf("Table.TransformColumns operation %d must contain two or three values", i) }
		if err := reserveTableColumnWorkspace(ctx, "Table.TransformColumns operation pair", pairLength, 32); err != nil { return Value{}, err }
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

	// Cell transformations retain the original field identity. The shared
	// builder also handles schemas extended by MissingField.UseNull without
	// inventing source dependencies for those newly introduced fields.
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return TableValue(result), nil
}
