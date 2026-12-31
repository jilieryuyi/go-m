package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableIteratorRequiresRetainedOutputRowReservation reports whether the
// most recently emitted row replaced a child row that carried a retained
// reservation. ExpandList only needs a new caller-owned charge when it has
// released such an input token; eager/unowned source rows keep their existing
// working-set-only accounting.
func (it *expandListColumnIterator) tableIteratorRequiresRetainedOutputRowReservation() bool {
	return it != nil && it.publishedOutputRequiresReservation
}

type expandListColumnIterator struct {
	inner                              TableRowIterator
	column                             string
	outerColumnCount                   int
	pendingRow                         Value
	pendingRowOwner                    TableRowIterator
	hasPendingRow                      bool
	pendingListValue                   Value
	pendingListFieldFound              bool
	hasPendingListValue                bool
	listInitialized                    bool
	items                              *ListIterator
	itemIndex                          int64
	pendingItem                        Value
	hasPendingItem                     bool
	nullPending                        bool
	closed                             bool
	closeErr                           error
	closeRetryErr                      error
	terminalErr                        error
	workingSet                         *tableWorkingSet
	workingSetReleaseErr               error
	pendingRowReleaseErr               error
	pendingOutput                      Value
	hasPendingOutput                   bool
	workingSetRowPrepared              bool
	pendingRowRequiresReservation      bool
	publishedOutputRequiresReservation bool
}

func (it *expandListColumnIterator) Next(ctx *EvaluationContext) (result Value, ok bool, resultErr error) {
	// The outer validator observes the previous output marker immediately
	// after this call returns. Reaching the next call means that observation
	// has completed and the marker can be reset.
	it.publishedOutputRequiresReservation = false
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Closed cleanup diagnostics take precedence over a caller's cancelled context.
	if it.closed {
		return Value{}, false, tableIteratorClosedNext(ctx, true, tableIteratorClosedError(it.terminalErr, joinTableIteratorCloseErrors(it.closeErr, it.closeRetryErr)), it.workingSetReleaseErr)
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if err := it.releaseWorkingSet("working set cleanup retry"); err != nil {
		return Value{}, false, err
	}
	if it.hasPendingOutput {
		return it.commitPendingOutput(), true, nil
	}
	defer func() {
		if it.workingSet != nil && !it.hasPendingOutput {
			if cleanupErr := it.releaseWorkingSet("working set cleanup"); cleanupErr != nil {
				resultErr = errors.Join(resultErr, cleanupErr)
				result, ok = Value{}, false
			}
		}
	}()
	for {
		if it.hasPendingRow {
			if !it.listInitialized {
				// Field evaluation may complete successfully while its consumer
				// context is canceled (for example, a lazy field thunk cancels
				// immediately before returning its value). Commit that completed
				// result before observing cancellation so a later consumer can
				// resume without invoking the thunk a second time.
				value := it.pendingListValue
				found := it.pendingListFieldFound
				if !it.hasPendingListValue {
					var err error
					value, found, err = it.pendingRow.fieldWithContextCommitCallbackResult(it.column, ctx)
					if err != nil {
						return Value{}, false, it.fail(err)
					}
					it.pendingListValue = value
					it.pendingListFieldFound = found
					it.hasPendingListValue = true
				}
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				if !found {
					return Value{}, false, it.fail(fmt.Errorf("source row is missing column %q", it.column))
				}
				// A dynamic list generator retains its memoized production state
				// independently of the source cursor. When expanding such a list,
				// the detached output row needs a caller-owned reservation even if
				// the schema-ordered source row had no published-row token.
				if value.kind == KindList && value.listGenerator != nil {
					it.pendingRowRequiresReservation = true
				}
				if value.Kind() == KindNull {
					it.nullPending = true
				} else {
					if value.Kind() != KindList {
						return Value{}, false, it.fail(fmt.Errorf("column %q must contain lists or null", it.column))
					}
					var err error
					it.items, err = NewListIterator(value, ctx)
					if err != nil {
						return Value{}, false, it.fail(fmt.Errorf("column %q: %w", it.column, err))
					}
				}
				it.listInitialized = true
				it.pendingListValue = Value{}
				it.pendingListFieldFound = false
				it.hasPendingListValue = false
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
			}
			// Acquire and retain the next list item before reserving the
			// output-row working set. A byte-budget failure while constructing
			// the expanded row must not prevent the generator from advancing,
			// nor may a retry ask the generator for the same item again.
			if it.nullPending || it.hasPendingItem {
				if it.workingSet == nil {
					it.workingSet = newTableWorkingSet(ctx)
				}
				if !it.workingSetRowPrepared {
					if err := it.workingSet.Reserve(48); err != nil {
						return Value{}, false, fmt.Errorf("Table.ExpandListColumn working set: %w", err)
					}
					if err := it.workingSet.ReserveItems(2*it.outerColumnCount, 24); err != nil {
						return Value{}, false, fmt.Errorf("Table.ExpandListColumn schema working set: %w", err)
					}
					it.workingSetRowPrepared = true
				}
			}
			if it.nullPending {
				row, err := it.withValue(NullValue(), ctx, it.workingSet)
				if err != nil {
					return Value{}, false, it.fail(err)
				}
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				if err := it.releasePendingRowOwner(); err != nil {
					return Value{}, false, fmt.Errorf("Table.ExpandListColumn source row release: %w", err)
				}
				it.pendingOutput, it.hasPendingOutput = row, true
				if err := it.releaseWorkingSet("working set cleanup"); err != nil {
					return Value{}, false, err
				}
				return it.commitPendingOutput(), true, nil
			}
			if it.hasPendingItem {
				row, err := it.withValue(it.pendingItem, ctx, it.workingSet)
				if err != nil {
					return Value{}, false, it.fail(err)
				}
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				if err := it.releasePendingRowOwner(); err != nil {
					return Value{}, false, fmt.Errorf("Table.ExpandListColumn source row release: %w", err)
				}
				it.pendingOutput, it.hasPendingOutput = row, true
				if err := it.releaseWorkingSet("working set cleanup"); err != nil {
					return Value{}, false, err
				}
				return it.commitPendingOutput(), true, nil
			}
			if it.items != nil {
				item, hasItem, err := it.items.NextWithContextCommitCallbackResultWithoutCacheCharge(ctx)
				if err != nil {
					return Value{}, false, it.fail(fmt.Errorf("Table.ExpandListColumn item %d: %w", it.itemIndex, err))
				}
				if hasItem {
					it.pendingItem, it.hasPendingItem = item, true
					continue
				}
				if err := it.clearPending(); err != nil {
					return Value{}, false, fmt.Errorf("Table.ExpandListColumn source row release: %w", err)
				}
				if err := it.releaseWorkingSet("empty-list working set cleanup"); err != nil {
					return Value{}, false, err
				}
				continue
			}
			if err := it.clearPending(); err != nil {
				return Value{}, false, fmt.Errorf("Table.ExpandListColumn source row release: %w", err)
			}
			continue
		}
		// A previous row may have been detached from the expansion state after
		// its list reached EOF, while its owned-row refund remained pending.
		// Retry that refund before asking the source for another row.
		if it.pendingRowOwner != nil {
			if err := it.releasePendingRowOwner(); err != nil {
				return Value{}, false, fmt.Errorf("Table.ExpandListColumn source row release retry: %w", err)
			}
		}
		row, hasRow, err := invokeTableIteratorNextOwned(it.inner, ctx)
		if err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			if state, ok := it.inner.(tableIteratorCleanupState); ok && state.tableIteratorCleanupPending() {
				return Value{}, false, it.finishCleanup(err)
			}
			return Value{}, false, it.finish(err)
		}
		if !hasRow {
			if closeErr := it.Close(); closeErr != nil {
				// EOF cleanup is retryable independently of evaluation
				// termination. Keep it out of terminalErr while the child
				// still owns resources.
				return Value{}, false, closeErr
			}
			return Value{}, false, nil
		}
		it.pendingRow, it.hasPendingRow = row, true
		it.pendingRowOwner = it.inner
		it.pendingRowRequiresReservation = tableIteratorPublishedRowReservationBytes(it.inner) > 0
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
}

func (it *expandListColumnIterator) releaseWorkingSet(operation string) error {
	if it.workingSet == nil {
		return nil
	}
	if err := it.workingSet.Release(); err != nil {
		cleanupErr := fmt.Errorf("%w: Table.ExpandListColumn %s: %w", ErrTableWorkingSetCleanup, operation, err)
		it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
		return cleanupErr
	}
	it.workingSet = nil
	it.workingSetReleaseErr = nil
	it.workingSetRowPrepared = false
	return nil
}

func (it *expandListColumnIterator) commitPendingOutput() Value {
	result := it.pendingOutput
	it.pendingOutput = Value{}
	it.hasPendingOutput = false
	it.publishedOutputRequiresReservation = it.pendingRowRequiresReservation
	if it.nullPending {
		it.clearPending()
	} else {
		it.pendingItem = Value{}
		it.hasPendingItem = false
		it.itemIndex++
	}
	return result
}

func (it *expandListColumnIterator) withValue(value Value, ctx *EvaluationContext, workingSet *tableWorkingSet) (Value, error) {
	fields, err := it.pendingRow.FieldsWithContext(ctx)
	if err != nil {
		return Value{}, err
	}
	// The detached source fields and the replacement RecordValue field
	// vector coexist until the output row is constructed. The initial row
	// reservation covers both vectors for the declared outer schema; only
	// dynamically added outer fields require growth here.
	if len(fields) > it.outerColumnCount {
		if err := workingSet.ReserveItems(2*(len(fields)-it.outerColumnCount), 24); err != nil {
			return Value{}, fmt.Errorf("Table.ExpandListColumn dynamic field working set: %w", err)
		}
	}
	for i := range fields {
		if fields[i].Name == it.column {
			fields[i].Value = value
			row, err := RecordValue(fields...)
			if err != nil {
				return Value{}, err
			}
			// Reuse the detached output row as the next expansion's source
			// snapshot. The caller owns its row reservation, so the upstream
			// intermediate row can be released after the first output is built.
			it.pendingRow = row
			return row, nil
		}
	}
	return Value{}, fmt.Errorf("source row is missing column %q", it.column)
}

func (it *expandListColumnIterator) releasePendingRowOwner() error {
	if it.pendingRowOwner == nil {
		return nil
	}
	if err := releaseOwnedTableIteratorRow(it.pendingRowOwner); err != nil {
		return err
	}
	it.pendingRowOwner = nil
	it.pendingRowReleaseErr = nil
	return nil
}

func (it *expandListColumnIterator) clearPending() error {
	var ownerErr error
	if it.pendingRowOwner != nil {
		if err := releaseOwnedTableIteratorRow(it.pendingRowOwner); err != nil {
			it.pendingRowReleaseErr = appendTableIteratorCloseError(it.pendingRowReleaseErr, err)
			ownerErr = err
		} else {
			it.pendingRowOwner = nil
			it.pendingRowReleaseErr = nil
		}
	}
	if it.items != nil {
		// Cursor cleanup is independent of the source-row refund. Even when
		// the owner remains pending, do not retain the list generator/context.
		_ = it.items.Close()
		it.items = nil
	}
	if ownerErr != nil {
		return ownerErr
	}
	it.pendingRow = Value{}
	it.hasPendingRow = false
	it.pendingRowRequiresReservation = false
	it.pendingListValue = Value{}
	it.pendingListFieldFound = false
	it.hasPendingListValue = false
	it.workingSetRowPrepared = false
	it.listInitialized = false
	it.itemIndex = 0
	it.pendingItem = Value{}
	it.hasPendingItem = false
	it.nullPending = false
	return nil
}

func (it *expandListColumnIterator) fail(err error) error {
	if isTransientEvaluationError(err) {
		return err
	}
	return it.finish(err)
}

func (it *expandListColumnIterator) finishCleanup(err error) error {
	closeErr := it.Close()
	// A child Next error may itself represent a failed EOF cleanup. Keep
	// that failure in the cleanup channel rather than terminalErr.
	it.terminalErr = nil
	if closeErr != nil {
		return closeErr
	}
	return err
}

func (it *expandListColumnIterator) finish(err error) error {
	closeErr := it.Close()
	if closeErr != nil {
		err = joinTableIteratorCloseErrors(err, fmt.Errorf("Table.ExpandListColumn iterator close: %w", closeErr))
	}
	it.terminalErr = err
	return err
}

func (it *expandListColumnIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.items != nil || it.workingSet != nil || it.pendingRowOwner != nil
}

func (it *expandListColumnIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.pendingOutput = Value{}
		it.hasPendingOutput = false
		it.column = ""
		it.outerColumnCount = 0
	}
	// Snapshot whether child cleanup is pending before releasing the
	// published row. Some children cannot refund a row until their own Close
	// releases the token; that dependency is distinct from a one-shot refund
	// failure and may be retried after a successful child Close below.
	// Only an explicit cleanup-state contract can establish that the child
	// actually owns pending cleanup. tableIteratorCleanupPendingSafely treats
	// an absent contract as "unknown/pending" to prevent unsafe detachment;
	// that conservative fallback must not be mistaken for a dependency that
	// justifies consuming a one-shot row-refund failure in this same Close.
	_, childHasCleanupState := it.inner.(tableIteratorCleanupState)
	_, childHasCleanupStateWithError := it.inner.(tableIteratorCleanupStateWithError)
	childPendingBeforeClose, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	// Attempt pending-row teardown once per Close call. If the owner refund
	// fails without a known child-cleanup dependency, retain it for the next
	// explicit Close invocation rather than consuming a one-shot failure.
	pendingRowErr := it.clearPending()
	// Closing the wrapper is terminal, but a failed child cleanup remains
	// owned and must be retried by a later Close call.
	it.closeRetryErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	if it.pendingRowOwner != nil {
		retryAfterChildClose := pendingRowErr == nil
		if pendingRowErr != nil && (childHasCleanupState || childHasCleanupStateWithError) &&
			childPendingBeforeClose && childStateErr == nil && it.closeRetryErr == nil {
			childPendingAfterClose, afterStateErr := tableIteratorCleanupPendingSafely(it.inner)
			retryAfterChildClose = afterStateErr == nil && !childPendingAfterClose
		}
		if retryAfterChildClose {
			if err := it.releasePendingRowOwner(); err != nil {
				it.pendingRowReleaseErr = appendTableIteratorCloseError(it.pendingRowReleaseErr, err)
			}
		}
	}
	_ = it.releaseWorkingSet("close cleanup")
	return joinTableIteratorCloseErrors(it.closeErr, it.closeRetryErr, it.workingSetReleaseErr, it.pendingRowReleaseErr)
}

func tableExpandListColumn(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ExpandListColumn: %w", ErrTypeMismatch)
	}
	table := args[0].table
	if table == nil {
		return Value{}, fmt.Errorf("Table.ExpandListColumn: %w", ErrTypeMismatch)
	}
	column, ok := args[1].Text()
	if !ok || column == "" {
		return Value{}, fmt.Errorf("Table.ExpandListColumn column must be non-empty text")
	}
	if tableColumnIndex(table.columns, column) < 0 {
		return Value{}, fmt.Errorf("Table.ExpandListColumn: column %q not found", column)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	staging := newRetainedByteReservation(ctx)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.ExpandListColumn input schema snapshot"); err != nil {
		return Value{}, err
	}
	columns := table.Columns()
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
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
			itemType = semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(itemType)}
		}
		columns[columnIndex].Type = typePointer(itemType)
		columns[columnIndex].TypeName = itemType.String()
	}
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.ExpandListColumn"); err != nil {
		return Value{}, err
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := table.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		return &expandListColumnIterator{inner: inner, column: column, outerColumnCount: len(table.columns)}, nil
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "ExpandListColumn"
	result.planDetails = fmt.Sprintf("column=%s", column)
	result.planSources = []*Table{table}
	result.columnLineage = tableIdentityColumnLineage(table, result.columns, nil)
	return tableValueOwned(result), nil
}
