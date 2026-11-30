package runtime

import "fmt"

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
}

func (it *groupLazyIterator) initialize(context *EvaluationContext) error {
	if it.initialized { return it.initErr }
	it.initialized = true
	grouped, err := it.source.Group(context, it.keys, it.aggregations, it.kind)
	if err != nil {
		it.initErr = err
		return err
	}
	// Group already validates and charges its output rows. Iterate would wrap
	// this materialized result in another budget-charging validator.
	it.inner = &sliceTableIterator{rows: grouped.rows}
	return nil
}

func (it *groupLazyIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	if err := it.initialize(context); err != nil { return Value{}, false, err }
	return it.inner.Next(context)
}

func (it *groupLazyIterator) Close() error {
	if it.inner != nil { return it.inner.Close() }
	return nil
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
	return NewLazyTable(columns, func() (TableRowIterator, error) {
		return &groupLazyIterator{source: t, keys: keyCopy, aggregations: aggregationCopy, kind: kind}, nil
	})
}
