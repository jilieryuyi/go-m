package runtime

import (
	"errors"
	"fmt"
	"unsafe"
)

// fillUpTableIterator buffers a repeatable source once per traversal because
// FillUp needs future values. It charges both row and estimated retained-byte
// budgets while buffering, and preserves the current row if a byte budget
// rejects the reservation.
type fillUpTableIterator struct {
	source *Table
	selected map[string]struct{}
	rows []Value
	sourceIterator TableRowIterator
	sourceDone bool
	pendingRow Value
	hasPendingRow bool
	nextReverse int
	previous map[string]Value
	buffered bool
	initialized bool
	output []Value
	outputIndex int
	closed bool
	closeErr error
	closeRetryErr error
	terminalErr error
	reservation *retainedByteReservation
	rowsCapacityBytes int64
	pendingRowReserved bool
	previousStateReserved bool
}

func (it *fillUpTableIterator) initialize(ctx *EvaluationContext) error {
	if it.initialized { return nil }
	// EOF is durable, but the source iterator remains owned until its Close
	// boundary confirms that all deferred child cleanup has completed.
	if it.sourceDone && it.sourceIterator != nil {
		if closeErr := closeTableIteratorOnceAttempt(&it.sourceIterator, &it.closeErr); closeErr != nil {
			return closeErr
		}
	}
	if !it.buffered {
		if it.sourceIterator == nil && !it.sourceDone {
			iterator, err := it.source.Iterate()
			if err != nil { return err }
			it.sourceIterator = iterator
		}
		for !it.sourceDone {
			if err := ctx.HostContext().Err(); err != nil { return err }
			if !it.hasPendingRow {
				row, ok, err := invokeTableIteratorNextOwned(it.sourceIterator, ctx)
				if err != nil { return err }
				if !ok {
					it.sourceDone = true
					if closeErr := closeTableIteratorOnceAttempt(&it.sourceIterator, &it.closeErr); closeErr != nil {
						return closeErr
					}
					break
				}
				it.pendingRow = row
				it.hasPendingRow = true
			}
			fields, err := it.pendingRow.FieldsWithContext(ctx)
			if err != nil { return err }
			retainedBytes := int64(64 + len(fields)*48)
			for _, field := range fields {
				retainedBytes += int64(len(field.Name))
				if value, ok := field.Value.Text(); ok { retainedBytes += int64(len(value)) }
			}
			if !it.pendingRowReserved {
				// A validating source already owns a published-row token for
				// this exact value. Adopt that token instead of charging a second
				// copy while both parent and child temporarily retain the row.
				// The validator detaches it only after destination admission
				// succeeds; on failure the source remains the budget owner.
				if adopter, ok := it.sourceIterator.(interface {
					adoptPublishedRowReservation(*EvaluationContext, int64) (*retainedByteReservation, bool, error)
				}); ok && it.reservation == nil {
					token, adopted, err := adopter.adoptPublishedRowReservation(ctx, retainedBytes)
					if err != nil { return err }
					if adopted {
						it.reservation = token
						it.pendingRowReserved = true
					}
				}
				if !it.pendingRowReserved {
					if err := it.reserveRetainedBytes(ctx, retainedBytes); err != nil { return err }
					it.pendingRowReserved = true
				}
			}
			// The FillUp buffer now owns an independent retained-byte charge
			// for this row. Release the validating source's published-row
			// reservation before reserving the reverse working set; otherwise
			// the same row is charged to both parent and child during buffering.
			// A failed release remains attached to the child and is retried
			// here without rereading or dropping the pending row.
			if err := releaseOwnedTableIteratorRow(it.sourceIterator); err != nil { return err }
			if err := it.ensureRowsCapacity(ctx); err != nil { return err }
			it.rows = append(it.rows, it.pendingRow)
			it.pendingRow = Value{}
			it.hasPendingRow = false
			it.pendingRowReserved = false
		}
		it.nextReverse = len(it.rows)-1
		it.buffered = true
	}
	return it.fillReverse(ctx)
}


// ensureRowsCapacity reserves the replacement backing array before allocating
// it. The old capacity remains charged until the copy completes, so temporary
// overlap during growth is included in the peak memory budget.
func (it *fillUpTableIterator) ensureRowsCapacity(ctx *EvaluationContext) error {
	if len(it.rows) < cap(it.rows) { return nil }
	// Start with one slot: FillUp may be driven under a tight byte
	// budget, and eagerly reserving four Value slots can reject a single
	// pending row even when the row and a minimal buffer fit. Continue
	// geometric growth after the first committed row.
	newCapacity := 1
	if cap(it.rows) > 0 {
		if cap(it.rows) > int(^uint(0)>>1)/2 { return fmt.Errorf("Table.FillUp row buffer capacity overflow") }
		newCapacity = cap(it.rows) * 2
	}
	valueSize := int64(unsafe.Sizeof(Value{}))
	if int64(newCapacity) > int64(^uint64(0)>>1)/valueSize { return fmt.Errorf("Table.FillUp row buffer byte size overflow") }
	newCapacityBytes := int64(newCapacity) * valueSize
	if err := it.reserveRetainedBytes(ctx, newCapacityBytes); err != nil { return err }
	rows := make([]Value, len(it.rows), newCapacity)
	copy(rows, it.rows)
	it.rows = rows
	if it.rowsCapacityBytes > 0 {
		if err := it.reservation.ReleaseBytes(it.rowsCapacityBytes); err != nil { return err }
	}
	it.rowsCapacityBytes = newCapacityBytes
	return nil
}
// reserveRetainedBytes accounts for the complete buffer in the context that is
// currently driving the iterator. A retry with a fresh context must transfer
// the outstanding reservation rather than silently treating previously
// buffered rows as free memory.
func (it *fillUpTableIterator) reserveRetainedBytes(ctx *EvaluationContext, additional int64) error {
	if it.reservation == nil { it.reservation = newRetainedByteReservation(ctx) }
	if err := it.reservation.Transfer(ctx); err != nil { return err }
	return it.reservation.Reserve(additional)
}

func (it *fillUpTableIterator) fillReverse(ctx *EvaluationContext) error {
	// Transfer retained charges even when a retry starts after source EOF.
	if err := it.reserveRetainedBytes(ctx, 0); err != nil { return err }
	if !it.previousStateReserved {
		stateBytes := int64(64) + int64(len(it.selected))*32
		if err := it.reserveRetainedBytes(ctx, stateBytes); err != nil { return err }
		it.previous = make(map[string]Value, len(it.selected))
		it.previousStateReserved = true
	}
	for it.nextReverse >= 0 {
		if err := ctx.HostContext().Err(); err != nil { return err }
		scratchBytes := int64(32) + int64(len(it.source.columns))*48
		if err := ctx.consumeBytes(scratchBytes); err != nil { return err }
		err := it.fillReverseRow(ctx)
		ctx.releaseBytes(scratchBytes)
		if err != nil { return err }
	}
	it.output = it.rows
	it.rows = nil
	it.previous = nil
	it.initialized = true
	return nil
}

func (it *fillUpTableIterator) fillReverseRow(ctx *EvaluationContext) error {
	row := it.rows[it.nextReverse]
	fields, err := row.FieldsWithContext(ctx)
	if err != nil { return err }
	if err := ctx.HostContext().Err(); err != nil { return err }
	for i := range fields {
		if _, fill := it.selected[fields[i].Name]; !fill { continue }
		if fields[i].Value.Kind() == KindNull {
			if value, exists := it.previous[fields[i].Name]; exists { fields[i].Value = value }
		}
	}
	normalized, err := RecordValue(fields...)
	if err != nil { return err }
	if err := ctx.HostContext().Err(); err != nil { return err }
	// Commit the row before updating carry state; no temporary updates map.
	it.rows[it.nextReverse] = normalized
	for i := range fields {
		if _, fill := it.selected[fields[i].Name]; !fill { continue }
		if fields[i].Value.Kind() != KindNull { it.previous[fields[i].Name] = fields[i].Value }
	}
	it.nextReverse--
	return nil
}

func (it *fillUpTableIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx == nil { ctx = NewEvaluationContext() }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
	if it.closed { return Value{}, false, tableIteratorClosedError(it.terminalErr, it.closeErr) }
	if err := it.initialize(ctx); err != nil {
		if isTransientEvaluationError(err) { return Value{}, false, err }
		return Value{}, false, it.finish(err)
	}
	if it.outputIndex >= len(it.output) {
		if err := it.Close(); err != nil {
			it.terminalErr = err
			return Value{}, false, err
		}
		return Value{}, false, nil
	}
	row := it.output[it.outputIndex]
	it.outputIndex++
	return row, true, nil
}

func (it *fillUpTableIterator) finish(err error) error {
	if closeErr := it.Close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("Table.FillUp iterator close: %w", closeErr))
	}
	it.terminalErr = err
	return err
}

func (it *fillUpTableIterator) tableIteratorCleanupPending() bool {
	return it.sourceIterator != nil || it.reservation != nil
}

func (it *fillUpTableIterator) Close() error {
	// closeRetryErr is attempt-local; a successful retry must not replay a
	// transient reservation/source cleanup diagnostic from an earlier call.
	it.closeRetryErr = nil
	it.closed = true
	it.rows = nil
	it.output = nil
	if it.reservation != nil {
		if err := it.reservation.Release(); err != nil {
			it.closeRetryErr = joinTableIteratorCloseErrors(it.closeRetryErr, err)
		} else {
			it.reservation = nil
			it.closeRetryErr = nil
		}
	}
	if it.reservation == nil {
		it.rowsCapacityBytes = 0
		it.previousStateReserved = false
	}
	it.previous = nil
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingRowReserved = false
	childCloseErr := closeTableIteratorOnceAttempt(&it.sourceIterator, &it.closeErr)
	it.closeRetryErr = joinTableIteratorCloseErrors(it.closeRetryErr, childCloseErr)
	it.source = nil
	it.selected = nil
	// A terminal Next/finish result already published the completed source
	// Close diagnostic to its caller. Keep that diagnostic in terminalErr for
	// closed-Next replay, but do not report it again as unfinished work from a
	// later explicit Close. A still-failing reservation/source cleanup remains
	// attempt-local and is returned until its owner is successfully released.
	if it.terminalErr != nil {
		// The terminal Next result already includes every completed source
		// Close diagnostic captured by finish/EOF. The shared close helper may
		// surface that same completed history through closeRetryErr when a child
		// wrapper retains it beside another retryable owner. Remove only the
		// already-published closeErr causes; independent retry failures remain.
		it.closeRetryErr = removeTableIteratorCloseCause(it.closeRetryErr, it.closeErr)
		it.closeErr = nil
		return it.closeRetryErr
	}
	return joinTableIteratorCloseErrors(it.closeErr, it.closeRetryErr)
}

func tableFillUp(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.FillUp: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	names, err := textListOrSingle(args[1], ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FillUp columns: %w", err) }
	if len(names) == 0 { return Value{}, fmt.Errorf("Table.FillUp requires at least one column") }
	selected := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" { return Value{}, fmt.Errorf("Table.FillUp column name must not be empty") }
		if _, duplicate := selected[name]; duplicate { return Value{}, fmt.Errorf("Table.FillUp duplicate column %q", name) }
		selected[name] = struct{}{}
	}
	available := make(map[string]struct{}, len(table.columns))
	for _, column := range table.columns { available[column.Name] = struct{}{} }
	for name := range selected {
		if _, ok := available[name]; !ok { return Value{}, fmt.Errorf("Table.FillUp: column %q not found", name) }
	}
	if ctx == nil { ctx = NewEvaluationContext() }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(ctx)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.FillUp input schema snapshot"); err != nil { return Value{}, err }
	columns := table.Columns()
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.FillUp"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &fillUpTableIterator{source:table, selected:selected}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "FillUp"
	result.planDetails = fmt.Sprintf("columns=%v; requires per-traversal buffering", names)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return TableValue(result), nil
}
