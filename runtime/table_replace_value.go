package runtime

import (
	"fmt"
)

// mValuesEqual implements scalar M equality for the value kinds accepted by
// Replacer.ReplaceValue. Compound values are compared structurally by their
// deterministic representation until the runtime exposes a shared comparer.
func mValuesEqual(left, right Value) bool {
	if left.Kind() != right.Kind() { return false }
	switch left.Kind() {
	case KindNull:
		return true
	case KindLogical:
		return left.logical == right.logical
	case KindNumber:
		if left.number == nil || right.number == nil { return left.number == nil && right.number == nil }
		return left.number.Cmp(right.number) == 0
	case KindText:
		return left.text == right.text
	case KindList, KindRecord:
		return left.String() == right.String()
	default:
		return false
	}
}

func tableReplaceValue(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 5 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.ReplaceValue: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	replacer := args[3]
	if replacer.Kind() != KindFunction { return Value{}, fmt.Errorf("Table.ReplaceValue replacer must be a function") }
	columns, err := textListOrSingle(args[4], context)
	if err != nil { return Value{}, fmt.Errorf("Table.ReplaceValue columnsToSearch: %w", err) }
	if len(columns) == 0 { return Value{}, fmt.Errorf("Table.ReplaceValue requires at least one column") }
	selected := make(map[string]struct{}, len(columns))
	for _, name := range columns {
		if name == "" { return Value{}, fmt.Errorf("Table.ReplaceValue column name must not be empty") }
		if _, duplicate := selected[name]; duplicate { return Value{}, fmt.Errorf("Table.ReplaceValue duplicate column %q", name) }
		selected[name] = struct{}{}
		if tableColumnIndex(table.columns, name) < 0 { return Value{}, fmt.Errorf("Table.ReplaceValue: column %q not found", name) }
	}
	result, err := NewLazyTable(table.Columns(), func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil { return nil, openErr }
		return &transformTableIterator{inner: inner, label: "Table.ReplaceValue", transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
			fields, fieldErr := row.FieldsWithContext(rowContext)
			if fieldErr != nil { return Value{}, fieldErr }
			for i := range fields {
				if _, found := selected[fields[i].Name]; !found { continue }
				arguments := [3]Value{fields[i].Value, args[1], args[2]}
				if reserveErr := reserveCallbackArgumentBytes(rowContext, int64(len(arguments)), "Table.ReplaceValue replacer"); reserveErr != nil { return Value{}, fmt.Errorf("column %q arguments: %w", fields[i].Name, reserveErr) }
				replaced, callErr := invokeHostFunction(replacer, arguments[:], rowContext)
				if callErr != nil { return Value{}, fmt.Errorf("column %q: %w", fields[i].Name, callErr) }
				fields[i].Value = replaced
			}
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "ReplaceValue"
	result.planDetails = fmt.Sprintf("columns=%v", columns)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return TableValue(result), nil
}

