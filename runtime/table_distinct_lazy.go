package runtime

import (
	"fmt"
	"time"
)

// distinctLazyIterator emits each first-seen row immediately. It retains a
// hash index for scalar rows and a semantic-comparison fallback for composite
// rows; memory therefore grows with the number of distinct values.
type distinctLazyIterator struct {
	inner TableRowIterator
	hashes map[string]struct{}
	fallback []Value
	stats *TableExecutionStats
	initialized bool
	initErr error
	closed bool
}

func (it *distinctLazyIterator) Next(context *EvaluationContext) (Value, bool, error) {
	started := time.Now()
	defer func() { if it.stats != nil { it.stats.addOperatorElapsed("Distinct", time.Since(started)) } }()
	if context == nil { context = NewEvaluationContext() }
	if it.initErr != nil { return Value{}, false, it.initErr }
	if it.closed { return Value{}, false, nil }
	if !it.initialized {
		if err := context.consumeBytes(64); err != nil { it.initErr = err; return Value{}, false, err }
		it.hashes = make(map[string]struct{})
		it.initialized = true
	}
	for {
		if err := context.HostContext().Err(); err != nil { it.initErr = err; return Value{}, false, err }
		row, ok, err := it.inner.Next(context)
		if err != nil { it.initErr = err; return Value{}, false, err }
		if !ok { return Value{}, false, nil }
		if it.stats != nil { it.stats.addOperator("Distinct", TableOperatorStats{RowsIn: 1}) }
		fields, err := row.FieldsWithContext(context)
		if err != nil { it.initErr = err; return Value{}, false, err }
		values := make([]Value, len(fields))
		for i := range fields { values[i] = fields[i].Value }
		key, hashable, err := tableValuesKey(values)
		if err != nil { it.initErr = err; return Value{}, false, err }
		if hashable {
			if _, exists := it.hashes[key]; exists { continue }
			charge := int64(len(key) + 96)
			if err := context.consumeBytes(charge); err != nil { it.initErr = err; return Value{}, false, err }
			it.hashes[key] = struct{}{}
			if it.stats != nil { it.stats.addOperator("Distinct", TableOperatorStats{DistinctHashIndexBytes:uint64(charge)}) }
		} else {
			duplicate := false
			for _, existing := range it.fallback {
				equal, compareErr := valuesEqualWithContext(row, existing, context)
				if compareErr != nil { it.initErr = compareErr; return Value{}, false, compareErr }
				if equal { duplicate = true; break }
			}
			if duplicate { continue }
			const charge int64 = 72
			if err := context.consumeBytes(charge); err != nil { it.initErr = err; return Value{}, false, err }
			it.fallback = append(it.fallback, row)
			if it.stats != nil { it.stats.addOperator("Distinct", TableOperatorStats{DistinctFallbackBytes:uint64(charge)}) }
		}
		if it.stats != nil { it.stats.addOperator("Distinct", TableOperatorStats{RowsOut:1}) }
		return row, true, nil
	}
}

func (it *distinctLazyIterator) Close() error {
	if it.closed { return nil }
	it.closed = true
	if it.inner == nil { return nil }
	return it.inner.Close()
}

// DistinctLazy returns a repeatable lazy table that emits first-seen unique
// rows while consuming the source. It does not materialize the source, though
// its retained distinct-key state grows with cardinality.
func (t *Table) DistinctLazy() (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		inner, openErr := t.Iterate()
		if openErr != nil { return nil, openErr }
		return &distinctLazyIterator{inner:inner}, nil
	})
	if err != nil { return nil, err }
	result.distinctSource = t
	return result, nil
}
