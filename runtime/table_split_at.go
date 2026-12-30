package runtime

import "fmt"

// tableSplitAtNativeFunction keeps the table validator on the first argument
// only; the count validator runs inside tableSplitAt with count semantics.
func tableSplitAtNativeFunction() *NativeFunction {
	function := stdlibFunction("Table.SplitAt", []string{"table", "count"}, tableUnary, tableSplitAt)
	function.Parameters[1].Validate = nil
	return function
}

// tableSplitAt divides a table at a zero-based row position. Both outputs are
// lazy windows over the same source, so splitting does not eagerly consume it.
func tableSplitAt(args []Value, _ *EvaluationContext) (Value, error) {
	if len(args) != 2 {
		return Value{}, fmt.Errorf("Table.SplitAt expects 2 arguments")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, ErrTypeMismatch
	}
	count, err := tableWindowCount(args[1], "Table.SplitAt count")
	if err != nil {
		return Value{}, err
	}
	before, err := table.RangeRowsLazy(0, count)
	if err != nil {
		return Value{}, err
	}
	after, err := table.RangeRowsLazy(count, -1)
	if err != nil {
		return Value{}, err
	}
	return ListValue(TableValue(before), TableValue(after)), nil
}
