package runtime

import (
	"fmt"
)

// recordAdvancedFunctions contains record operations whose behavior is shared
// by the M standard library and the table runtime.
func recordAdvancedFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunctionWithOptional("Record.ReorderFields", []string{"record", "fieldOrder", "missingField"}, []int{2}, reorderRecordFields),
		stdlibFunctionWithOptional("Record.TransformFields", []string{"record", "transformOperations", "defaultTransformation"}, []int{2}, transformRecordFields),
		stdlibFunction("Record.ToTable", []string{"record"}, nil, recordToTable),
		stdlibFunction("Record.FromTable", []string{"table"}, tableUnary, recordFromTable),
	}
}

func reorderRecordFields(args []Value, context *EvaluationContext) (Value, error) {
	fields, err := args[0].FieldsWithContext(context)
	if err != nil { return Value{}, err }
	names, err := textList(args[1], context)
	if err != nil { return Value{}, err }
	policy := "Error"
	if len(args) > 2 && args[2].Kind() != KindNull {
		policy, err = missingFieldPolicy(args[2])
		if err != nil { return Value{}, err }
	}
	byName := make(map[string]Value, len(fields))
	for _, field := range fields { byName[field.Name] = field.Value }
	out := make([]RecordField, 0, len(fields)+len(names))
	seen := make(map[string]struct{}, len(fields)+len(names))
	for _, name := range names {
		if _, duplicate := seen[name]; duplicate { return Value{}, fmt.Errorf("Record.ReorderFields: duplicate field %q", name) }
		seen[name] = struct{}{}
		value, found := byName[name]
		if !found {
			switch policy {
			case "Ignore": continue
			case "UseNull": value = NullValue()
			default: return Value{}, fmt.Errorf("Record.ReorderFields: field %q not found", name)
			}
		}
		out = append(out, RecordField{Name:name, Value:value})
	}
	for _, field := range fields {
		if _, included := seen[field.Name]; !included { out = append(out, field) }
	}
	return RecordValue(out...)
}

func missingFieldPolicy(value Value) (string, error) {
	if number, ok := value.Number(); ok && number.IsInt() && number.Num().IsInt64() {
		switch number.Num().Int64() {
		case 0: return "Error", nil
		case 1: return "Ignore", nil
		case 2: return "UseNull", nil
		}
	}
	name, ok := value.Text()
	if !ok { return "", fmt.Errorf("%w: missingField must be a MissingField constant", ErrTypeMismatch) }
	switch name {
	case "Error", "MissingField.Error": return "Error", nil
	case "Ignore", "MissingField.Ignore": return "Ignore", nil
	case "UseNull", "MissingField.UseNull": return "UseNull", nil
	default: return "", fmt.Errorf("unknown missing-field policy %q", name)
	}
}

type recordTransformOperation struct {
	fieldName string
	transform Value
	newName string
}

func transformRecordFields(args []Value, context *EvaluationContext) (Value, error) {
	fields, err := args[0].FieldsWithContext(context)
	if err != nil { return Value{}, err }
	operations, err := args[1].ListWithContext(context)
	if err != nil { return Value{}, err }
	parsed := make(map[string]recordTransformOperation, len(operations))
	for i, operation := range operations {
		items, itemErr := operation.ListWithContext(context)
		if itemErr != nil || (len(items) != 2 && len(items) != 3) {
			return Value{}, fmt.Errorf("Record.TransformFields operation %d must contain {fieldName, transformation[, newFieldName]}", i)
		}
		name, ok := items[0].Text()
		if !ok { return Value{}, fmt.Errorf("Record.TransformFields operation %d field name must be text", i) }
		if _, exists := parsed[name]; exists { return Value{}, fmt.Errorf("Record.TransformFields: field %q has multiple operations", name) }
		if items[1].Kind() != KindFunction { return Value{}, fmt.Errorf("Record.TransformFields operation %d transformation must be a function", i) }
		newName := name
		if len(items) == 3 {
			newName, ok = items[2].Text()
			if !ok { return Value{}, fmt.Errorf("Record.TransformFields operation %d new field name must be text", i) }
		}
		parsed[name] = recordTransformOperation{fieldName:name, transform:items[1], newName:newName}
	}
	byName := make(map[string]struct{}, len(fields))
	for _, field := range fields { byName[field.Name] = struct{}{} }
	for name := range parsed { if _, found := byName[name]; !found { return Value{}, fmt.Errorf("Record.TransformFields: field %q not found", name) } }
	var defaultTransform Value
	hasDefault := len(args) > 2 && args[2].Kind() != KindNull
	if hasDefault {
		if args[2].Kind() != KindFunction { return Value{}, fmt.Errorf("Record.TransformFields defaultTransformation must be a function") }
		defaultTransform = args[2]
	}
	out := make([]RecordField, len(fields))
	for i, field := range fields {
		op, selected := parsed[field.Name]
		transform := defaultTransform
		newName := field.Name
		if selected { transform, newName = op.transform, op.newName }
		value := field.Value
		if selected || hasDefault {
			value, err = invokeMFunction(transform, []Value{field.Value}, context)
			if err != nil { return Value{}, fmt.Errorf("Record.TransformFields field %q: %w", field.Name, err) }
		}
		out[i] = RecordField{Name:newName, Value:value}
	}
	return RecordValue(out...)
}

func invokeMFunction(function Value, arguments []Value, context *EvaluationContext) (Value, error) {
	callable, ok := function.Function()
	if !ok { return Value{}, ErrTypeMismatch }
	if closure, ok := callable.(*Closure); ok { return closure.InvokeWithContext(arguments, context) }
	if native, ok := callable.(*NativeFunction); ok { return native.Invoke(arguments, context) }
	result := callable.Call(arguments)
	if result.Kind() == KindError { return Value{}, mErrorFromValue(result) }
	if !result.IsValid() { return Value{}, fmt.Errorf("function returned an invalid value") }
	return result, nil
}

func recordToTable(args []Value, context *EvaluationContext) (Value, error) {
	fields, err := args[0].FieldsWithContext(context)
	if err != nil { return Value{}, err }
	rows := make([]Value, len(fields))
	for i, field := range fields {
		row, rowErr := RecordValue(
			RecordField{Name:"Name", Value:TextValue(field.Name)},
			RecordField{Name:"Value", Value:field.Value},
		)
		if rowErr != nil { return Value{}, rowErr }
		rows[i] = row
	}
	table, err := NewTable([]TableColumn{{Name:"Name", TypeName:"text"}, {Name:"Value", TypeName:"any"}}, rows)
	if err != nil { return Value{}, err }
	return TableValue(table), nil
}

func recordFromTable(args []Value, context *EvaluationContext) (Value, error) {
	table, ok := args[0].Table()
	if !ok { return Value{}, ErrTypeMismatch }
	if table == nil { return Value{}, fmt.Errorf("Record.FromTable: nil table") }
	if tableColumnIndex(table.columns, "Name") < 0 || tableColumnIndex(table.columns, "Value") < 0 {
		return Value{}, fmt.Errorf("Record.FromTable requires Name and Value columns")
	}
	materialized, err := table.Materialize(context, 0)
	if err != nil { return Value{}, err }
	fields := make([]RecordField, 0, len(materialized.rows))
	seen := make(map[string]struct{}, len(materialized.rows))
	for i, row := range materialized.rows {
		nameValue, found, fieldErr := row.FieldWithContext("Name", context)
		if fieldErr != nil { return Value{}, fieldErr }
		if !found { return Value{}, fmt.Errorf("Record.FromTable row %d is missing Name", i) }
		name, ok := nameValue.Text()
		if !ok { return Value{}, fmt.Errorf("Record.FromTable row %d Name must be text", i) }
		if _, duplicate := seen[name]; duplicate { return Value{}, fmt.Errorf("Record.FromTable duplicate field name %q", name) }
		seen[name] = struct{}{}
		value, found, fieldErr := row.FieldWithContext("Value", context)
		if fieldErr != nil { return Value{}, fieldErr }
		if !found { return Value{}, fmt.Errorf("Record.FromTable row %d is missing Value", i) }
		fields = append(fields, RecordField{Name:name, Value:value})
	}
	return RecordValue(fields...)
}
