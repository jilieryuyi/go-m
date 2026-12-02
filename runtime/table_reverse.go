package runtime

import "fmt"

// ReverseRows returns a table with rows in reverse source order.
//
// Reversing a stream is a blocking operation: the source must be consumed
// before the first output row can be produced. Materialize uses the supplied
// evaluation context so cancellation and row/byte limits remain effective.
func (t *Table) ReverseRows(context *EvaluationContext) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("Table.ReverseRows requires a table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	materialized, err := t.Materialize(context, 0)
	if err != nil {
		return nil, err
	}
	rows := make([]Value, len(materialized.rows))
	for i := range materialized.rows {
		rows[len(materialized.rows)-1-i] = materialized.rows[i]
	}
	result, err := NewTable(materialized.Columns(), rows)
	if err != nil {
		return nil, err
	}
	result.planOperation = "ReverseRows"
	result.planDetails = "blocking; reverses source row order"
	result.planSources = []*Table{t}
	return result, nil
}

func tableReverseRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 1 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ReverseRows: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	result, err := table.ReverseRows(context)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}
