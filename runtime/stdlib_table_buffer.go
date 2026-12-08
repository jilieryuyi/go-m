package runtime

import (
	"errors"
	"fmt"
	"sync"
)

// tableBuffer implements Table.Buffer's optional options record. BufferMode.Eager
// (0) preserves the traditional eager snapshot. BufferMode.Delayed (1) returns
// a lazy boundary that materializes exactly once when its first consumer asks
// for rows; a transient failed materialization remains retryable.
func tableBuffer(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return Value{}, fmt.Errorf("Table.Buffer requires a table and optional options record")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, fmt.Errorf("Table.Buffer table: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	mode := int64(0) // BufferMode.Eager
	if len(args) > 1 && args[1].Kind() != KindNull {
		if args[1].Kind() != KindRecord {
			return Value{}, fmt.Errorf("Table.Buffer options must be a record or null: %w", ErrTypeMismatch)
		}
		value, found, err := args[1].FieldWithContext("BufferMode", context)
		if err != nil {
			return Value{}, fmt.Errorf("Table.Buffer options BufferMode: %w", err)
		}
		if found && value.Kind() != KindNull {
			number, valid := value.Number()
			if !valid || !number.IsInt() || !number.Num().IsInt64() {
				return Value{}, fmt.Errorf("Table.Buffer BufferMode must be BufferMode.Eager or BufferMode.Delayed")
			}
			mode = number.Num().Int64()
		}
	}
	switch mode {
	case 0:
		buffered, err := table.Buffer(context)
		if err != nil {
			return Value{}, fmt.Errorf("Table.Buffer: %w", err)
		}
		return TableValue(buffered), nil
	case 1:
		gate := make(chan struct{}, 1)
		gate <- struct{}{}
		var snapshot *Table
		var materializeErr error
		result, err := NewLazyTable(table.Columns(), func() (TableRowIterator, error) {
			<-gate
			defer func() { gate <- struct{}{} }()
			if snapshot == nil {
				callContext := context
				// The iterator's Next context is not available at factory time.
				// The first evaluation context is supplied through the lazy
				// table's execution context below by delayedBufferIterator.
				_ = callContext
				return &delayedBufferIterator{source: table, publish: func(buffered *Table) { snapshot = buffered }, snapshot: func() *Table { return snapshot }, materializeErr: func() error { return materializeErr }, cacheMaterializeErr: func(err error) { materializeErr = err }, gate: gate}, nil
			}
			return snapshot.Iterate()
		})
		if err != nil {
			return Value{}, err
		}
		result.planOperation = "Buffer"
		result.planDetails = "mode=Delayed"
		result.planSources = []*Table{table}
		return TableValue(result), nil
	default:
		return Value{}, fmt.Errorf("Table.Buffer unsupported BufferMode value %d", mode)
	}
}


// acquireDelayedBufferGate waits for shared snapshot state with cancellation.
func acquireDelayedBufferGate(context *EvaluationContext, gate chan struct{}) error {
	if gate == nil {
		return fmt.Errorf("Table.Buffer delayed materialization gate is unavailable")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	host := context.HostContext()
	select {
	case <-host.Done():
		return host.Err()
	case <-gate:
		// Cancellation may race with acquisition. Return ownership before
		// reporting it so another reader can continue materialization.
		if err := host.Err(); err != nil {
			gate <- struct{}{}
			return err
		}
		return nil
	}
}

func releaseDelayedBufferGate(gate chan struct{}) {
	gate <- struct{}{}
}

type delayedBufferIterator struct {
	source *Table
	publish func(*Table)
	snapshot func() *Table
	materializeErr func() error
	cacheMaterializeErr func(error)
	gate chan struct{}
	nextMu sync.Mutex
	inner TableRowIterator
	closed bool
	closeErr error
	terminalErr error
}

func (it *delayedBufferIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.nextMu.Lock()
	defer it.nextMu.Unlock()
	if it.closed {
		return Value{}, false, tableIteratorClosedError(it.terminalErr, it.closeErr)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if it.inner == nil {
		if err := acquireDelayedBufferGate(context, it.gate); err != nil {
			return Value{}, false, err
		}
		buffered := it.snapshot()
		if buffered == nil {
			if materializeErr := it.materializeErr(); materializeErr != nil {
				releaseDelayedBufferGate(it.gate)
				return Value{}, false, fmt.Errorf("Table.Buffer delayed materialization: %w", materializeErr)
			}
			var err error
			buffered, err = it.source.Buffer(context)
			if err != nil {
				if !isTransientEvaluationError(err) {
					it.cacheMaterializeErr(err)
				}
				releaseDelayedBufferGate(it.gate)
				return Value{}, false, fmt.Errorf("Table.Buffer delayed materialization: %w", err)
			}
			it.publish(buffered)
		}
		iterator, err := buffered.Iterate()
		releaseDelayedBufferGate(it.gate)
		if err != nil {
			return Value{}, false, err
		}
		it.inner = iterator
	}
	row, ok, err := invokeTableIteratorNext(it.inner, context)
	if err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		return Value{}, false, it.finish(err)
	}
	if !ok {
		if closeErr := it.closeLocked(); closeErr != nil {
			it.terminalErr = closeErr
			return Value{}, false, closeErr
		}
	}
	return row, ok, nil
}

func (it *delayedBufferIterator) finish(err error) error {
	closeErr := it.closeLocked()
	if closeErr != nil {
		err = errors.Join(err, fmt.Errorf("Table.Buffer delayed iterator close: %w", closeErr))
	}
	it.terminalErr = err
	return err
}

func (it *delayedBufferIterator) Close() error {
	it.nextMu.Lock()
	defer it.nextMu.Unlock()
	return it.closeLocked()
}

// closeLocked requires nextMu. Keeping the state transition and underlying
// iterator release in one critical section prevents Close from racing Next.
func (it *delayedBufferIterator) closeLocked() error {
	if it.closed {
		return it.closeErr
	}
	it.closed = true
	if it.inner != nil {
		inner := it.inner
		it.inner = nil
		it.closeErr = invokeTableIteratorClose(inner)
	}
	return it.closeErr
}
