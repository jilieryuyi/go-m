package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

func tableCombine(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 1 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.Combine tables: %w", ErrTypeMismatch)
	}
	var values []Value
	var err error
	list := args[0]
	if list.listBackingValid() && list.lazyList == nil && list.listRange == nil &&
		list.listView == nil && list.listConcat == nil && list.listZip == nil && list.listGenerator == nil {
		// The eager immutable backing slice already is the argument snapshot.
		// Reuse it instead of materializing a second Value slice through
		// ListWithContext, which charges temporary bytes/rows that Combine
		// cannot retain or refund after extracting the table pointers.
		values = list.list
	} else {
		values, err = list.ListWithContext(context)
		if err != nil { return Value{}, fmt.Errorf("Table.Combine tables: %w", err) }
	}
	tables := make([]*Table, len(values))
	for i, value := range values {
		if value.Kind() != KindTable || value.table == nil {
			return Value{}, fmt.Errorf("Table.Combine item %d: expected a valid table", i)
		}
		// Table payloads are immutable. Retain the existing table directly;
		// Value.Table() would deep-clone every input row before a lazy combine.
		tables[i] = value.table
	}

	var names []string
	var declaredSchema []TableColumn
	if len(args) > 1 && args[1].Kind() != KindNull {
		switch args[1].Kind() {
		case KindList:
			names, err = textList(args[1], context)
			if err != nil { return Value{}, fmt.Errorf("Table.Combine columns: %w", err) }
		case KindType:
			declaredSchema, err = tableColumnsFromTypeValue(args[1])
			if err != nil { return Value{}, fmt.Errorf("Table.Combine schema: %w", err) }
			for _, column := range declaredSchema { names = append(names, column.Name) }
		default:
			return Value{}, fmt.Errorf("Table.Combine columns must be a list of column names or a table type")
		}
		if len(names) == 0 { return Value{}, fmt.Errorf("Table.Combine columns must not be empty") }
		seen := make(map[string]struct{}, len(names))
		for _, name := range names {
			if name == "" { return Value{}, fmt.Errorf("Table.Combine column name must not be empty") }
			if _, exists := seen[name]; exists { return Value{}, fmt.Errorf("Table.Combine duplicate column %q", name) }
			seen[name] = struct{}{}
		}
	} else {
		seen := make(map[string]struct{})
		for _, table := range tables {
			for _, column := range table.columns {
				if _, exists := seen[column.Name]; exists { continue }
				seen[column.Name] = struct{}{}
				names = append(names, column.Name)
			}
		}
	}
	// Empty materialized inputs contribute declared names and types, but
	// must not make a column optional merely because they contain no rows.
	// Lazy inputs are treated as potentially populated because their cardinality
	// is not known without consuming them.
	hasPopulatedInputs := false
	for _, table := range tables {
		if table.iteratorFactory != nil || len(table.rows) > 0 {
			hasPopulatedInputs = true
			break
		}
	}
	columns := make([]TableColumn, len(names))
	for i, name := range names {
		columns[i] = TableColumn{Name:name, TypeName:"any", Type:&semantic.Type{Kind:semantic.TypeAny}, Optional:true}
		if len(declaredSchema) > 0 {
			columns[i] = declaredSchema[i]
			continue
		}
		var merged semantic.Type
		hasType := false
		allPresent := len(tables) > 0
		optional := false
		for _, table := range tables {
			presenceRelevant := !hasPopulatedInputs || table.iteratorFactory != nil || len(table.rows) > 0
			index := tableColumnIndex(table.columns, name)
			if index < 0 {
				if presenceRelevant {
					allPresent = false
				}
				continue
			}
			candidate := table.columns[index]
			optional = optional || candidate.Optional
			candidateType := semanticTypeFromName(candidate.TypeName)
			if candidate.Type != nil { candidateType = *candidate.Type }
			if !hasType {
				merged = candidateType
				hasType = true
			} else {
				merged = mergeSemanticTypes(merged, candidateType)
			}
		}
		if hasType {
			columns[i].Type = &merged
			columns[i].TypeName = merged.String()
		}
		columns[i].Optional = optional || !allPresent
	}
	if len(tables) == 0 {
		empty, err := NewTable(columns, nil)
		if err != nil { return Value{}, err }
		return tableValueOwned(empty), nil
	}
	// Keep a dedicated immutable snapshot for the reusable iterator factory.
	// Every Iterate call gets its own mutable slice because the iterator clears
	// consumed entries as it advances to release source-table references.
	factoryTables := append([]*Table(nil), tables...)
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		iteratorTables := append([]*Table(nil), factoryTables...)
		return &tableCombineIterator{tables:iteratorTables, columns:columns}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "Combine"
	result.planDetails = fmt.Sprintf("tables=%d, columns=%s", len(tables), strings.Join(names, ","))
	result.planSources = append([]*Table(nil), tables...)
	// A source plan's root operation is identical for every output column.
	// Snapshot it once per input instead of rebuilding the entire plan tree
	// inside the column-by-input lineage loop.
	sourceOperations := make([]string, len(tables))
	for i, source := range tables {
		sourceOperations[i] = source.planNode().Operation
	}

	// Count the exact number of source edges before constructing lineage.
	// This avoids one independently growing Sources slice per output column.
	sourceCount := 0
	for _, column := range columns {
		for _, source := range tables {
			if tableColumnIndex(source.columns, column.Name) >= 0 {
				sourceCount++
			}
		}
	}
	result.columnLineage = make([]ColumnLineage, len(columns))
	var sourcesBacking []ColumnLineageSource
	if sourceCount > 0 {
		sourcesBacking = make([]ColumnLineageSource, sourceCount)
	}
	sourceOffset := 0
	for columnIndex, column := range columns {
		mapping := ColumnLineage{OutputName: column.Name}
		columnSourceCount := 0
		for _, source := range tables {
			if tableColumnIndex(source.columns, column.Name) >= 0 {
				columnSourceCount++
			}
		}
		if columnSourceCount > 0 {
			sourceEnd := sourceOffset + columnSourceCount
			mapping.Sources = sourcesBacking[sourceOffset:sourceEnd:sourceEnd]
			sourceIndex := 0
			for inputIndex, source := range tables {
				if tableColumnIndex(source.columns, column.Name) < 0 {
					continue
				}
				mapping.Sources[sourceIndex] = ColumnLineageSource{
					InputIndex: inputIndex, ColumnName: column.Name,
					Operation: sourceOperations[inputIndex],
				}
				sourceIndex++
			}
			sourceOffset = sourceEnd
		}
		if len(mapping.Sources) == 1 {
			mapping.SourceName = mapping.Sources[0].ColumnName
			mapping.SourceInputIndex = mapping.Sources[0].InputIndex
			mapping.SourceOperation = mapping.Sources[0].Operation
		}
		result.columnLineage[columnIndex] = mapping
	}
	return tableValueOwned(result), nil
}

func sameSemanticType(left, right *semantic.Type) bool {
	if left == nil || right == nil { return left == nil && right == nil }
	return left.String() == right.String()
}

type tableCombineIterator struct {
	tables []*Table
	columns []TableColumn
	index int
	current TableRowIterator
	closed bool
	closeErr error
	terminalErr error
	pendingChildErr error
	closedResultErr error
	pendingRow Value
	hasPendingRow bool
}

func (it *tableCombineIterator) finish(err error) error {
	if it.closed {
		if it.terminalErr != nil { return it.terminalErr }
		return err
	}
	closeErr := it.Close()
	if closeErr != nil {
		if err == nil { err = fmt.Errorf("Table.Combine input %d close: %w", it.index, closeErr) } else {
			err = errors.Join(err, fmt.Errorf("Table.Combine input %d close: %w", it.index, closeErr))
		}
	}
	it.terminalErr = err
	// Close caches the diagnostics visible at the time of the cleanup attempt.
	// finish adds the operation failure after Close returns, so refresh that
	// snapshot to ensure subsequent Next calls retain both read and cleanup causes.
	it.closedResultErr = err
	return err
}

func (it *tableCombineIterator) fail(err error) error {
	if isTransientEvaluationError(err) { return err }
	return it.finish(err)
}

func (it *tableCombineIterator) Next(context *EvaluationContext) (value Value, ok bool, resultErr error) {
	if it.closed {
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, nil, &it.closedResultErr)
		return Value{}, false, err
	}
	workingSet := newTableWorkingSet(context)
	defer func() {
		if releaseErr := workingSet.Release(); releaseErr != nil {
			cleanupErr := fmt.Errorf("Table.Combine working-set release: %w", releaseErr)
			// Do not lose a fully projected row if releasing this call's
			// temporary budget fails. Keep it as the iterator checkpoint so
			// the caller can retry after repairing the accounting ledger.
			if ok {
				it.pendingRow = value
				it.hasPendingRow = true
				value = Value{}
				ok = false
			}
			resultErr = errors.Join(resultErr, cleanupErr)
			if it.closed {
				it.terminalErr = errors.Join(it.terminalErr, cleanupErr)
			}
		}
	}()
	for it.index < len(it.tables) {
		if context != nil {
			if err := context.HostContext().Err(); err != nil {
				if isTransientEvaluationError(err) { return Value{}, false, err }
				return Value{}, false, it.finish(err)
			}
		}
		if it.current == nil {
			iterator, err := it.tables[it.index].Iterate()
			if err != nil {
				wrapped := fmt.Errorf("Table.Combine input %d: %w", it.index, err)
				if isTransientEvaluationError(err) { return Value{}, false, wrapped }
				return Value{}, false, it.finish(wrapped)
			}
			it.current = iterator
		}
		var row Value
		if it.hasPendingRow {
			row = it.pendingRow
		} else {
			var ok bool
			var err error
			row, ok, err = invokeTableIteratorNextOwned(it.current, context)
			if err != nil {
				wrapped := fmt.Errorf("Table.Combine input %d: %w", it.index, err)
				if isTransientEvaluationError(err) { return Value{}, false, wrapped }
				var cleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &cleanupOnlyErr) {
					// EOF committed this input boundary. Retry its cleanup before
					// advancing to the next input, rather than making Combine
					// terminal when the deferred child Close can now complete.
					if retryErr := retryTableIteratorEOFCleanup(it.current, err); retryErr == nil {
						inputIndex := it.index
						it.current = nil
						it.tables[inputIndex] = nil
						it.index++
						continue
					}
					it.closed = true
					if closeErr := closeTableIteratorOnceAttempt(&it.current, &it.closeErr); closeErr != nil {
						it.pendingChildErr = fmt.Errorf("Table.Combine input %d close: %w", it.index, closeErr)
						wrapped = errors.Join(wrapped, it.pendingChildErr)
					}
					it.tables = nil
					it.columns = nil
					return Value{}, false, wrapped
				}
				// A validating child closes itself when it observes EOF. If that
				// close fails but retains ownership, Next returns the cleanup
				// diagnostic. Give the child wrapper one explicit cleanup attempt
				// here, then leave any remaining retry to the caller's Close.
				if owner, pending := it.current.(interface{ tableIteratorCleanupPending() bool }); pending && owner.tableIteratorCleanupPending() {
					it.closed = true
					if closeErr := closeTableIteratorOnceAttempt(&it.current, &it.closeErr); closeErr != nil {
						it.pendingChildErr = fmt.Errorf("Table.Combine input %d close: %w", it.index, closeErr)
						wrapped = errors.Join(wrapped, it.pendingChildErr)
					}
					it.tables = nil
					it.columns = nil
					return Value{}, false, wrapped
				}
				return Value{}, false, it.finish(wrapped)
			}
			if !ok {
				inputIndex := it.index
				// Retain the current iterator if its Close reports pending
				// cleanup. finish/Close can then retry it instead of losing
				// the only ownership handle.
				childClosed := false
				var childCloseErr error
				// A validating iterator may already have attempted child cleanup
				// while returning EOF from Next. Capture that provenance before
				// Close consumes its one-shot handoff; the Close below is then
				// the one allowed retry for this demand.
				closeAttemptedFromNext := hasTableIteratorCloseAttempted(it.current)
				closeErr := closeTableIteratorOnce(&it.current, &childClosed, &childCloseErr)
				if closeErr != nil && it.current != nil && !closeAttemptedFromNext {
					// EOF commits the input boundary. Make one bounded cleanup retry
					// before returning control: this lets a child whose first Close
					// failed transiently detach without requiring the caller to know
					// about an internal iterator ownership layer. Keep the first
					// diagnostic observable even when that retry succeeds.
					firstCloseErr := closeErr
					var retryClosed bool
					retryErr := closeTableIteratorOnce(&it.current, &retryClosed, &childCloseErr)
					if retryErr == nil {
						it.closed = true
						it.terminalErr = firstCloseErr
						it.tables = nil
						it.columns = nil
						return Value{}, false, firstCloseErr
					}
					closeErr = appendTableIteratorCloseError(firstCloseErr, retryErr)
				}
				if closeErr != nil {
					// A second failed attempt leaves cleanup explicitly owned by
					// Combine. The caller can retry through Close; this transient
					// cleanup diagnostic must not become a terminal operation error.
					it.closed = true
					it.pendingChildErr = fmt.Errorf("Table.Combine input %d close: %w", inputIndex, closeErr)
					it.tables = nil
					it.columns = nil
					return Value{}, false, it.pendingChildErr
				}
				// The input iterator is now fully detached. Drop the consumed
				// Table instead of retaining earlier inputs until final EOF.
				it.tables[inputIndex] = nil
				it.index++
				continue
			}
			it.pendingRow = row
			it.hasPendingRow = true
		}
		if err := workingSet.Reserve(48); err != nil {
			return Value{}, false, it.fail(fmt.Errorf("Table.Combine row working set: %w", err))
		}
		if err := workingSet.ReserveItems(len(it.columns), 24); err != nil {
			return Value{}, false, it.fail(fmt.Errorf("Table.Combine schema working set: %w", err))
		}
		fields, err := row.FieldsWithContext(context)
		if err != nil {
			wrapped := fmt.Errorf("Table.Combine input %d row conversion: %w", it.index, err)
			if isTransientEvaluationError(err) {
				// The row is checkpointed in pendingRow, so the child no longer
				// needs to retain its published-row budget while a lazy field is
				// retried. Release the owned row charge before returning control.
				if releaseErr := releaseOwnedTableIteratorRow(it.current); releaseErr != nil {
					return Value{}, false, errors.Join(wrapped, fmt.Errorf("Table.Combine input %d row release: %w", it.index, releaseErr))
				}
				return Value{}, false, wrapped
			}
			return Value{}, false, it.finish(wrapped)
		}
		if len(fields) > len(it.columns) {
			if err := workingSet.ReserveItems(len(fields)-len(it.columns), 24); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.Combine dynamic field working set: %w", err))
			}
		}
		if err := workingSet.ReserveItems(len(fields), 32); err != nil {
			return Value{}, false, it.fail(fmt.Errorf("Table.Combine projection working set: %w", err))
		}
		if err := workingSet.Reserve(32); err != nil {
			return Value{}, false, it.fail(fmt.Errorf("Table.Combine projection overhead: %w", err))
		}
		if err := workingSet.ReserveItems(len(it.columns), 24); err != nil {
			return Value{}, false, it.fail(fmt.Errorf("Table.Combine output fields working set: %w", err))
		}
		byName := make(map[string]Value, len(fields))
		for _, field := range fields { byName[field.Name] = field.Value }
		ordered := make([]RecordField, 0, len(it.columns))
		for _, column := range it.columns {
			value, exists := byName[column.Name]
			if !exists { continue }
			ordered = append(ordered, RecordField{Name:column.Name, Value:value})
		}
		result, err := RecordValue(ordered...)
		if err != nil { return Value{}, false, it.finish(err) }
		// The projected Combine record is now independent of the child's
		// temporary row reservation. Release it before publishing the result.
		if err := releaseOwnedTableIteratorRow(it.current); err != nil {
			return Value{}, false, fmt.Errorf("Table.Combine input %d row release: %w", it.index, err)
		}
		it.pendingRow = Value{}
		it.hasPendingRow = false
		return result, true, nil
	}
	if err := it.Close(); err != nil {
		// At EOF, a retryable child Close failure is a cleanup obligation,
		// not a terminal execution error. Preserve the historical diagnostic
		// only when the child reports that cleanup is already complete.
		if !it.tableIteratorCleanupPending() {
			it.terminalErr = err
		}
		return Value{}, false, err
	}
	return Value{}, false, nil
}

func (it *tableCombineIterator) Close() error {
	it.closed = true
	it.pendingRow = Value{}
	it.hasPendingRow = false
	// closeTableIteratorOnceAttempt preserves a child with retryable cleanup
	// state and detaches children whose cleanup is complete, even when they
	// return a historical diagnostic. Keep this attempt's error separate so
	// a successful retry can clear it without losing completed diagnostics.
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.current, &it.closeErr)
	it.tables = nil
	it.columns = nil
	aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, it.pendingChildErr, nil)
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

func (it *tableCombineIterator) tableIteratorCleanupPending() bool {
	return it.current != nil
}
