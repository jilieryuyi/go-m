package runtime

import (
	"errors"
	"fmt"
	"time"
)

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Pending state keeps the current row and stage position across transient errors.
ckage runtime

import (
	"fmt"
	"time"
)

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Pending state keeps the current row and stage position across transient errors.
type filterProjectDistinctTableIterator struct {
	inner TableRowIterator
	names []string
	predicates []Value
	indexes []int
	distinct distinctTableIterator
	stats *TableExecutionStats
	nodeIDs map[string]string
	closed bool
	closeErr error
	terminalErr error
	pendingRow Value
	hasPendingRow bool
	pendingProjected Value
	hasProjected bool
	pendingProjectionFields []RecordField
	projectionCursor int
	predicateCursor int
}
func (it *filterProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil { it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta) }
}
func (it *filterProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil { it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed) }
}
func (it *filterProjectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingProjectionFields = nil
	it.projectionCursor = 0
	it.predicateCursor = 0
}
func (it *filterProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed { return Value{}, false, it.terminalErr }
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.addElapsed("Project", elapsed)
			it.addElapsed("Filter", elapsed)
			it.addElapsed("Distinct", elapsed)
		}
	}()
	if err := it.distinct.initialize(context); err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		if !it.hasPendingRow {
			row, ok, err := it.inner.Next(context)
			if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }; if !ok { return Value{}, false, nil }
			it.pendingRow = row
			it.hasPendingRow = true
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsIn: 1})
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		if !it.hasProjected {
			if it.pendingProjectionFields == nil {
				it.pendingProjectionFields = make([]RecordField, 0, len(it.names))
				it.projectionCursor = 0
			}
			for it.projectionCursor < len(it.names) {
				name := it.names[it.projectionCursor]
				value, found, fieldErr := it.pendingRow.FieldWithContext(name, context)
				if fieldErr != nil { if isTransientEvaluationError(fieldErr) { return Value{}, false, fieldErr }; return Value{}, false, it.fail(fieldErr) }
				if !found { return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: missing column %q", name)) }
				it.pendingProjectionFields = append(it.pendingProjectionFields, RecordField{Name: name, Value: value})
				it.projectionCursor++
			}
			projected, err := RecordValue(it.pendingProjectionFields...)
			if err != nil { return Value{}, false, it.fail(err) }
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsOut: 1}) }
		}
		keep := true
		for i := it.predicateCursor; i < len(it.predicates); i++ {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1}) }
			result, invokeErr := invokeHostFunction(it.predicates[i], []Value{it.pendingProjected}, context)
			if invokeErr != nil { wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr); if isTransientEvaluationError(invokeErr) { return Value{}, false, wrapped }; return Value{}, false, it.fail(wrapped) }
			value, valid := result.Logical()
			if !valid { return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch)) }
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value { keep = false; break }
		}
		if !keep {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsRejected: 1}) }
			it.resetPending()
			continue
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
		if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsOut: 1}) }
		projected := it.pendingProjected
		it.resetPending()
		if unique { return projected, true, nil }
	}
}
func (it *filterProjectDistinctTableIterator) fail(err error) error {
	closeErr := it.Close()
	if closeErr != nil { err = errors.Join(err, fmt.Errorf("iterator close: %w", closeErr)) }
	it.terminalErr = err
	return err
}

func (it *filterProjectDistinctTableIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	it.resetPending()
	it.distinct.closed = true
	it.distinct.releaseState()
	if it.inner != nil { it.closeErr = it.inner.Close() }
	return it.closeErr
}

// filterThenProjectDistinctTableIterator fuses Filter -> Project -> Distinct.
// Predicates see the complete source row; distinct keys use projected output.
ckage runtime

import (
	"fmt"
	"time"
)

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Pending state keeps the current row and stage position across transient errors.
ckage runtime

import (
	"fmt"
	"time"
)

// filterProjectDistinctTableIterator fuses Project -> Filter -> Distinct.
// Pending state keeps the current row and stage position across transient errors.
type filterProjectDistinctTableIterator struct {
	inner TableRowIterator
	names []string
	predicates []Value
	indexes []int
	distinct distinctTableIterator
	stats *TableExecutionStats
	nodeIDs map[string]string
	closed bool
	closeErr error
	pendingRow Value
	hasPendingRow bool
	pendingProjected Value
	hasProjected bool
	pendingProjectionFields []RecordField
	projectionCursor int
	predicateCursor int
}
func (it *filterProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil { it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta) }
}
func (it *filterProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil { it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed) }
}
func (it *filterProjectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingProjectionFields = nil
	it.projectionCursor = 0
	it.predicateCursor = 0
}
func (it *filterProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed { return Value{}, false, it.terminalErr }
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.addElapsed("Project", elapsed)
			it.addElapsed("Filter", elapsed)
			it.addElapsed("Distinct", elapsed)
		}
	}()
	if err := it.distinct.initialize(context); err != nil { return Value{}, false, err }
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		if !it.hasPendingRow {
			row, ok, err := it.inner.Next(context)
			if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }; if !ok { return Value{}, false, nil }
			it.pendingRow = row
			it.hasPendingRow = true
			if it.stats != nil {
				it.addOperator("Project", TableOperatorStats{RowsIn: 1})
				it.addOperator("Filter", TableOperatorStats{RowsIn: 1})
			}
		}
		if !it.hasProjected {
			if it.pendingProjectionFields == nil {
				it.pendingProjectionFields = make([]RecordField, 0, len(it.names))
				it.projectionCursor = 0
			}
			for it.projectionCursor < len(it.names) {
				name := it.names[it.projectionCursor]
				value, found, fieldErr := it.pendingRow.FieldWithContext(name, context)
				if fieldErr != nil { if isTransientEvaluationError(fieldErr) { return Value{}, false, fieldErr }; return Value{}, false, it.fail(fieldErr) }
				if !found { return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: missing column %q", name)) }
				it.pendingProjectionFields = append(it.pendingProjectionFields, RecordField{Name: name, Value: value})
				it.projectionCursor++
			}
			projected, err := RecordValue(it.pendingProjectionFields...)
			if err != nil { return Value{}, false, err }
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsOut: 1}) }
		}
		keep := true
		for i := it.predicateCursor; i < len(it.predicates); i++ {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1}) }
			result, invokeErr := invokeHostFunction(it.predicates[i], []Value{it.pendingProjected}, context)
			if invokeErr != nil { wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr); if isTransientEvaluationError(invokeErr) { return Value{}, false, wrapped }; return Value{}, false, it.fail(wrapped) }
			value, valid := result.Logical()
			if !valid { return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch)) }
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value { keep = false; break }
		}
		if !keep {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsRejected: 1}) }
			it.resetPending()
			continue
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil { return Value{}, false, err }
		if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsOut: 1}) }
		projected := it.pendingProjected
		it.resetPending()
		if unique { return projected, true, nil }
	}
}
func (it *filterProjectDistinctTableIterator) fail(err error) error {
	closeErr := it.Close()
	if closeErr != nil { err = errors.Join(err, fmt.Errorf("iterator close: %w", closeErr)) }
	it.terminalErr = err
	return err
}

func (it *filterProjectDistinctTableIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	it.resetPending()
	it.distinct.closed = true
	it.distinct.releaseState()
	if it.inner != nil { it.closeErr = it.inner.Close() }
	return it.closeErr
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
	nodeIDs map[string]string
	closed bool
	closeErr error
	terminalErr error
	pendingRow Value
	hasPendingRow bool
	pendingProjected Value
	hasProjected bool
	pendingProjectionFields []RecordField
	projectionCursor int
	pendingProjectCounted bool
	predicateCursor int
}
func (it *filterThenProjectDistinctTableIterator) addOperator(name string, delta TableOperatorStats) {
	if it.stats != nil { it.stats.addOperatorAtNode(name, it.nodeIDs[name], delta) }
}
func (it *filterThenProjectDistinctTableIterator) addElapsed(name string, elapsed time.Duration) {
	if it.stats != nil { it.stats.addOperatorElapsedAtNode(name, it.nodeIDs[name], elapsed) }
}
func (it *filterThenProjectDistinctTableIterator) resetPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingProjected = Value{}
	it.hasProjected = false
	it.pendingProjectionFields = nil
	it.projectionCursor = 0
	it.pendingProjectCounted = false
	it.predicateCursor = 0
}
func (it *filterThenProjectDistinctTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if it.closed { return Value{}, false, it.terminalErr }
	started := time.Now()
	defer func() {
		if it.stats != nil {
			elapsed := time.Since(started)
			it.addElapsed("Filter", elapsed)
			it.addElapsed("Project", elapsed)
			it.addElapsed("Distinct", elapsed)
		}
	}()
	if err := it.distinct.initialize(context); err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		if !it.hasPendingRow {
			row, ok, err := it.inner.Next(context)
			if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }; if !ok { return Value{}, false, nil }
			it.pendingRow = row
			it.hasPendingRow = true
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsIn: 1}) }
		}
		keep := true
		for i := it.predicateCursor; i < len(it.predicates); i++ {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{PredicateEvaluations: 1}) }
			result, invokeErr := invokeHostFunction(it.predicates[i], []Value{it.pendingRow}, context)
			if invokeErr != nil { wrapped := fmt.Errorf("Table.SelectRows row %d: %w", it.indexes[i], invokeErr); if isTransientEvaluationError(invokeErr) { return Value{}, false, wrapped }; return Value{}, false, it.fail(wrapped) }
			value, valid := result.Logical()
			if !valid { return Value{}, false, it.fail(fmt.Errorf("Table.SelectRows row %d: %w: predicate must return logical", it.indexes[i], ErrTypeMismatch)) }
			it.indexes[i]++
			it.predicateCursor = i + 1
			if !value { keep = false; break }
		}
		if !keep {
			if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsRejected: 1}) }
			it.resetPending()
			continue
		}
		if !it.hasProjected {
			if !it.pendingProjectCounted {
				if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsIn: 1}) }
				it.pendingProjectCounted = true
			}
			if it.pendingProjectionFields == nil {
				it.pendingProjectionFields = make([]RecordField, 0, len(it.names))
				it.projectionCursor = 0
			}
			for it.projectionCursor < len(it.names) {
				name := it.names[it.projectionCursor]
				value, found, fieldErr := it.pendingRow.FieldWithContext(name, context)
				if fieldErr != nil { if isTransientEvaluationError(fieldErr) { return Value{}, false, fieldErr }; return Value{}, false, it.fail(fieldErr) }
				if !found { return Value{}, false, it.fail(fmt.Errorf("Table.SelectColumns row: missing column %q", name)) }
				it.pendingProjectionFields = append(it.pendingProjectionFields, RecordField{Name: name, Value: value})
				it.projectionCursor++
			}
			projected, err := RecordValue(it.pendingProjectionFields...)
			if err != nil { return Value{}, false, it.fail(err) }
			it.pendingProjected = projected
			it.hasProjected = true
			if it.stats != nil { it.addOperator("Project", TableOperatorStats{RowsOut: 1}) }
		}
		unique, err := it.distinct.accept(it.pendingProjected, context)
		if err != nil { if isTransientEvaluationError(err) { return Value{}, false, err }; return Value{}, false, it.fail(err) }
		if it.stats != nil { it.addOperator("Filter", TableOperatorStats{RowsOut: 1}) }
		projected := it.pendingProjected
		it.resetPending()
		if unique { return projected, true, nil }
	}
}
func (it *filterThenProjectDistinctTableIterator) fail(err error) error {
	closeErr := it.Close()
	if closeErr != nil { err = errors.Join(err, fmt.Errorf("iterator close: %w", closeErr)) }
	it.terminalErr = err
	return err
}

func (it *filterThenProjectDistinctTableIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	it.resetPending()
	it.distinct.closed = true
	it.distinct.releaseState()
	if it.inner != nil { it.closeErr = it.inner.Close() }
	return it.closeErr
}
