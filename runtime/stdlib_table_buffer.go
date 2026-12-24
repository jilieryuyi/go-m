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
func tableBuffer(args []Value, context *EvaluationContext) (result Value, resultErr error) {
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
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		staging := newRetainedByteReservation(context)
		defer func() {
			releaseReservationAndJoin(staging, "Table.Buffer delayed schema staging release", &resultErr)
			if resultErr != nil { result = Value{} }
		}()
		if err := reserveTableColumnsSchema(staging, table.columns, "Table.Buffer delayed input schema snapshot"); err != nil { return Value{}, err }
		columns := table.Columns()
		if err := context.HostContext().Err(); err != nil { return Value{}, err }
		if err := reserveLazyProjectionSchema(context, len(columns), "Table.Buffer delayed"); err != nil { return Value{}, err }
		state := newDelayedBufferState()
		result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
			// Iterator creation must not wait for the shared materialization gate:
			// the caller's EvaluationContext is only available to Next.
			return &delayedBufferIterator{source: table, state: state}, nil
		})
		if err != nil {
			return Value{}, err
		}
		result.planOperation = "Buffer"
		result.planDetails = "mode=Delayed"
		// Preserve an immutable explain-plan snapshot rather than retaining the
		// complete source Table (rows, iterator factory, and callback graph).
		result.planSourceNodes = []TablePlanNode{table.Plan()}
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

// delayedBufferState groups the one-time materialization state shared by all
// iterators produced by a delayed Table.Buffer. Its fields are accessed only
// while gate is held; iterator-local lifecycle state remains protected by nextMu.
type delayedBufferState struct {
	gate chan struct{}
	snapshot *Table
	// reservation is the exact budget owner for the retained snapshot. Keep
	// it beside the snapshot so ownership is not discarded at publication.
	// Deterministic disposal still requires a table-level lifetime API.
	reservation *retainedByteReservation
	materializeErr error
}

func newDelayedBufferState() *delayedBufferState {
	gate := make(chan struct{}, 1)
	gate <- struct{}{}
	return &delayedBufferState{gate: gate}
}

type delayedBufferIterator struct {
	source *Table
	state *delayedBufferState
	nextMu sync.Mutex
	inner TableRowIterator
	closed bool
	closeErr error
	terminalErr error
}

// tableRowsAlreadyNormalized marks this iterator as a reader over the private
// materialized snapshot. The snapshot crossed the validating iterator boundary
// during publication, so each delayed reader must not normalize and charge the
// same immutable rows again.
func (it *delayedBufferIterator) tableRowsAlreadyNormalized() {}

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
		if it.state == nil {
			return Value{}, false, fmt.Errorf("Table.Buffer delayed materialization state is unavailable")
		}
		if err := acquireDelayedBufferGate(context, it.state.gate); err != nil {
			return Value{}, false, err
		}
		buffered := it.state.snapshot
		if buffered == nil {
			if it.state.materializeErr != nil {
				materializeErr := it.state.materializeErr
				releaseDelayedBufferGate(it.state.gate)
				return Value{}, false, fmt.Errorf("Table.Buffer delayed materialization: %w", materializeErr)
			}
			var err error
			var reservation *retainedByteReservation
			buffered, reservation, err = it.source.materializeWithReservation(context, 0)
			if err != nil {
				if !isTransientEvaluationError(err) {
					it.state.materializeErr = err
				}
				releaseDelayedBufferGate(it.state.gate)
				return Value{}, false, fmt.Errorf("Table.Buffer delayed materialization: %w", err)
			}
			// The private snapshot is now the execution source. Its provenance
			// edge and this iterator's original source pointer would otherwise
			// keep the pre-buffer source graph alive for every reader's lifetime.
			buffered.planSources = nil
			it.state.snapshot = buffered
			it.state.reservation = reservation
		}
		// Other readers may have published the shared snapshot while this
		// iterator waited for the gate. Drop our source reference in either case.
		it.source = nil
		iterator, err := buffered.Iterate()
		releaseDelayedBufferGate(it.state.gate)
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
	// Closed prevents further reads, but an underlying iterator whose Close
	// failed with pending cleanup remains owned and must be retried.
	if it.closed && it.inner == nil {
		return it.closeErr
	}
	it.closed = true
	// A reader closed before first Next must not retain the source table graph.
	it.source = nil
	// The shared state owns the published snapshot; a closed cursor no longer
	// needs that state (and its retained snapshot reservation) reachable.
	it.state = nil
	attemptErr := closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	return cacheTableIteratorResult(&it.closedResultErr, joinTableIteratorCloseErrors(it.closeErr, attemptErr))
}

// tableIteratorCleanupPending keeps this wrapper attached to an outer owner
// while a failed child Close still has retryable resources.
func (it *delayedBufferIterator) tableIteratorCleanupPending() bool {
	return it != nil && it.inner != nil
}

