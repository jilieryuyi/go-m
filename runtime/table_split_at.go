package runtime

import "fmt"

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
	return RecordValue(
		RecordField{Name: "Before", Value: TableValue(before)},
		RecordField{Name: "After", Value: TableValue(after)},
	)
}
