package runtime

import (
	"fmt"
	"time"
)

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Predicates receive projected records, and Distinct retains the first
// projected occurrence. The source is traversed once and rows are emitted
// incrementally; no intermediate projected or filtered table is materialized.
type filterProjectDistinctTableIterator struct {
	inner      TableRowIterator
	names      []string
	predicates []Value
	indexes    []int
	distinct   distinctTableIterator
	stats      *TableExecutionStats
	closed     bool
}

func (it *filterProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.closed {
		return Value{}, false, nil
	}
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.stats.addOperatorElapsed("Project", elapsed)
			it.stats.addOperatorElapsed("Filter", elapsed)
			it.stats.addOperatorElapsed("Distinct", elapsed)
		}
	}()
	if err := it.distinct.initialize(context); err != nil {
		return Value{}, false, err
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		row, ok, err := it.inner.Next(context)
		if err != nil || !ok {
			return Value{}, ok, err
		}
		if it.stats != nil {
			it.stats.addOperator("Project", TableOperatorStats{RowsIn: 1})
			it.stats.addOperator("Filter", TableOperatorStats{RowsIn: 1})
		}
		fields := make([]RecordField, len(it.names))
		for i, name := range it.names {
			value, found, fieldErr := row.FieldWithContext(name, context)
			if fieldErr != nil {
				return Value{}, false, fieldErr
			}
			if !found {
				return Value{}, false, fmt.Errorf("Table.SelectColumns row: missing column %q", name)
			}
			fields[i] = RecordField{Name: name, Value: value}
		}
		projected, err := RecordValue(fields...)
		if err != nil {
			return Value{}, false, err
		}
		if it.stats != nil {
			it.stats.addOperator("Project", TableOperatorStats{RowsOut: 1})
		}

		keep := true
		for i, predicate := range it.predicates {
			if it.stats != nil {
				it.stats.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1})
			}
			result, invokeErr := invokeHostFunction(predicate, []Value{projected}, context)
			if invokeErr != nil {
				return Value{}, false, fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr)
			}
			value, valid := result.Logical()
			if !valid {
				return Value{}, false, fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch)
			}
			it.indexes[i]++
			if !value {
				keep = false
				break
			}
		}
		if !keep {
			if it.stats != nil {
				it.stats.addOperator("Filter", TableOperatorStats{RowsRejected: 1})
			}
			continue
		}
		if it.stats != nil {
			it.stats.addOperator("Filter", TableOperatorStats{RowsOut: 1})
		}
		unique, err := it.distinct.accept(projected, context)
		if err != nil {
			return Value{}, false, err
		}
		if unique {
			return projected, true, nil
		}
	}
}

func (it *filterProjectDistinctTableIterator) Close() error {
	if it.closed {
		return nil
	}
	it.closed = true
	it.distinct.closed = true
	if it.inner == nil {
		return nil
	}
	return it.inner.Close()
}


// filterThenProjectDistinctTableIterator fuses Filter -> Project -> Distinct.
// Predicates see the complete source row; distinct keys use projected output.
type filterThenProjectDistinctTableIterator struct {
	inner TableRowIterator
	predicates []Value
	indexes []int
	names []string
	distinct distinctTableIterator
	stats *TableExecutionStats
	closed bool
}

func (it *filterThenProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed { return Value{}, false, nil }
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.stats.addOperatorElapsed("Filter", elapsed)
			it.stats.addOperatorElapsed("Project", elapsed)
			it.stats.addOperatorElapsed("Distinct", elapsed)
		}
	}()
	if err := it.distinct.initialize(context); err != nil { return Value{}, false, err }
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		row, ok, err := it.inner.Next(context)
		if err != nil || !ok { return Value{}, ok, err }
		if it.stats != nil { it.stats.addOperator("Filter", TableOperatorStats{RowsIn: 1}) }
		keep := true
		for i, predicate := range it.predicates {
			if it.stats != nil { it.stats.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1}) }
			result, invokeErr := invokeHostFunction(predicate, []Value{row}, context)
			if invokeErr != nil { return Value{}, false, fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr) }
			value, valid := result.Logical()
			if !valid { return Value{}, false, fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch) }
			it.indexes[i]++
			if !value { keep = false; break }
		}
		if !keep {
			if it.stats != nil { it.stats.addOperator("Filter", TableOperatorStats{RowsRejected: 1}) }
			continue
		}
		if it.stats != nil {
			it.stats.addOperator("Filter", TableOperatorStats{RowsOut: 1})
			it.stats.addOperator("Project", TableOperatorStats{RowsIn: 1})
		}
		fields := make([]RecordField, len(it.names))
		for i, name := range it.names {
			value, found, fieldErr := row.FieldWithContext(name, context)
			if fieldErr != nil { return Value{}, false, fieldErr }
			if !found { return Value{}, false, fmt.Errorf("Table.SelectColumns row: missing column %q", name) }
			fields[i] = RecordField{Name: name, Value: value}
		}
		projected, err := RecordValue(fields...)
		if err != nil { return Value{}, false, err }
		if it.stats != nil { it.stats.addOperator("Project", TableOperatorStats{RowsOut: 1}) }
		unique, err := it.distinct.accept(projected, context)
		if err != nil { return Value{}, false, err }
		if unique { return projected, true, nil }
	}
}

func (it *filterThenProjectDistinctTableIterator) Close() error {
	if it.closed { return nil }
	it.closed = true
	it.distinct.closed = true
	if it.inner == nil { return nil }
	return it.inner.Close()
}
