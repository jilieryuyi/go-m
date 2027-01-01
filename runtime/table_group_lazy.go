package runtime

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// groupLazyIterator defers the blocking grouping operation until the first
// requested output row. Group currently retains all source rows and group
// state, so this is a deferred/materialized operator, not bounded-memory
// streaming aggregation.
type groupLazyIterator struct {
	completedAggregations   map[tableGroupAggregationResultKey]Value
	source                  *Table
	keys                    []string
	aggregations            []TableAggregation
	kind                    GroupKind
	comparer                Value
	inner                   TableRowIterator
	sourceIterator          TableRowIterator
	sourceExhausted         bool
	sourceReservation       *retainedByteReservation
	sourceSchemaReady       bool
	sourceColumns           []TableColumn
	sourceRows              []Value
	sourcePendingRow        *Value
	materialized            *Table
	materializedReservation *retainedByteReservation
	initialized             bool
	initErr                 error
	stats                   *TableExecutionStats
	nodeID                  string
	closed                  bool
	closeAttemptedFromNext  bool
	// closeCallFromNext marks only the active Next-to-Close call; unlike the
	// durable closeAttemptedFromNext marker, it cannot leak into explicit retries.
	closeCallFromNext          bool
	closeErr                   error
	terminalErr                error
	pendingChildErr            error
	closedResultErr            error
	closedBeforeInitialization bool
}

var errGroupLazyClosedBeforeInitialization = errors.New("Table.Group iterator closed before initialization")

func (it *groupLazyIterator) materializeSource(context *EvaluationContext) (*Table, error) {
	if it.sourceIterator == nil {
		opened, err := it.source.Iterate()
		if err != nil {
			return nil, err
		}
		it.sourceIterator = opened
	}
	if it.sourceReservation != nil && !it.sourceSchemaReady {
		if err := it.sourceReservation.Release(); err != nil {
			return nil, fmt.Errorf("Table.Group source schema rollback retry: %w", err)
		}
		it.sourceReservation = nil
	}
	if !it.sourceSchemaReady {
		reservation := newRetainedByteReservation(context)
		if err := reserveTableColumnsSchema(reservation, it.source.columns, "Table.Group source schema"); err != nil {
			if releaseErr := reservation.Release(); releaseErr != nil {
				it.sourceReservation = reservation
				return nil, errors.Join(err, fmt.Errorf("Table.Group source schema rollback: %w", releaseErr))
			}
			return nil, err
		}
		it.sourceReservation = reservation
		it.sourceColumns = cloneTableColumns(it.source.columns)
		it.sourceSchemaReady = true
	} else if err := it.sourceReservation.Transfer(context); err != nil {
		return nil, fmt.Errorf("Table.Group source snapshot reservation transfer: %w", err)
	}
	for {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		if it.sourcePendingRow == nil && !it.sourceExhausted {
			// Let the source iterator own its callback completion boundary.
			// Deferring cancellation around the entire upstream Next would also
			// publish nested lazy-field thunks that cancel while being evaluated
			// (for example, an Expand payload). The source iterator already keeps
			// its completed predicate/decision; this materializer only needs to
			// retain a row when Next actually returns one.
			row, ok, err := invokeTableIteratorNext(it.sourceIterator, context)
			if err != nil {
				return nil, err
			}
			if !ok {
				// EOF is durable across cleanup retries. Never call Next again
				// after this point, even if Close must be retried.
				it.sourceExhausted = true
			} else {
				it.sourcePendingRow = &row
			}
		}
		if it.sourcePendingRow == nil && it.sourceExhausted {
			sourceCloseErr := invokeTableIteratorClose(it.sourceIterator)
			pending, stateErr := retainTableIteratorAfterCloseFailure(it.sourceIterator, sourceCloseErr)
			if pending {
				cleanupErr := joinTableIteratorCloseErrors(sourceCloseErr, stateErr)
				if sourceCloseErr == nil {
					cleanupErr = errors.Join(
						cleanupErr,
						tableIteratorPendingCloseDiagnostic(it.sourceIterator),
						tableIteratorDeferredCleanupError{},
					)
				}
				return nil, fmt.Errorf("Table.Group source iterator close: %w", cleanupErr)
			}
			// The cleanup contract says ownership is complete when pending is
			// false, even if Close returned a durable diagnostic. Detach before
			// returning that diagnostic so terminal initialization cannot cause
			// an accidental duplicate Close during parent cleanup.
			it.sourceIterator = nil
			if sourceCloseErr != nil || stateErr != nil {
				return nil, fmt.Errorf("Table.Group source iterator close: %w", joinTableIteratorCloseErrors(sourceCloseErr, stateErr))
			}
			snapshot := &Table{
				columns:      it.sourceColumns,
				versionState: it.source.ensureVersionState(),
				changeSet:    cloneTableChangeSet(it.source.changeSet),
				rows:         it.sourceRows,
			}
			snapshot.columnLineage = cloneColumnLineage(it.source.columnLineage)
			snapshot.planOperation = "Materialize"
			snapshot.planDetails = fmt.Sprintf("rows=%d", len(it.sourceRows))
			snapshot.planSourceNodes = []TablePlanNode{it.source.Plan()}
			it.materializedReservation = it.sourceReservation
			it.sourceReservation = nil
			it.sourceColumns = nil
			it.sourceRows = nil
			it.sourceExhausted = false
			return snapshot, nil
		}
		// A source can return a completed row while canceling its caller. Keep
		// that row locally until its retained slot has been charged and appended.
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		if err := it.sourceReservation.Reserve(24); err != nil {
			return nil, fmt.Errorf("Table.Group source row %d snapshot: %w", len(it.sourceRows), err)
		}
		it.sourceRows = append(it.sourceRows, *it.sourcePendingRow)
		it.sourcePendingRow = nil
	}
}

func (it *groupLazyIterator) initialize(context *EvaluationContext) error {
	if it.initialized {
		return it.initErr
	}
	if it.materialized == nil {
		materialized, err := it.materializeSource(context)
		if err != nil {
			if isTransientEvaluationError(err) {
				return err
			}
			it.initialized = true
			it.initErr = err
			return err
		}
		it.materialized = materialized
	}
	if it.materializedReservation != nil {
		if err := it.materializedReservation.Transfer(context); err != nil {
			return fmt.Errorf("Table.Group materialized snapshot transfer: %w", err)
		}
	}
	if it.completedAggregations == nil {
		it.completedAggregations = make(map[tableGroupAggregationResultKey]Value)
	}
	grouped, err := it.source.groupMaterializedWithStatsAndResume(context, it.materialized, it.keys, it.aggregations, it.kind, it.stats, it.completedAggregations, it.comparer)
	if err != nil {
		if isTransientEvaluationError(err) {
			return err
		}
		it.initialized = true
		it.initErr = err
		return err
	}
	if it.materializedReservation != nil {
		if err := it.materializedReservation.Release(); err != nil {
			return fmt.Errorf("Table.Group materialized snapshot release: %w", err)
		}
		it.materializedReservation = nil
	}
	it.materialized = nil
	it.initialized = true
	// Group already validates and charges its output rows. Iterate would wrap
	// this materialized result in another budget-charging validator.
	it.inner = &sliceTableIterator{rows: grouped.rows}
	return nil
}

func (it *groupLazyIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// A clean Close before initialization abandons no active operation. In
	// that narrow case, honor cancellation on the subsequent Next call rather
	// than replacing it with the synthetic "closed before initialization"
	// diagnostic. Once initialization or cleanup has produced a real terminal
	// result, the stable iterator diagnostic continues to take precedence.
	if it.closed && it.closedBeforeInitialization {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	// Once closed, preserve the iterator's terminal/cleanup diagnostic.
	// Caller cancellation must not mask the result of an earlier Close.
	if it.closed {
		terminalErr := it.terminalErr
		if it.closedBeforeInitialization {
			terminalErr = appendTableIteratorCloseError(terminalErr, errGroupLazyClosedBeforeInitialization)
		}
		err, _ := tableIteratorClosedNextResult(context, true, terminalErr, it.closeErr, it.pendingChildErr, nil, &it.closedResultErr)
		return Value{}, false, err
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if stats := it.stats; it.stats != nil {
		nodeID := it.nodeID
		started := time.Now()
		defer func() { stats.addOperatorElapsedAtNode("Group", nodeID, time.Since(started)) }()
	}
	if err := it.initialize(context); err != nil {
		// A context-scoped failure leaves the repeatable plan available for a
		// fresh evaluation context. Permanent failures terminate this iterator:
		// release its plan references and preserve the terminal cause for retries.
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		it.terminalErr = err
		closeErr := it.Close()
		it.closeAttemptedFromNext = true
		return Value{}, false, tableIteratorClosedError(it.terminalErr, closeErr)
	}
	row, ok, err := it.inner.Next(context)
	if err != nil {
		if isTransientEvaluationError(err) {
			return Value{}, false, err
		}
		var cleanupOnlyErr joinCleanupOnlyError
		if errors.As(err, &cleanupOnlyErr) {
			// A child can reach durable EOF while its Close still owns a
			// retryable cleanup obligation. Group is the semantic owner at
			// this boundary: make one explicit child retry, then preserve the
			// cleanup-only result for the caller even if ownership settles.
			// Never store an attempt-local cleanup failure as a terminal read
			// error on the Group.
			closeErr := it.Close()
			it.closeAttemptedFromNext = true
			_, stateErr := tableIteratorCleanupPendingSafely(it)
			// Keep the original EOF cleanup diagnostic observable even when
			// this owner-level retry completes the child's cleanup. The retry
			// resolves ownership, not the fact that this Next boundary observed
			// a cleanup failure. Deduplicate the retry result against the
			// original marker while preserving genuinely independent causes.
			cleanupErr := appendTableIteratorCloseError(cleanupOnlyErr.err, closeErr)
			cleanupErr = appendTableIteratorCloseError(cleanupErr, stateErr)
			if cleanupErr == nil {
				cleanupErr = tableIteratorDeferredCleanupError{}
			}
			return Value{}, false, joinCleanupOnlyError{err: cleanupErr}
		}
		it.terminalErr = err
		closeErr := it.Close()
		it.closeAttemptedFromNext = true
		return Value{}, false, tableIteratorClosedError(it.terminalErr, closeErr)
	}
	if !ok {
		if closeErr := it.Close(); closeErr != nil {
			it.closeAttemptedFromNext = true
			return Value{}, false, closeErr
		}
		it.closeAttemptedFromNext = true
		return Value{}, false, nil
	}
	if it.stats != nil {
		it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{RowsOut: 1, Groups: 1})
	}
	return row, true, nil
}

func (it *groupLazyIterator) Close() error {
	wasNextClose := it.closeAttemptedFromNext
	it.closeAttemptedFromNext = false
	// Explicit Close is a new cleanup attempt. A previous closed Next or
	// failed Close may have cached the old pending diagnostic; rebuild it
	// from the current ownership state after this retry.
	it.closedResultErr = nil
	if wasNextClose {
		clearTableIteratorCloseAttemptedFromNext(it.inner)
		clearTableIteratorCloseAttemptedFromNext(it.sourceIterator)
	}
	firstAttempt := !it.closed
	it.closed = true
	// A child may own retryable resources even after the lazy Group has
	// released its materialized-plan references. Keep that ownership handle
	// until cleanup completes, and allow repeated Close to retry it.
	var childCleanupErr error
	var reservationCleanupErr error
	priorPendingChildErr := it.pendingChildErr
	// Snapshot the child's attempt-only diagnostic independently from the
	// wrapper's pending handoff. Composed children can retain a completed
	// diagnostic and a retryable attempt at the same time; the handoff alone
	// does not identify which cause must be removed when ownership completes.
	priorPendingAttemptDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	// priorPendingChildErr can contain both the retryable attempt and a
	// durable child diagnostic. Keep the full snapshot for classification,
	// but subtract only the attempt/probe causes from completed history.
	priorPendingDiagnostic := joinTableIteratorCloseErrors(
		removeTableIteratorCloseCause(priorPendingChildErr, tableIteratorDeferredCleanupError{}),
		priorPendingAttemptDiagnostic,
	)
	if it.inner != nil {
		childCloseErr := invokeTableIteratorClose(it.inner)
		pending, stateErr := retainTableIteratorAfterCloseFailure(it.inner, childCloseErr)
		if pending {
			// A nil Close result does not prove that a child with an explicit
			// cleanup-state contract has relinquished its resources. Keep the
			// child attached and publish a synthetic handoff so the caller knows
			// another explicit Close boundary is required.
			childCleanupErr = joinTableIteratorCloseErrors(childCloseErr, stateErr)
			if childCloseErr == nil {
				childCleanupErr = errors.Join(
					childCleanupErr,
					tableIteratorPendingCloseDiagnostic(it.inner),
					tableIteratorDeferredCleanupError{},
				)
			}
			// A failure from a child that still owns cleanup is attempt-local.
			// pendingChildErr carries the retry handoff; copying the same
			// failure into closeErr would make a successful retry report it
			// forever. Completed diagnostics are handled after ownership ends.
			it.pendingChildErr = childCleanupErr
		} else {
			// A direct leaf has no separate completed-diagnostic channel.
			// Retire its complete previous handoff from the parent's cache
			// before considering any independent diagnostic from this retry.
			if !tableIteratorHasComposedCloseDiagnostics(it.inner) {
				it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingChildErr)
			}
			// This attempt completed ownership transfer, but an earlier
			// pending attempt may already have published a distinct error.
			// Preserve concrete history before recording the final attempt;
			// a synthetic nil-but-pending handoff is not a cleanup failure.
			// Errors observed while the child explicitly remained pending are
			// attempt-local. A clean retry resolves them; only preserve that
			// history when the completing Close itself still reports a concrete
			// diagnostic (for example, cleanup completed with an error).
			priorDiagnostic := priorPendingDiagnostic
			// Reconcile the prior handoff against any diagnostic already retained
			// by this owner. A successful retry must not replay an earlier
			// attempt merely because another cleanup path cached the same cause.
			it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
			// Some composed wrappers replay their previous Close result while
			// reporting that cleanup is now complete. Remove the prior pending
			// attempt from the completing result, then recover only diagnostics
			// that the child explicitly classifies as completed history. A
			// transient cleanup-state probe panic (or another pending-attempt
			// error) must not become permanent merely because the retry also
			// completed with an independent diagnostic.
			completedAttemptErr := joinTableIteratorCloseErrors(
				removeTableIteratorRetryAttemptCause(childCloseErr, priorPendingAttemptDiagnostic),
				removeTableIteratorRetryAttemptCause(stateErr, priorPendingAttemptDiagnostic),
			)
			completedAttemptErr = removeTableIteratorCleanupStateProbeError(completedAttemptErr)
			if tableIteratorHasComposedCloseDiagnostics(it.inner) {
				completedChildDiagnostic := tableIteratorCompletedCloseDiagnostic(it.inner)
				// A retrying child may have copied its first failed Close and
				// the transient cleanup-state probe panic into its completed
				// diagnostic view while the parent handoff was pending. Once
				// this Close completes ownership, subtract only the child's
				// attempt snapshot; preserve an independent diagnostic from the
				// completing retry.
				completedChildDiagnostic = removeTableIteratorRetryAttemptCause(
					completedChildDiagnostic, priorPendingAttemptDiagnostic,
				)
				completedChildDiagnostic = removeTableIteratorCleanupStateProbeError(completedChildDiagnostic)
				it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingAttemptDiagnostic)
				it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
				it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildDiagnostic)
			} else if completedAttemptErr != nil {
				// A direct leaf has no separate completed-diagnostic channel.
				// Preserve its concrete first failure only when the completing
				// Close also reports an independent diagnostic.
				it.closeErr = appendTableIteratorCloseError(it.closeErr, priorDiagnostic)
			} else {
				// A direct child has no separate completed-diagnostic channel.
				// Its entire previous pending handoff is therefore attempt-local
				// when a clean retry completes; retire it from the parent's cache.
				it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingDiagnostic)
			}
			it.closeErr = appendTableIteratorCloseError(it.closeErr, completedAttemptErr)
			it.pendingChildErr = nil
			it.inner = nil
		}
	}
	// Retain the exact source iterator while initialization is retryable; Close
	// is the terminal ownership boundary and must drain it before dropping refs.
	if it.sourceIterator != nil {
		// Snapshot completed history before invoking Close: composed source
		// iterators may detach descendants or reconcile their diagnostic state
		// during this call, even when the public Close result is nil.
		priorSourceCompletedDiagnostic := tableIteratorCompletedCloseDiagnostic(it.sourceIterator)
		sourceCloseErr := invokeTableIteratorClose(it.sourceIterator)
		pending, stateErr := retainTableIteratorAfterCloseFailure(it.sourceIterator, sourceCloseErr)
		if pending {
			sourceCleanupErr := joinTableIteratorCloseErrors(sourceCloseErr, stateErr)
			if sourceCloseErr == nil {
				sourceCleanupErr = errors.Join(
					sourceCleanupErr,
					tableIteratorPendingCloseDiagnostic(it.sourceIterator),
					tableIteratorDeferredCleanupError{},
				)
			}
			childCleanupErr = errors.Join(childCleanupErr, fmt.Errorf("Table.Group source iterator close: %w", sourceCleanupErr))
		} else {
			// A source can have already closed itself while propagating a
			// terminal Next error. Its later explicit Close may correctly be
			// nil, but the completed source-close diagnostic must still cross
			// the Group ownership boundary before the source handle is dropped.
			completedSourceDiagnostic := appendTableIteratorCloseError(
				priorSourceCompletedDiagnostic,
				tableIteratorCompletedCloseDiagnostic(it.sourceIterator),
			)
			completedSourceDiagnostic = removeTableIteratorCleanupStateProbeError(completedSourceDiagnostic)
			if sourceCloseErr != nil || stateErr != nil {
				it.closeErr = appendTableIteratorCloseError(it.closeErr, fmt.Errorf("Table.Group source iterator close: %w", joinTableIteratorCloseErrors(sourceCloseErr, stateErr)))
			}
			it.closeErr = appendTableIteratorCloseError(it.closeErr, completedSourceDiagnostic)
			it.sourceIterator = nil
		}
	}
	// Reservation refunds are attempt-local, unlike completed child-close
	// diagnostics. Keep failed tokens attached so a later Close can retry, but
	// do not turn a repaired accounting mismatch into permanent close history.
	if it.sourceReservation != nil {
		if err := it.sourceReservation.Release(); err != nil {
			reservationCleanupErr = errors.Join(reservationCleanupErr, fmt.Errorf("%w: Table.Group source reservation release: %w", ErrTableRetainedResourceCleanup, err))
		} else {
			it.sourceReservation = nil
		}
	}
	if it.materializedReservation != nil {
		if err := it.materializedReservation.Release(); err != nil {
			reservationCleanupErr = errors.Join(reservationCleanupErr, fmt.Errorf("%w: Table.Group materialized reservation release: %w", ErrTableRetainedResourceCleanup, err))
		} else {
			it.materializedReservation = nil
		}
	}
	it.materialized = nil
	it.completedAggregations = nil
	it.sourcePendingRow = nil
	it.sourceColumns = nil
	it.sourceRows = nil
	// A grouped result is materialized during initialization. Drop the
	// iterator's source and aggregation references on every terminal path.
	it.source = nil
	it.keys = nil
	it.aggregations = nil
	it.comparer = Value{}
	it.stats = nil
	it.nodeID = ""
	it.kind = 0
	// Source cleanup can remain pending even before Group initialization has
	// produced an output iterator. Publish that attempt-local diagnostic just
	// like an inner-output cleanup failure so closed Next does not hide it
	// behind caller cancellation. A later successful Close refreshes the
	// cached result and clears the resolved pending diagnostic.
	it.pendingChildErr = childCleanupErr
	// Only a clean, first explicit Close before initialization represents
	// intentional abandonment. A failed cleanup Close must not leave this
	// marker behind after a later retry successfully releases its child.
	if firstAttempt && !it.initialized && it.terminalErr == nil &&
		it.closeErr == nil && childCleanupErr == nil && reservationCleanupErr == nil {
		it.closedBeforeInitialization = true
	}
	return cacheTableIteratorResult(&it.closedResultErr, tableIteratorClosedError(it.terminalErr, joinTableIteratorCloseErrors(it.closeErr, childCleanupErr, reservationCleanupErr)))
}

func (it *groupLazyIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || it.sourceIterator != nil || it.sourceReservation != nil || it.materializedReservation != nil
}

func groupKindName(kind GroupKind) string {
	switch kind {
	case GroupKindGlobal:
		return "global"
	case GroupKindLocal:
		return "local"
	default:
		return fmt.Sprintf("unknown(%d)", kind)
	}
}

// GroupLazy creates a repeatable table whose grouping work is deferred until
// consumption. It is a blocking operator: first Next consumes and groups the
// complete source before yielding output. Existing evaluation budgets and
// cancellation checks are reused by Group.
func (t *Table) GroupLazy(keys []string, aggregations []TableAggregation, kind GroupKind) (*Table, error) {
	return t.GroupLazyWithComparer(keys, aggregations, kind, Value{})
}

// GroupLazyWithContext creates a lazy grouping plan with schema allocations
// charged to the supplied evaluation context.
func (t *Table) GroupLazyWithContext(context *EvaluationContext, keys []string, aggregations []TableAggregation, kind GroupKind) (*Table, error) {
	return t.GroupLazyWithComparerAndContext(context, keys, aggregations, kind, Value{})
}

// GroupLazyWithComparer defers grouping and optionally compares composite keys
// with an M comparer. Single-column keys are passed as scalar values; multiple
// keys are passed as a list in the declared key-column order.
func (t *Table) GroupLazyWithComparer(keys []string, aggregations []TableAggregation, kind GroupKind, comparer Value) (*Table, error) {
	return t.GroupLazyWithComparerAndContext(NewEvaluationContext(), keys, aggregations, kind, comparer)
}

// GroupLazyWithComparerAndContext accounts for the detached source-schema
// snapshot and retained projected schema at lazy-plan construction time.
func (t *Table) GroupLazyWithComparerAndContext(context *EvaluationContext, keys []string, aggregations []TableAggregation, kind GroupKind, comparer Value) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	// GroupLazy uses a temporary staging reservation only while validating
	// and snapshotting the input schema. Unlike GroupLocalStreaming, it does
	// not retain a separate input schema in its published plan, so this token
	// must be released by the defer below and must never be detached here.
	staging := newRetainedByteReservation(context)
	defer func() {
		if cleanupErr := staging.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.Group schema staging release: %w", cleanupErr))
			result = nil
		}
	}()
	if err := reserveTableColumnsSchema(staging, t.columns, "Table.Group input schema snapshot"); err != nil {
		return nil, err
	}
	inputColumns := t.Columns()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if comparer.Kind() != KindInvalid && comparer.Kind() != KindNull && comparer.Kind() != KindFunction {
		return nil, fmt.Errorf("Table.Group comparer must be a function or null")
	}
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if kind != GroupKindGlobal && kind != GroupKindLocal {
		return nil, fmt.Errorf("unsupported group kind %d", kind)
	}
	columns := make([]TableColumn, 0, len(keys)+len(aggregations))
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for _, key := range keys {
		index := tableColumnIndex(inputColumns, key)
		if index < 0 {
			return nil, fmt.Errorf("unknown group key column %q", key)
		}
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("duplicate group key column %q", key)
		}
		seen[key] = struct{}{}
		columns = append(columns, inputColumns[index])
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" {
			return nil, fmt.Errorf("group aggregation name must not be empty")
		}
		if _, exists := seen[aggregation.Name]; exists {
			return nil, fmt.Errorf("duplicate group output column %q", aggregation.Name)
		}
		if aggregation.Function.Kind() != KindFunction {
			return nil, fmt.Errorf("%w: group aggregation %q must be a function", ErrTypeMismatch, aggregation.Name)
		}
		if err := validateAggregationInputColumns(inputColumns, aggregation.Name, aggregation.InputColumns); err != nil {
			return nil, err
		}
		seen[aggregation.Name] = struct{}{}
		columns = append(columns, aggregationResultColumn(aggregation.Name, aggregation.TypeName, aggregation.Type))
	}
	keyCopy := append([]string(nil), keys...)
	aggregationCopy := cloneTableAggregations(aggregations)
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.Group"); err != nil {
		return nil, err
	}
	grouped, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &groupLazyIterator{source: t, keys: keyCopy, aggregations: aggregationCopy, kind: kind, comparer: comparer}, nil
	})
	if err != nil {
		return nil, err
	}
	grouped.planOperation = "Group"
	grouped.planDetails = fmt.Sprintf("kind=%s, keys=[%s], aggregations=%d", groupKindName(kind), strings.Join(keyCopy, ","), len(aggregationCopy))
	grouped.planSources = []*Table{t}
	grouped.columnLineage = buildGroupColumnLineage(keyCopy, aggregationCopy)
	return grouped, nil
}

// cloneTableAggregations snapshots aggregation descriptors and their nested
// dependency slices. Lazy grouping plans retain these descriptors beyond the
// call that creates them, so they must not alias caller-owned backing arrays.

func buildGroupColumnLineage(keys []string, aggregations []TableAggregation) []ColumnLineage {
	lineageCount := len(keys)
	sourceColumnCount := 0
	for _, aggregation := range aggregations {
		if len(aggregation.InputColumns) == 0 {
			continue
		}
		lineageCount++
		sourceColumnCount += len(aggregation.InputColumns)
	}
	if lineageCount == 0 {
		return nil
	}
	lineage := make([]ColumnLineage, lineageCount)
	var sourceColumnsBacking []string
	if sourceColumnCount > 0 {
		sourceColumnsBacking = make([]string, sourceColumnCount)
	}
	for i, key := range keys {
		lineage[i] = ColumnLineage{OutputName: key, SourceName: key, SourceOperation: "Group"}
	}
	lineageIndex := len(keys)
	sourceOffset := 0
	for _, aggregation := range aggregations {
		if len(aggregation.InputColumns) == 0 {
			continue
		}
		sourceEnd := sourceOffset + len(aggregation.InputColumns)
		lineage[lineageIndex] = ColumnLineage{
			OutputName:      aggregation.Name,
			SourceOperation: "Group",
			SourceColumns:   sourceColumnsBacking[sourceOffset:sourceEnd:sourceEnd],
		}
		copy(lineage[lineageIndex].SourceColumns, aggregation.InputColumns)
		sourceOffset = sourceEnd
		lineageIndex++
	}
	return lineage
}

func cloneTableAggregations(aggregations []TableAggregation) []TableAggregation {
	cloned := append([]TableAggregation(nil), aggregations...)
	for i := range cloned {
		cloned[i].InputColumns = append([]string(nil), aggregations[i].InputColumns...)
	}
	return cloned
}

// GroupLocalStreaming returns a bounded-state streaming implementation of
// contiguous grouping. It buffers only the active group and one lookahead row.
// Unlike GroupLazy, it can emit the first group before consuming the full input.
func (t *Table) GroupLocalStreaming(keys []string, aggregations []TableAggregation) (*Table, error) {
	return t.GroupLocalStreamingWithContext(NewEvaluationContext(), keys, aggregations)
}

// GroupLocalStreamingWithContext snapshots the input schema before publishing
// a streaming grouping plan, so iterator creation never performs an
// unbudgeted schema copy after opening the source.
func (t *Table) GroupLocalStreamingWithContext(context *EvaluationContext, keys []string, aggregations []TableAggregation) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("Table.GroupLocalStreaming requires at least one key column")
	}
	// The streaming plan retains an independent input-column slice and a
	// detached semantic schema snapshot for aggregation subtables. Account
	// the outer column slots and nested type graph separately from the
	// independently allocated output schema.
	inputSchemaReservation := newRetainedByteReservation(context)
	outputSchemaReservation := newRetainedByteReservation(context)
	defer func() {
		if cleanupErr := releaseRetainedReservations([]*retainedByteReservation{inputSchemaReservation, outputSchemaReservation}, "Table.GroupLocalStreaming schema rollback"); cleanupErr != nil {
			resultErr = errors.Join(resultErr, cleanupErr)
			result = nil
		}
	}()
	// The shared schema helper accounts for the detached nested semantic type
	// graph; reserve the retained outer column slots separately before cloning
	// the input slice.
	if err := inputSchemaReservation.ReserveSchema(int64(len(t.columns)), "Table.GroupLocalStreaming input schema column slots"); err != nil {
		return nil, err
	}
	if err := reserveTableColumnsSchema(inputSchemaReservation, t.columns, "Table.GroupLocalStreaming input schema snapshot"); err != nil {
		return nil, err
	}
	inputColumns := cloneTableColumns(t.columns)
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for _, key := range keys {
		if tableColumnIndex(inputColumns, key) < 0 {
			return nil, fmt.Errorf("unknown group key column %q", key)
		}
		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("duplicate group key column %q", key)
		}
		seen[key] = struct{}{}
	}
	columns := make([]TableColumn, 0, len(keys)+len(aggregations))
	for _, key := range keys {
		columns = append(columns, inputColumns[tableColumnIndex(inputColumns, key)])
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" {
			return nil, fmt.Errorf("group aggregation name must not be empty")
		}
		if _, ok := seen[aggregation.Name]; ok {
			return nil, fmt.Errorf("duplicate group output column %q", aggregation.Name)
		}
		if aggregation.Function.Kind() != KindFunction {
			return nil, fmt.Errorf("%w: group aggregation %q must be a function", ErrTypeMismatch, aggregation.Name)
		}
		if err := validateAggregationInputColumns(inputColumns, aggregation.Name, aggregation.InputColumns); err != nil {
			return nil, err
		}
		seen[aggregation.Name] = struct{}{}
		columns = append(columns, aggregationResultColumn(aggregation.Name, aggregation.TypeName, aggregation.Type))
	}
	keyCopy := append([]string(nil), keys...)
	// Plans outlive the caller's argument slices. Take ownership of nested
	// aggregation dependency lists just as GroupLazy does, so caller mutation
	// cannot rewrite retained plan metadata after construction.
	aggregationCopy := cloneTableAggregations(aggregations)
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if int64(len(columns)) > int64(^uint64(0)>>1)/48 {
		return nil, fmt.Errorf("Table.GroupLocalStreaming output schema size overflow")
	}
	if err := outputSchemaReservation.Reserve(int64(len(columns)) * 48); err != nil {
		return nil, fmt.Errorf("Table.GroupLocalStreaming output schema allocation: %w", err)
	}
	grouped, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		source, err := t.Iterate()
		if err != nil {
			return nil, err
		}
		return &localGroupStreamingIterator{
			inner: source, inputColumns: inputColumns, keys: keyCopy,
			aggregations: aggregationCopy, outputColumns: columns,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	grouped.planOperation = "Group"
	grouped.planDetails = fmt.Sprintf("local-streaming, keys=%s, aggregations=%d", strings.Join(keyCopy, ","), len(aggregationCopy))
	grouped.planSources = []*Table{t}
	grouped.columnLineage = buildGroupColumnLineage(keyCopy, aggregationCopy)
	// The input snapshot and output schema have independent lifetimes and
	// accounting owners. Detach both only after the complete plan is published.
	inputSchemaReservation.Detach()
	outputSchemaReservation.Detach()
	return grouped, nil
}

type localGroupStreamingIterator struct {
	inner        TableRowIterator
	inputColumns []TableColumn
	// outputColumns is the immutable schema snapshot used by the public
	// validating iterator. Keep its aggregation annotations alongside the
	// callback descriptors so streaming result validation uses the exact
	// published contract, even if a descriptor's optional Type pointer was
	// not retained by an upstream plan transformation.
	outputColumns []TableColumn
	keys          []string
	aggregations  []TableAggregation

	// The active group and the lookahead candidate are separate checkpoints.
	// A row is never discarded until it has been charged and either appended
	// to the active group or retained as the next group's first row.
	active           bool
	activeKeys       []Value
	activeKeyBytes   int64
	activeRows       []Value
	candidate        Value
	hasCandidate     bool
	candidateCharged bool
	// The upstream iterator may publish a row with a reservation of its own.
	// Keep that ownership checkpoint until this Group has charged its retained
	// candidate slot, then release it before advancing the child.
	candidateSourceRowPendingRelease bool
	candidateKeys                    []Value
	candidateKeyBytes                int64
	candidateKeyIndex                int
	// candidateKeyValueReady separates a successfully forced key value from
	// the cursor commit. Cancellation can leave the cursor on this key while
	// retaining the value so retry never invokes its lazy producer again.
	candidateKeyValueReady bool
	candidateKeysReady     bool
	candidateCompareIndex  int
	candidateEquality      *valueEqualityState
	sourceDone             bool
	groupBoundary          bool
	done                   bool

	// Aggregation callbacks and output charging are also resumable. Successful
	// callbacks are not invoked again when a later callback or output charge
	// runs out of budget.
	aggregationSubtable *Table
	aggregationFields   []RecordField
	aggregationIndex    int
	// completedAggregationIndex is the terminal publication checkpoint. Keep it
	// independently of Close clearing callback descriptors during EOF cleanup.
	completedAggregationIndex  int
	pendingAggregationValue    Value
	hasPendingAggregationValue bool
	completedResult            Value
	resultReady                bool

	groupIndex             int
	closed                 bool
	closeAttemptedFromNext bool
	// closeCallFromNext is scoped to one Next-triggered Close call. It is
	// consumed by Close and must not be confused with the persistent retry marker.
	closeCallFromNext bool
	// descendantNextCloseHandoffPublished records that this LocalGroup has
	// already exposed a descendant's Next-owned Close attempt to its caller.
	// Keep the marker through that one publication only; later explicit Close
	// calls must clear descendant provenance and actually advance cleanup.
	descendantNextCloseHandoffPublished bool
	// Preserve consumed Close origin until the reservation Release boundary.
	// Close clears the one-shot flags before cleanup, so observers cannot read
	// the original call provenance from those flags directly.
	reservationReleaseWasCloseCallFromNext bool
	reservationReleaseWasNextClose         bool
	closeErr                               error
	// completedEqualityCloseDiagnostic records a durable diagnostic emitted
	// by a completed Equality owner. It is narrower than closeErr, which can
	// also contain unrelated source/transfer history and must not cause a
	// recovered reservation failure to leak into a successful Close retry.
	completedEqualityCloseDiagnostic bool
	completedEqualityCloseErr        error
	// completedChildCloseErr retains permanent child diagnostics independently of retryable refund handoffs.
	completedChildCloseErr error
	terminalErr            error
	// Reservation cleanup failures are retryable and must not become permanent
	// terminal Next diagnostics after the retained token has been refunded.
	terminalReservationErr error
	// terminalReservationErrFromGroupCompletion marks a refund failure already
	// surfaced by clearActiveGroup. After recovery, its original cause remains
	// available to parent diagnostic hooks; it is not replayed by direct Close.
	terminalReservationErrFromGroupCompletion bool
	// reservationGroupCompletionHistoryRequired keeps a completed-group
	// refund failure visible to closed Next after Close has recovered its token.
	reservationGroupCompletionHistoryRequired bool
	// Final EOF refunds are reported by Next and must not be replayed by direct Close.
	terminalReservationErrFromFinalGroupCompletion bool
	pendingChildErr                                error
	// pendingCloseHandoffErr snapshots the exact diagnostic published when
	// child Close remained pending. A composed child may cache that same
	// aggregate in its completed channel during the successful retry; retain
	// the snapshot until ownership detaches so it can be retired without
	// discarding the completing retry's independent diagnostic.
	pendingCloseHandoffErr error
	// Retain retired handoffs as exclusions because closeErr may continue to
	// contain the published pending aggregate alongside a completing retry.
	retiredCloseHandoffErr                 error
	reservationReleaseErr                  error
	reservationReleaseHistoryErr           error
	reservationReleaseEverFailed           bool
	reservationRecoveryDiagnosticRequired  bool
	reservationCandidateKeyHistoryRequired bool
	// A reservation failure discovered by a direct Close with no source or
	// Equality cleanup owner remains a stable direct-Close diagnostic after
	// the token is recovered. Refunds overlapping an attached owner instead
	// remain attempt-local unless that owner is still pending after this call.
	reservationDirectCloseHistoryRequired bool
	// A refund failure concurrent with retained source cleanup remains a
	// direct-Close history diagnostic after the source and reservation retry.
	reservationSourceCloseHistoryRequired bool
	// Equality-only retries must not promote an unrelated recovered refund
	// into the generic LocalGroup close diagnostic. The reservation-specific
	// parent hook still exposes it so cached parent errors can be filtered.
	reservationEqualityOnlyRecovery bool
	// A failed context handoff remains attempt-local while Next can retry it.
	// If the caller closes before a successful retry, preserve that abandoned
	// handoff as a stable cleanup diagnostic.
	pendingTransferErr error
	closedResultErr    error
	// closedNextObserved distinguishes a caller-observed closed-Next result from
	// the cache populated internally by Close itself.
	closedNextObserved  bool
	stats               *TableExecutionStats
	nodeID              string
	resourceContext     *EvaluationContext
	retainedReservation *retainedByteReservation
}

func (it *localGroupStreamingIterator) keyValues(row Value, context *EvaluationContext) ([]Value, error) {
	values := make([]Value, len(it.keys))
	for i, name := range it.keys {
		value, found, err := row.FieldWithContext(name, context)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("group row missing key %q", name)
		}
		values[i] = value
	}
	return values, nil
}

func isGroupBudgetError(err error) bool {
	return errors.Is(err, ErrEvaluationByteLimit) || errors.Is(err, ErrEvaluationRowLimit)
}

// prepareCandidateKeys checkpoints key extraction by column. If a later lazy
// field fails, already evaluated key fields are retained.
// releaseCandidateKeyReservation refunds the comparison-only key vector after
// its candidate has been committed to the active group. A failed refund keeps
// the exact reservation token and key checkpoint reachable; Next retries it
// before reading another source row.
func (it *localGroupStreamingIterator) releaseCandidateKeyReservation() error {
	if it.candidateKeyBytes > 0 {
		if it.retainedReservation == nil {
			return fmt.Errorf("%w: group candidate key reservation is missing", ErrTableRetainedResourceCleanup)
		}
		if err := it.retainedReservation.ReleaseBytes(it.candidateKeyBytes); err != nil {
			// Keep the accounting cause in the diagnostic text, but expose this
			// failure through the cleanup sentinel alone. A multi-%w aggregate
			// also unwraps to the low-level ledger mismatch, causing Next's
			// terminal-error path to misclassify a retryable refund as an ordinary
			// operation failure and eagerly Close the still-owned source.
			cleanupErr := fmt.Errorf("%w: group candidate key reservation release: %v", ErrTableRetainedResourceCleanup, err)
			// Candidate-key refunds can fail during Next, before Close has a
			// chance to classify the reservation against source ownership.
			// Preserve this published failure as recoverable history: even if
			// the source closes successfully on the following Close boundary,
			// repairing the exact token must not erase the diagnostic already
			// returned to the caller.
			it.reservationReleaseEverFailed = true
			it.reservationRecoveryDiagnosticRequired = true
			it.reservationCandidateKeyHistoryRequired = true
			it.reservationReleaseHistoryErr = appendTableIteratorCloseError(it.reservationReleaseHistoryErr, cleanupErr)
			return cleanupErr
		}
	}
	it.candidateKeys = nil
	it.candidateKeyBytes = 0
	it.candidateKeyIndex = 0
	it.candidateKeyValueReady = false
	it.candidateKeysReady = false
	// Preserve the completed comparison count until pullCandidate installs the
	// next row and resets its cursor. This keeps the committed comparison
	// visible across the remainder of the current group checkpoint.
	it.candidateEquality = nil
	return nil
}

func (it *localGroupStreamingIterator) prepareCandidateKeys(context *EvaluationContext) error {
	if it.candidateKeysReady {
		return nil
	}
	if it.candidateKeys == nil {
		bytes, sizeErr := tableRetainedRowBytes(len(it.keys))
		if sizeErr != nil {
			return sizeErr
		}
		if it.retainedReservation == nil {
			it.retainedReservation = newRetainedByteReservation(context)
		}
		if err := it.retainedReservation.Reserve(bytes); err != nil {
			return err
		}
		it.candidateKeyBytes = bytes
		it.resourceContext = context
		it.candidateKeys = make([]Value, len(it.keys))
	}
	for it.candidateKeyIndex < len(it.keys) {
		name := it.keys[it.candidateKeyIndex]
		// Commit a successful lazy thunk result independently from the
		// candidate cursor. If the producer cancels the host context after
		// returning its value, the thunk must memoize that value so retry does
		// not repeat user work, while this Group checkpoint must remain on the
		// same key until the cancellation boundary has passed.
		if !it.candidateKeyValueReady {
			value, found, err := it.candidate.fieldWithContextCommitCallbackResult(name, context)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("group row missing key %q", name)
			}
			it.candidateKeys[it.candidateKeyIndex] = value
			it.candidateKeyValueReady = true
		}
		if err := context.HostContext().Err(); err != nil {
			return err
		}
		it.candidateKeyValueReady = false
		it.candidateKeyIndex++
	}
	it.candidateKeysReady = true
	return nil
}

func (it *localGroupStreamingIterator) pullCandidate(context *EvaluationContext) error {
	if it.hasCandidate || it.sourceDone {
		return nil
	}
	row, ok, err := invokeTableIteratorNextOwned(it.inner, context)
	if err != nil {
		// A streaming child can observe EOF and close itself in the same
		// call. Its cleanup diagnostic must not discard the final group
		// already accumulated from preceding rows.
		var cleanupOnly joinCleanupOnlyError
		stableChildErr := tableIteratorStableTerminalError(it.inner)
		completedCloseErr := tableIteratorCompletedCloseDiagnostic(it.inner)
		completedEOFSignal := hasTableIteratorCloseAttempted(it.inner) && stableChildErr == nil
		// A Filter (and several transparent wrappers) can discover EOF and
		// return its completed source-Close diagnostic directly, without
		// publishing the Next-close marker used by composed Join/Validator
		// owners. A completed Close diagnostic with no stable read cause and
		// no remaining cleanup ownership is the same durable EOF boundary:
		// preserve the final active group and defer the diagnostic to the
		// following Next/explicit Close instead of discarding that group.
		if completedCloseErr != nil {
			// The completed Close channel can overlap the wrapper's stable
			// terminal aggregate when EOF cleanup was the only failure. Remove
			// that known Close cause first, then preserve the final group only
			// when no independent read/predicate error remains.
			operationRemainder := removeTableIteratorCloseCause(err, completedCloseErr)
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			completedEOFSignal = completedEOFSignal || (operationRemainder == nil && !pending && stateErr == nil)
		}
		if errors.As(err, &cleanupOnly) || completedEOFSignal {
			// EOF is durable, but cleanup-only can describe either a completed
			// Close with a stable diagnostic or a still-pending retry. Preserve
			// child ownership in the latter case; detaching a pending validator
			// here would orphan its reservation before Group.Close can retry it.
			it.sourceDone = true
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			if stateErr != nil {
				it.pendingChildErr = errors.Join(err, stateErr)
				return nil
			}
			if pending {
				it.pendingChildErr = err
				return nil
			}
			// A completed child Close leaves only a stable historical
			// diagnostic. Cache it once and detach the exhausted child so the
			// final group can be published without issuing another Close.
			it.closeErr = appendTableIteratorCloseError(it.closeErr, err)
			it.inner = nil
			it.descendantNextCloseHandoffPublished = false
			return nil
		}
		return err
	}
	if !ok {
		// EOF is a source checkpoint too. A source can discover EOF and cancel
		// the consumer in the same call; retain sourceDone, but do not proceed
		// into aggregation or final output publication in the canceled turn.
		it.sourceDone = true
		if err := context.HostContext().Err(); err != nil {
			return err
		}
		return nil
	}
	it.candidate = row
	it.hasCandidate = true
	it.candidateCharged = false
	it.candidateSourceRowPendingRelease = true
	it.candidateKeys = nil
	it.candidateKeyBytes = 0
	it.candidateKeyIndex = 0
	it.candidateKeyValueReady = false
	it.candidateKeysReady = false
	it.candidateCompareIndex = 0
	if it.stats != nil {
		it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{RowsIn: 1})
	}
	// The source may return a row while canceling the consumer. Retain the
	// candidate checkpoint before surfacing cancellation so retry never pulls
	// the source a second time.
	if err := context.HostContext().Err(); err != nil {
		return err
	}
	return nil
}

func (it *localGroupStreamingIterator) chargeCandidate(context *EvaluationContext) error {
	if it.candidateCharged {
		if it.resourceContext != context {
			if err := it.rechargeRetainedRows(context); err != nil {
				return err
			}
		}
	} else {
		if it.retainedReservation == nil {
			it.retainedReservation = newRetainedByteReservation(context)
		}
		if err := it.retainedReservation.Reserve(24); err != nil {
			return err
		}
		if it.stats != nil {
			it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{
				GroupRetainedBytes: 24,
				GroupRetainedRows:  1,
			})
		}
		it.candidateCharged = true
		it.resourceContext = context
	}
	// A successful owned read transfers retention responsibility to Group.
	// Do not advance the source or lose the candidate if the upstream refund
	// fails; the next call retries this exact release.
	if it.candidateSourceRowPendingRelease {
		if err := releaseOwnedTableIteratorRow(it.inner); err != nil {
			return fmt.Errorf("%w: group source row reservation release: %w", ErrTableRetainedResourceCleanup, err)
		}
		it.candidateSourceRowPendingRelease = false
	}
	return nil
}

// rechargeRetainedRows applies the active checkpoint's row and key-vector
// estimates to a new evaluation context. Statistics remain cumulative for the iterator,
// so recharging a fresh context deliberately does not add duplicate byte totals.
func (it *localGroupStreamingIterator) rechargeRetainedRows(context *EvaluationContext) error {
	rowCount := len(it.activeRows)
	if it.candidateCharged {
		if rowCount == int(^uint(0)>>1) {
			return fmt.Errorf("retained Group row count overflow")
		}
		rowCount++
	}
	bytes, err := tableRetainedRowBytes(rowCount)
	if err != nil {
		return err
	}
	keyBytes, err := addIncrementalGroupReservationBytes(it.activeKeyBytes, it.candidateKeyBytes)
	if err != nil {
		return err
	}
	bytes, err = addIncrementalGroupReservationBytes(bytes, keyBytes)
	if err != nil {
		return err
	}
	if bytes == 0 {
		it.resourceContext = context
		return nil
	}
	if it.retainedReservation == nil {
		// Older checkpoints may have no retained charge yet. Create a token
		// for the complete checkpoint so subsequent retries can transfer it.
		it.retainedReservation = newRetainedByteReservation(context)
		if err := it.retainedReservation.Reserve(bytes); err != nil {
			return err
		}
	} else if err := it.retainedReservation.Transfer(context); err != nil {
		// A failed handoff is attempt-local while Next can retry it. If the
		// source ledger is repaired, a later successful transfer supersedes this
		// attempt and clean EOF must not replay it as historical Close state.
		it.pendingTransferErr = fmt.Errorf("%w: group retained reservation transfer: %w", ErrTableRetainedResourceCleanup, err)
		return it.pendingTransferErr
	}
	it.pendingTransferErr = nil
	it.resourceContext = context
	return nil
}

func (it *localGroupStreamingIterator) activateCandidate(context *EvaluationContext) error {
	if err := it.prepareCandidateKeys(context); err != nil {
		return err
	}
	if err := it.chargeCandidate(context); err != nil {
		return err
	}
	it.active = true
	// A completed aggregation checkpoint remains observable until the next
	// group is activated. Reset its cursor only at this new ownership boundary,
	// not while publishing/clearing the previous group's completed result.
	it.aggregationIndex = 0
	it.completedAggregationIndex = 0
	// Transfer the candidate key vector into the active group instead of
	// copying it; its existing reservation follows the retained slice.
	it.activeKeys = it.candidateKeys
	it.activeKeyBytes = it.candidateKeyBytes
	it.candidateKeyBytes = 0
	it.activeRows = append(it.activeRows, it.candidate)
	if it.stats != nil {
		it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{GroupRows: 1})
	}
	it.candidate = Value{}
	it.hasCandidate = false
	it.candidateCharged = false
	it.candidateSourceRowPendingRelease = false
	it.candidateKeys = nil
	it.candidateKeyIndex = 0
	it.candidateKeyValueReady = false
	it.candidateKeysReady = false
	it.candidateCompareIndex = 0
	it.candidateEquality = nil
	return nil
}

func (it *localGroupStreamingIterator) completeGroupReservationRefund() {
	if it.terminalReservationErrFromGroupCompletion {
		// A retry may complete from clearActiveGroup itself, without passing
		// through Close. Preserve the published failure for parent reconciliation
		// before retiring the completed-group provenance and pending diagnostic.
		it.reservationReleaseEverFailed = true
		// Completed-group refunds are published by Next, then repaired by
		// Close. Their original failure is parent-reconciliation history only;
		// unlike candidate-key or source-coupled failures it is not a direct
		// Close diagnostic after the reservation token has been released.
		it.reservationReleaseHistoryErr = appendTableIteratorCloseError(
			it.reservationReleaseHistoryErr, it.terminalReservationErr,
		)
	}
	it.terminalReservationErr = nil
	it.terminalReservationErrFromGroupCompletion = false
	it.terminalReservationErrFromFinalGroupCompletion = false
	it.reservationReleaseErr = nil
}

func (it *localGroupStreamingIterator) completeGroupReservationRelease() {
	it.completeGroupReservationRefund()
	it.retainedReservation = nil
}

func (it *localGroupStreamingIterator) clearActiveGroup() {
	// The completed group's rows are no longer retained once its result has
	// been published. A charged lookahead candidate and its key vector belong
	// to the next group and remain reserved; refund only this group's rows and keys.
	// At source EOF there is no lookahead checkpoint. Release the reservation as
	// a whole rather than relying on reconstructed row/key byte totals: the
	// final group is the last owner of every byte charged by this iterator.
	if it.retainedReservation != nil && it.sourceDone && !it.hasCandidate {
		if err := it.retainedReservation.Release(); err != nil {
			it.terminalReservationErr = errors.Join(it.terminalReservationErr, fmt.Errorf("%w: final group reservation release: %w", ErrTableRetainedResourceCleanup, err))
			it.terminalReservationErrFromGroupCompletion = true
			it.terminalReservationErrFromFinalGroupCompletion = true
		} else {
			it.completeGroupReservationRelease()
		}
	} else if it.retainedReservation != nil && (len(it.activeRows) > 0 || it.activeKeyBytes > 0) {
		released, cleanupErr := tableRetainedRowBytes(len(it.activeRows))
		if cleanupErr == nil {
			released, cleanupErr = addIncrementalGroupReservationBytes(released, it.activeKeyBytes)
		}
		if cleanupErr == nil {
			cleanupErr = it.retainedReservation.ReleaseBytes(released)
			if cleanupErr == nil {
				// This group's refund is complete even when a lookahead
				// candidate keeps the shared reservation alive for the next group.
				it.completeGroupReservationRefund()
			}
		}
		if cleanupErr == nil && it.retainedReservation.Bytes() == 0 {
			cleanupErr = it.retainedReservation.Release()
			if cleanupErr == nil {
				it.completeGroupReservationRelease()
			}
		}
		if cleanupErr != nil {
			it.terminalReservationErrFromGroupCompletion = true
			// With no completed rows, this checkpoint has no result boundary
			// that can carry the cleanup diagnostic. Preserve it for closed Next;
			// when rows were published, a later closed Next must be clean after
			// Close repairs the reservation.
			it.reservationGroupCompletionHistoryRequired = len(it.activeRows) == 0
			// The completed output row is still returned by this Next call.
			// Surface the cleanup failure on the next call, where Close can
			// retry the retained token without losing the already-published row.
			it.terminalReservationErr = errors.Join(it.terminalReservationErr, fmt.Errorf("%w: group completed reservation release: %w", ErrTableRetainedResourceCleanup, cleanupErr))
		}
	}

	it.active = false
	it.groupBoundary = false
	it.activeKeys = nil
	it.activeKeyBytes = 0
	it.activeRows = nil
	it.aggregationSubtable = nil
	it.aggregationFields = nil
	// Keep aggregationIndex as the completed-group checkpoint until the next
	// candidate is activated; activateCandidate resets it for the next group.
	it.pendingAggregationValue = Value{}
	it.hasPendingAggregationValue = false
	it.completedResult = Value{}
	it.resultReady = false
}

func (it *localGroupStreamingIterator) prepareGroupResult(context *EvaluationContext) error {
	if it.aggregationSubtable == nil {
		subtable, err := NewTable(it.inputColumns, it.activeRows)
		if err != nil {
			return err
		}
		it.aggregationSubtable = subtable
		it.aggregationFields = make([]RecordField, 0, len(it.keys)+len(it.aggregations))
		for i, name := range it.keys {
			it.aggregationFields = append(it.aggregationFields, RecordField{Name: name, Value: it.activeKeys[i]})
		}
	}
	for it.aggregationIndex < len(it.aggregations) {
		aggregation := it.aggregations[it.aggregationIndex]
		if !it.hasPendingAggregationValue {
			if it.stats != nil {
				it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{AggregationCalls: 1})
			}
			// The callback may cancel the consumer and still return a valid
			// result. Keep cancellation deferred until the result is stored in
			// this iterator's retry checkpoint; otherwise the callback is replayed
			// when the caller retries with a fresh context.
			restoreCompletion := context.deferPostCancellationForCallback()
			value, err := invokeMFunctionWithScopedBudgetedArg(aggregation.Function, TableValue(it.aggregationSubtable), context, "Table.Group aggregation")
			if err != nil {
				restoreCompletion()
				if contextErr := context.HostContext().Err(); contextErr != nil {
					return contextErr
				}
				return fmt.Errorf("Table.Group group %d aggregation %q: %w", it.groupIndex, aggregation.Name, err)
			}
			it.pendingAggregationValue = value
			it.hasPendingAggregationValue = true
			restoreCompletion()
		}
		if err := context.HostContext().Err(); err != nil {
			return err
		}
		// LocalGroup publishes its rows through a streaming iterator. Validate
		// the callback result against the declared aggregation type before
		// committing it to the output record, rather than relying exclusively
		// on the outer table materializer to normalize the completed row.
		// Keep the successful callback value in its retry checkpoint while
		// type validation runs so a transient validation failure never invokes
		// user aggregation code a second time.
		expectedType := aggregation.Type
		if expectedType == nil {
			outputIndex := len(it.keys) + it.aggregationIndex
			if outputIndex < len(it.outputColumns) {
				expectedType = it.outputColumns[outputIndex].Type
			}
		}
		if expectedType != nil {
			matches, typeErr := valueMatchesType(it.pendingAggregationValue, *expectedType, context)
			if typeErr != nil {
				return fmt.Errorf("Table.Group group %d aggregation %q: %w", it.groupIndex, aggregation.Name, typeErr)
			}
			if !matches {
				return fmt.Errorf("Table.Group group %d aggregation %q: value does not conform to %s: %w", it.groupIndex, aggregation.Name, expectedType.String(), ErrTypeMismatch)
			}
		}
		it.aggregationFields = append(it.aggregationFields, RecordField{Name: aggregation.Name, Value: it.pendingAggregationValue})
		it.pendingAggregationValue = Value{}
		it.hasPendingAggregationValue = false
		it.aggregationIndex++
	}
	if !it.resultReady {
		result, err := RecordValue(it.aggregationFields...)
		if err != nil {
			return err
		}
		it.completedResult = result
		it.resultReady = true
	}
	return nil
}

func (it *localGroupStreamingIterator) Next(context *EvaluationContext) (value Value, ok bool, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Once closed, preserve terminal and cleanup diagnostics even when the
	// caller's context has since been canceled.
	if it.closed {
		it.closedNextObserved = true
		// Reservation diagnostics are relevant only while refund ownership
		// remains pending. The shared helper caches the resulting diagnostic
		// snapshot so repeated closed Next calls preserve error identity;
		// an explicit Close retry invalidates that snapshot before refreshing it.
		historyErr := it.reservationReleaseHistoryErr
		terminalReservationErr := it.terminalReservationErr
		if it.retainedReservation == nil && !it.terminalReservationErrFromGroupCompletion &&
			it.reservationReleaseErr == nil && !it.reservationGroupCompletionHistoryRequired {
			// The reservation token is the ownership authority for retryable
			// cleanup. A refund failure already published by clearActiveGroup is
			// different: it is the completed group's terminal Next diagnostic,
			// not merely an attempt-local Close error. Preserve that history after
			// Close repairs the token; other recovered refund history remains
			// parent-facing only.
			historyErr = nil
			terminalReservationErr = nil
			it.reservationReleaseErr = nil
		}
		localErr := errors.Join(terminalReservationErr, it.reservationReleaseErr, historyErr)
		err, _ := tableIteratorClosedNextResult(context, true, it.terminalErr, it.closeErr, it.pendingChildErr, localErr, &it.closedResultErr)
		return Value{}, false, err
	}
	if err := context.HostContext().Err(); err != nil {
		// Cancellation before any source work is a terminal abandonment of
		// this fresh cursor: close the source now instead of leaking it. If a
		// checkpoint or retryable child state already exists, preserve it for
		// a later call with a live context.
		if !it.active && !it.hasCandidate && it.retainedReservation == nil &&
			it.candidateEquality == nil && !tableIteratorHasRetryableNextError(it.inner) {
			it.closeCallFromNext = true
			closeErr := it.Close()
			if closeErr != nil {
				it.closeAttemptedFromNext = true
				return Value{}, false, errors.Join(err, closeErr)
			}
			it.closeAttemptedFromNext = true
		}
		return Value{}, false, err
	}
	if stats := it.stats; it.stats != nil {
		nodeID := it.nodeID
		started := time.Now()
		defer func() { stats.addOperatorElapsedAtNode("Group", nodeID, time.Since(started)) }()
	}
	defer func() {
		// All context-scoped failures preserve the active group, lookahead row,
		// comparison cursor, and completed aggregation checkpoints. A caller may
		// retry with a fresh context after depth exhaustion or cancellation too.
		if resultErr == nil || isTransientEvaluationError(resultErr) ||
			isOnlyTableIteratorCleanupHandoffError(resultErr) || it.pendingTransferErr != nil {
			// Retained-reservation transfer failures are retryable checkpoints,
			// not terminal iterator failures. Keep the source attached and let a
			// later Next retry the same atomic ownership transfer after its
			// source ledger has been repaired.
			return
		}
		operationErr := resultErr
		// Some branches (notably the known-EOF branch) explicitly attempt Close
		// so they can return its cleanup diagnostic without publishing another
		// row. Do not run Close a second time from this terminal-error defer:
		// a retryable child may succeed on that second call, detaching the only
		// cleanup owner before the caller gets a chance to retry explicitly.
		if it.closed {
			// A Close failure is a retryable cleanup attempt when this iterator
			// still owns resources, even if the child returned an ordinary error
			// rather than the cleanup-only wrapper. Do not promote that attempt
			// diagnostic to terminalErr: a later explicit Close may repair it.
			var cleanupOnly joinCleanupOnlyError
			pendingCleanup := it.tableIteratorCleanupPending()
			if !pendingCleanup && !errors.As(operationErr, &cleanupOnly) {
				it.terminalErr = operationErr
			}
			it.closedResultErr = nil
			return
		}
		// Snapshot independently completed child Close history before the
		// cleanup chain can detach its last owner. The public Next aggregate
		// may already contain both the operation failure and this leaf Close
		// error; explicit Close must still expose the cleanup cause separately.
		// Snapshot completed Close history before deriving the operation-only
		// cause. At EOF a child can finish Source.Close and return that completed
		// diagnostic from Next without exposing a stable terminal operation
		// error. If we subtract only pending attempts, the Close error is
		// mistaken for a read failure and permanently stored in terminalErr.
		completedClose := tableIteratorCompletedCloseDiagnostic(it.inner)
		pendingAttemptDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
		completedClose = removeTableIteratorRetryAttemptCause(completedClose, pendingAttemptDiagnostic)
		completedClose = removeTableIteratorCleanupStateProbeError(completedClose)
		stableOperationErr := tableIteratorStableTerminalError(it.inner)
		// A nested validator may itself have misclassified a completed child
		// Close result as its stable terminal error. The independently exposed
		// Close channels are authoritative at this LocalGroup boundary too:
		// strip those exact causes even when the child already supplied a
		// stable-terminal snapshot. Genuine operation causes remain unchanged.
		knownClose := joinTableIteratorCloseErrors(
			tableIteratorPendingCloseDiagnostic(it.inner),
			pendingAttemptDiagnostic,
			completedClose,
		)
		if stableOperationErr == nil {
			// Transparent/deferred children can publish only cleanup channels
			// through the stable-terminal hook. Subtract both pending attempts
			// and independently completed Close history from this exact Next
			// result before classifying the remainder as an operation failure.
			stableOperationErr = removeTableIteratorCloseCause(operationErr, knownClose)
		} else {
			stableOperationErr = removeTableIteratorCloseCause(stableOperationErr, knownClose)
		}
		// The child may already have published a joined Next result and then
		// marked that aggregate as reported to its own Close channel. In that
		// case its completed-Close accessor intentionally returns no duplicate,
		// but LocalGroup still needs to split the independently reported Close
		// leaf from the operation error it is caching. Derive that remainder
		// from this exact Next result before the child is detached.
		// Only subtract a known stable operation cause from the published
		// Next result. A direct leaf may not expose that optional channel at
		// all; in that case operationErr is not evidence of a Close failure.
		// Treating it as one duplicates read failures into LocalGroup.closeErr
		// and makes a later explicit Close report the read error again.
		var operationCloseErr error
		if stableOperationErr != nil {
			operationCloseErr = removeTableIteratorCloseCause(operationErr, stableOperationErr)
		}
		completedClose = tableIteratorCompletedCloseDiagnostic(it.inner)
		completedClose = removeTableIteratorCloseCause(completedClose, stableOperationErr)
		// A child may expose the Close attempt that is currently failing
		// through both its completed snapshot and its live attempt channel.
		// This Next-triggered cleanup is still retryable while the child owns
		// resources; do not promote that attempt into LocalGroup's permanent
		// completed history before Close has reconciled the ownership state.
		completedClose = removeTableIteratorRetryAttemptCause(
			completedClose, tableIteratorPendingCloseAttemptDiagnostic(it.inner),
		)
		// The attempt-only accessor intentionally omits a cleanup failure when
		// that same cause is already present in the published Next result. That
		// does not make the Close attempt completed: if the child still owns
		// cleanup, subtract its pending Close diagnostic before promoting the
		// snapshot into durable LocalGroup history. LocalGroup.Close below
		// retains and republishes that retryable handoff at the caller boundary.
		if pending, stateErr := tableIteratorCleanupPendingSafely(it.inner); pending || stateErr != nil {
			pendingCloseDiagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
			completedClose = removeTableIteratorRetryAttemptCause(
				completedClose, pendingCloseDiagnostic,
			)
			// operationCloseErr is the Close remainder split out of the
			// published Next result. While the child still owns cleanup, that
			// remainder is the same retryable attempt, not completed history;
			// leave it to LocalGroup.Close's pending handoff instead of caching
			// a second copy beside the childCleanupErr it will return.
			operationCloseErr = removeTableIteratorRetryAttemptCause(
				operationCloseErr, pendingCloseDiagnostic,
			)
		}
		completedClose = appendTableIteratorCloseError(completedClose, operationCloseErr)
		it.completedChildCloseErr = appendTableIteratorCloseError(it.completedChildCloseErr, completedClose)
		it.closeErr = appendTableIteratorCloseError(it.closeErr, completedClose)
		// Publish the operation failure before cleanup starts. Nested cleanup
		// can re-enter iterator lifecycle code, so assigning only after Close
		// risks losing the primary terminal cause during that transition.
		// Keep only the operation portion in terminalErr. operationErr is the
		// complete child Next result and may also contain an independently
		// reported Close failure; that remainder belongs to Close history.
		it.terminalErr = stableOperationErr
		it.closeCallFromNext = true
		closeErr := it.Close()
		it.closeAttemptedFromNext = true
		// Close may update cleanup diagnostics, but terminalErr remains the
		// operation-only snapshot used by later Next/Close reconciliation.
		it.terminalErr = stableOperationErr
		// Close may have populated a closed-Next snapshot before the terminal
		// operation cause was attached. Force the next closed Next to rebuild
		// the snapshot with both independent diagnostics.
		it.closedResultErr = nil
		if closeErr != nil {
			reportedCloseErr := closeErr
			// A child Next result can already publish its retryable Close failure.
			// LocalGroup.Close still returns that pending attempt so an explicit
			// caller can observe it, but joining it again here duplicates the same
			// cleanup cause in this single Next result. Remove it from the added
			// Close branch only when the exact pending diagnostic is already
			// represented in operationErr; keep independent refund/cleanup errors.
			if pendingCloseDiagnostic := tableIteratorPendingCloseDiagnostic(it.inner); pendingCloseDiagnostic != nil {
				withoutPending := removeTableIteratorRetryAttemptCause(operationErr, pendingCloseDiagnostic)
				if !sameTableIteratorCloseCauses(withoutPending, operationErr) {
					reportedCloseErr = removeTableIteratorRetryAttemptCause(reportedCloseErr, pendingCloseDiagnostic)
				}
			}
			if reportedCloseErr != nil {
				resultErr = errors.Join(operationErr, fmt.Errorf("group iterator close: %w", reportedCloseErr))
			}
		}
	}()
	// A terminal failure means this iterator will never consume its retained
	// checkpoint again. Report it before attempting to transfer that checkpoint
	// into a caller's context; otherwise an unrelated budget/cancellation error
	// can mask the real terminal cause and postpone deterministic cleanup.
	if it.terminalReservationErr != nil {
		// A completed group may have been published successfully even though
		// releasing its retained reservation failed. The next demand reports
		// that deferred cleanup failure and owns the first source Close attempt;
		// otherwise the cleanup-only early return would leave the upstream
		// iterator open indefinitely.
		reservationErr := it.terminalReservationErr
		it.closeCallFromNext = true
		closeErr := it.Close()
		it.closeAttemptedFromNext = true
		return Value{}, false, joinTableIteratorCloseErrors(reservationErr, closeErr)
	}
	if it.terminalErr != nil {
		return Value{}, false, it.terminalErr
	}
	// A canceled consumer cannot make progress. Check it before transferring
	// the retained checkpoint so cancellation neither moves ownership to a
	// context that will not consume it nor gets masked by that context's budget.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	// Once source EOF is known and there is no lookahead candidate, this
	// checkpoint can only be consumed to publish the final active group (or
	// released on EOF). Keep its reservation with the context that originally
	// owns it instead of transferring bytes that are about to be refunded.
	// In particular, a damaged source ledger must not prevent an already
	// completed final row from being published.
	if it.resourceContext != context && !(it.sourceDone && !it.hasCandidate) {
		if err := it.rechargeRetainedRows(context); err != nil {
			return Value{}, false, err
		}
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	// A joined candidate no longer needs its comparison keys. If the prior
	// refund failed, retry it before advancing the source or preparing keys for
	// the next candidate; otherwise stale keys could be compared with a new row.
	if !it.hasCandidate && it.candidateKeysReady {
		if err := it.releaseCandidateKeyReservation(); err != nil {
			return Value{}, false, err
		}
	}
	if it.done {
		// The final group may already have triggered one Next-owned Close
		// immediately before it was published. The following Next is only the
		// EOF notification boundary; repeating Close here would consume the
		// caller's first explicit retry in the same demand.
		if it.closeAttemptedFromNext {
			diagnostic := joinTableIteratorCloseErrors(
				it.terminalReservationErr,
				it.closeErr,
				it.pendingChildErr,
				it.reservationReleaseErr,
			)
			pending, stateErr := tableIteratorCleanupPendingSafely(it)
			if pending || stateErr != nil {
				diagnostic = errors.Join(diagnostic, stateErr)
				if diagnostic == nil {
					diagnostic = ErrTableRetainedResourceCleanup
				}
				return Value{}, false, joinCleanupOnlyError{err: diagnostic}
			}
			return Value{}, false, diagnostic
		}
		it.closeCallFromNext = true
		closeErr := it.Close()
		if closeErr != nil {
			it.closeAttemptedFromNext = true
			return Value{}, false, closeErr
		}
		it.closeAttemptedFromNext = true
		return Value{}, false, nil
	}

	if !it.active {
		if err := it.pullCandidate(context); err != nil {
			return Value{}, false, err
		}
		if !it.hasCandidate {
			it.done = true
			it.closeCallFromNext = true
			closeErr := it.Close()
			if closeErr != nil {
				it.closeAttemptedFromNext = true
				return Value{}, false, closeErr
			}
			it.closeAttemptedFromNext = true
			return Value{}, false, nil
		}
		if err := it.activateCandidate(context); err != nil {
			return Value{}, false, err
		}
	}

	// Continue consuming the current contiguous run. Candidate state survives
	// errors from lazy key extraction, equality evaluation, and resource limits.
	for !it.sourceDone && !it.groupBoundary {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if err := it.pullCandidate(context); err != nil {
			return Value{}, false, err
		}
		if !it.hasCandidate {
			break
		}
		if err := it.prepareCandidateKeys(context); err != nil {
			return Value{}, false, err
		}
		matched := true
		for it.candidateCompareIndex < len(it.activeKeys) {
			index := it.candidateCompareIndex
			if it.candidateEquality == nil {
				it.candidateEquality = newValueEqualityState(it.activeKeys[index], it.candidateKeys[index])
			}
			equal, err := it.candidateEquality.Next(context)
			if err != nil {
				// Preserve the nested comparison stack, table iterators, and
				// retained-byte reservation across transient context failures.
				// Re-running a one-shot equality helper here could reopen lazy
				// values and repeat side effects after the outer row checkpoint.
				return Value{}, false, err
			}
			// Next may complete the comparison immediately before the host
			// context is canceled. Keep the completed state until this boundary
			// check passes so retry consumes its cached result instead of
			// reopening nested lazy iterators.
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			it.candidateEquality = nil
			it.candidateCompareIndex++
			if !equal {
				matched = false
				break
			}
		}
		if !matched {
			if err := it.chargeCandidate(context); err != nil {
				return Value{}, false, err
			}
			it.groupBoundary = true
			break
		}
		if err := it.chargeCandidate(context); err != nil {
			return Value{}, false, err
		}
		it.activeRows = append(it.activeRows, it.candidate)
		if it.stats != nil {
			it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{GroupRows: 1})
		}
		it.candidate = Value{}
		it.hasCandidate = false
		it.candidateCharged = false
		// This candidate joined the current group; its key vector was only
		// needed for comparison and can now be refunded.
		if err := it.releaseCandidateKeyReservation(); err != nil {
			return Value{}, false, err
		}
	}

	if err := it.prepareGroupResult(context); err != nil {
		return Value{}, false, err
	}
	// Table.Iterate wraps this streaming iterator in validatingTableIterator,
	// which owns the public output-row budget charge. Charging here as well
	// double-counts every published group and makes a retry fail even when its
	// new context has sufficient budget.
	result := it.completedResult
	completedAggregationIndex := it.aggregationIndex
	it.completedAggregationIndex = completedAggregationIndex
	it.groupIndex++
	if it.stats != nil {
		it.stats.addOperatorAtNode("Group", it.nodeID, TableOperatorStats{Groups: 1, RowsOut: 1})
	}
	it.clearActiveGroup()
	if it.sourceDone && !it.hasCandidate {
		it.done = true
		// EOF is already known: release the source before returning the final
		// group. A close failure is reported on the following Next/Close so the
		// successfully computed final row is not lost. Close tears down the
		// active aggregation workspace, but the completed cursor remains the
		// published checkpoint until another group is activated.
		it.closeCallFromNext = true
		_ = it.Close()
		it.closeAttemptedFromNext = true
	}
	it.aggregationIndex = completedAggregationIndex
	return result, true, nil
}

// recoveredReservationReleaseDiagnostic identifies a reservation failure
// that has been repaired but remains useful to parent owners reconciling
// cached Close history after detaching this child. The marker is never part
// of a direct Close result: current cleanup results and historical parent
// reconciliation diagnostics have separate ownership channels.
var errLocalGroupReservationReleaseRecovered = fmt.Errorf(
	"%w: %w",
	ErrTableRetainedResourceCleanup,
	errors.New("prior group retained reservation release recovered"),
)

func (it *localGroupStreamingIterator) recoveredReservationReleaseDiagnostic() error {
	if it.retainedReservation != nil || it.reservationReleaseHistoryErr == nil {
		return nil
	}
	// Use one stable error value so every parent observes the exact same
	// recovery cause. The private cause keeps it distinct from unrelated
	// diagnostics that share the public retained-resource classification.
	return errLocalGroupReservationReleaseRecovered
}

// tableIteratorRecoveredCloseDiagnostic remains the general diagnostic
// accessor used by LocalGroup lifecycle assertions. Parent close helpers use
// the narrower reservation-specific hook below so completed Equality
// diagnostics are never mistaken for recovered reservation failures.
func (it *localGroupStreamingIterator) tableIteratorRecoveredCloseDiagnostic() error {
	// An independently recovered refund remains directly inspectable. An
	// Equality-only retry is different: its refund was unrelated to source
	// cleanup and must not become generic LocalGroup close history.
	if it.reservationEqualityOnlyRecovery && !it.reservationRecoveryDiagnosticRequired {
		return nil
	}
	return it.recoveredReservationReleaseDiagnostic()
}

func (it *localGroupStreamingIterator) tableIteratorRecoveredReservationCloseDiagnostic() error {
	if it.retainedReservation != nil || !it.reservationReleaseEverFailed {
		return nil
	}
	// Parent owners may have cached either the original failed refund attempt
	// or the stable recovery marker returned by a later Close retry. Exclude
	// both reservation-only diagnostics when this Group is detached, while
	// leaving independent completed child/Equality diagnostics untouched.
	return errors.Join(it.reservationReleaseHistoryErr, it.recoveredReservationReleaseDiagnostic())
}

func (it *localGroupStreamingIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || it.candidateSourceRowPendingRelease || it.retainedReservation != nil || (it.candidateEquality != nil && it.candidateEquality.hasPendingCleanup())
}

func (it *localGroupStreamingIterator) Close() error {
	// A failed group-completion refund was already published by Next. If this
	// Close retries that same token, its recovery is not a new direct-Close
	// failure even when the source owner also detaches during this boundary.
	groupCompletionRefundAtCloseStart := it.terminalReservationErrFromGroupCompletion
	wasCloseCallFromNext := it.closeCallFromNext
	wasNextClose := it.closeAttemptedFromNext
	it.reservationReleaseWasCloseCallFromNext = wasCloseCallFromNext
	it.reservationReleaseWasNextClose = wasNextClose
	// A nested validator can perform the first Close while its own Next is
	// unwinding, before LocalGroup itself has reached its Close boundary. If
	// that descendant still owns cleanup, this LocalGroup Close must publish
	// the handoff rather than clearing its marker and retrying the leaf in the
	// same caller boundary.
	preserveDescendantNextClose := false
	// Keep the first cleanup-state probe failure as part of this Close
	// boundary. The probe is allowed to recover on a subsequent inspection,
	// but that must not erase the diagnostic that caused us to preserve the
	// descendant's retry handoff in the first place.
	var descendantCleanupStateErr error
	var descendantCleanupPending bool
	// If LocalGroup itself already attempted Close from Next, the next
	// caller-issued Close is unconditionally a fresh retry boundary for its
	// retained child chain. Descendant markers must not turn that retry into
	// another deferred handoff.
	// A probe panic from the preceding Close is already a conservative
	// pending-state observation. Re-probing at the start of the next explicit
	// retry would consume the one-shot callback before the descendant's Close
	// gets its own post-Close ownership check, producing two probes for one
	// retry boundary. Let the retry proceed directly; its Close path will
	// establish the new ownership state.
	priorCleanupProbePanicked := errors.Is(it.pendingChildErr, errTableIteratorCleanupStateProbePanicked) ||
		errors.Is(it.pendingCloseHandoffErr, errTableIteratorCleanupStateProbePanicked) ||
		errors.Is(tableIteratorPendingCloseAttemptDiagnostic(it.inner), errTableIteratorCleanupStateProbePanicked)
	descendantCloseAttempted := hasTableIteratorCloseAttempted(it.inner)
	// A validating child sets closed before entering Close from its terminal
	// Next unwind. During that first leaf Close callback, its Next-owned marker
	// is not published yet, so the marker-only traversal above is still false.
	// Treat a validating descendant as an attempted boundary only when it
	// actually closed during its own terminal Next unwind. An explicit parent
	// Close also sets closed before entering the child, but that is a completed
	// caller attempt, not a reason to publish another handoff on the next Close.
	// The source validator can be hidden behind deferred/fused adapters.
	// Resolve the nested validator through that transparent ownership chain:
	// when it has already entered Close during its own Next unwind, LocalGroup
	// must publish the retry handoff instead of invoking that validator again.
	if child := tableIteratorNestedValidatingChild(it.inner); child != nil && child.closed && child.closeAttemptedFromNext {
		descendantCloseAttempted = true
		// A closed validator that still retains its child has not completed
		// cleanup. During the first parent Close boundary, the retained
		// ownership pointer is authoritative even if the diagnostic probe
		// cannot observe the pending cause. Once this LocalGroup has already
		// published descendantNextCloseHandoffPublished, however, the caller
		// is now issuing that explicit retry: do not publish the same handoff
		// again or the retained validator can never be reached.
		if child.inner != nil && !it.descendantNextCloseHandoffPublished {
			// The child may have closed itself while Group.Next was pulling a
			// candidate. Group's own terminal-error Close is still part of that
			// same Next unwind (wasCloseCallFromNext), not a fresh retry. Retain
			// the already-closed validator and publish its cleanup handoff so
			// the caller's first explicit Close can perform the retry.
			descendantCleanupPending = true
			preserveDescendantNextClose = true
		}
	}
	if !it.descendantNextCloseHandoffPublished && !wasCloseCallFromNext && !wasNextClose &&
		!priorCleanupProbePanicked && it.inner != nil && descendantCloseAttempted {
		pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
		descendantCleanupPending = descendantCleanupPending || pending
		descendantCleanupStateErr = stateErr
		// A failed Next-owned Close is itself authoritative retry provenance.
		// Some validating children retain the concrete attempt diagnostic even
		// when their cleanup-state probe cannot observe the leaf's pending
		// state. Do not clear that handoff and re-enter Close in this same
		// parent boundary; the next explicit Close owns the retry.
		attemptDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
		pendingCloseDiagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
		descendantCleanupPending = descendantCleanupPending ||
			attemptDiagnostic != nil || pendingCloseDiagnostic != nil
		preserveDescendantNextClose = preserveDescendantNextClose || pending || stateErr != nil ||
			attemptDiagnostic != nil || pendingCloseDiagnostic != nil
	}
	it.closeCallFromNext = false
	it.closeAttemptedFromNext = false
	// A Next-triggered child Close is already the first cleanup attempt.
	// The first caller-issued Close is the retry boundary, so clear descendant
	// provenance before traversing the retained source owner below, unless a
	// nested owner has already published that same one-shot handoff.
	if !wasCloseCallFromNext && !preserveDescendantNextClose && it.inner != nil {
		// The first caller-issued Close after a Next-triggered attempt is a
		// real retry boundary when that attempt published a pending diagnostic.
		// This remains true when LocalGroup itself owns the Next-close marker:
		// that marker describes the already-attempted parent boundary, not a
		// reason to preserve stale descendant markers. Clear the complete chain
		// so this explicit retry reaches the retained source.
		clearTableIteratorCloseAttemptedFromNext(it.inner)
	}
	firstAttempt := !it.closed
	// Remember whether this retry begins with a previously classified
	// source-coupled refund and an attached source owner. If this attempt
	// repairs the refund, report that history once even if source cleanup
	// also completes below; later idempotent Close calls must not replay it.
	sourceWasAttachedAtCloseStart := it.inner != nil
	sourceRefundHistoryAtCloseStart := it.reservationSourceCloseHistoryRequired
	// A closed Next call publishes the refund history to the caller. Preserve
	// that diagnostic for the subsequent explicit Close retry even if this
	// retry also finishes and detaches the child owner.
	closedNextWasObservedAtCloseStart := it.closedNextObserved
	// Keep source-coupled refund history eligible for the retry that actually
	// repairs the reservation, whether or not the caller separately observed
	// closed Next between the failed and successful Close attempts. The history
	// is emitted only on the successful recovery boundary, never on later retries.
	reservationRecoveredThisAttempt := false
	// A completed nested Equality diagnostic is durable independently of
	// retryable sibling cleanup. Determine whether one exists after invoking
	// Equality Close below, because that attempt itself may complete an owner
	// while publishing its diagnostic.
	it.closed = true
	// If the caller abandons a failed handoff by closing before Next can retry
	// it, retain that diagnostic as completed cleanup history. A later
	// successful Next handoff clears pendingTransferErr before reaching here.
	if it.pendingTransferErr != nil {
		it.closeErr = appendTableIteratorCloseError(it.closeErr, it.pendingTransferErr)
		it.pendingTransferErr = nil
	}
	// A prior local refund or nested Close may have failed. Keep both
	// ownership handles reachable so repeated Close can retry the complete
	// cleanup chain without invoking an already-closed source twice. A child
	// that proves cleanup complete contributes a stable diagnostic; a child
	// that still owns resources contributes only this attempt's error and stays
	// attached until a later Close successfully finishes cleanup.
	var equalityCleanupErr error
	var childCleanupErr error
	// Preserve a probe panic observed while deciding whether to retain the
	// descendant handoff, even if a later probe in this same Close succeeds.
	childCleanupErr = appendTableIteratorCloseError(childCleanupErr, descendantCleanupStateErr)
	var completedPriorChildRetryDiagnostic error
	priorPendingChildErr := it.pendingChildErr
	priorPublishedHandoffErr := it.pendingCloseHandoffErr
	priorPendingAttemptDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
	priorCompletedChildDiagnostic := tableIteratorCompletedCloseDiagnostic(it.inner)
	// A composed child can temporarily expose the same failed Close attempt
	// through both its completed-diagnostic snapshot and its live pending-
	// attempt channel. The pending channel is authoritative while ownership is
	// retained: subtract that exact attempt before promoting the snapshot to
	// LocalGroup's durable completed history. Otherwise a successful later
	// Close retry still replays the first transient source-Close failure.
	priorCompletedChildDiagnostic = removeTableIteratorRetryAttemptCause(
		priorCompletedChildDiagnostic, priorPendingAttemptDiagnostic,
	)
	// Cleanup-state probe panics describe this retry boundary, not a completed
	// descendant Close. Keeping one in the completed snapshot makes the final
	// pending-attempt exclusion remove the very probe error that Close must
	// publish to its caller.
	priorCompletedChildDiagnostic = removeTableIteratorCleanupStateProbeError(
		priorCompletedChildDiagnostic,
	)
	// A child may expose its already-published Next operation failure through
	// the completed-diagnostic accessor when a composed iterator cached a
	// joined Next+Close result during terminal cleanup. That operation cause
	// is not Close history: LocalGroup's terminal channel already preserves it
	// for Next/parent terminal inspection. Retain only the independent Close
	// remainder before promoting the snapshot to durable completed history.
	priorCompletedChildDiagnostic = removeTableIteratorCloseCause(
		priorCompletedChildDiagnostic, tableIteratorStableTerminalError(it.inner),
	)
	// Completed descendant Close history is independent of the retryable
	// reservation handoff. Snapshot it before any child retry can detach or
	// normalize its diagnostic channels; retain it on LocalGroup itself so a
	// successful refund retry cannot make the original leaf Close error vanish.
	it.completedChildCloseErr = appendTableIteratorCloseError(
		it.completedChildCloseErr, priorCompletedChildDiagnostic,
	)
	completedPriorChildRetryDiagnostic = priorCompletedChildDiagnostic
	childOwnsRetryHistoryAtClose := false
	switch it.inner.(type) {
	case *groupLazyIterator, *validatingTableIterator:
		childOwnsRetryHistoryAtClose = true
	}
	if it.candidateEquality != nil {
		equalityCleanupErr = it.candidateEquality.Close()
		// Preserve completed Equality diagnostics independently from a sibling
		// cursor's retryable cleanup handoff. The latter is attempt-local and
		// may be retired when the sibling succeeds on a later Close.
		it.completedEqualityCloseErr = appendTableIteratorCloseError(
			it.completedEqualityCloseErr, it.candidateEquality.cleanupErr,
		)
		it.completedEqualityCloseErr = appendTableIteratorCloseError(
			it.completedEqualityCloseErr, it.candidateEquality.terminalErr,
		)
		if !it.candidateEquality.hasPendingCleanup() {
			// Completed nested iterator diagnostics survive alongside sibling
			// retryable cleanup. Close() returns only the current attempt error,
			// while cleanupErr/terminalErr retain already-completed failures.
			completedEqualityErr := errors.Join(equalityCleanupErr, it.candidateEquality.cleanupErr, it.candidateEquality.terminalErr)
			it.candidateEquality = nil
			if completedEqualityErr != nil {
				it.completedEqualityCloseDiagnostic = true
				it.completedEqualityCloseErr = appendTableIteratorCloseError(
					it.completedEqualityCloseErr, completedEqualityErr,
				)
			}
			it.closeErr = appendTableIteratorCloseError(it.closeErr, completedEqualityErr)
			equalityCleanupErr = nil
		} else {
			// Still pending: this failure belongs to this attempt only.
			childCleanupErr = errors.Join(childCleanupErr, equalityCleanupErr)
			equalityCleanupErr = nil
		}
	}
	// Fold the independently retained completed Equality history into the
	// durable LocalGroup close channel on every attempt. Keeping it only in the
	// side field made direct Close retries depend on the caller observing the
	// first handoff, while parent wrappers inspect closeErr as completed state.
	it.closeErr = appendTableIteratorCloseError(it.closeErr, it.completedEqualityCloseErr)
	if firstAttempt {
		it.candidate = Value{}
		it.hasCandidate = false
		it.candidateCharged = false
		// Keep candidateSourceRowPendingRelease until the upstream published
		// row reservation has actually been returned below. Clearing this
		// checkpoint here would orphan the child's reservation on Close.
		it.candidateKeys = nil
		it.candidateKeyBytes = 0
		it.candidateKeyIndex = 0
		it.candidateKeyValueReady = false
		it.candidateKeysReady = false
		it.candidateCompareIndex = 0
		it.active = false
		it.activeKeys = nil
		it.activeKeyBytes = 0
		it.activeRows = nil
		it.groupBoundary = false
		it.aggregationSubtable = nil
		it.aggregationFields = nil
		// Explicit Close abandons an unfinished iterator checkpoint and must
		// release its cursor state. Automatic EOF Close preserves the published
		// final-group cursor so the completed result remains observable.
		if !it.done {
			it.aggregationIndex = 0
			it.completedAggregationIndex = 0
		}
		it.pendingAggregationValue = Value{}
		it.hasPendingAggregationValue = false
		it.completedResult = Value{}
		it.resultReady = false
		it.resourceContext = nil
		it.inputColumns = nil
		it.keys = nil
		it.aggregations = nil
		it.stats = nil
		it.nodeID = ""
	}
	// Do not release the candidate's published source row separately here.
	// The child Close owns that row reservation and also releases its local
	// schema/index reservations. Calling releaseOwnedTableIteratorRow first
	// duplicates the same refund attempt immediately before child Close; a
	// failed first attempt then produces duplicate errors and can obscure the
	// child's terminal Close diagnostic. Keep the checkpoint while the child
	// remains attached, and clear it only when child cleanup is complete.
	var reservationCleanupErr error
	// clearActiveGroup may already have attempted the final-group refund in
	// this same Next call. Do not immediately retry that failed token from the
	// Next-owned Close boundary; publish the failure and leave the token for
	// the caller's next explicit Close attempt.
	if it.retainedReservation != nil && !(wasCloseCallFromNext && it.terminalReservationErrFromGroupCompletion) {
		if err := it.retainedReservation.Release(); err == nil {
			reservationRecoveredThisAttempt = true
			// A refund failure recorded while publishing a completed group is
			// durable history for parent-cache reconciliation even when this
			// retry repairs the token. Source-coupled failures are classified
			// separately after the source Close attempt below; other recovered
			// refund history remains parent-only.
			if it.terminalReservationErrFromGroupCompletion {
				// Next already published the failed refund. Move that cause into
				// the recovered-history channel before clearing the retryable
				// terminal field. The publication-boundary flag below determines
				// whether closed Next retains this history; parent owners can always
				// reconcile it through the recovered-history channel.
				it.reservationReleaseEverFailed = true
				// This completed-group failure was already surfaced by Next.
				// Keep it available to parent cache reconciliation without
				// arming the direct-Close replay used by independent refunds.
				it.reservationReleaseHistoryErr = joinTableIteratorCloseErrors(
					it.reservationReleaseHistoryErr, it.terminalReservationErr,
				)
			}
			// A successful Release resolves the reservation failure regardless
			// of whether it originated in Next or explicit Close. Preserve only
			// the separate historical marker above for parent reconciliation.
			it.terminalReservationErr = nil
			// An Equality-only retry keeps an unrelated Group refund failure in
			// the parent-reconciliation channel, not in LocalGroup's durable
			// child-close history. Once the token is actually released, remove
			// that attempt from closeErr so a later idempotent Close cannot replay
			// the stale refund error as if cleanup were still failing.
			if it.reservationEqualityOnlyRecovery {
				// This token's failed refund overlapped only Equality's
				// independent retry owner. Once the token is released, its
				// history remains available to parent reconciliation, but it
				// must not survive in any direct-Close recovery classification.
				it.closeErr = removeTableIteratorCloseCause(it.closeErr, it.reservationReleaseHistoryErr)
				it.reservationRecoveryDiagnosticRequired = false
				it.reservationSourceCloseHistoryRequired = false
				it.reservationDirectCloseHistoryRequired = false
			}
			it.retainedReservation = nil
			// The completed-group provenance applies only while its refund is
			// still pending. Once Release succeeds, closed Next must stop
			// replaying that attempt-local failure; the durable history remains
			// available to parent owners through the recovery diagnostic hook.
			it.terminalReservationErrFromGroupCompletion = false
			it.terminalReservationErrFromFinalGroupCompletion = false
			// Direct Close replay is decided separately from the source-coupled
			// history flag after the source cleanup attempt.
			it.reservationReleaseErr = nil
		} else {
			// A retained reservation remains owned and retryable after a failed
			// release. Preserve the first cleanup diagnostic for closed-Next
			// reporting while ownership remains pending and for parent-cache
			// reconciliation after a later Close retry returns the token.
			reservationCleanupErr = fmt.Errorf("%w: group retained reservation release: %w", ErrTableRetainedResourceCleanup, err)
			// Keep the diagnostic for direct Close/closed-Next callers, but
			// distinguish it from completed child diagnostics. A parent may
			// suppress this recovered reservation error once this iterator
			// proves that all cleanup ownership has been released.
			it.reservationReleaseEverFailed = true
			// Preserve the refund failure for parent-cache reconciliation.
			// Whether it belongs to direct-Close source history is decided only
			// after the source cleanup attempt below establishes that ownership
			// actually remains pending.
			it.reservationReleaseHistoryErr = appendTableIteratorCloseError(it.reservationReleaseHistoryErr, reservationCleanupErr)
		}
	}
	// A child that still owns cleanup keeps its failure attempt-local so a
	// later retry can succeed; a completed cleanup diagnostic is permanent.
	if it.inner != nil {
		// LocalGroup owns the retained source directly. Its first caller-issued
		// Close after a Next-owned failure is the retry attempt itself; do not
		// spend that boundary merely publishing a second synthetic handoff.
		// Outer wrappers preserve their own handoff state independently.
		if (wasCloseCallFromNext || preserveDescendantNextClose) && descendantCloseAttempted {
			// A descendant may have closed itself while this Next was reaching
			// EOF or propagating a source error. Do not consume the caller's
			// first explicit-Close deferral boundary from inside that same Next
			// or while the parent is publishing the descendant's handoff.
			// Preserve the descendant's EOF cleanup diagnostic and leave its
			// ownership attached for the explicit Close sequence.
			pending, stateErr := descendantCleanupPending, descendantCleanupStateErr
			// When the entry probe already established the descendant state,
			// reuse that snapshot for this Close boundary. A cleanup-state
			// callback may be stateful or panic once; invoking it again here
			// duplicates user code and can consume the diagnostic before the
			// retry owner publishes it.
			if wasCloseCallFromNext {
				// The descendant's Next-owned Close may already have run its
				// post-Close cleanup-state probe. If that probe panicked, the
				// attempt diagnostic is the authoritative conservative
				// pending observation for this same Close boundary. Reuse it
				// instead of invoking a stateful callback a second time.
				priorAttempt := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
				if errors.Is(priorAttempt, errTableIteratorCleanupStateProbePanicked) {
					pending = true
					stateErr = errTableIteratorCleanupStateProbePanicked
				} else {
					pending, stateErr = tableIteratorCleanupPendingSafely(it.inner)
					// The state probe can be false for a leaf that has no
					// cleanup-pending hook even though its Next-owned Close
					// returned an error retained by the validating wrapper.
					// That concrete attempt must still be retried on a later
					// caller boundary, not from this Next unwind.
					// The validator may retain a failed child Close in its
					// pending diagnostic channel without publishing the separate
					// attempt-only marker. During this Next-owned unwind that
					// diagnostic is still authoritative retry provenance; probing
					// only cleanup state or the attempt channel would let LocalGroup
					// invoke the same child Close a second time.
					pending = pending || priorAttempt != nil ||
						tableIteratorPendingCloseDiagnostic(it.inner) != nil
				}
			}
			if errors.Is(stateErr, errTableIteratorCleanupStateProbePanicked) {
				descendantCleanupStateErr = appendTableIteratorCloseError(descendantCleanupStateErr, stateErr)
			}
			if pending {
				// The descendant already spent its Next-triggered Close attempt.
				// Preserve its concrete attempt-local diagnostic as well as the
				// synthetic ownership marker: the state probe is only a boolean
				// and cannot recover the source Close error on its own.
				childDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.inner)
				// Completed child Close history is durable independently of this
				// pending ownership handoff. Cache it separately so a later retry
				// can clear the attempt without replaying transient leaf failures.
				// Only history completed before this Close attempt is durable.
				// Some wrappers update their completed channel while a Close is
				// still pending; reading it after the callback would promote this
				// attempt's transient failure into permanent parent history.
				// Read the completed channel after Close even when the child
				// remains pending: it may have completed the leaf Close while a
				// sibling reservation refund is still retryable. The accessor
				// excludes the child's live attempt channel; subtract the exact
				// pre-call attempt snapshot as an additional guard.
				completedChildDiagnostic := tableIteratorCompletedCloseDiagnostic(it.inner)
				completedChildDiagnostic = removeTableIteratorRetryAttemptCause(
					completedChildDiagnostic,
					priorPendingAttemptDiagnostic,
				)
				// The descendant may have attempted Close during the Next that
				// brought us here. Its attempt-only accessor is sampled above,
				// after that attempt, while priorPendingAttemptDiagnostic is only
				// the pre-Close snapshot. Exclude both: a composed validator can
				// temporarily mirror the just-failed attempt into its completed
				// cache even though cleanupPending still proves ownership remains.
				completedChildDiagnostic = removeTableIteratorRetryAttemptCause(
					completedChildDiagnostic,
					childDiagnostic,
				)
				completedChildDiagnostic = removeTableIteratorCleanupStateProbeError(completedChildDiagnostic)
				it.completedChildCloseErr = appendTableIteratorCloseError(it.completedChildCloseErr, completedChildDiagnostic)
				it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildDiagnostic)
				// A cleanup-state probe panic makes this entire boundary
				// retryable, even when a composed child cached a Close diagnostic
				// as completed during the just-finished Next-owned attempt. Capture
				// only the completed-history delta created since Close entry so
				// the next explicit retry can retire that attempt without erasing
				// diagnostics that were already durable beforehand.
				completedDuringAttempt := error(nil)
				if stateErr != nil {
					completedDuringAttempt = tableIteratorCompletedCloseDiagnostic(it.inner)
					completedDuringAttempt = removeTableIteratorRetryAttemptCause(
						completedDuringAttempt, priorCompletedChildDiagnostic,
					)
					completedDuringAttempt = removeTableIteratorCleanupStateProbeError(completedDuringAttempt)
				}
				childCleanupErr = appendTableIteratorCloseError(childCleanupErr, it.pendingChildErr)
				childCleanupErr = appendTableIteratorCloseError(childCleanupErr, childDiagnostic)
				childCleanupErr = appendTableIteratorCloseError(childCleanupErr, completedDuringAttempt)
				childCleanupErr = appendTableIteratorCloseError(childCleanupErr, descendantCleanupStateErr)
				childCleanupErr = appendTableIteratorCloseError(childCleanupErr, stateErr)
				childCleanupErr = appendTableIteratorCloseError(childCleanupErr, tableIteratorDeferredCleanupError{})
				if preserveDescendantNextClose {
					it.descendantNextCloseHandoffPublished = true
				}
			} else {
				// The descendant completed its Next-owned Close after an earlier
				// retryable handoff. Its pending diagnostic can still contain the
				// previous attempt's failure (including a transient cleanup-state
				// probe panic); remove that exact handoff before preserving any
				// diagnostic produced by the completing attempt.
				childDiagnostic := tableIteratorPendingCloseDiagnostic(it.inner)
				childDiagnostic = removeTableIteratorRetryAttemptCause(childDiagnostic, priorPendingAttemptDiagnostic)
				childDiagnostic = removeTableIteratorCleanupStateProbeError(childDiagnostic)
				it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingAttemptDiagnostic)
				it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
				// The Next-owned attempt may already have been copied into the
				// LocalGroup completed-child cache while the descendant still
				// retained ownership. Once this retry proves cleanup complete,
				// retire that exact attempt from the durable cache as well; keep
				// the independent stable operation/Close causes.
				it.completedChildCloseErr = removeTableIteratorRetryAttemptCause(
					it.completedChildCloseErr, priorPendingAttemptDiagnostic,
				)
				it.completedChildCloseErr = removeTableIteratorCleanupStateProbeError(
					it.completedChildCloseErr,
				)
				it.closeErr = appendTableIteratorCloseError(it.closeErr, childDiagnostic)
				it.closeErr = appendTableIteratorCloseError(it.closeErr, removeTableIteratorCloseCause(it.terminalErr, tableIteratorStableTerminalError(it.inner)))
				it.inner = nil
				it.descendantNextCloseHandoffPublished = false
				it.candidateSourceRowPendingRelease = false
			}
		} else {
			// Capture the stable read/operation cause before Close can detach
			// the child. A child's Close result may itself be a joined
			// Next+Close diagnostic; strip only the stable Next cause from
			// that result, never the other way around. In particular, an EOF
			// CloseError can be the LocalGroup terminalErr while still being
			// an independent cleanup diagnostic that outer owners must retain.
			stableChildTerminalErr := tableIteratorStableTerminalError(it.inner)
			// Direct leaves do not expose the optional stable-terminal channel.
			// When their Close result repeats the exact non-cleanup Next error,
			// subtract that known operation cause from the Close attempt without
			// promoting it into completed Close history. Cleanup-only EOF markers
			// are excluded: their cause is itself the permanent Close diagnostic.
			operationCauseForClose := stableChildTerminalErr
			if operationCauseForClose == nil && it.terminalErr != nil {
				var cleanupOnly joinCleanupOnlyError
				if !errors.As(it.terminalErr, &cleanupOnly) {
					operationCauseForClose = it.terminalErr
				}
			}
			childCloseErr := invokeTableIteratorClose(it.inner)
			pending, stateErr := retainTableIteratorAfterCloseFailure(it.inner, childCloseErr)
			if childCloseErr == nil && !pending && stateErr == nil {
				// Reconcile only the previous attempt snapshot for composed
				// children. Their durable Close history remains queryable after
				// the retry and must be copied before detaching the owner.
				// A direct leaf has no diagnostic owner to reconcile, so its
				// prior failed Close result is the whole attempt snapshot.
				completedChildDiagnostic := error(nil)
				if tableIteratorHasComposedCloseDiagnostics(it.inner) {
					// Completed history is queried from the child directly;
					// the prior handoff is intentionally not replayed here.
					// LocalGroup may have cached the failed Next-owned attempt
					// in its completed channel while the child was still pending.
					// Retire that exact attempt now that this Close proves the
					// descendant has relinquished ownership.
					it.completedChildCloseErr = removeTableIteratorRetryAttemptCause(
						it.completedChildCloseErr, priorPendingAttemptDiagnostic,
					)
					it.completedChildCloseErr = removeTableIteratorCleanupStateProbeError(
						it.completedChildCloseErr,
					)
					completedChildDiagnostic = tableIteratorCompletedCloseDiagnostic(it.inner)
					// A composed child may temporarily mirror the failed Close
					// attempt into its completed channel while retaining ownership.
					// Once this retry proves cleanup complete, remove only that
					// pre-retry attempt before promoting the child's history.
					completedChildDiagnostic = removeTableIteratorRetryAttemptCause(
						completedChildDiagnostic, priorPendingAttemptDiagnostic,
					)
					completedChildDiagnostic = removeTableIteratorCleanupStateProbeError(
						completedChildDiagnostic,
					)
					// A retry may detach the only wrapper that exposes the
					// completed diagnostic. Preserve the pre-retry snapshot too:
					// it was captured before this Close mutates or detaches the
					// child, and represents completed history rather than the
					// retryable refund attempt.
					// This accessor is specifically the completed-history
					// channel, not the pending handoff. Do not subtract the
					// pending attempt snapshot here: a mixed handoff can share
					// the same leaf cause with the durable completed channel,
					// and removing it would erase the stable source Close error.
					completedChildDiagnostic = appendTableIteratorCloseError(
						completedChildDiagnostic,
						removeTableIteratorCleanupStateProbeError(priorCompletedChildDiagnostic),
					)
					// Keep the completed leaf channel independent from the
					// attempt cache below. The latter is reconciled against the
					// retry snapshot and can legitimately discard the same cause
					// when it was first published inside a mixed handoff.
					it.completedChildCloseErr = appendTableIteratorCloseError(
						it.completedChildCloseErr, completedChildDiagnostic,
					)
					// The child's completed-history snapshot was captured before
					// retry and already copied above after excluding its pending
					// attempt. Do not reconstruct completed history from the parent
					// handoff: transparent wrappers can leave a retryable cleanup
					// failure in that aggregate even when their attempt accessor has
					// normalized it away. Re-promoting that residual would make a
					// successful retry permanently report the old pending failure.

				}
				it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingAttemptDiagnostic)
				// Stable terminal operation errors remain in terminalErr and have
				// already crossed the Next boundary. Only completed child Close
				// history belongs in this cleanup channel.
				it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildDiagnostic)
				it.inner = nil
				it.descendantNextCloseHandoffPublished = false
				it.candidateSourceRowPendingRelease = false
			} else {
				cleanupAttemptErr := joinTableIteratorCloseErrors(
					removeTableIteratorCloseCause(childCloseErr, operationCauseForClose),
					removeTableIteratorCloseCause(stateErr, operationCauseForClose),
				)
				if pending || stateErr != nil {
					// A wrapper may return nil while retaining a descendant's
					// cleanup obligation. Keep that ownership and its concrete
					// nested cause for the next explicit Close boundary.
					if childCloseErr == nil {
						cleanupAttemptErr = errors.Join(
							cleanupAttemptErr,
							tableIteratorPendingCloseAttemptDiagnostic(it.inner),
							tableIteratorDeferredCleanupError{},
						)
					}
					// A still-pending Close failure belongs to this attempt only.
					// pendingChildErr is the retry handoff; copying the same
					// failure into closeErr would make a successful retry report
					// the stale error forever. Completed direct-leaf diagnostics
					// are retained in the ownership-complete branch below.
					// If cleanup-state inspection itself failed, a composed child
					// may already have moved this attempt's Close error into its
					// completed cache. Include only the new cache delta in the pending
					// handoff; otherwise the successful retry cannot identify that
					// diagnostic as belonging to the failed probe boundary.
					if tableIteratorHasComposedCloseDiagnostics(it.inner) {
						// A child can finish the source leaf Close successfully while
						// retaining a sibling reservation refund. That leaf diagnostic
						// is completed history, not part of the retryable refund attempt.
						completedDuringAttempt := tableIteratorCompletedCloseDiagnostic(it.inner)
						completedDuringAttempt = removeTableIteratorRetryAttemptCause(
							completedDuringAttempt, priorCompletedChildDiagnostic,
						)
						completedDuringAttempt = removeTableIteratorRetryAttemptCause(
							completedDuringAttempt, priorPendingAttemptDiagnostic,
						)
						completedDuringAttempt = removeTableIteratorCleanupStateProbeError(completedDuringAttempt)
						it.completedChildCloseErr = appendTableIteratorCloseError(it.completedChildCloseErr, completedDuringAttempt)
						it.closeErr = appendTableIteratorCloseError(it.closeErr, completedDuringAttempt)
						cleanupAttemptErr = appendTableIteratorCloseError(cleanupAttemptErr, completedDuringAttempt)
					}
					childCleanupErr = errors.Join(childCleanupErr, cleanupAttemptErr)
				} else {
					// Ownership is complete. The earlier pending diagnostic belongs
					// to a failed attempt and must not survive a successful retry
					// when the child is a composed retrying wrapper. A direct leaf
					// has no parent diagnostic cache to reconcile, so its concrete
					// attempt history remains durable. A completed child diagnostic
					// is retained even when Close also replays a terminal read cause.
					if priorPendingChildErr != nil {
						priorRetryDiagnostic := priorPendingChildErr
						if tableIteratorHasComposedCloseDiagnostics(it.inner) {
							// A composed child exposes completed diagnostics through
							// its completed-history channel, which was snapshotted
							// before this retry. The residual parent handoff is not
							// another completed channel: it can contain only a
							// retryable child-Close error when the child's own
							// attempt accessor has already normalized/detached that
							// error. Promoting that residual makes a successful retry
							// replay "cleanup remains pending" forever. Preserve the
							// independent completed leaf history from
							// priorCompletedChildDiagnostic above instead.
							priorRetryDiagnostic = nil
						}
						priorRetryDiagnostic = removeTableIteratorCloseCause(
							priorRetryDiagnostic, tableIteratorDeferredCleanupError{},
						)
						priorRetryDiagnostic = removeTableIteratorCleanupStateProbeError(
							priorRetryDiagnostic,
						)
						completedPriorChildRetryDiagnostic = appendTableIteratorCloseError(
							completedPriorChildRetryDiagnostic, priorRetryDiagnostic,
						)
					}
					priorDiagnostic := priorPendingChildErr
					// A composed child can return its previous retry diagnostic
					// again from Close even after detaching its leaf. That result
					// is not a new completed failure: it is the same attempt that
					// LocalGroup already published while ownership was pending.
					// Retire it before cleanupAttemptErr is copied into either
					// completedChildCloseErr or closeErr below.
					if tableIteratorHasComposedCloseDiagnostics(it.inner) {
						cleanupAttemptErr = removeTableIteratorRetryAttemptCause(
							cleanupAttemptErr, priorPendingAttemptDiagnostic,
						)
						cleanupAttemptErr = removeTableIteratorRetryAttemptCause(
							cleanupAttemptErr, priorPendingChildErr,
						)
					}
					completedAttemptErr := cleanupAttemptErr
					if tableIteratorHasComposedCloseDiagnostics(it.inner) {
						// Reconcile both the prior handoff cached by this
						// LocalGroup and the descendant-owned attempt snapshot.
						// The former also contains cleanup-state probe errors
						// generated at this boundary, which are absent from the
						// child's own snapshot.
						priorDiagnostic = joinTableIteratorCloseErrors(
							priorPendingChildErr, priorPendingAttemptDiagnostic,
						)
						// This LocalGroup may already have copied the prior pending
						// attempt into completedChildCloseErr when ownership remained
						// attached. Retire that exact attempt now that this retry
						// proves completion; preserve independent stable leaf causes.
						it.completedChildCloseErr = removeTableIteratorRetryAttemptCause(
							it.completedChildCloseErr, priorPendingAttemptDiagnostic,
						)
						it.completedChildCloseErr = removeTableIteratorCleanupStateProbeError(
							it.completedChildCloseErr,
						)
						// Ownership has completed, so copy only durable child Close
						// history. Pending diagnostics also contain transient probe
						// failures and must not be promoted to permanent history.
						completedChildDiagnostic := tableIteratorCompletedCloseDiagnostic(it.inner)
						// A composed descendant can expose a cached aggregate in
						// its completed channel while its child is still pending.
						// Exclude the exact retryable handoff before promoting that
						// channel into LocalGroup's durable Close history.
						// GroupLazy's completed channel explicitly reconciles a
						// failed first Close with an independently failing completing
						// retry. Its first failure is therefore durable history, not
						// merely the pending attempt snapshot observed by LocalGroup.
						switch it.inner.(type) {
						case *groupLazyIterator, *validatingTableIterator:
							// Both wrappers reconcile their completed diagnostic
							// channel against their own pending-attempt state. Applying
							// LocalGroup's broader pre-retry snapshot a second time can
							// erase a durable leaf Close cause that shared a handoff
							// with an independent reservation refund failure.
						default:
							completedChildDiagnostic = removeTableIteratorRetryAttemptCause(
								completedChildDiagnostic,
								priorPendingAttemptDiagnostic,
							)
						}
						// Do not subtract the parent's full handoff from the child's
						// completed channel. That aggregate can include a permanent
						// leaf Close cause alongside retryable refund/probe failures;
						// removing it wholesale erases the stable cause when the child
						// completes its retry. The child's own attempt snapshot above
						// is the narrow exclusion boundary.
						// Reconcile LocalGroup's cached Close result against only the
						// descendant's retryable attempt snapshot. The published handoff
						// can contain a completed leaf Close diagnostic alongside a
						// refundable reservation failure; never clear that aggregate
						// wholesale when the retry repairs the reservation.
						it.closeErr = removeTableIteratorRetryAttemptCause(
							it.closeErr,
							priorPendingAttemptDiagnostic,
						)
						// The LocalGroup also caches the handoff it published to
						// its parent. A nested validator can retain that diagnostic
						// in pendingChildErr without exposing it through the child's
						// attempt-only accessor. Once this retry has detached the
						// child, retire that exact retry snapshot from closeErr;
						// completed child history was captured before the retry and
						// is restored independently below.
						it.closeErr = removeTableIteratorRetryAttemptCause(
							it.closeErr,
							priorPendingChildErr,
						)
						// The exact prior handoff is the attempt result published
						// by this LocalGroup when the descendant first remained
						// pending. A composed descendant may have copied that result
						// into its completed channel, making its own attempt-only
						// snapshot insufficient to identify the stale handoff.
						// Probe panics are synthetic retry-boundary diagnostics,
						// never completed child Close history.
						completedChildDiagnostic = removeTableIteratorCleanupStateProbeError(completedChildDiagnostic)
						// Preserve completed history that predates this retry. The
						// full parent handoff can include the same permanent leaf
						// cause together with retryable refund/probe diagnostics.
						priorStableCompletedDiagnostic := removeTableIteratorRetryAttemptCause(
							priorCompletedChildDiagnostic, priorPendingAttemptDiagnostic,
						)
						priorStableCompletedDiagnostic = removeTableIteratorCleanupStateProbeError(
							priorStableCompletedDiagnostic,
						)
						completedChildDiagnostic = appendTableIteratorCloseError(
							completedChildDiagnostic, priorStableCompletedDiagnostic,
						)
						// This child has now reported cleanup complete. Its concrete
						// Close result is durable even when a transparent validating
						// wrapper has no completed-history cache for a direct leaf
						// Close failure. Merge it with the child's completed channel;
						// appendTableIteratorCloseError deduplicates already-known causes.
						completedChildDiagnostic = appendTableIteratorCloseError(
							completedChildDiagnostic, cleanupAttemptErr,
						)
						it.completedChildCloseErr = appendTableIteratorCloseError(
							it.completedChildCloseErr, completedChildDiagnostic,
						)
						// Probe panics are synthetic retry-boundary diagnostics, not
						// child Close history. They can be cached by an ancestor even
						// though the child itself completed successfully on retry.
						it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
						// GroupLazy owns its completed retry history. Preserve the
						// earlier concrete handoff at this parent boundary as well:
						// wrappers around GroupLazy may expose only the final child
						// error through their completed-diagnostic accessor.
						if _, childOwnsRetryHistory := it.inner.(*groupLazyIterator); childOwnsRetryHistory && childCloseErr != nil {
							earlier := removeTableIteratorCloseCause(priorPendingChildErr, tableIteratorDeferredCleanupError{})
							earlier = removeTableIteratorCloseCauseFromCleanupOnly(earlier, errTableIteratorCleanupStateProbePanicked)
							earlier = removeTableIteratorCloseCause(earlier, errTableIteratorCleanupStateProbePanicked)
							// GroupLazy owns its durable retry history. Exclude its
							// first concrete failure from the published handoff's
							// retirement set so the parent does not erase it.
							completedPriorChildRetryDiagnostic = appendTableIteratorCloseError(
								completedPriorChildRetryDiagnostic, earlier,
							)
							it.closeErr = appendTableIteratorCloseError(it.closeErr, earlier)
						}
						it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildDiagnostic)
					} else {
						// A direct leaf has no internal history cache. If the
						// completing retry also fails, retain both the earlier
						// published failure and this final diagnostic. A clean
						// retry resolves the earlier attempt without replaying it.
						if completedAttemptErr != nil {
							it.closeErr = appendTableIteratorCloseError(it.closeErr, priorDiagnostic)
						} else {
							it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorPendingAttemptDiagnostic)
						}
					}
					// The prior handoff describes an attempt that explicitly left
					// child cleanup pending. Once ownership completes, that attempt
					// is resolved even if the completing Close returns its own
					// durable diagnostic. Keep only the completing diagnostic;
					// completed composed-child history was captured separately above.
					completedAttemptErr = removeTableIteratorRetryAttemptCause(completedAttemptErr, priorPendingAttemptDiagnostic)
					if tableIteratorHasComposedCloseDiagnostics(it.inner) {
						completedAttemptErr = removeTableIteratorRetryAttemptCause(completedAttemptErr, priorPendingChildErr)
					}
					// Retire the Next-owned retry snapshot from the durable
					// completed-child cache as well as the returned attempt.
					// Keep the completing Close diagnostic and stable operation
					// cause, which are appended through their own channels.
					it.completedChildCloseErr = removeTableIteratorRetryAttemptCause(
						it.completedChildCloseErr, priorPendingAttemptDiagnostic,
					)
					it.completedChildCloseErr = removeTableIteratorCleanupStateProbeError(
						it.completedChildCloseErr,
					)
					it.closeErr = appendTableIteratorCloseError(it.closeErr, completedAttemptErr)
					it.inner = nil
					it.descendantNextCloseHandoffPublished = false
					it.candidateSourceRowPendingRelease = false
				}
			}
		}
	} else {
		it.candidateSourceRowPendingRelease = false
	}
	// A source handle present at the refund boundary is not enough to make
	// the refund source-coupled: its Close may have completed successfully in
	// this same attempt. Promote the history only when source ownership remains
	// attached after the source cleanup attempt. This applies equally when the
	// refund was first discovered by Next and when Close discovered it: once
	// both independent cleanup owners remain pending, the refund diagnostic
	// must remain visible across source retries.
	if reservationCleanupErr != nil && it.inner != nil && !groupCompletionRefundAtCloseStart {
		// A completed-group refund was already published by Next. Even if
		// its first explicit Close retry fails while the source is attached,
		// that failure remains parent-reconciliation history; it must not be
		// promoted to source-coupled direct-Close history. Source-coupled
		// classification is reserved for independent refunds discovered at
		// the Close boundary.
		it.reservationRecoveryDiagnosticRequired = true
		it.reservationSourceCloseHistoryRequired = true
	}
	// Classify an explicit-Close refund only after every independent child
	// owner has completed its attempt. The reservation is visited before the
	// source below, so deciding here would miss a completed child diagnostic
	// that is discovered later in this same Close call.
	if reservationCleanupErr != nil && !wasCloseCallFromNext &&
		!groupCompletionRefundAtCloseStart && !sourceWasAttachedAtCloseStart &&
		!it.reservationEqualityOnlyRecovery &&
		it.closeErr == nil && it.inner == nil && it.candidateEquality == nil &&
		!it.completedEqualityCloseDiagnostic {
		// A source attached at Close entry does not make the refund
		// source-coupled if its Close completed in this same boundary. Once
		// the source is detached, the still-pending standalone refund is an
		// independent direct-Close failure and must survive its later repair.
		it.reservationDirectCloseHistoryRequired = true
	}
	// Source-coupled refund history is a direct-Close diagnostic only while
	// the source still owns unfinished cleanup. Once this attempt detaches the
	// source, keep the durable history for parent cache reconciliation but do
	// not replay it on later idempotent Close calls.
	if it.inner == nil && !it.completedEqualityCloseDiagnostic {
		it.reservationSourceCloseHistoryRequired = false
		// A refund that failed in the same Close boundary as a source that
		// was successfully detached is not source-coupled history. Keep the
		// reservation's parent-reconciliation record (reservationReleaseHistoryErr
		// / reservationReleaseEverFailed), but do not leave the source-recovery
		// classification armed after its only source owner has completed.
		if sourceWasAttachedAtCloseStart && sourceRefundHistoryAtCloseStart &&
			!groupCompletionRefundAtCloseStart && !it.reservationDirectCloseHistoryRequired {
			// This recovery marker was armed only because a retained source
			// and the reservation were both pending. Once the source owner
			// detaches, keep the refund history for parent reconciliation but
			// stop replaying it as a direct Close failure. Do not gate this on
			// reservationRecoveryAtCloseStart: that flag is precisely the
			// source-coupled classification being retired here.
			it.reservationRecoveryDiagnosticRequired = false
		}
	}
	// A child Close can complete one descendant (and publish its durable
	// diagnostic) while another reservation owner remains pending. Keep the
	// completed cause in completedChildCloseErr/closeErr, but do not copy it
	// into the retry handoff: pending diagnostics describe only work that a
	// later Close must still retry.
	childCleanupErr = tableIteratorPendingAttemptExcludingDiagnostic(
		childCleanupErr, it.completedChildCloseErr,
	)
	// Probe panics are diagnostics of this Close boundary, not completed
	// descendant history. Re-append the captured probe after completed-history
	// subtraction so a coincident leaf Close error cannot mask it.
	childCleanupErr = appendTableIteratorCloseError(childCleanupErr, descendantCleanupStateErr)
	it.pendingChildErr = childCleanupErr
	if it.inner == nil {
		if priorPublishedHandoffErr != nil {
			// Keep a permanent exclusion snapshot so completed-diagnostic
			// queries do not replay this handoff after pending state is cleared.
			it.retiredCloseHandoffErr = appendTableIteratorCloseError(
				it.retiredCloseHandoffErr, priorPublishedHandoffErr,
			)
			// A published handoff can mix the retryable child-Close attempt
			// with independently completed leaf history. Reconcile the former
			// from the parent's durable cache now that the child has detached,
			// then restore the pre-retry completed snapshot below. This also
			// covers validating children whose own retry accessor has already
			// cleared its pending channel before LocalGroup observes detachment.
			retryablePublishedHandoff := removeTableIteratorRetryAttemptCause(
				priorPublishedHandoffErr, priorCompletedChildDiagnostic,
			)
			// For a direct child, a completing Close may return a second
			// independent diagnostic. completedPriorChildRetryDiagnostic is
			// the earlier concrete failure deliberately retained for that
			// case; exclude it from handoff retirement so reconciling the
			// retryable publication cannot erase the durable first failure.
			retryablePublishedHandoff = removeTableIteratorRetryAttemptCause(
				retryablePublishedHandoff, completedPriorChildRetryDiagnostic,
			)
			it.closeErr = removeTableIteratorRetryAttemptCause(
				it.closeErr, retryablePublishedHandoff,
			)
			it.completedChildCloseErr = removeTableIteratorRetryAttemptCause(
				it.completedChildCloseErr, retryablePublishedHandoff,
			)
			// Keep the existing child-owner reconciliation for attempt causes
			// not represented in the published parent handoff.
			if !childOwnsRetryHistoryAtClose {
				it.closeErr = removeTableIteratorRetryAttemptCause(
					it.closeErr, priorPendingAttemptDiagnostic,
				)
			}
			it.closeErr = removeTableIteratorCloseCause(
				it.closeErr, tableIteratorDeferredCleanupError{},
			)
			it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
		}
		it.pendingCloseHandoffErr = nil
		// Keep a completed retry's independent prior child cause outside the
		// attempt/handoff filters above. It is durable only when this retry also
		// reports a concrete diagnostic; a clean retry still retires the attempt.
		it.closeErr = appendTableIteratorCloseError(it.closeErr, completedPriorChildRetryDiagnostic)
		if priorPublishedHandoffErr != nil {
			// The completed-retry snapshot is appended after the first handoff
			// reconciliation above. A composed child can expose the failed
			// attempt through that accessor even after its live pending channel
			// has been normalized, so reconcile once more after every cache
			// append. Exclude the pre-retry completed snapshot first: an
			// independent leaf Close failure may be present in both channels.
			retryablePublishedHandoff := removeTableIteratorRetryAttemptCause(
				priorPublishedHandoffErr, priorCompletedChildDiagnostic,
			)
			retryablePublishedHandoff = removeTableIteratorRetryAttemptCause(
				retryablePublishedHandoff, completedPriorChildRetryDiagnostic,
			)
			it.closeErr = removeTableIteratorRetryAttemptCause(
				it.closeErr, retryablePublishedHandoff,
			)
			it.completedChildCloseErr = removeTableIteratorRetryAttemptCause(
				it.completedChildCloseErr, retryablePublishedHandoff,
			)
		}
	} else if childCleanupErr != nil {
		// Preserve the full handoff as published to parent wrappers. The
		// descendant's own attempt/completed accessors may not reconstruct
		// probe panics or retained-resource markers on a later retry.
		it.pendingCloseHandoffErr = childCleanupErr
	}
	// Equality cleanup is an independent retry owner. Preserve its narrower
	// reservation-recovery marker when it fails alongside a refund, but do not
	// promote an unrelated refund into generic history merely because source
	// cleanup is also pending. A previously published terminal reservation
	// failure is handled separately at the successful refund boundary above.
	if reservationCleanupErr != nil && !wasCloseCallFromNext &&
		(it.candidateEquality != nil || it.completedEqualityCloseDiagnostic) && it.inner == nil {
		// Without a retained source, this refund is coupled only to Equality's
		// independent retry owner. Keep its parent-cache marker narrow and do
		// not classify it as source-coupled reservation recovery.
		it.reservationEqualityOnlyRecovery = true
	}
	// Keep only the current refund attempt here. A successful retry must
	// clear the pending diagnostic while preserving completed child-close
	// diagnostics in closeErr.
	it.reservationReleaseErr = reservationCleanupErr
	// Keep terminalErr after cleanup succeeds: explicit Close reports only
	// cleanup diagnostics, but subsequent Next calls must still replay the
	// original terminal operation failure.
	// An explicit Close is a new cleanup attempt. Invalidate any closed-Next
	// snapshot produced by the previous attempt so Next observes the current
	// pending-refund state (or the stable historical diagnostics after repair).
	it.closedResultErr = nil
	// A recovered reservation failure is historical metadata for parent
	// cache reconciliation, never a failure of this direct Close attempt.
	// It can already have been captured inside a durable child/Equality
	// aggregate by an earlier handoff, so filter the exact recovered marker
	// from every return channel at this final ownership boundary. The remover
	// splits genuine errors.Join aggregates but preserves independent
	// contextual child diagnostics.
	recoveredReservationErr := it.recoveredReservationReleaseDiagnostic()
	var recoveredSourceReservationErr error
	if it.completedEqualityCloseDiagnostic && it.reservationSourceCloseHistoryRequired {
		// A completed Equality diagnostic is durable direct-Close history.
		// Keep its independently recovered source-coupled refund diagnostic
		// alongside it, including on idempotent Close calls.
		recoveredSourceReservationErr = it.reservationReleaseHistoryErr
	} else if reservationRecoveredThisAttempt &&
		sourceWasAttachedAtCloseStart && sourceRefundHistoryAtCloseStart &&
		it.retainedReservation == nil &&
		(it.inner != nil || closedNextWasObservedAtCloseStart) {
		// If closed Next already published the source-coupled refund history,
		// the following explicit Close must report that historical refund once
		// even when it also completes child cleanup. Without that observation,
		// a retry that repairs both owners is a successful Close; history remains
		// available only to parent reconciliation.
		recoveredSourceReservationErr = it.reservationReleaseHistoryErr
	}
	var recoveredDirectCloseErr error
	if recoveredSourceReservationErr == nil &&
		(it.reservationRecoveryDiagnosticRequired || it.reservationCandidateKeyHistoryRequired) &&
		it.retainedReservation == nil && it.inner == nil {
		// A refund failure published by Next (for example, candidate-key
		// release) remains a stable diagnostic after its token is repaired,
		// even when the source completes during the subsequent Close. If the
		// same history is already being returned through the source-coupled
		// channel above, do not append it a second time.
		recoveredDirectCloseErr = it.reservationReleaseHistoryErr
	}
	if recoveredSourceReservationErr == nil && it.reservationDirectCloseHistoryRequired &&
		it.retainedReservation == nil && it.inner == nil {
		// This marker is set only after the original direct-Close attempt has
		// detached every source owner while leaving the independent reservation
		// refund pending. Once that token is repaired, replay its stable history
		// regardless of the entry-state snapshots from the retrying Close call.
		recoveredDirectCloseErr = it.reservationReleaseHistoryErr
	}
	return joinTableIteratorCloseErrors(
		recoveredDirectCloseErr,
		removeTableIteratorCloseCause(it.terminalReservationErr, recoveredReservationErr),
		removeTableIteratorCloseCause(it.closeErr, recoveredReservationErr),
		removeTableIteratorCloseCause(equalityCleanupErr, recoveredReservationErr),
		removeTableIteratorCloseCause(childCleanupErr, recoveredReservationErr),
		removeTableIteratorCloseCause(reservationCleanupErr, recoveredReservationErr),
		recoveredSourceReservationErr,
		it.completedEqualityCloseErr,
		it.completedChildCloseErr,
	)
}
