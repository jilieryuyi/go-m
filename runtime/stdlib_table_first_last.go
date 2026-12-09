package runtime

import (
	"errors"
	"fmt"
)

// tableFirstLast returns the first or last row without materializing the
// source table. The presence bitmap is required because an explicit null
// default is different from omitting the optional default argument.
func tableFirstLast(arguments []Value, supplied []bool, context *EvaluationContext, last bool) (result Value, resultErr error) {
	name := "Table.First"
	if last {
		name = "Table.Last"
	}
	if len(arguments) != 2 || len(supplied) != 2 {
		return Value{}, fmt.Errorf("%w: %s requires its table and optional default argument slots", ErrInvalidArity, name)
	}
	if arguments[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("%s: %w", name, ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	table, ok := arguments[0].Table()
	if !ok || table == nil {
		return Value{}, fmt.Errorf("%s: %w", name, ErrTypeMismatch)
	}
	iterator, err := table.Iterate()
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", name, err)
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			closeErr = fmt.Errorf("%s iterator close: %w", name, closeErr)
			if resultErr == nil {
				resultErr = closeErr
			} else {
				resultErr = errors.Join(resultErr, closeErr)
			}
		}
	}()

	var selected Value
	found := false
	for rowIndex := int64(0); ; rowIndex++ {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("%s row %d: %w", name, rowIndex, err)
		}
		row, hasRow, nextErr := iterator.Next(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s row %d: %w", name, rowIndex, nextErr)
		}
		if !hasRow {
			break
		}
		if !found || last {
			selected = row
			found = true
		}
		if !last {
			break
		}
	}
	if found {
		return selected, nil
	}
	if supplied[1] {
		return arguments[1], nil
	}
	return Value{}, fmt.Errorf("%s: table is empty and no default value was supplied", name)
}

func tableFirst(arguments []Value, supplied []bool, context *EvaluationContext) (Value, error) {
	return tableFirstLast(arguments, supplied, context, false)
}

func tableLast(arguments []Value, supplied []bool, context *EvaluationContext) (Value, error) {
	return tableFirstLast(arguments, supplied, context, true)
}
