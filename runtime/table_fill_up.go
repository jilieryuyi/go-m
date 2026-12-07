package runtime

import (
	"errors"
	"fmt"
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
	terminalErr error
}

func (it *fillUpTableIterator) initialize(ctx *EvaluationContext) error {
	if it.initialized { return nil }
	if !it.buffered {
		if it.sourceIterator == nil && !it.sourceDone {
			iterator, err := it.source.Iterate()
			if err != nil { return err }
			it.sourceIterator = iterator
		}
		for !it.sourceDone {
			if err := ctx.HostContext().Err(); err != nil { return err }
			if !it.hasPendingRow {
				row, ok, err := it.sourceIterator.Next(ctx)
				if err != nil { return err }
				if !ok {
					it.sourceDone = true
					sourceIterator := it.sourceIterator
					it.sourceIterator = nil
					if closeErr := invokeTableIteratorClose(sourceIterator); closeErr != nil { return closeErr }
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
			if err := ctx.consumeBytes(retainedBytes); err != nil { return err }
			it.rows = append(it.rows, it.pendingRow)
			it.pendingRow = Value{}
			it.hasPendingRow = false
		}
		it.nextReverse = len(it.rows)-1
		it.previous = make(map[string]Value, len(it.selected))
		it.buffered = true
	}
	return it.fillReverse(ctx)
}

func (it *fillUpTableIterator) fillReverse(ctx *EvaluationContext) error {
	for it.nextReverse >= 0 {
		if err := ctx.HostContext().Err(); err != nil { return err }
		row := it.rows[it.nextReverse]
		fields, err := row.FieldsWithContext(ctx)
		if err != nil { return err }
		updates := make(map[string]Value, len(it.selected))
		for i := range fields {
			if _, fill := it.selected[fields[i].Name]; !fill { continue }
			if fields[i].Value.Kind() == KindNull {
				if value, exists := it.previous[fields[i].Name]; exists { fields[i].Value = value }
			} else {
				updates[fields[i].Name] = fields[i].Value
			}
		}
		normalized, err := RecordValue(fields...)
		if err != nil { return err }
		// Commit the row and carry-forward state atomically.
		it.rows[it.nextReverse] = normalized
		for name, value := range updates { it.previous[name] = value }
		it.nextReverse--
	}
	it.output = it.rows
	it.rows = nil
	it.previous = nil
	it.initialized = true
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

func (it *fillUpTableIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	it.rows = nil
	it.output = nil
	it.previous = nil
	it.pendingRow = Value{}
	it.hasPendingRow = false
	if it.sourceIterator != nil {
		err := invokeTableIteratorClose(it.sourceIterator)
		it.sourceIterator = nil
		it.closeErr = err
	}
	it.source = nil
	it.selected = nil
	return it.closeErr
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
	result, err := NewLazyTable(table.Columns(), func() (TableRowIterator, error) {
		return &fillUpTableIterator{source:table, selected:selected}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "FillUp"
	result.planDetails = fmt.Sprintf("columns=%v; requires per-traversal buffering", names)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return TableValue(result), nil
}
