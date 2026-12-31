package runtime

import (
	"errors"
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// expandTableColumnIterator performs a lazy one-to-many expansion. Each
// nested row is paired with its owning outer row; empty/null nested tables
// contribute no output rows.
type expandTableColumnIterator struct {
	outer                TableRowIterator
	column               string
	columnOptional       bool
	fields               []string
	outputNames          []string
	optionalFields       map[string]bool
	outerColumnCount     int
	pendingOuter         Value
	pendingOuterState    string // diagnostic provenance for the retained outer snapshot
	pendingSourceRow     Value
	pendingSourceOwner   TableRowIterator
	pendingOuterOwner    TableRowIterator
	hasPendingSourceRow  bool
	pendingNestedRow     Value
	pendingNestedState   string // diagnostic provenance for the retained nested row
	pendingNestedOwner   TableRowIterator
	hasPendingNestedRow  bool
	nested               TableRowIterator
	nestedClosePending   bool
	outerClosePending    bool
	closed               bool
	closeErr             error
	nestedCloseErr       error
	outerCloseErr        error
	terminalErr          error
	workingSet           *tableWorkingSet
	workingSetReleaseErr error

	// The most recently emitted row replaced at least one child row carrying
	// a retained reservation. The validating parent observes this marker
	// immediately after Next returns.
	publishedOutputRequiresReservation bool
}

func (it *expandTableColumnIterator) Next(ctx *EvaluationContext) (result Value, resultOK bool, resultErr error) {
	// The parent validator has observed the previous output marker before it
	// can invoke Next again.
	it.publishedOutputRequiresReservation = false
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Closed cleanup diagnostics take precedence over a caller's cancelled context.
	if it.closed {
		return Value{}, false, tableIteratorClosedNext(ctx, true, tableIteratorClosedError(it.terminalErr, it.closeErr), it.workingSetReleaseErr)
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	// A previous output row may have failed to refund its temporary working
	// set. Retry that exact owner before touching the nested cursor or row.
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			return Value{}, false, fmt.Errorf("%w: Table.ExpandTableColumn working set cleanup retry: %w", ErrTableWorkingSetCleanup, err)
		}
		it.workingSet = nil
		it.workingSetReleaseErr = nil
	}
	for {
		if !it.hasPendingSourceRow && it.pendingSourceOwner != nil {
			// A prior branch may have finished consuming the source row but
			// failed to refund its owner. Retry that refund before advancing
			// the outer cursor or replacing the retained owner.
			if err := releaseOwnedTableIteratorRow(it.pendingSourceOwner); err != nil {
				return Value{}, false, fmt.Errorf("outer row reservation release retry: %w", err)
			}
			it.pendingSourceOwner = nil
		}
		if it.nested == nil && it.pendingOuterOwner != nil && !it.hasPendingNestedRow {
			// Nested EOF may have closed the child but failed to refund the
			// outer row that it kept alive. Retry that exact owner before the
			// outer cursor is allowed to advance.
			if err := releaseOwnedTableIteratorRow(it.pendingOuterOwner); err != nil {
				return Value{}, false, fmt.Errorf("outer row reservation release retry after nested EOF: %w", err)
			}
			it.pendingOuterOwner = nil
			it.pendingOuter = NullValue()
			it.pendingOuterState = "nested EOF reservation retry"
		}
		// A nested cursor may be detached by EOF Close after it has
		// committed a final row to this owner. The accepted row remains
		// publishable even though the cursor itself is now nil.
		if it.nested != nil || it.hasPendingNestedRow {
			if !it.hasPendingNestedRow {
				nestedRow, ok, err := invokeTableIteratorNextOwned(it.nested, ctx)
				if err != nil {
					// Context-scoped failures do not consume the logical nested row.
					// Keep the iterator open so its own retryable cursor can resume.
					if isTransientEvaluationError(err) {
						// A transient failure belongs to this caller, which retries the
						// same nested cursor; surface its own sentinel unwrapped.
						return Value{}, false, err
					}
					pendingNestedCleanup, nestedStateErr := tableIteratorCleanupPendingSafely(it.nested)
					if nestedStateErr != nil {
						return Value{}, false, errors.Join(fmt.Errorf("nested iterator: %w", err), nestedStateErr)
					}
					var nestedCleanupOnlyErr joinCleanupOnlyError
					if errors.As(err, &nestedCleanupOnlyErr) {
						// Semantic owners such as Group already close their child
						// while unwinding EOF from Next. Re-entering Close here would
						// consume another owner's retry boundary in the same call
						// (and can detach a still-retryable leaf). Preserve that
						// chain for the caller's explicit Close instead.
						if _, closesOnNext := it.nested.(*groupLazyIterator); closesOnNext {
							return Value{}, false, fmt.Errorf("nested iterator: %w", err)
						}
						// A validating iterator is a transparent owner that can
						// expose deferred EOF cleanup directly. Drain its explicit
						// Close boundaries until the child releases ownership.
						// Other wrappers get one parent-owned attempt; their own
						// Next/Close state machines decide when the next retry is due.
						maxNestedEOFCleanupRetries := 1
						if _, transparent := it.nested.(*validatingTableIterator); transparent {
							maxNestedEOFCleanupRetries = 64
						}
						var nestedCloseRetryErr error
						for attempt := 0; attempt < maxNestedEOFCleanupRetries; attempt++ {
							clearTableIteratorCloseAttemptedFromNext(it.nested)
							closeErr := it.closeNested()
							nestedCloseRetryErr = appendTableIteratorCloseError(nestedCloseRetryErr, closeErr)
							pending, stateErr := tableIteratorCleanupPendingSafely(it.nested)
							if stateErr != nil {
								return Value{}, false, errors.Join(fmt.Errorf("nested iterator: %w", err), nestedCloseRetryErr, stateErr)
							}
							if !pending && it.nested == nil {
								if it.pendingOuterOwner != nil {
									if releaseErr := releaseOwnedTableIteratorRow(it.pendingOuterOwner); releaseErr != nil {
										return Value{}, false, releaseErr
									}
									it.pendingOuterOwner = nil
								}
								if it.pendingSourceOwner != nil {
									if releaseErr := releaseOwnedTableIteratorRow(it.pendingSourceOwner); releaseErr != nil {
										return Value{}, false, releaseErr
									}
									it.pendingSourceOwner = nil
								}
								it.pendingOuter = NullValue()
								it.pendingOuterState = "nested cleanup retry"
								break
							}
							if attempt == maxNestedEOFCleanupRetries-1 {
								return Value{}, false, errors.Join(
									fmt.Errorf("nested iterator: %w", err),
									nestedCloseRetryErr,
									fmt.Errorf("nested EOF cleanup remains pending after %d retries", maxNestedEOFCleanupRetries),
								)
							}
						}
						if it.nested != nil {
							return Value{}, false, appendTableIteratorCloseError(fmt.Errorf("nested iterator: %w", err), nestedCloseRetryErr)
						}
						continue
					}
					if pendingNestedCleanup {
						// A non-marker Next error is not proof of EOF cleanup.
						// Make at most this owner's single Close attempt and retain
						// the child when cleanup remains pending; the caller's next
						// explicit Close is the next retry boundary.
						clearTableIteratorCloseAttemptedFromNext(it.nested)
						closeErr := it.closeNested()
						pending, stateErr := tableIteratorCleanupPendingSafely(it.nested)
						if stateErr != nil {
							return Value{}, false, errors.Join(fmt.Errorf("nested iterator: %w", err), closeErr, stateErr)
						}
						if pending || it.nested != nil {
							return Value{}, false, errors.Join(fmt.Errorf("nested iterator: %w", err), closeErr)
						}
						return Value{}, false, it.finish(errors.Join(fmt.Errorf("nested iterator: %w", err), closeErr))
					}

					return Value{}, false, it.finish(fmt.Errorf("nested iterator: %w", err))
				}
				if ok {
					it.pendingNestedRow = nestedRow
					it.pendingNestedState = "nested row accepted"
					it.pendingNestedOwner = it.nested
					it.hasPendingNestedRow = true
					// Commit the nested cursor result before surfacing cancellation.
					// A fresh context can then resume this exact row without
					// advancing the nested iterator a second time.
					if err := ctx.HostContext().Err(); err != nil {
						return Value{}, false, err
					}
				} else if !it.hasPendingNestedRow {
					// The nested cursor can report EOF only for the state observed
					// when Next began. If a row was committed while that call was
					// in flight (for example by an unsupported reentrant consumer),
					// that accepted row takes precedence over the stale EOF result:
					// never close its owner or clear the outer snapshot underneath it.
					if closeErr := it.closeNested(); closeErr != nil {
						// Preserve the first EOF Close diagnostic for this Next call.
						// A later retry may release the nested owner, but cannot make
						// the initial cleanup failure disappear from this boundary.
						firstCloseErr := closeErr
						// Close can report a retryable nested EOF cleanup failure
						// even when Next returned a clean EOF. Keep this boundary
						// local to the nested row; do not close the outer expansion.
						pendingAfterClose, stateAfterCloseErr := tableIteratorCleanupPendingSafely(it.nested)
						if stateAfterCloseErr != nil {
							return Value{}, false, errors.Join(fmt.Errorf("nested iterator close: %w", closeErr), stateAfterCloseErr)
						}
						retriedPendingCleanup := pendingAfterClose
						if pendingAfterClose {
							const maxNestedEOFCleanupRetries = 64
							for attempt := 0; attempt < maxNestedEOFCleanupRetries && pendingAfterClose; attempt++ {
								clearTableIteratorCloseAttemptedFromNext(it.nested)
								closeErr = it.closeNested()
								pendingAfterClose, stateAfterCloseErr = tableIteratorCleanupPendingSafely(it.nested)
								if stateAfterCloseErr != nil {
									return Value{}, false, errors.Join(closeErr, stateAfterCloseErr)
								}
								if attempt == maxNestedEOFCleanupRetries-1 && pendingAfterClose {
									return Value{}, false, errors.Join(closeErr, fmt.Errorf("nested EOF cleanup remains pending after %d retries", maxNestedEOFCleanupRetries))
								}
							}
							if it.nested != nil {
								return Value{}, false, fmt.Errorf("nested iterator close: %w", closeErr)
							}
						}
						// A completed Close diagnostic is durable and still ends
						// this expansion, including the independently owned outer
						// cleanup. Only a retryable pending cleanup that subsequently
						// succeeds is local to this nested-row EOF boundary.
						if !retriedPendingCleanup {
							return Value{}, false, it.finish(fmt.Errorf("nested iterator close: %w", firstCloseErr))
						}
						// The nested owner has completed after a retry. Preserve the
						// first attempt's diagnostic for this Next boundary, but do
						// not make a nested-row EOF failure terminal for the whole
						// expansion: later outer rows must remain readable.
						if it.nested != nil {
							return Value{}, false, fmt.Errorf("nested iterator close: %w", firstCloseErr)
						}
						if it.pendingOuterOwner != nil {
							if releaseErr := releaseOwnedTableIteratorRow(it.pendingOuterOwner); releaseErr != nil {
								return Value{}, false, errors.Join(
									fmt.Errorf("nested iterator close: %w", firstCloseErr),
									fmt.Errorf("outer row reservation release after nested EOF: %w", releaseErr),
								)
							}
							it.pendingOuterOwner = nil
						}
						// Close/retry is another state boundary: a child can publish
						// its final row while completing EOF cleanup. Preserve the
						// outer snapshot if that happened during Close.
						if it.hasPendingNestedRow {
							return Value{}, false, fmt.Errorf("nested iterator close: %w", firstCloseErr)
						}
						it.pendingOuter = NullValue()
						it.pendingOuterState = "nested EOF cleanup"
						if it.pendingSourceOwner != nil {
							if releaseErr := releaseOwnedTableIteratorRow(it.pendingSourceOwner); releaseErr != nil {
								return Value{}, false, errors.Join(
									fmt.Errorf("nested iterator close: %w", firstCloseErr),
									fmt.Errorf("source row reservation release after nested EOF: %w", releaseErr),
								)
							}
							it.pendingSourceOwner = nil
						}
						return Value{}, false, fmt.Errorf("nested iterator close: %w", firstCloseErr)
					}
					// Re-check after Close, immediately before destructive EOF
					// cleanup: an accepted final row takes precedence over stale EOF.
					if it.hasPendingNestedRow {
						continue
					}
					// EOF means this outer row has no nested output. This must
					// advance the outer cursor whether Close succeeded immediately
					// or completed after a diagnostic/retry.
					if it.pendingOuterOwner != nil {
						if releaseErr := releaseOwnedTableIteratorRow(it.pendingOuterOwner); releaseErr != nil {
							return Value{}, false, releaseErr
						}
						it.pendingOuterOwner = nil
					}
					it.pendingOuter = NullValue()
					it.pendingOuterState = "nested EOF"
					if it.pendingSourceOwner != nil {
						if releaseErr := releaseOwnedTableIteratorRow(it.pendingSourceOwner); releaseErr != nil {
							return Value{}, false, fmt.Errorf("source row reservation release: %w", releaseErr)
						}
						it.pendingSourceOwner = nil
					}
					continue
				}
			}
			retainedNestedRow := it.pendingNestedRow
			// This row's detached field vectors and replacement record are
			// ephemeral: Materialize separately accounts the retained output row.
			// Reserve before asking lazy records to allocate their field slices.
			workingSet := newTableWorkingSet(ctx)
			it.workingSet = workingSet
			// Retain ownership if the refund fails. If the output was otherwise
			// ready, restore its pending nested row so retry cannot skip it.
			defer func() {
				if releaseErr := workingSet.Release(); releaseErr != nil {
					cleanupErr := fmt.Errorf("%w: Table.ExpandTableColumn working set cleanup: %w", ErrTableWorkingSetCleanup, releaseErr)
					it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
					if resultErr == nil {
						resultErr = cleanupErr
					} else {
						resultErr = joinTableIteratorCloseErrors(resultErr, cleanupErr)
					}
					if resultOK {
						it.pendingNestedRow = retainedNestedRow
						it.pendingNestedState = "nested row restored after working set refund"
						it.hasPendingNestedRow = true
					}
					result = Value{}
					resultOK = false
				} else {
					it.workingSet = nil
					it.workingSetReleaseErr = nil
				}
			}()
			if err := workingSet.Reserve(48); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn working set: %w", err))
			}
			// FieldsWithContext allocates the detached outer field vector.
			if err := workingSet.ReserveItems(it.outerColumnCount, 24); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn outer fields working set: %w", err))
			}
			outerFields, err := it.pendingOuter.fieldsWithContextCommitCallbackResults(ctx)
			if err != nil {
				return Value{}, false, it.fail(fmt.Errorf(
					"Table.ExpandTableColumn outer row fields (kind %d; outerState=%q; hasSource=%t sourceKind=%d sourceOwner=%t hasNested=%t nestedRowKind=%d nestedState=%q nestedOwner=%t outerOwner=%t nested=%T outer=%T): %w",
					it.pendingOuter.Kind(), it.pendingOuterState, it.hasPendingSourceRow, it.pendingSourceRow.Kind(), it.pendingSourceOwner != nil,
					it.hasPendingNestedRow, it.pendingNestedRow.Kind(), it.pendingNestedState, it.pendingNestedOwner != nil, it.pendingOuterOwner != nil,
					it.nested, it.outer, err))
			}
			if len(outerFields) > it.outerColumnCount {
				if err := workingSet.ReserveItems(len(outerFields)-it.outerColumnCount, 24); err != nil {
					return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn dynamic outer field working set: %w", err))
				}
			}
			// The selected nested fields and the final output field vector
			// coexist. The output vector also contains every non-expanded
			// outer field, not just the newly selected fields.
			if err := workingSet.ReserveItems(len(it.fields), 24); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn expanded fields working set: %w", err))
			}
			if len(outerFields) == 0 {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn source field is missing from outer row"))
			}
			maxInt := int(^uint(0) >> 1)
			outerOutputCount := len(outerFields) - 1
			if len(it.outputNames) > maxInt-outerOutputCount {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn output field count overflows int"))
			}
			outputFieldCount := outerOutputCount + len(it.outputNames)
			if err := workingSet.ReserveItems(outputFieldCount, 24); err != nil {
				return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn output fields working set: %w", err))
			}
			// An absent optional field is republished as absence rather than as
			// an explicit null. The nested table already normalizes an omitted
			// optional column to null, so a null read here is indistinguishable
			// from omission. The output schema keeps the field optional, so the
			// table boundary normalizes the omission back to null and an optional
			// non-nullable column is never asked to accept a supplied null.
			expanded := make([]RecordField, 0, len(it.fields))
			for i, name := range it.fields {
				value, found, fieldErr := retainedNestedRow.fieldWithContextCommitCallbackResult(name, ctx)
				if fieldErr != nil {
					return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn nested row field %q: %w", name, fieldErr))
				}
				if !found {
					if !it.optionalFields[name] {
						return Value{}, false, it.finish(fmt.Errorf("nested row is missing field %q", name))
					}
					continue
				}
				if it.optionalFields[name] && value.Kind() == KindNull {
					continue
				}
				expanded = append(expanded, RecordField{Name: it.outputNames[i], Value: value})
			}
			out := make([]RecordField, 0, outputFieldCount)
			for _, field := range outerFields {
				if field.Name == it.column {
					out = append(out, expanded...)
				} else {
					out = append(out, field)
				}
			}
			row, rowErr := RecordValue(out...)
			if rowErr != nil {
				return Value{}, false, it.finish(rowErr)
			}
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			// The output record replaces the nested row and, for the first
			// nested output, the outer source row. Preserve a retained output
			// charge only when one of those input rows carried an owned charge;
			// eager/unowned inputs keep their established working-set accounting.
			requiresOutputReservation :=
				tableIteratorPublishedRowReservationBytes(it.pendingNestedOwner) > 0 ||
					tableIteratorPublishedRowReservationBytes(it.pendingOuterOwner) > 0

			// The nested cursor has already advanced to this row. Keep both the
			// row snapshot and its owner attached until the reservation refund
			// succeeds, so a failed refund retries this exact output row.
			if it.pendingNestedOwner != nil {
				if releaseErr := releaseOwnedTableIteratorRow(it.pendingNestedOwner); releaseErr != nil {
					return Value{}, false, fmt.Errorf("nested row reservation release: %w", releaseErr)
				}
				it.pendingNestedOwner = nil
			}
			it.pendingNestedRow = Value{}
			it.pendingNestedState = "nested row consumed"
			it.hasPendingNestedRow = false
			// The output row is detached from both input rows. Keep the
			// immutable outer snapshot for subsequent nested rows, but release
			// its upstream published-row reservation after the first output
			// has captured the outer fields. Per-output working-set accounting
			// covers each later copy of those fields.
			if it.pendingOuterOwner != nil {
				if releaseErr := releaseOwnedTableIteratorRow(it.pendingOuterOwner); releaseErr != nil {
					// The nested cursor has already advanced. Restore the consumed
					// nested row so a retry can rebuild this exact output after
					// the outer reservation refund succeeds.
					it.pendingNestedRow = retainedNestedRow
					it.pendingNestedState = "nested row restored after outer reservation refund"
					it.hasPendingNestedRow = true
					return Value{}, false, fmt.Errorf("outer row reservation release: %w", releaseErr)
				}
				it.pendingOuterOwner = nil
			}
			it.publishedOutputRequiresReservation = requiresOutputReservation
			return row, true, nil
		}

		if !it.hasPendingSourceRow {
			// A nil outer owner is possible for a partially constructed iterator
			// and after its final nested EOF has been cleaned up. Treat it as EOF
			// instead of invoking a method through a nil interface.
			if it.outer == nil {
				return Value{}, false, nil
			}
			outerRow, ok, err := invokeTableIteratorNextOwned(it.outer, ctx)
			if err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				var outerCleanupOnlyErr joinCleanupOnlyError
				if errors.As(err, &outerCleanupOnlyErr) {
					// A semantic owner such as Group may settle its child cleanup
					// before returning the cleanup-only EOF marker. The marker still
					// describes this Next boundary, not a terminal row-read failure.
					// Route it through finishCleanup even when no ownership remains:
					// that closes/detaches this wrapper without replaying the
					// attempt-local diagnostic on subsequent EOF calls.
					return Value{}, false, it.finishCleanup(fmt.Errorf("outer iterator: %w", err))
				}
				if state, ok := it.outer.(tableIteratorCleanupState); ok && state.tableIteratorCleanupPending() {
					// The child may have reached EOF and reported a retryable
					// cleanup failure from its own Next call. Treat that as a
					// cleanup boundary, not a new terminal evaluation failure:
					// finishCleanup keeps the diagnostic out of terminalErr.
					return Value{}, false, it.finishCleanup(fmt.Errorf("outer iterator: %w", err))
				}
				return Value{}, false, it.finish(fmt.Errorf("outer iterator: %w", err))
			}
			if !ok {
				if closeErr := it.Close(); closeErr != nil {
					return Value{}, false, closeErr
				}
				return Value{}, false, nil
			}
			it.pendingSourceRow = outerRow
			it.pendingSourceOwner = it.outer
			it.hasPendingSourceRow = true
			// Retain a successfully read outer row before checking cancellation.
			// This keeps the upstream cursor and expansion state in sync.
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
		outerRow := it.pendingSourceRow
		nestedValue, found, err := outerRow.fieldWithContextCommitCallbackResult(it.column, ctx)
		if err != nil {
			// The outer iterator has advanced. Retain the row on transient
			// failure; permanent evaluation failures terminate and release both
			// owned iterators. Keep the field boundary in the error so a type
			// mismatch can be distinguished from nested cursor validation.
			return Value{}, false, it.fail(fmt.Errorf("Table.ExpandTableColumn source column %q: %w", it.column, err))
		}
		// Lazy field evaluation may itself cancel the consumer while still
		// producing a value. Keep pendingSourceRow intact and do not discard
		// null/optional rows or open a nested iterator in the canceled turn.
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !found {
			if it.columnOptional {
				if it.pendingSourceOwner != nil {
					if releaseErr := releaseOwnedTableIteratorRow(it.pendingSourceOwner); releaseErr != nil {
						return Value{}, false, fmt.Errorf("optional source row reservation release: %w", releaseErr)
					}
					it.pendingSourceOwner = nil
				}
				it.pendingSourceRow = NullValue()
				it.hasPendingSourceRow = false
				it.pendingOuter = NullValue()
				it.pendingOuterState = "optional source missing"
				continue
			}
			return Value{}, false, it.finish(fmt.Errorf("source row is missing required column %q", it.column))
		}
		if nestedValue.Kind() == KindNull {
			if it.pendingSourceOwner != nil {
				if releaseErr := releaseOwnedTableIteratorRow(it.pendingSourceOwner); releaseErr != nil {
					return Value{}, false, fmt.Errorf("null source row reservation release: %w", releaseErr)
				}
				it.pendingSourceOwner = nil
			}
			it.pendingSourceRow = NullValue()
			it.hasPendingSourceRow = false
			it.pendingOuter = NullValue()
			it.pendingOuterState = "null nested source"
			continue
		}
		if nestedValue.Kind() != KindTable {
			return Value{}, false, it.finish(fmt.Errorf("column %q must contain tables or null", it.column))
		}
		nestedTable := nestedValue.table
		if nestedTable == nil {
			return Value{}, false, it.finish(fmt.Errorf("column %q contains an invalid table value", it.column))
		}
		nestedIterator, err := nestedTable.Iterate()
		if err != nil {
			if isTransientEvaluationError(err) {
				return Value{}, false, err
			}
			// finish/Close owns pendingSourceOwner and will retain it if the
			// refund fails. Do not discard the handle on this error path.
			return Value{}, false, it.finish(fmt.Errorf("nested iterator open: %w", err))
		}
		// Publish ownership of the newly opened iterator before checking
		// cancellation: a fresh context can resume it, and Close still owns it.
		it.pendingOuter = outerRow
		it.pendingOuterState = "outer row accepted"
		it.pendingSourceRow = Value{}
		it.hasPendingSourceRow = false
		it.pendingOuterOwner = it.pendingSourceOwner // retain outer row charge while nested rows are expanded
		it.pendingSourceOwner = nil
		it.nested = nestedIterator
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
}

func (it *expandTableColumnIterator) fail(err error) error {
	if isTransientEvaluationError(err) {
		return err
	}
	return it.finish(err)
}

func (it *expandTableColumnIterator) finish(err error) error {
	closeErr := it.Close()
	if closeErr != nil {
		// Some nested-EOF paths already include the nested Close diagnostic
		// in the operation error. In that case Close() reconstructs the same
		// contextual cause from nestedCloseErr, so subtract only that duplicate.
		// A nested read failure does not contain the later Close diagnostic:
		// retain it alongside the independent outer/working-set/refund failures.
		if it.nestedCloseErr != nil && errors.Is(err, it.nestedCloseErr) {
			closeErr = removeTableIteratorCloseCause(closeErr, it.nestedCloseErr)
		}
		if closeErr != nil {
			err = joinTableIteratorCloseErrors(err, fmt.Errorf("Table.ExpandTableColumn iterator close: %w", closeErr))
		}
	}
	it.terminalErr = err
	return err
}

// tableIteratorRequiresRetainedOutputRowReservation reports whether the
// most recently emitted detached row replaced an input row with a retained
// published-row reservation. The parent validator uses this to account for
// the new output after ExpandTable releases its child row owners.
func (it *expandTableColumnIterator) tableIteratorRequiresRetainedOutputRowReservation() bool {
	return it != nil && it.publishedOutputRequiresReservation
}

// tableRowsPreserveSparseOptionalFields keeps omitted optional nested fields
// absent while this expanded row passes through intermediate table operators.
// The final consumer boundary can normalize those omissions to null; filling
// them here would turn a valid optional absence into an explicit null that
// non-nullable optional column types reject after a rename or projection.
func (*expandTableColumnIterator) tableRowsPreserveSparseOptionalFields() {}

func (it *expandTableColumnIterator) tableIteratorCleanupPending() bool {
	return it.workingSet != nil || it.nested != nil || it.outer != nil || it.pendingNestedOwner != nil || it.pendingSourceOwner != nil || it.pendingOuterOwner != nil
}

// closeOwnedIterator preserves an iterator whose Close failed while cleanup
// is still pending. A historical diagnostic from an already-clean child is
// retained, but its callback is never replayed. A later successful retry
// clears only the retryable diagnostic.
func closeExpandOwnedIterator(owner *TableRowIterator, pending *bool, diagnostic *error) error {
	if owner == nil || *owner == nil {
		return nil
	}
	err := invokeTableIteratorClose(*owner)
	// A nil Close result is not sufficient to prove that an owned iterator
	// released its resources. Some wrappers deliberately return nil while
	// retaining a deferred child/reservation for the next cleanup boundary.
	// Match the common iterator close helper: consult the ownership probe
	// before detaching, and keep the child attached while it remains pending.
	if err == nil {
		stillPending, stateErr := tableIteratorCleanupPendingSafely(*owner)
		if stillPending || stateErr != nil {
			*pending = true
			diagnosticErr := stateErr
			if diagnosticErr == nil {
				diagnosticErr = fmt.Errorf("%w: child cleanup remains pending", ErrTableRetainedResourceCleanup)
			}
			return errors.Join(diagnosticErr, err)
		}
	}
	if err != nil {
		stillPending, stateErr := retainTableIteratorAfterCloseFailure(*owner, err)
		if stillPending {
			// A still-live child failure belongs only to this attempt. Do not
			// promote it to a historical diagnostic before cleanup completes.
			*pending = true
			return joinTableIteratorCloseErrors(err, stateErr)
		}
		// The child reports cleanup complete (or Close panicked). Preserve
		// this final diagnostic, but never replay the completed callback.
		*owner = nil
		*pending = false
		*diagnostic = joinTableIteratorCloseErrors(err, stateErr)
		return *diagnostic
	}
	*owner = nil
	if *pending {
		*diagnostic = nil
	}
	*pending = false
	return nil
}

func (it *expandTableColumnIterator) finishCleanup(err error) error {
	// A validating child can return a typed cleanup-only EOF marker after its
	// own Next-triggered Close deliberately deferred one or more descendants.
	// The Expand wrapper is now at a distinct EOF boundary, so keep advancing
	// Close through the owned chain until that deferred cleanup settles. Do not
	// apply this drain to arbitrary Close failures: those remain caller-retryable
	// and retain their original diagnostics.
	var cleanupOnlyErr joinCleanupOnlyError
	if errors.As(err, &cleanupOnlyErr) {
		// A semantic Group has already attempted its child Close while
		// unwinding EOF from Next. Advance only one additional explicit
		// boundary here; draining every pending state in this same call would
		// consume retries owned by deeper wrappers. Transparent validators,
		// by contrast, may expose multiple deferred cleanup boundaries.
		if _, semanticOwner := it.outer.(*groupLazyIterator); semanticOwner {
			// Group.Next already owns the EOF cleanup boundary and performs
			// one explicit child retry before returning this marker. If that
			// retry completed ownership, finish the Expand wrapper now while
			// preserving the diagnostic from this Next boundary. If cleanup
			// remains pending, retain the complete chain for the caller's
			// next explicit Close rather than consuming another retry here.
			pending, stateErr := tableIteratorCleanupPendingSafely(it.outer)
			if stateErr != nil {
				it.terminalErr = nil
				return errors.Join(err, fmt.Errorf("Table.ExpandTableColumn Group EOF cleanup state: %w", stateErr))
			}
			if !pending {
				closeErr := it.Close()
				it.terminalErr = nil
				return appendTableIteratorCloseError(err, closeErr)
			}
			it.terminalErr = nil
			return err
		}
		maxNestedEOFCleanupRetries := 64
		var retryErr error
		for attempt := 0; attempt < maxNestedEOFCleanupRetries; attempt++ {
			// Each Close is a distinct retry boundary. Clear Next-triggered
			// deferrals throughout the nested chain before asking it to close.
			clearTableIteratorCloseAttemptedFromNext(it)
			retryErr = it.Close()
			pending, stateErr := tableIteratorCleanupPendingSafely(it)
			if stateErr != nil {
				it.terminalErr = nil
				return errors.Join(retryErr, fmt.Errorf("Table.ExpandTableColumn EOF cleanup state: %w", stateErr))
			}
			if !pending {
				it.terminalErr = nil
				// The original typed marker describes an attempt-local Close
				// deferral, not a failed row read. Once a later explicit Close
				// succeeds, publish the durable EOF without replaying that marker.
				return retryErr
			}
			if attempt == maxNestedEOFCleanupRetries-1 {
				it.terminalErr = nil
				return errors.Join(
					retryErr,
					fmt.Errorf("Table.ExpandTableColumn EOF cleanup remains pending after %d retries", maxNestedEOFCleanupRetries),
				)
			}
		}
	}
	closeErr := it.Close()
	// EOF-driven child Close failures are cleanup-only. Preserve their full
	// diagnostic in closeErr, never duplicate them in terminalErr.
	it.terminalErr = nil
	if closeErr != nil {
		return closeErr
	}
	return err
}

func (it *expandTableColumnIterator) closeNested() error {
	return closeExpandOwnedIterator(&it.nested, &it.nestedClosePending, &it.nestedCloseErr)
}

func (it *expandTableColumnIterator) closeOuter() error {
	return closeExpandOwnedIterator(&it.outer, &it.outerClosePending, &it.outerCloseErr)
}

func (it *expandTableColumnIterator) Close() error {
	if !it.closed {
		it.closed = true
		it.pendingNestedRow = Value{}
		it.pendingNestedState = "iterator close"
		it.hasPendingNestedRow = false
		// Row-reservation owners are released below, independently. Do not
		// discard these handles here: a failed refund must remain retryable.
		it.pendingSourceRow = Value{}
		it.hasPendingSourceRow = false
		it.pendingOuter = Value{}
		it.pendingOuterState = "iterator close"
		it.fields = nil
		it.outputNames = nil
		it.optionalFields = nil
		it.column = ""
		it.outerColumnCount = 0
		it.columnOptional = false
	}

	// Attempt every owner independently. One failed refund/Close must never
	// prevent another resource or iterator from releasing its resources.
	var rowReleaseErr error
	for _, owner := range []*TableRowIterator{&it.pendingNestedOwner, &it.pendingSourceOwner, &it.pendingOuterOwner} {
		if *owner != nil {
			if err := releaseOwnedTableIteratorRow(*owner); err != nil {
				rowReleaseErr = errors.Join(rowReleaseErr, err)
			} else {
				*owner = nil
			}
		}
	}
	if it.workingSet != nil {
		if err := it.workingSet.Release(); err != nil {
			it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr,
				fmt.Errorf("%w: Table.ExpandTableColumn working set close cleanup: %w", ErrTableWorkingSetCleanup, err))
		} else {
			it.workingSet = nil
			it.workingSetReleaseErr = nil
		}
	}
	nestedAttemptErr := it.closeNested()
	outerAttemptErr := it.closeOuter()

	var workingSetErr, nestedErr, outerErr error
	if it.workingSetReleaseErr != nil {
		workingSetErr = it.workingSetReleaseErr
	}
	// A pending child remains attached and its Close error is attempt-local.
	// Completed children are detached by closeExpandOwnedIterator, whose
	// historical diagnostic is retained in the corresponding *CloseErr field.
	if it.nested != nil {
		nestedErr = nestedAttemptErr
	} else if it.nestedCloseErr != nil {
		nestedErr = fmt.Errorf("nested iterator close: %w", it.nestedCloseErr)
	}
	if it.outer != nil {
		outerErr = outerAttemptErr
	} else if it.outerCloseErr != nil {
		outerErr = fmt.Errorf("outer iterator close: %w", it.outerCloseErr)
	}
	composed := joinTableIteratorCloseErrors(workingSetErr, nestedErr, outerErr, rowReleaseErr)
	// Repeated Close calls rebuild equivalent diagnostics from the retained
	// per-owner fields. Replay the cached aggregate while the causes match so
	// callers comparing repeated Close results still see one identity; a retry
	// that resolves or adds a cause replaces it.
	if it.closeErr == nil || !sameTableIteratorCloseCauses(it.closeErr, composed) {
		it.closeErr = composed
	}
	// A terminal operation failure is part of this iterator's observable
	// result: Close replays it so a consumer that never retries Next still
	// observes why iteration stopped, alongside any cleanup cause.
	return tableIteratorClosedError(it.terminalErr, it.closeErr)
}

func tableExpandTableColumn(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 3 || len(args) > 4 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ExpandTableColumn: %w", ErrTypeMismatch)
	}
	table := args[0].table
	if table == nil {
		return Value{}, fmt.Errorf("Table.ExpandTableColumn: %w", ErrTypeMismatch)
	}
	columnName, ok := args[1].Text()
	if !ok || columnName == "" {
		return Value{}, fmt.Errorf("Table.ExpandTableColumn column must be non-empty text")
	}
	fields, err := textListOrSingle(args[2], ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.ExpandTableColumn fieldNames: %w", err)
	}
	if len(fields) == 0 {
		return Value{}, fmt.Errorf("Table.ExpandTableColumn requires at least one field")
	}
	newNames := append([]string(nil), fields...)
	if len(args) == 4 && args[3].Kind() != KindNull {
		newNames, err = textListOrSingle(args[3], ctx)
		if err != nil {
			return Value{}, fmt.Errorf("Table.ExpandTableColumn newColumnNames: %w", err)
		}
		if len(newNames) != len(fields) {
			return Value{}, fmt.Errorf("Table.ExpandTableColumn newColumnNames length %d does not match fieldNames length %d", len(newNames), len(fields))
		}
	}
	sourceIndex := tableColumnIndex(table.columns, columnName)
	if sourceIndex < 0 {
		return Value{}, fmt.Errorf("Table.ExpandTableColumn: column %q not found", columnName)
	}
	// The expanded source column is replaced by the selected nested fields.
	// Reusing its name for one of those fields is rejected just like a
	// collision with any other output column; otherwise the replacement
	// silently shadows the source column's identity in the output schema.
	for _, name := range newNames {
		if name == columnName {
			return Value{}, fmt.Errorf("Table.ExpandTableColumn output column %q conflicts with expanded source column", name)
		}
	}
	seenFields := make(map[string]struct{}, len(fields))
	for _, name := range fields {
		if name == "" {
			return Value{}, fmt.Errorf("Table.ExpandTableColumn field name must not be empty")
		}
		if _, duplicate := seenFields[name]; duplicate {
			return Value{}, fmt.Errorf("Table.ExpandTableColumn duplicate field %q", name)
		}
		seenFields[name] = struct{}{}
	}
	optionalFields := make(map[string]bool, len(fields))
	declaredRowType := (*semantic.Type)(nil)
	declared := table.columns[sourceIndex].Type
	if declared != nil {
		nestedType := cloneType(*declared)
		if nestedType.Kind == semantic.TypeNullable && nestedType.Item != nil {
			nestedType = *nestedType.Item
		}
		if nestedType.Kind == semantic.TypeTable && nestedType.Row != nil && nestedType.Row.Kind == semantic.TypeRecord {
			declaredRowType = nestedType.Row
			declaredFields := make(map[string]semantic.TypeField, len(declaredRowType.Fields))
			for _, field := range declaredRowType.Fields {
				declaredFields[field.Name] = field
			}
			for _, name := range fields {
				field, exists := declaredFields[name]
				if !exists {
					return Value{}, fmt.Errorf("Table.ExpandTableColumn: nested field %q is not declared in column %q", name, columnName)
				}
				optionalFields[name] = field.Optional
			}
		}
	}
	outputColumns := make([]TableColumn, 0, len(table.columns)-1+len(newNames))
	seenOutput := make(map[string]struct{}, cap(outputColumns))
	appendColumn := func(column TableColumn) error {
		if column.Name == "" {
			return fmt.Errorf("Table.ExpandTableColumn output name must not be empty")
		}
		if _, duplicate := seenOutput[column.Name]; duplicate {
			return fmt.Errorf("Table.ExpandTableColumn output column %q is duplicated", column.Name)
		}
		seenOutput[column.Name] = struct{}{}
		outputColumns = append(outputColumns, column)
		return nil
	}
	for i, sourceColumn := range table.columns {
		if i != sourceIndex {
			if err := appendColumn(sourceColumn); err != nil {
				return Value{}, err
			}
			continue
		}
		nestedType := sourceColumn.Type
		if nestedType != nil && nestedType.Kind == semantic.TypeNullable && nestedType.Item != nil {
			nestedType = nestedType.Item
		}
		var rowType *semantic.Type
		if nestedType != nil && nestedType.Kind == semantic.TypeTable {
			rowType = nestedType.Row
		}
		for i, name := range newNames {
			column := TableColumn{Name: name, TypeName: "any", Type: typePointer(semantic.AnyType())}
			if rowType != nil && rowType.Kind == semantic.TypeRecord {
				for _, field := range rowType.Fields {
					if field.Name != fields[i] {
						continue
					}
					fieldType := cloneType(field.Type)
					column.Type = typePointer(fieldType)
					column.TypeName = fieldType.String()
					column.Optional = field.Optional
					break
				}
			}
			if err := appendColumn(column); err != nil {
				return Value{}, err
			}
		}
	}
	result, err := NewLazyTable(outputColumns, func() (TableRowIterator, error) {
		outer, openErr := table.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		return &expandTableColumnIterator{outer: outer, column: columnName, fields: append([]string(nil), fields...), outputNames: append([]string(nil), newNames...), optionalFields: optionalFields, columnOptional: table.columns[sourceIndex].Optional, outerColumnCount: len(table.columns)}, nil
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "ExpandTableColumn"
	result.planDetails = fmt.Sprintf("column=%s fields=%v", columnName, fields)
	result.planSources = []*Table{table}
	result.columnLineage = buildExpandColumnLineage(table.columns, columnName, newNames, fields, result.planOperation)
	return tableValueOwned(result), nil
}
