package runtime

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// groupLazyIterator defers the blocking grouping operation until the first
// requested output row. Group currently retains all source rows and group
// state, so this is a deferred/materialized operator, not bounded-memory
// streaming aggregation.
type groupLazyIterator struct {
	source       *Table
	keys         []string
	aggregations []TableAggregation
	kind         GroupKind
	inner        TableRowIterator
	initialized  bool
	initErr      error
	stats        *TableExecutionStats
	nodeID       string
	closed       bool
	closeErr     error
}

func (it *groupLazyIterator) initialize(context *EvaluationContext) error {
	if it.initialized { return it.initErr }
	it.initialized = true
	grouped, err := it.source.groupWithStats(context, it.keys, it.aggregations, it.kind, it.stats)
	if err != nil {
		// Evaluation budgets are scoped to the supplied context. Do not turn a
		// budget exhaustion into a permanent initialization failure: callers may
		// retry the same lazy table with a fresh, larger context. groupWithStats
		// closes its source iterator on failure, and Table.Iterate is repeatable.
		if errors.Is(err, ErrEvaluationByteLimit) || errors.Is(err, ErrEvaluationRowLimit) {
			it.initialized = false
			it.initErr = nil
			return err
		}
		it.initErr = err
		return err
	}
	// Group already validates and charges its output rows. Iterate would wrap
	// this materialized result in another budget-charging validator.
	it.inner = &sliceTableIterator{rows: grouped.rows}
	return nil
}

func (it *groupLazyIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed { return Value{}, false, nil }
	if it.stats != nil { started := time.Now(); defer func() { it.stats.addOperatorElapsedAtNode("Group", it.nodeID, time.Since(started)) }() }
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	if err := it.initialize(context); err != nil { return Value{}, false, err }
	row, ok, err := it.inner.Next(context)
	if it.stats != nil && err == nil && ok { it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{RowsOut: 1, Groups: 1}) }
	return row, ok, err
}

func (it *groupLazyIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	if it.inner != nil {
		it.closeErr = it.inner.Close()
		it.inner = nil
	}
	// A grouped result is materialized during initialization. Drop the
	// iterator's source and aggregation references on every terminal path.
	it.source = nil
	it.keys = nil
	it.aggregations = nil
	return it.closeErr
}

func groupKindName(kind GroupKind) string {
	switch kind {
	case GroupKindGlobal:
		return "global"
	case GroupKindLocal:
		return "local"
	default:
		return fmt.Sprintf("unknown(%d)", kind)
	}
}

// GroupLazy creates a repeatable table whose grouping work is deferred until
// consumption. It is a blocking operator: first Next consumes and groups the
// complete source before yielding output. Existing evaluation budgets and
// cancellation checks are reused by Group.
func (t *Table) GroupLazy(keys []string, aggregations []TableAggregation, kind GroupKind) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if len(keys) == 0 { return nil, fmt.Errorf("Table.Group requires at least one key column") }
	if kind != GroupKindGlobal && kind != GroupKindLocal { return nil, fmt.Errorf("unsupported group kind %d", kind) }
	columns := make([]TableColumn, 0, len(keys)+len(aggregations))
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for _, key := range keys {
		index := tableColumnIndex(t.columns, key)
		if index < 0 { return nil, fmt.Errorf("unknown group key column %q", key) }
		if _, exists := seen[key]; exists { return nil, fmt.Errorf("duplicate group key column %q", key) }
		seen[key] = struct{}{}
		columns = append(columns, t.columns[index])
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" { return nil, fmt.Errorf("group aggregation name must not be empty") }
		if _, exists := seen[aggregation.Name]; exists { return nil, fmt.Errorf("duplicate group output column %q", aggregation.Name) }
		if aggregation.Function.Kind() != KindFunction { return nil, fmt.Errorf("%w: group aggregation %q must be a function", ErrTypeMismatch, aggregation.Name) }
		seen[aggregation.Name] = struct{}{}
		columns = append(columns, TableColumn{Name: aggregation.Name, TypeName: aggregation.TypeName})
	}
	keyCopy := append([]string(nil), keys...)
	aggregationCopy := append([]TableAggregation(nil), aggregations...)
	grouped, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &groupLazyIterator{source: t, keys: keyCopy, aggregations: aggregationCopy, kind: kind}, nil
	})
	if err != nil { return nil, err }
	grouped.planOperation = "Group"
	grouped.planDetails = fmt.Sprintf("kind=%s, keys=[%s], aggregations=%d", groupKindName(kind), strings.Join(keyCopy, ","), len(aggregationCopy))
	grouped.planSources = []*Table{t}
	return grouped, nil
}

 
// GroupLocalStreaming returns a bounded-state streaming implementation of
// contiguous grouping. It buffers only the active group and one lookahead row.
// Unlike GroupLazy, it can emit the first group before consuming the full input.
func (t *Table) GroupLocalStreaming(keys []string, aggregations []TableAggregation) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if len(keys) == 0 { return nil, fmt.Errorf("Table.Group requires at least one key column") }
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for _, key := range keys {
		if tableColumnIndex(t.columns, key) < 0 { return nil, fmt.Errorf("unknown group key column %q", key) }
		if _, ok := seen[key]; ok { return nil, fmt.Errorf("duplicate group key column %q", key) }
		seen[key] = struct{}{}
	}
	columns := make([]TableColumn, 0, len(keys)+len(aggregations))
	for _, key := range keys { columns = append(columns, t.columns[tableColumnIndex(t.columns, key)]) }
	for _, aggregation := range aggregations {
		if aggregation.Name == "" { return nil, fmt.Errorf("group aggregation name must not be empty") }
		if _, ok := seen[aggregation.Name]; ok { return nil, fmt.Errorf("duplicate group output column %q", aggregation.Name) }
		if aggregation.Function.Kind() != KindFunction { return nil, fmt.Errorf("%w: group aggregation %q must be a function", ErrTypeMismatch, aggregation.Name) }
		seen[aggregation.Name] = struct{}{}
		columns = append(columns, TableColumn{Name: aggregation.Name, TypeName: aggregation.TypeName})
	}
	keyCopy := append([]string(nil), keys...)
	aggregationCopy := append([]TableAggregation(nil), aggregations...)
	grouped, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		source, err := t.Iterate()
		if err != nil { return nil, err }
		return &localGroupStreamingIterator{inner: source, inputColumns: t.Columns(), keys: keyCopy, aggregations: aggregationCopy}, nil
	})
	if err != nil { return nil, err }
	grouped.planOperation = "Group"
	grouped.planDetails = fmt.Sprintf("local-streaming, keys=%s, aggregations=%d", strings.Join(keyCopy, ","), len(aggregationCopy))
	grouped.planSources = []*Table{t}
	return grouped, nil
}

type localGroupStreamingIterator struct {
	inner TableRowIterator
	inputColumns []TableColumn
	keys []string
	aggregations []TableAggregation
	pending Value
	hasPending bool
	pendingCharged bool
	done bool
	groupIndex int
	closed bool
	closeErr error
	stats *TableExecutionStats
	nodeID string
}

func (it *localGroupStreamingIterator) keyValues(row Value, context *EvaluationContext) ([]Value, error) {
	values := make([]Value, len(it.keys))
	for i, name := range it.keys {
		value, found, err := row.FieldWithContext(name, context)
		if err != nil { return nil, err }
		if !found { return nil, fmt.Errorf("group row missing key %q", name) }
		values[i] = value
	}
	return values, nil
}

func (it *localGroupStreamingIterator) Next(context *EvaluationContext) (value Value, ok bool, resultErr error) {
	if it.closed { return Value{}, false, nil }
	if it.stats != nil { started := time.Now(); defer func() { it.stats.addOperatorElapsedAtNode("Group", it.nodeID, time.Since(started)) }() }
	if context == nil { context = NewEvaluationContext() }
	// A terminal error must release the source immediately. Preserve both the
	// execution failure and a possible cleanup failure for errors.Is/As.
	defer func() {
		if resultErr == nil { return }
		if closeErr := it.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("group iterator close: %w", closeErr))
		}
	}()
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	if it.done { return Value{}, false, nil }
	var first Value
	if it.hasPending {
		first, it.pending, it.hasPending = it.pending, Value{}, false
	} else {
		row, ok, err := it.inner.Next(context)
		if err != nil { return Value{}, false, err }
		if !ok { it.done = true; return Value{}, false, nil }
		first = row
		if it.stats != nil { it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{RowsIn: 1}) }
	}
	if it.stats != nil { it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{GroupRows: 1}) }
	keys, err := it.keyValues(first, context)
	if err != nil { return Value{}, false, err }
	rows := []Value{first}
	if !it.pendingCharged {
		if err := chargeTableResource(context, it.stats, "Group", tableResourceGroupRetained, 24, 1, it.nodeID); err != nil { return Value{}, false, err }
	}
	it.pendingCharged = false
	for {
		if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
		row, ok, err := it.inner.Next(context)
		if err != nil { return Value{}, false, err }
		if !ok { it.done = true; break }
		if it.stats != nil { it.stats.addOperator("Group", TableOperatorStats{RowsIn: 1}) }
		nextKeys, err := it.keyValues(row, context)
		if err != nil { return Value{}, false, err }
		equal := true
		for i := range keys {
			equal, err = valuesEqualWithContext(keys[i], nextKeys[i], context)
			if err != nil { return Value{}, false, err }
			if !equal { break }
		}
		if !equal {
			if err := chargeTableResource(context, it.stats, "Group", tableResourceGroupRetained, 24, 1, it.nodeID); err != nil { return Value{}, false, err }
			it.pending, it.hasPending, it.pendingCharged = row, true, true
			break
		}
		if err := chargeTableResource(context, it.stats, "Group", tableResourceGroupRetained, 24, 1, it.nodeID); err != nil { return Value{}, false, err }
		rows = append(rows, row)
		if it.stats != nil { it.stats.addOperator("Group", TableOperatorStats{GroupRows: 1}) }
	}
	subtable, err := NewTable(it.inputColumns, rows)
	if err != nil { return Value{}, false, err }
	fields := make([]RecordField, 0, len(it.keys)+len(it.aggregations))
	for i, name := range it.keys { fields = append(fields, RecordField{Name:name, Value:keys[i]}) }
	for _, aggregation := range it.aggregations {
		if it.stats != nil { it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{AggregationCalls: 1}) }
		value, err := invokeHostFunction(aggregation.Function, []Value{TableValue(subtable)}, context)
		if err != nil { return Value{}, false, fmt.Errorf("Table.Group group %d aggregation %q: %w", it.groupIndex, aggregation.Name, err) }
		fields = append(fields, RecordField{Name:aggregation.Name, Value:value})
	}
	result, err := RecordValue(fields...)
	if err != nil { return Value{}, false, err }
	if err := context.consumeRows(1); err != nil { return Value{}, false, err }
	it.groupIndex++
	if it.stats != nil { it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{Groups: 1, RowsOut: 1}) }
	return result, true, nil
}

func (it *localGroupStreamingIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	// Release the lookahead row immediately; resource charges remain scoped to
	// the evaluation and are intentionally not refunded.
	it.pending = Value{}
	it.hasPending = false
	it.pendingCharged = false
	if it.inner != nil {
		it.closeErr = it.inner.Close()
		it.inner = nil
	}
	return it.closeErr
}
