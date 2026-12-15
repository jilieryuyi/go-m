package semantic

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

// specializeTableBuiltinInvocation refines the generic table<T> result when
// the invocation has statically-known column arguments. Dynamic arguments
// deliberately retain the conservative generic result.
func (in *typeInferencer) specializeTableBuiltinInvocation(
	invocation *ast.InvokeExpr,
	parameters []FunctionTypeParameter,
	actualTypes map[*ast.Argument]Type,
	fallback Type,
) Type {
	name, identifier := builtinInvocationName(invocation)
	if name == "" || in.resolution == nil {
		return fallback
	}
	binding := in.resolution.NodeBindings[identifier]
	if binding == nil || binding.Symbol == nil || binding.Symbol.Kind != SymbolBuiltin || binding.Symbol.Builtin == nil {
		return fallback
	}
	arguments, _, _ := bindInvocationArguments(invocation.Arguments, parameters)
	byName := make(map[string]*ast.Argument, len(arguments))
	for _, argument := range arguments {
		if argument.argument != nil && argument.parameter >= 0 && argument.parameter < len(parameters) {
			byName[parameters[argument.parameter].Name] = argument.argument
		}
	}
	if name == "Table.Combine" {
		tablesArgument := byName["tables"]
		if tablesArgument == nil {
			return fallback
		}
		items, static := staticListItems(tablesArgument.Value)
		if !static {
			return fallback
		}
		tables := make([]Type, 0, len(items))
		for _, item := range items {
			tables = append(tables, in.infer(item))
		}
		var columns []string
		if columnsArgument := byName["columns"]; columnsArgument != nil {
			var columnsStatic bool
			columns, columnsStatic = staticTextList(columnsArgument.Value)
			if !columnsStatic {
				return fallback
			}
		}
		result, err := CombineTableSchemas(tables, columns)
		if err != nil {
			in.addDiagnostic(fmt.Sprintf("%s schema inference failed: %v", name, err), invocation.GetSpan())
			return UnknownType()
		}
		return result
	}
	tableArgument := byName["table"]
	if tableArgument == nil {
		tableArgument = byName["table1"]
	}
	if tableArgument == nil {
		return fallback
	}
	source, ok := actualTypes[tableArgument]
	if !ok {
		source = in.infer(tableArgument.Value)
	}

	var result Type
	var err error
	switch name {
	case "Table.SelectRows":
		conditionArgument := byName["condition"]
		if conditionArgument == nil {
			return fallback
		}
		row, rowErr := tableRowRecord(source)
		if rowErr != nil {
			return fallback
		}
		clearInferredExpressionTypes(in.result, conditionArgument.Value)
		condition := in.inferArgument(conditionArgument.Value, callbackContextTypeWithReturn(row, primitive("logical")))
		if condition.Kind != TypeFunction {
			return fallback
		}
		return cloneType(source)
	case "Table.TransformRows":
		transformArgument := byName["transform"]
		if transformArgument == nil {
			return fallback
		}
		row, rowErr := tableRowRecord(source)
		if rowErr != nil {
			return fallback
		}
		context := callbackContextType(row)
		clearInferredExpressionTypes(in.result, transformArgument.Value)
		transform := in.inferArgument(transformArgument.Value, context)
		if transform.Kind != TypeFunction || transform.Return == nil {
			return fallback
		}
		return Type{Kind: TypeList, Item: typePointer(cloneType(*transform.Return))}
	case "Table.Group":
		keyArgument, aggregateArgument := byName["key"], byName["aggregatedColumns"]
		if keyArgument == nil || aggregateArgument == nil {
			return fallback
		}
		keys, keysStatic := staticTextOrList(keyArgument.Value)
		aggregateItems, aggregatesStatic := staticListItems(aggregateArgument.Value)
		if !keysStatic || !aggregatesStatic {
			return fallback
		}
		row, rowErr := tableRowRecord(source)
		if rowErr != nil {
			return fallback
		}
		groupRows := Type{Kind: TypeTable, Row: typePointer(cloneType(row))}
		aggregations := make([]TableGroupColumn, 0, len(aggregateItems))
		for _, item := range aggregateItems {
			parts, valid := staticListItems(item)
			if !valid || (len(parts) != 2 && len(parts) != 3) {
				return fallback
			}
			columnName, nameStatic := staticText(parts[0])
			if !nameStatic {
				return fallback
			}
			columnType := UnknownType()
			if len(parts) == 3 {
				var typeStatic bool
				columnType, typeStatic = in.staticMType(parts[2])
				if !typeStatic {
					return fallback
				}
			} else {
				clearInferredExpressionTypes(in.result, parts[1])
				callback := in.inferArgument(parts[1], callbackContextType(groupRows))
				if callback.Kind == TypeFunction && callback.Return != nil {
					columnType = cloneType(*callback.Return)
				}
			}
			aggregations = append(aggregations, TableGroupColumn{Name: columnName, Type: columnType})
		}
		result, err = GroupTableSchema(source, keys, aggregations)
	case "Table.TransformColumns":
		if missingArgument := byName["missingField"]; missingArgument != nil {
			if _, static := staticIdentifier(missingArgument.Value); !static {
				return fallback
			}
		}
		operationsArgument := byName["transformOperations"]
		if operationsArgument == nil {
			return fallback
		}
		items, static := staticListItems(operationsArgument.Value)
		if !static {
			return fallback
		}
		row, rowErr := tableRowRecord(source)
		if rowErr != nil {
			return fallback
		}
		transforms := make([]TableColumnTransform, 0, len(items))
		transformedNames := make(map[string]struct{}, len(items))
		for _, item := range items {
			parts, valid := staticListItems(item)
			if !valid || (len(parts) != 2 && len(parts) != 3) {
				return fallback
			}
			columnName, nameStatic := staticText(parts[0])
			if !nameStatic {
				return fallback
			}
			field, fieldExists := findTypeField(row.Fields, columnName)
			clearInferredExpressionTypes(in.result, parts[1])
			var callback Type
			if fieldExists {
				callback = in.inferArgument(parts[1], callbackContextType(field.Type))
			} else {
				callback = in.infer(parts[1])
			}
			if callback.Kind != TypeFunction || callback.Return == nil {
				return fallback
			}
			columnType := cloneType(*callback.Return)
			if len(parts) == 3 {
				declared, typeStatic := in.staticMType(parts[2])
				if !typeStatic {
					return fallback
				}
				if declared.Kind != TypeUnknown {
					columnType = declared
				}
			}
			transformedNames[columnName] = struct{}{}
			transforms = append(transforms, TableColumnTransform{Name: columnName, Type: columnType})
		}
		if defaultArgument := byName["defaultTransformation"]; defaultArgument != nil {
			defaultType, exists := actualTypes[defaultArgument]
			if !exists {
				defaultType = in.infer(defaultArgument.Value)
			}
			if defaultType.Kind != TypeNull {
				for _, field := range row.Fields {
					if _, explicitlyTransformed := transformedNames[field.Name]; explicitlyTransformed {
						continue
					}
					clearInferredExpressionTypes(in.result, defaultArgument.Value)
					defaultCallback := in.inferArgument(defaultArgument.Value, callbackContextType(field.Type))
					if defaultCallback.Kind != TypeFunction || defaultCallback.Return == nil {
						return fallback
					}
					transforms = append(transforms, TableColumnTransform{Name: field.Name, Type: cloneType(*defaultCallback.Return)})
				}
			}
		}
		result, err = TransformTableColumnSchemasWithMissingPolicy(source, transforms, staticMissingFieldPolicy(byName["missingField"]))
	case "Table.SelectColumns", "Table.RemoveColumns":
		columnArgument := byName["columns"]
		if columnArgument == nil {
			return fallback
		}
		columns, static := staticTextList(columnArgument.Value)
		if !static {
			return fallback
		}
		if name == "Table.SelectColumns" {
			result, err = SelectTableColumnsWithMissingPolicy(source, columns, staticMissingFieldPolicy(byName["missingField"]))
		} else {
			result, err = RemoveTableColumnsWithMissingPolicy(source, columns, staticMissingFieldPolicy(byName["missingField"]))
		}
	case "Table.RenameColumns":
		renameArgument := byName["renames"]
		if renameArgument == nil {
			return fallback
		}
		renames, static := staticTextPairs(renameArgument.Value)
		if !static {
			return fallback
		}
		result, err = RenameTableColumnsWithMissingPolicy(source, renames, staticMissingFieldPolicy(byName["missingField"]))
	case "Table.TransformColumnTypes":
		transformArgument := byName["transformOperations"]
		if transformArgument == nil {
			return fallback
		}
		changes, static := in.staticTypeChanges(transformArgument.Value)
		if !static {
			return fallback
		}
		result, err = TransformTableColumnTypesWithMissingPolicy(source, changes, staticMissingFieldPolicy(byName["missingField"]))
	case "Table.ReorderColumns":
		orderArgument := byName["columnOrder"]
		if orderArgument == nil {
			return fallback
		}
		columns, static := staticTextList(orderArgument.Value)
		if !static {
			return fallback
		}
		result, err = ReorderTableColumnsWithMissingPolicy(source, columns, staticMissingFieldPolicy(byName["missingField"]))
	case "Table.ExpandRecordColumn":
		columnArgument := byName["column"]
		fieldsArgument := byName["fieldNames"]
		if columnArgument == nil || fieldsArgument == nil {
			return fallback
		}
		column, columnStatic := staticText(columnArgument.Value)
		fields, fieldsStatic := staticTextList(fieldsArgument.Value)
		if !columnStatic || !fieldsStatic {
			return fallback
		}
		newNames, namesStatic := staticOptionalTextList(byName["newColumnNames"])
		if !namesStatic {
			return fallback
		}
		result, err = ExpandTableRecordColumn(source, column, fields, newNames)
	case "Table.ExpandListColumn":
		columnArgument := byName["column"]
		if columnArgument == nil {
			return fallback
		}
		column, static := staticText(columnArgument.Value)
		if !static {
			return fallback
		}
		result, err = ExpandTableListColumn(source, column)
	case "Table.NestedJoin", "Table.Join":
		leftKeyArgument, rightKeyArgument := byName["key1"], byName["key2"]
		rightTableArgument := byName["table2"]
		if leftKeyArgument == nil || rightKeyArgument == nil || rightTableArgument == nil {
			return fallback
		}
		leftKeys, leftStatic := staticTextOrList(leftKeyArgument.Value)
		rightKeys, rightStatic := staticTextOrList(rightKeyArgument.Value)
		if !leftStatic || !rightStatic {
			return fallback
		}
		rightTable, exists := actualTypes[rightTableArgument]
		if !exists {
			rightTable = in.infer(rightTableArgument.Value)
		}
		if name == "Table.NestedJoin" {
			newColumnArgument := byName["newColumnName"]
			if newColumnArgument == nil {
				return fallback
			}
			newColumn, static := staticText(newColumnArgument.Value)
			if !static {
				return fallback
			}
			result, err = NestedJoinTableSchemas(source, rightTable, leftKeys, rightKeys, newColumn)
		} else {
			result, err = JoinTableSchemas(source, rightTable, leftKeys, rightKeys)
		}
	case "Table.AddIndexColumn":
		nameArgument := byName["newColumnName"]
		if nameArgument == nil {
			return fallback
		}
		columnName, static := staticText(nameArgument.Value)
		if !static {
			return fallback
		}
		columnType := primitive("number")
		if typeArgument := byName["columnType"]; typeArgument != nil {
			var ok bool
			columnType, ok = in.staticMType(typeArgument.Value)
			if !ok {
				return fallback
			}
		}
		result, err = AddTableIndexColumnWithType(source, columnName, columnType)
	case "Table.AddColumn":
		nameArgument := byName["newColumnName"]
		generatorArgument := byName["columnGenerator"]
		if nameArgument == nil || generatorArgument == nil {
			return fallback
		}
		columnName, static := staticText(nameArgument.Value)
		if !static {
			return fallback
		}
		row, rowErr := tableRowRecord(source)
		if rowErr != nil {
			return fallback
		}
		clearInferredExpressionTypes(in.result, generatorArgument.Value)
		generator := in.inferArgument(generatorArgument.Value, callbackContextType(row))
		if generator.Kind != TypeFunction || generator.Return == nil {
			return fallback
		}
		columnType := cloneType(*generator.Return)
		if declaredArgument := byName["columnType"]; declaredArgument != nil {
			if declared, ok := in.staticMType(declaredArgument.Value); ok {
				if declared.Kind != TypeUnknown {
					if !IsAssignable(*generator.Return, declared) {
						in.addDiagnostic("Table.AddColumn generator result "+generator.Return.String()+" is not assignable to declared column type "+declared.String(), declaredArgument.GetSpan())
						return UnknownType()
					}
					columnType = declared
				}
			}
		}
		result, err = AddTableColumn(source, columnName, columnType)
	default:
		return fallback
	}
	if err != nil {
		in.addDiagnostic(fmt.Sprintf("%s schema inference failed: %v", name, err), invocation.GetSpan())
		return UnknownType()
	}
	return result
}

func builtinInvocationName(invocation *ast.InvokeExpr) (string, *ast.Identifier) {
	if invocation == nil {
		return "", nil
	}
	expression := invocation.Function
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	identifier, ok := expression.(*ast.Identifier)
	if !ok || identifier == nil {
		return "", nil
	}
	return identifier.Name, identifier
}

func staticText(expression ast.Expr) (string, bool) {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	literal, ok := expression.(*ast.Literal)
	if !ok || literal == nil || literal.Kind != token.Text {
		return "", false
	}
	return literal.Value, true
}

func staticTextList(expression ast.Expr) ([]string, bool) {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	list, ok := expression.(*ast.ListExpr)
	if !ok || list == nil {
		return nil, false
	}
	result := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		value, ok := staticText(item)
		if !ok {
			return nil, false
		}
		result = append(result, value)
	}
	return result, true
}

func staticTextPairs(expression ast.Expr) ([][2]string, bool) {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	list, ok := expression.(*ast.ListExpr)
	if !ok || list == nil {
		return nil, false
	}
	result := make([][2]string, 0, len(list.Items))
	for _, item := range list.Items {
		pair, ok := staticTextList(item)
		if !ok || len(pair) != 2 {
			return nil, false
		}
		result = append(result, [2]string{pair[0], pair[1]})
	}
	return result, true
}

func unwrapParenthesized(expression ast.Expr) ast.Expr {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			return expression
		}
		expression = parenthesized.Expression
	}
}

func staticMissingFieldPolicy(argument *ast.Argument) string {
	if argument == nil {
		return ""
	}
	value, ok := staticIdentifier(argument.Value)
	if !ok {
		return ""
	}
	return value
}

func staticTextOrList(expression ast.Expr) ([]string, bool) {
	if value, ok := staticText(expression); ok {
		return []string{value}, true
	}
	return staticTextList(expression)
}

// callbackContextType creates the one-argument function contract used by M
// each-expressions and explicit lambdas in table callbacks.
func callbackContextType(parameter Type) Type {
	return callbackContextTypeWithReturn(parameter, UnknownType())
}

func callbackContextTypeWithReturn(parameter, result Type) Type {
	return Type{
		Kind:       TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "_", Type: cloneType(parameter)}},
		Return:     typePointer(cloneType(result)),
	}
}

// clearInferredExpressionTypes invalidates a previously context-free inference
// of a callback subtree so that its implicit parameter can be rebound safely.
func clearInferredExpressionTypes(result *TypeInference, expression ast.Expr) {
	if result == nil || expression == nil {
		return
	}
	delete(result.Types, expression)
	switch node := expression.(type) {
	case *ast.ParenthesizedExpr:
		clearInferredExpressionTypes(result, node.Expression)
	case *ast.LetExpr:
		for _, binding := range node.Bindings {
			if binding != nil {
				clearInferredExpressionTypes(result, binding.Value)
			}
		}
		clearInferredExpressionTypes(result, node.In)
	case *ast.IfExpr:
		clearInferredExpressionTypes(result, node.Condition)
		clearInferredExpressionTypes(result, node.Then)
		clearInferredExpressionTypes(result, node.Else)
	case *ast.UnaryExpr:
		clearInferredExpressionTypes(result, node.Operand)
	case *ast.BinaryExpr:
		clearInferredExpressionTypes(result, node.Left)
		clearInferredExpressionTypes(result, node.Right)
	case *ast.EachExpr:
		clearInferredExpressionTypes(result, node.Expression)
	case *ast.FunctionExpr:
		clearInferredExpressionTypes(result, node.Body)
	case *ast.InvokeExpr:
		clearInferredExpressionTypes(result, node.Function)
		for _, argument := range node.Arguments {
			if argument != nil {
				clearInferredExpressionTypes(result, argument.Value)
			}
		}
	case *ast.FieldAccessExpr:
		clearInferredExpressionTypes(result, node.Target)
	case *ast.ProjectionExpr:
		clearInferredExpressionTypes(result, node.Target)
	case *ast.ItemAccessExpr:
		clearInferredExpressionTypes(result, node.Target)
		clearInferredExpressionTypes(result, node.Item)
	case *ast.ListExpr:
		for _, item := range node.Items {
			clearInferredExpressionTypes(result, item)
		}
	case *ast.ListRangeExpr:
		clearInferredExpressionTypes(result, node.Start)
		clearInferredExpressionTypes(result, node.End)
	case *ast.RecordExpr:
		for _, field := range node.Fields {
			if field != nil {
				clearInferredExpressionTypes(result, field.Value)
			}
		}
	case *ast.MetadataExpr:
		clearInferredExpressionTypes(result, node.Expression)
		clearInferredExpressionTypes(result, node.Metadata)
	case *ast.AsExpr:
		clearInferredExpressionTypes(result, node.Expression)
	case *ast.IsExpr:
		clearInferredExpressionTypes(result, node.Expression)
	case *ast.ErrorExpr:
		clearInferredExpressionTypes(result, node.Reason)
	case *ast.TryExpr:
		clearInferredExpressionTypes(result, node.Expression)
		clearInferredExpressionTypes(result, node.Otherwise)
		clearInferredExpressionTypes(result, node.Catch)
	case *ast.SectionAccessExpr:
		clearInferredExpressionTypes(result, node.Section)
	}
}

// inferTableConstructor infers #table({"Col", ...}, {{...}, ...}) intrinsic
// invocations whose columns and rows are statically shaped.
func (in *typeInferencer) inferTableConstructor(invocation *ast.InvokeExpr) (Type, bool) {
	if invocation == nil || len(invocation.Arguments) != 2 {
		return Type{}, false
	}
	literal, ok := invocation.Function.(*ast.Literal)
	if !ok || literal == nil || literal.Kind != token.IntrinsicKeyword || literal.Value != "#table" {
		return Type{}, false
	}
	columnsArg := invocation.Arguments[0]
	rowsArg := invocation.Arguments[1]
	if columnsArg == nil || rowsArg == nil {
		return Type{}, false
	}
	var columns []string
	if names, ok := staticTextList(columnsArg.Value); ok {
		columns = names
	} else {
		items, ok := staticListItems(columnsArg.Value)
		if !ok {
			return Type{}, false
		}
		for _, item := range items {
			parts, valid := staticListItems(item)
			if !valid || len(parts) == 0 {
				return Type{}, false
			}
			name, nameStatic := staticText(parts[0])
			if !nameStatic {
				return Type{}, false
			}
			columns = append(columns, name)
		}
	}
	rowItems, ok := staticListItems(rowsArg.Value)
	if !ok {
		for _, item := range rowItems {
			in.infer(item)
		}
		return Type{}, false
	}
	columnTypes := make([]Type, len(columns))
	for index := range columnTypes {
		columnTypes[index] = UnknownType()
	}
	seenRows := false
	for _, row := range staticRows(rowItems) {
		parts, valid := staticListItems(row)
		if !valid {
			return Type{}, false
		}
		for index := 0; index < len(columns) && index < len(parts); index++ {
			valueType := in.infer(parts[index])
			if !seenRows {
				columnTypes[index] = valueType
			} else if columnTypes[index].Kind == TypeUnknown {
				columnTypes[index] = valueType
			} else if valueType.Kind != TypeUnknown {
				columnTypes[index] = in.commonTypeNoDiagnostic(columnTypes[index], valueType)
			}
		}
		seenRows = true
	}
	fields := make([]TypeField, len(columns))
	for index, name := range columns {
		fields[index] = TypeField{Name: name, Type: columnTypes[index]}
	}
	return Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: fields})}, true
}

func staticRows(items []ast.Expr) []ast.Expr {
	return items
}
