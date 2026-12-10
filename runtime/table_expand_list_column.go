package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

type expandListColumnIterator struct {
	inner TableRowIterator
	column string
	outerColumnCount int
	pendingRow Value
	hasPendingRow bool
	listInitialized bool
	items *ListIterator
	itemIndex int64
	pendingItem Value
	hasPendingItem bool
	nullPending bool
	closed bool
	closeErr error
	terminalErr error
}

func (it *expandListColumnIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx == nil { ctx = NewEvaluationContext() }
	if it.closed { return Value{}, false, tableIteratorClosedError(it.terminalErr, it.closeErr) }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
	workingSet := newTableWorkingSet(ctx)
	defer workingSet.Release()
	for {
		if it.hasPendingRow {
			if err := workingSet.Reserve(48); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandListColumn working set: %w", err))
			}
			if err := workingSet.ReserveItems(it.outerColumnCount, 24); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandListColumn schema working set: %w", err))
			}
			if !it.listInitialized {
				value, found, err := it.pendingRow.FieldWithContext(it.column, ctx)
				if err != nil { return Value{}, false, it.fail(err) }
				// A lazy list-column thunk may cancel the consumer while still
				// returning its value. Keep the source row pending and defer list
				// initialization until a fresh context is supplied.
				if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
				if !found { return Value{}, false, it.fail(fmt.Errorf("source row is missing column %q", it.column)) }
				if value.Kind() == KindNull {
					it.nullPending = true
				} else {
					if value.Kind() != KindList { return Value{}, false, it.fail(fmt.Errorf("column %q must contain lists or null", it.column)) }
					it.items, err = NewListIterator(value, ctx)
					if err != nil { return Value{}, false, it.fail(fmt.Errorf("column %q: %w", it.column, err)) }
				}
				it.listInitialized = true
				// NewListIterator may itself perform context-sensitive setup.
				// Keep the initialized iterator in pending state before returning.
				if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
			}
			if it.nullPending {
				row, err := it.withValue(NullValue(), ctx, workingSet)
				if err != nil { return Value{}, false, it.fail(err) }
				if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
				it.clearPending()
				return row, true, nil
			}
			if it.hasPendingItem {
				row, err := it.withValue(it.pendingItem, ctx, workingSet)
				if err != nil { return Value{}, false, it.fail(err) }
				if err := ctx.HostContext().Err(); err != nil { return Value{}, false, err }
				it.pendingItem = Value{}
				it.hasPendingItem = false
				it.itemIndex++
				return row, true, nil
			}
			if it.items != nil {
				item, ok, err := it.items.NextWithContext(ctx)
				if err != nil { return Value{}, false, it.fail(fmt.Errorf("Table.ExpandListColumn item %d: %w", it.itemIndex, err)) }
				if ok {
					it.pendingItem = item
					it.hasPendingItem = true
					continue
				}
				it.clearPending()
				// Empty lists do not emit a row. Their detached source fields and
				// per-row bookkeeping are no longer live, so return that temporary
				// reservation before scanning the next source row in this Next call.
				workingSet.Release()
				continue
			}
			it.clearPending()
			continue
		}
		row, ok, err := it.inner.Next(ctx)
		if err != nil {
			if isTransientEvaluationError(err) { return Value{}, false, err }
			return Value{}, false, it.finish(err)
		}
		if !ok {
			if closeErr := it.Close(); closeErr != nil {
				it.terminalErr = closeErr
				return Value{}, false, closeErr
			}
			return Value{}, false, nil
		}
		it.pendingRow = row
		it.hasPendingRow = true
		// The source may complete a row read while canceling this consumer.
		// Retain the row before returning so a fresh context can resume without
		// advancing the upstream iterator or constructing partial output.
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
}

func (it *expandListColumnIterator) withValue(value Value, ctx *EvaluationContext, workingSet *tableWorkingSet) (Value, error) {
	fields, err := it.pendingRow.FieldsWithContext(ctx)
	if err != nil { return Value{}, err }
	// The detached source fields and the replacement RecordValue field
	// vector coexist until the output row is constructed.
	if err := workingSet.ReserveItems(len(fields), 24); err != nil {
		return Value{}, fmt.Errorf("Table.ExpandListColumn output fields working set: %w", err)
	}
	if len(fields) > it.outerColumnCount {
		if err := workingSet.ReserveItems(len(fields)-it.outerColumnCount, 24); err != nil { return Value{}, fmt.Errorf("Table.ExpandListColumn dynamic field working set: %w", err) }
	}
	for i := range fields {
		if fields[i].Name == it.column { fields[i].Value = value; return RecordValue(fields...) }
	}
	return Value{}, fmt.Errorf("source row is missing column %q", it.column)
}

func (it *expandListColumnIterator) clearPending() {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.listInitialized = false
	if it.items != nil {
		// ListIterator owns references to the source list and its construction
		// context. Expansion may stop before list EOF (for example, explicit
		// Close or a later permanent row error), so release that cursor here
		// rather than relying on garbage collection.
		_ = it.items.Close()
		it.items = nil
	}
	it.itemIndex = 0
	it.pendingItem = Value{}
	it.hasPendingItem = false
	it.nullPending = false
}

func (it *expandListColumnIterator) fail(err error) error {
	if isTransientEvaluationError(err) { return err }
	return it.finish(err)
}

func (it *expandListColumnIterator) finish(err error) error {
	closeErr := it.Close()
	if closeErr != nil {
		err = errors.Join(err, fmt.Errorf("Table.ExpandListColumn iterator close: %w", closeErr))
	}
	it.terminalErr = err
	return err
}

func (it *expandListColumnIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil
}

func (it *expandListColumnIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.clearPending()
		it.column = ""
		it.outerColumnCount = 0
	}
	// Closing the wrapper is terminal, but a failed child cleanup remains
	// owned and must be retried by a later Close call.
	if it.inner != nil {
		if err := invokeTableIteratorClose(it.inner); err != nil {
			it.closeErr = appendTableIteratorCloseError(it.closeErr, err)
			if state, ok := it.inner.(tableIteratorCleanupState); ok && !state.tableIteratorCleanupPending() {
				it.inner = nil
			}
		} else {
			it.inner = nil
		}
	}
	return it.closeErr
}

func tableExpandListColumn(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.ExpandListColumn: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	column, ok := args[1].Text()
	if !ok || column == "" { return Value{}, fmt.Errorf("Table.ExpandListColumn column must be non-empty text") }
	if tableColumnIndex(table.columns, column) < 0 { return Value{}, fmt.Errorf("Table.ExpandListColumn: column %q not found", column) }
	if ctx == nil { ctx = NewEvaluationContext() }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(ctx)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.ExpandListColumn input schema snapshot"); err != nil { return Value{}, err }
	columns := table.Columns()
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	columnIndex := tableColumnIndex(columns, column)
	if columnIndex >= 0 {
		itemType := semantic.AnyType()
		declared := columns[columnIndex].Type
		outerNullable := columns[columnIndex].Optional
		if declared != nil {
			listType := cloneType(*declared)
			if listType.Kind == semantic.TypeNullable && listType.Item != nil {
				outerNullable = true
				listType = *listType.Item
			}
			if listType.Kind == semantic.TypeList && listType.Item != nil {
				itemType = cloneType(*listType.Item)
			}
		}
		if outerNullable && itemType.Kind != semantic.TypeNullable {
			itemType = semantic.Type{Kind:semantic.TypeNullable, Item:typePointer(itemType)}
		}
		columns[columnIndex].Type = typePointer(itemType)
		columns[columnIndex].TypeName = itemType.String()
	}
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.ExpandListColumn"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil { return nil, openErr }
		return &expandListColumnIterator{inner:inner, column:column, outerColumnCount:len(table.columns)}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "ExpandListColumn"
	result.planDetails = fmt.Sprintf("column=%s", column)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return TableValue(result), nil
}
