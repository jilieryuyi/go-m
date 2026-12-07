package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableViewHandlers is the validated, immutable handler snapshot captured by a
// Table.View result. Only handlers with an implemented execution contract are
// accepted; unknown handlers remain inert for forward compatibility.
type tableViewHandlers struct {
	onAccess Value
	getRows  Value
}

// invokeTableViewFunction invokes a handler without discarding native/closure
// errors or the caller's evaluation context.
func invokeTableViewFunction(handler Value, context *EvaluationContext) (Value, error) {
	if handler.Kind() != KindFunction {
		return Value{}, fmt.Errorf("Table.View handler must be a function")
	}
	if native, ok := handler.function.(*NativeFunction); ok {
		return native.Invoke(nil, context)
	}
	if closure, ok := handler.function.(*Closure); ok {
		return closure.InvokeWithContext(nil, context)
	}
	value := handler.function.Call(nil)
	if err, ok := value.Error(); ok {
		return Value{}, fmt.Errorf("Table.View handler: %s", err.Message)
	}
	return value, nil
}

func tableView(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 2 {
		return Value{}, fmt.Errorf("Table.View requires a table and handlers record")
	}
	source, ok := args[0].Table()
	if !ok || source == nil {
		return Value{}, fmt.Errorf("Table.View table: %w", ErrTypeMismatch)
	}
	if args[1].Kind() != KindRecord {
		return Value{}, fmt.Errorf("Table.View handlers: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	handlers := tableViewHandlers{}
	for _, entry := range []struct {
		name string
		dst  *Value
	}{{"OnAccess", &handlers.onAccess}, {"GetRows", &handlers.getRows}} {
		value, found, err := args[1].FieldWithContext(entry.name, context)
		if err != nil {
			return Value{}, fmt.Errorf("Table.View handler %s: %w", entry.name, err)
		}
		if !found || value.Kind() == KindNull {
			continue
		}
		if value.Kind() != KindFunction {
			return Value{}, fmt.Errorf("Table.View handler %s must be a function", entry.name)
		}
		*entry.dst = value
	}

	result, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		if handlers.onAccess.Kind() == KindFunction {
			if _, callErr := invokeTableViewFunction(handlers.onAccess, context); callErr != nil {
				return nil, fmt.Errorf("Table.View OnAccess: %w", callErr)
			}
		}
		rows := source
		if handlers.getRows.Kind() == KindFunction {
			value, callErr := invokeTableViewFunction(handlers.getRows, context)
			if callErr != nil {
				return nil, fmt.Errorf("Table.View GetRows: %w", callErr)
			}
			rows, ok = value.Table()
			if !ok || rows == nil {
				return nil, fmt.Errorf("Table.View GetRows must return a table: %w", ErrTypeMismatch)
			}
			if !sameTableSchema(source.columns, rows.columns) {
				return nil, fmt.Errorf("Table.View GetRows returned a table with a different schema")
			}
		}
		return rows.Iterate()
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "View"
	result.planDetails = "handler-backed table view"
	result.planSources = []*Table{source}
	result.columnLineage = cloneColumnLineage(source.columnLineage)
	return TableValue(result), nil
}

func sameTableSchema(left, right []TableColumn) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].Name != right[index].Name || left[index].TypeName != right[index].TypeName || left[index].Optional != right[index].Optional {
			return false
		}
		if (left[index].Type == nil) != (right[index].Type == nil) {
			return false
		}
		if left[index].Type != nil && !semantic.EqualTypes(*left[index].Type, *right[index].Type) {
			return false
		}
	}
	return true
}
