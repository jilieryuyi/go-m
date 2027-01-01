package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"github.com/jilieryuyi/go-m/semantic"
)

func tableJoinProbeKeyCacheBytes(keyCount int) (int64, error) {
	if keyCount < 0 {
		return 0, fmt.Errorf("negative composite key cache length: %d", keyCount)
	}
	// The cache owns a Value slot and a ready flag per key, plus a pair of
	// slice allocation headers. Derive the Value slot from the actual runtime
	// representation instead of assuming a fixed architecture-dependent size.
	perKey := int64(unsafe.Sizeof(Value{})) + int64(unsafe.Sizeof(bool(false)))
	perKey += 2 * int64(unsafe.Sizeof(uintptr(0)))
	const maxInt64 = int64(^uint64(0) >> 1)
	if perKey <= 0 || int64(keyCount) > maxInt64/perKey {
		return 0, fmt.Errorf("composite key cache size overflow")
	}
	return int64(keyCount) * perKey, nil
}

// JoinLazy buffers the right/build side and streams the left/probe side.
// The build side is initialized on first Next, not when this plan is created.
func (t *Table) JoinLazy(right *Table, leftKeys, rightKeys []string, kind JoinKind) (*Table, error) {
	return t.joinLazyWithStrategy(right, leftKeys, rightKeys, kind, JoinStrategyHash)
}

func (t *Table) joinLazyWithStrategy(right *Table, leftKeys, rightKeys []string, kind JoinKind, strategy JoinStrategy) (*Table, error) {
	if strategy != JoinStrategyHash && strategy != JoinStrategyNestedLoop {
		return nil, fmt.Errorf("unsupported join strategy %d", strategy)
	}
	if t == nil || right == nil {
		return nil, fmt.Errorf("Table.JoinLazy requires two tables")
	}
	if len(leftKeys) == 0 || len(leftKeys) != len(rightKeys) {
		return nil, fmt.Errorf("Table.JoinLazy requires equally sized, non-empty key lists")
	}
	if kind < JoinKindInner || kind > JoinKindRightSemi {
		return nil, fmt.Errorf("unsupported join kind %d", kind)
	}
	omitRightColumns := make(map[string]struct{})
	if kind != JoinKindLeftAnti && kind != JoinKindRightAnti && kind != JoinKindLeftSemi && kind != JoinKindRightSemi {
		for i := range leftKeys {
			if leftKeys[i] == rightKeys[i] {
				omitRightColumns[rightKeys[i]] = struct{}{}
			}
		}
		for _, col := range t.columns {
			if tableColumnIndex(right.columns, col.Name) >= 0 {
				if _, coalesced := omitRightColumns[col.Name]; !coalesced {
					return nil, fmt.Errorf("Table.Join duplicate output column %q; rename columns before joining", col.Name)
				}
			}
		}
	}
	for i := range leftKeys {
		if tableColumnIndex(t.columns, leftKeys[i]) < 0 {
			return nil, fmt.Errorf("unknown left join key column %q", leftKeys[i])
		}
		if tableColumnIndex(right.columns, rightKeys[i]) < 0 {
			return nil, fmt.Errorf("unknown right join key column %q", rightKeys[i])
		}
	}
	// The returned table is lazy: its iterator may be created long after
	// this method returns. Snapshot key lists now so caller mutation cannot
	// silently rewrite the join plan before its first iteration.
	leftKeyPlan := append([]string(nil), leftKeys...)
	rightKeyPlan := append([]string(nil), rightKeys...)
	leftColumns := t.Columns()
	rightColumns := right.Columns()
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter {
		leftColumns = nullableJoinColumns(leftColumns)
	}
	if kind == JoinKindLeftOuter || kind == JoinKindFullOuter {
		rightColumns = nullableJoinColumns(rightColumns)
	}
	var outputRightColumns []TableColumn
	if len(omitRightColumns) > 0 {
		for _, column := range rightColumns {
			if _, omitted := omitRightColumns[column.Name]; omitted {
				continue
			}
			outputRightColumns = append(outputRightColumns, column)
		}
	} else {
		outputRightColumns = rightColumns
	}
	var columns []TableColumn
	switch kind {
	case JoinKindLeftAnti, JoinKindLeftSemi:
		columns = leftColumns
	case JoinKindRightAnti, JoinKindRightSemi:
		columns = rightColumns
	default:
		columns = append(append([]TableColumn(nil), leftColumns...), outputRightColumns...)
	}
	var omitPlan map[string]struct{}
	if len(omitRightColumns) > 0 {
		omitPlan = omitRightColumns
	}
	joined, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		left, err := t.Iterate()
		if err != nil {
			return nil, err
		}
		return &streamJoinIterator{left: left, right: right, leftKeys: leftKeyPlan, rightKeys: rightKeyPlan, kind: kind, strategy: strategy, leftColumns: leftColumns, omitRightColumns: omitPlan}, nil
	})
	if err != nil {
		return nil, err
	}
	joined.planOperation = "Join"
	joined.planDetails = fmt.Sprintf("kind=%s, leftKeys=[%s], rightKeys=[%s]", joinKindName(kind), strings.Join(leftKeyPlan, ","), strings.Join(rightKeyPlan, ","))
	joined.planSources = []*Table{t, right}
	leftOperation := t.planNode().Operation
	rightOperation := right.planNode().Operation
	appendLineage := func(outputName, sourceName, sourceOperation string, sourceInput int) {
		joined.columnLineage = append(joined.columnLineage, ColumnLineage{
			OutputName: outputName, SourceName: sourceName,
			SourceOperation: sourceOperation, SourceInputIndex: sourceInput,
			Sources: []ColumnLineageSource{{InputIndex: sourceInput, ColumnName: sourceName, Operation: sourceOperation}},
		})
	}
	switch kind {
	case JoinKindLeftAnti:
		for _, column := range columns {
			appendLineage(column.Name, column.Name, leftOperation, 0)
		}
	case JoinKindRightAnti, JoinKindRightSemi:
		for _, column := range columns {
			appendLineage(column.Name, column.Name, rightOperation, 1)
		}
	case JoinKindLeftSemi:
		for _, column := range columns {
			appendLineage(column.Name, column.Name, leftOperation, 0)
		}
	default:
		for _, column := range leftColumns {
			appendLineage(column.Name, column.Name, leftOperation, 0)
		}
		for _, column := range outputRightColumns {
			appendLineage(column.Name, column.Name, rightOperation, 1)
		}
	}
	return joined, nil
}

func joinKindName(kind JoinKind) string {
	switch kind {
	case JoinKindInner:
		return "inner"
	case JoinKindLeftOuter:
		return "left-outer"
	case JoinKindRightOuter:
		return "right-outer"
	case JoinKindFullOuter:
		return "full-outer"
	case JoinKindLeftAnti:
		return "left-anti"
	case JoinKindRightAnti:
		return "right-anti"
	case JoinKindLeftSemi:
		return "left-semi"
	case JoinKindRightSemi:
		return "right-semi"
	default:
		return fmt.Sprintf("unknown(%d)", kind)
	}
}

// tableRowsAlreadyNormalized marks Join output as schema-ordered and validated.
// Both inputs cross their own validating Table iterator/materialization boundary
// before the Join consumes them. Join only concatenates those validated fields
// (or inserts the schema-defined nulls for outer joins), so running the outer
// validating wrapper again would needlessly force every lazy payload field.
func (*streamJoinIterator) tableRowsAlreadyNormalized() {}

type streamJoinIterator struct {
	left                TableRowIterator
	right               *Table
	leftKeys, rightKeys []string
	kind                JoinKind
	strategy            JoinStrategy
	leftColumns         []TableColumn
	// omitRightColumns lists right-side columns coalesced into a same-named
	// left column (matching join key names). Nil preserves the legacy
	// concatenation behavior for directly constructed iterators.
	omitRightColumns map[string]struct{}
	initialized      bool
	initErr          error
	rightRows        *Table
	// materializedRight survives transient index-build failures: the source
	// iterator has already been consumed and closed by Materialize.
	materializedRight            *Table
	materializedRightReservation *retainedByteReservation
	buckets                      map[string][]int
	hashable                     bool
	// candidatesHashable is true when the current candidate slice came from
	// an exact scalar-key bucket. Its rows are guaranteed to match the probe
	// key, so the semantic field-by-field comparison is redundant.
	candidatesHashable bool
	fallbackRows       []int
	rightMatched       []bool
	trackRight         bool
	leftIndex          int
	leftDone           bool
	leftRowOwned       bool
	// leftCloseComplete records that the probe child Close has completed.
	// A non-nil left may remain attached solely as the retry handle for an
	// owned probe-row refund; nil means the child is detached and any completed
	// Close diagnostic must be replayed before publishing the right-side tail.
	leftCloseComplete bool
	// completedFillUpCloseReported records that the probe's FillUp iterator
	// already surfaced a completed source-Close diagnostic through Next.
	// The public validator must not replay this cleanup-only EOF result from
	// the outer Join Close boundary.
	completedFillUpCloseReported bool
	// leftCloseAttemptedFromNext records probe Close initiated while
	// servicing Next, including EOF cleanup diagnostics returned by a child.
	leftCloseAttemptedFromNext bool
	rightTailIndex             int
	currentLeft                Value
	leftKeyPending             bool
	candidates                 []int
	candidateIndex             int
	// Composite-key equality is resumable. Keep its structural comparison
	// cursor across transient cancellation/resource-limit failures so retries
	// continue at the first unfinished nested value instead of replaying the
	// already-compared prefix.
	pendingEquality               *valueEqualityState
	pendingEqualityCandidate      int
	pendingEqualityKeyIndex       int
	pendingEqualityActive         bool
	pendingEqualityComplete       bool
	pendingEqualityResult         bool
	pendingEqualityCursorComplete bool
	pendingEqualityCursorResult   bool
	pendingEqualityReplayProbeKey bool
	pendingEqualityReplayKeySet   bool
	// The probe-side composite key values are reused across every fallback
	// candidate for this row, avoiding repeated lazy-record field lookups.
	fallbackLeftKeyValues     []Value
	fallbackLeftKeyValueReady []bool
	// Candidate-local deferred key fields are re-forced through independent
	// thunk cells after each completed candidate comparison.
	fallbackLeftKeyReplayFields      map[int]bool
	fallbackLeftKeyValuesReservation *retainedByteReservation
	matched, haveLeft                bool
	closed                           bool
	closeErr                         error
	closeCleanupErr                  error
	// pendingChildErr is the child-cleanup diagnostic for the most recent Close
	// attempt that still owns a retryable child. It is attempt-local so a
	// successful retry can clear it; completed diagnostics move to closeErr.
	pendingChildErr error
	// terminalErrReportedToClose records that Next already returned the
	// terminal aggregate. A later explicit Close is a cleanup retry boundary
	// and must not replay completed child diagnostics from that aggregate.
	terminalErrReportedToClose bool
	// closedResultErr caches the latest closed/Next cleanup aggregate. It may
	// be refreshed by an explicit Close independently of the terminal result.
	closedResultErr error
	// terminalResultErr is the exact aggregate published by the first permanent
	// failing Next. Repeated Next must replay it verbatim rather than re-aggregate
	// later Close diagnostics into a different terminal result.
	terminalResultErr error
	terminalErr       error
	stats             *TableExecutionStats
	nodeID            string
	// outputReservation owns the provisional charge for one unpublished row.
	outputReservation          *retainedByteReservation
	publishedOutputReservation *retainedByteReservation
	// returnedOutputReservation is retained only as a compatibility
	// diagnostic slot. Public Next detaches the output charge at publication;
	// the iterator must not refund a charge already transferred to its caller.
	returnedOutputReservation *retainedByteReservation
	resourceCleanupErr        error
	// Keep a fully constructed output row until the candidate cursor and
	// match bitmap can be committed under a live consumer context.
	pendingOutput    Value
	hasPendingOutput bool
	// Published index reservations belong to the context that admitted them.
	// They remain charged while this iterator retains the index and are
	// returned exactly once when Close drops that state.
	indexReservation         *retainedByteReservation
	matchTrackingReservation *retainedByteReservation
}

// tableIteratorCloseAttempted reports a probe Close initiated while
// servicing Next. A completed EOF diagnostic remains cleanup provenance even
// after the child itself has been detached.
func (it *streamJoinIterator) tableIteratorCloseAttempted() bool {
	return it != nil && it.leftCloseAttemptedFromNext
}

// resetPendingEquality drops the resumable comparison state after a candidate
// is committed or the probe row changes.
func (it *streamJoinIterator) resetPendingEquality() {
	it.pendingEquality = nil
	it.pendingEqualityCandidate = 0
	it.pendingEqualityKeyIndex = 0
	it.pendingEqualityActive = false
	it.pendingEqualityComplete = false
	it.pendingEqualityResult = false
	it.pendingEqualityCursorComplete = false
	it.pendingEqualityCursorResult = false
	it.pendingEqualityReplayProbeKey = false
	it.pendingEqualityReplayKeySet = false
}

// joinProbeKeyRequiresCandidateReplay reports whether comparing this value
// can invoke a deferred producer that must be replayed for each build candidate.
// Materialized scalar/composite values are stable snapshots and remain cached
// for the lifetime of the current probe row.
func joinProbeKeyRequiresCandidateReplay(value Value) bool {
	switch value.kind {
	case KindList:
		// Numeric ranges are immutable arithmetic descriptors: indexing them
		// has no deferred producer or candidate-local side effect.
		if value.lazyList != nil || value.listView != nil ||
			value.listConcat != nil || value.listZip != nil ||
			value.listGenerator != nil {
			return true
		}
		for _, item := range value.list {
			if joinProbeKeyRequiresCandidateReplay(item) {
				return true
			}
		}
	case KindRecord:
		if value.lazyFields != nil {
			return true
		}
		for _, field := range value.record {
			if joinProbeKeyRequiresCandidateReplay(field.Value) {
				return true
			}
		}
	}
	return false
}

// completedLazyFieldValue returns an already-forced lazy record field only
// when its original producer is retained for explicit candidate replay. The
// returned Value is used solely to classify whether that producer is deferred.
func (v Value) completedLazyFieldValue(name string) (Value, bool) {
	if v.kind == KindEmbeddedDocument {
		if v.embeddedDocument == nil || v.embeddedDocument.document == nil {
			return Value{}, false
		}
		return v.embeddedDocument.document.exports.completedLazyFieldValue(name)
	}
	if v.kind != KindRecord || v.lazyFields == nil {
		return Value{}, false
	}
	index, found := v.lazyRecordIndex[name]
	if !found {
		for i := range v.lazyFields {
			if v.lazyFields[i].Name == name {
				index, found = i, true
				break
			}
		}
	}
	if !found || index < 0 || index >= len(v.lazyFields) {
		return Value{}, false
	}
	return v.lazyFields[index].Thunk.completedValueForReplay()
}

// compareFallbackCandidate compares one composite-key candidate while
// retaining the structural equality cursor across transient failures.

func releaseJoinReservation(owner **retainedByteReservation, operation string) error {
	if owner == nil || *owner == nil {
		return nil
	}
	if err := (*owner).Release(); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	*owner = nil
	return nil
}

// clearFallbackLeftKeyValues drops the per-probe composite-key snapshot and
// refunds the exact retained slice charge. A failed refund keeps its owner so
// the next lifecycle boundary can retry it.
func (it *streamJoinIterator) clearFallbackLeftKeyValues() error {
	it.fallbackLeftKeyValues = nil
	it.fallbackLeftKeyValueReady = nil
	return releaseJoinReservation(&it.fallbackLeftKeyValuesReservation, "join probe key cache release")
}

func (it *streamJoinIterator) compareFallbackCandidate(right Value, context *EvaluationContext) (bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Honor cancellation before moving retained cache ownership. This mirrors
	// valueEqualityState.Next and prevents a canceled retry context from
	// becoming the budget owner for an operation that cannot make progress.
	if err := context.HostContext().Err(); err != nil {
		return false, err
	}
	// The cache slices themselves are retained allocations even before any
	// key slot becomes ready. Transfer their reservation on every retry
	// context before reusing either the backing arrays or cached Values; using
	// readiness as a proxy would leave an empty-but-allocated cache charged to
	// the previous context after a transient first-field failure.
	if it.fallbackLeftKeyValuesReservation != nil &&
		it.fallbackLeftKeyValuesReservation.Context() != context {
		if err := it.fallbackLeftKeyValuesReservation.Transfer(context); err != nil {
			return false, err
		}
	}
	if !it.pendingEqualityActive || it.pendingEqualityCandidate != it.candidateIndex {
		it.resetPendingEquality()
		it.pendingEqualityActive = true
		it.pendingEqualityCandidate = it.candidateIndex
	}
	if it.pendingEqualityComplete {
		return it.pendingEqualityResult, nil
	}
	for it.pendingEqualityKeyIndex < len(it.leftKeys) {
		keyIndex := it.pendingEqualityKeyIndex
		if it.pendingEquality == nil {
			var leftValue Value
			if keyIndex < len(it.fallbackLeftKeyValueReady) && it.fallbackLeftKeyValueReady[keyIndex] {
				leftValue = it.fallbackLeftKeyValues[keyIndex]
			}
			replayField := it.fallbackLeftKeyReplayFields[keyIndex]
			if !replayField {
				if completed, completedOK := it.currentLeft.completedLazyFieldValue(it.leftKeys[keyIndex]); completedOK {
					replayField = joinProbeKeyRequiresCandidateReplay(completed)
				}
			}
			// Persist the replay decision before invoking equality. A completed
			// candidate may close/mutate its lazy List cursor, and a transient
			// equality cleanup retry must not make the next candidate reuse the
			// first candidate's already-consumed value.
			if replayField {
				if it.fallbackLeftKeyReplayFields == nil {
					it.fallbackLeftKeyReplayFields = make(map[int]bool)
				}
				it.fallbackLeftKeyReplayFields[keyIndex] = true
			}
			if replayField || keyIndex >= len(it.fallbackLeftKeyValueReady) || !it.fallbackLeftKeyValueReady[keyIndex] {
				var leftFound bool
				var fieldErr error
				restore := context.deferPostCancellationForCallback()
				// A field may have been forced before Join sees this probe row.
				// If that cached value is itself deferred, replay its producer for
				// this first candidate instead of comparing an already-consumed value.
				if replayField {
					leftValue, leftFound, fieldErr = it.currentLeft.fieldWithFreshThunkContext(it.leftKeys[keyIndex], context)
				} else {
					leftValue, leftFound, fieldErr = it.currentLeft.FieldWithContext(it.leftKeys[keyIndex], context)
				}
				restore()
				if fieldErr != nil {
					return false, fieldErr
				}
				if !leftFound {
					return false, fmt.Errorf("join key missing from row")
				}
				if err := context.HostContext().Err(); err != nil {
					return false, err
				}
				if keyIndex < len(it.fallbackLeftKeyValueReady) {
					it.fallbackLeftKeyValues[keyIndex] = leftValue
					it.fallbackLeftKeyValueReady[keyIndex] = true
				}
			}
			// Capture candidate-replay semantics before equality consumes or
			// closes the lazy value. List equality may exhaust/mutate its lazy
			// cursor, making post-comparison inspection incorrectly classify the
			// now-materialized value as reusable across candidates.
			if !it.pendingEqualityReplayKeySet {
				it.pendingEqualityReplayProbeKey = replayField || joinProbeKeyRequiresCandidateReplay(leftValue)
				it.pendingEqualityReplayKeySet = true
			}
			restoreRight := context.deferPostCancellationForCallback()
			rightValue, rightFound, err := right.FieldWithContext(it.rightKeys[keyIndex], context)
			restoreRight()
			if err != nil {
				return false, err
			}
			if !rightFound {
				return false, fmt.Errorf("join key missing from row")
			}
			it.pendingEquality = newJoinFallbackValueEqualityState(leftValue, rightValue)
		}
		if !it.pendingEqualityCursorComplete {
			equal, err := it.pendingEquality.Next(context)
			if err != nil {
				// The equality state owns its nested list/record cursors. Do not
				// discard it on a transient error; Next will resume with a new
				// EvaluationContext on the next call.
				return false, err
			}
			it.pendingEqualityCursorResult = equal
			it.pendingEqualityCursorComplete = true
			// Next may itself finish a comparison and make one cleanup attempt.
			// If that attempt left nested ownership pending but surfaced no
			// diagnostic, do not immediately invoke Close again in this same
			// candidate attempt. The next call skips Next and retries Close.
			if it.pendingEquality.hasPendingIteratorCleanup() {
				return false, ErrTableRetainedResourceCleanup
			}
		}
		// The replay decision was captured before equality consumed the key.
		// Keep it intact until this field's equality cursor has fully closed, so
		// a pending Close retry cannot lose candidate-local replay semantics.
		// A completed structural comparison can still own nested iterator
		// cursors and their retained reservations. Close before dropping the
		// state; otherwise a successful comparison silently abandons those
		// charges and Join.Close can no longer reach them.
		// This call is a new candidate-level cleanup attempt. Equality.Next
		// normally advances the nested iterators' one-shot Next-to-Close
		// handoff, but a completed comparison with pending cleanup skips Next
		// on retry and reaches Close directly. Clear that handoff here so the
		// retained nested cursor can actually retry its Close operation.
		clearValueEqualityStateCloseAttemptedFromNext(it.pendingEquality)
		equalityCleanupErr := it.pendingEquality.Close()
		if it.pendingEquality.hasPendingCleanup() {
			if equalityCleanupErr == nil {
				equalityCleanupErr = ErrTableRetainedResourceCleanup
			}
			return false, equalityCleanupErr
		}
		it.closeErr = appendTableIteratorCloseError(it.closeErr, equalityCleanupErr)
		it.pendingEquality = nil
		equal := it.pendingEqualityCursorResult
		it.pendingEqualityCursorComplete = false
		it.pendingEqualityCursorResult = false
		// Reuse ordinary immutable probe-key values across build candidates.
		// Deferred List/Record values are different: their producers are
		// intentionally evaluated independently for each candidate, so retain
		// them only while this candidate's equality cursor is suspended.
		if it.pendingEqualityReplayProbeKey {
			if it.fallbackLeftKeyReplayFields == nil {
				it.fallbackLeftKeyReplayFields = make(map[int]bool)
			}
			it.fallbackLeftKeyReplayFields[keyIndex] = true
			if keyIndex < len(it.fallbackLeftKeyValues) {
				it.fallbackLeftKeyValues[keyIndex] = Value{}
			}
			if keyIndex < len(it.fallbackLeftKeyValueReady) {
				it.fallbackLeftKeyValueReady[keyIndex] = false
			}
		}
		// Replay semantics belong to one key slot, not the whole candidate.
		// Composite keys can mix deferred and immutable fields, so the next
		// key must capture its own decision after this cursor is committed.
		it.pendingEqualityReplayProbeKey = false
		it.pendingEqualityReplayKeySet = false
		if !equal {
			it.pendingEqualityComplete = true
			it.pendingEqualityResult = false
			return false, nil
		}
		it.pendingEqualityKeyIndex++
	}
	it.pendingEqualityComplete = true
	it.pendingEqualityResult = true
	return true, nil
}

func (it *streamJoinIterator) initialize(ctx *EvaluationContext) (resultErr error) {
	if it.initialized {
		return it.initErr
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// initialize is also used directly by internal retry paths and tests.
	// Do not move retained build ownership into an already-canceled context.
	if err := ctx.HostContext().Err(); err != nil {
		return err
	}
	// A previous local build rollback may have failed. Retry those exact
	// reservation owners before allocating a replacement index.
	if err := releaseJoinReservation(&it.indexReservation, "join hash index rollback retry"); err != nil {
		return err
	}
	if err := releaseJoinReservation(&it.matchTrackingReservation, "join match tracking rollback retry"); err != nil {
		return err
	}

	// Build into local state and publish it only after every resource charge
	// and key evaluation succeeds. A transient budget/cancellation error can
	// then be retried with a fresh EvaluationContext without retaining a
	// partially-built hash index or duplicating operator statistics.
	right := it.materializedRight
	if right != nil && it.materializedRightReservation != nil {
		// A completed build snapshot survives transient index-build failures.
		// When the caller retries with another EvaluationContext, move the
		// snapshot's retained-byte ownership before reusing that memory.
		// Transfer is transactional: an undersized destination leaves the
		// original owner and the retryable snapshot untouched.
		if err := it.materializedRightReservation.Transfer(ctx); err != nil {
			return fmt.Errorf("Table.Join build snapshot reservation: %w", err)
		}
		// Cancellation may race the transactional transfer. Stop before
		// allocating/publishing an index; the retained snapshot remains valid
		// and can be transferred again by the next healthy retry.
		if err := ctx.HostContext().Err(); err != nil {
			return err
		}
	}
	if right == nil {
		var err error
		right, it.materializedRightReservation, err = it.right.materializeWithReservation(ctx, 0)
		if err != nil {
			if !isTransientEvaluationError(err) {
				// A lazy source factory can return one permanent error that is
				// observed again by its deferred Close/materialization boundary.
				// Collapse wrappers and repeated Join leaves only when the whole
				// error tree has one unique underlying cause; preserve independent
				// read and cleanup failures as a real aggregate.
				err = tableIteratorSingleUnderlyingError(err)
				it.initialized = true
				it.initErr = err
			}
			return err
		}
		// Retain the completed snapshot before index construction. If a later
		// index reservation fails, retry must not reopen an exhausted source.
		it.materializedRight = right
		// The detached snapshot carries a planSources edge back to its source.
		// Join execution only needs the snapshot rows/schema from this point on;
		// keeping that provenance edge (and the original source field below)
		// would unnecessarily retain the pre-materialized build graph for the
		// lifetime of the streaming iterator.
		right.planSources = nil
		it.right = nil
	}

	trackRight := it.kind == JoinKindRightOuter || it.kind == JoinKindFullOuter || it.kind == JoinKindRightAnti || it.kind == JoinKindRightSemi
	var rightMatched []bool
	var buckets map[string][]int
	var fallbackRows []int
	hashable := true
	var matchTrackingBytes, hashIndexBytes, fallbackIndexBytes int64
	var hashDistinctKeys uint64
	var hashDuplicateRows, maxHashBucketRows uint64
	indexReservation := newRetainedByteReservation(ctx)
	matchTrackingReservation := newRetainedByteReservation(ctx)
	published := false
	defer func() {
		if published {
			return
		}
		if err := indexReservation.Release(); err != nil {
			it.indexReservation = indexReservation
			resultErr = errors.Join(resultErr, fmt.Errorf("join hash index rollback: %w", err))
		}
		if err := matchTrackingReservation.Release(); err != nil {
			it.matchTrackingReservation = matchTrackingReservation
			resultErr = errors.Join(resultErr, fmt.Errorf("join match tracking rollback: %w", err))
		}
	}()

	if trackRight {
		var sizeErr error
		matchTrackingBytes, sizeErr = tableJoinMatchTrackingBytes(len(right.rows))
		if sizeErr != nil {
			return sizeErr
		}
		if err := matchTrackingReservation.Reserve(matchTrackingBytes); err != nil {
			return err
		}
		rightMatched = make([]bool, len(right.rows))
	}
	if it.strategy == JoinStrategyNestedLoop {
		it.rightRows = right
		it.trackRight = trackRight
		it.rightMatched = rightMatched
		it.buckets = nil
		it.fallbackRows = nil
		it.hashable = false
		it.initialized = true
		it.matchTrackingReservation = matchTrackingReservation
		published = true
		if it.stats != nil {
			it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{
				BuildRows:              uint64(len(right.rows)),
				JoinMatchTrackingBytes: uint64(matchTrackingBytes),
			})
		}
		return nil
	}
	if err := indexReservation.Reserve(tableHashIndexBaseBytes); err != nil {
		return err
	}
	hashIndexBytes = 64
	buckets = make(map[string][]int)
	for i, row := range right.rows {
		if err := ctx.HostContext().Err(); err != nil {
			return err
		}
		key, ok, err := tableRowKeyWithCallbackCompletion(row, it.rightKeys, ctx)
		if err != nil {
			wrapped := fmt.Errorf("Table.Join right row %d: %w", i, err)
			if isTransientEvaluationError(err) {
				return wrapped
			}
			it.initialized = true
			it.initErr = wrapped
			return wrapped
		}
		// A lazy build-key thunk can cancel the consumer and still return a
		// valid key. Do not mutate or publish the local index in that turn;
		// the deferred reservation rollback leaves the snapshot retryable.
		if err := ctx.HostContext().Err(); err != nil {
			return err
		}
		if !ok {
			nextCapacity := cap(fallbackRows)
			var slackBytes int64
			if len(fallbackRows) == cap(fallbackRows) {
				nextCapacity, slackBytes = tableSliceGrowthSlack(cap(fallbackRows), len(fallbackRows)+1, tableHashIndexRowSlotBytes)
			}
			// Reserve the logical row and any growth slack together. No slice
			// mutation or allocation occurs until the complete charge succeeds.
			chargeBytes := tableHashIndexRowSlotBytes + slackBytes
			if err := indexReservation.Reserve(chargeBytes); err != nil {
				return err
			}
			fallbackIndexBytes += chargeBytes
			if len(fallbackRows) == cap(fallbackRows) {
				grown := make([]int, len(fallbackRows), nextCapacity)
				copy(grown, fallbackRows)
				fallbackRows = grown
			}
			fallbackRows = append(fallbackRows, i)
			continue
		}
		// Fetch the bucket and its existence bit in one map lookup. A second
		// lookup for every build row is avoidable on both unique and duplicate
		// key distributions.
		bucket, exists := buckets[key]
		nextCapacity := cap(bucket)
		var slackBytes int64
		if len(bucket) == cap(bucket) {
			nextCapacity, slackBytes = tableSliceGrowthSlack(cap(bucket), len(bucket)+1, tableHashIndexRowSlotBytes)
		}
		var entryBytes int64
		if !exists {
			entryBytes = tableHashIndexKeyEntryBytes(key)
			hashDistinctKeys++
		}
		// The key directory entry, row slot, and bucket growth are one
		// reservation. The local index is mutated only after admission.
		chargeBytes := entryBytes + tableHashIndexRowSlotBytes + slackBytes
		if err := indexReservation.Reserve(chargeBytes); err != nil {
			return err
		}
		hashIndexBytes += chargeBytes
		if len(bucket) == cap(bucket) {
			grown := make([]int, len(bucket), nextCapacity)
			copy(grown, bucket)
			bucket = grown
		}
		if exists {
			hashDuplicateRows++
		}
		bucket = append(bucket, i)
		if uint64(len(bucket)) > maxHashBucketRows {
			maxHashBucketRows = uint64(len(bucket))
		}
		buckets[key] = bucket
	}

	it.rightRows = right
	it.trackRight = trackRight
	it.rightMatched = rightMatched
	it.buckets = buckets
	it.fallbackRows = fallbackRows
	it.hashable = hashable
	it.initialized = true
	it.indexReservation = indexReservation
	it.matchTrackingReservation = matchTrackingReservation
	published = true
	if it.stats != nil {
		delta := TableOperatorStats{
			BuildRows:                     uint64(len(right.rows)),
			JoinMatchTrackingBytes:        uint64(matchTrackingBytes),
			JoinHashIndexBytes:            uint64(hashIndexBytes),
			JoinHashDistinctKeys:          hashDistinctKeys,
			JoinHashDistinctKeysObserved:  true,
			JoinHashDuplicateRows:         hashDuplicateRows,
			JoinHashDuplicateRowsObserved: true,
			JoinMaxHashBucketRows:         maxHashBucketRows,
			JoinMaxHashBucketRowsObserved: true,
			JoinFallbackIndexBytes:        uint64(fallbackIndexBytes),
		}
		it.stats.addOperatorAtNode("Join", it.nodeID, delta)
	}
	return nil
}

func (it *streamJoinIterator) prepareLeftKey(ctx *EvaluationContext) error {
	if !it.leftKeyPending {
		return nil
	}
	// A prior cancellation rollback may have failed to refund the cache
	// reservation. Keep that owner reachable and finish its refund before
	// allocating a replacement; otherwise the new owner would overwrite it.
	if err := releaseJoinReservation(&it.fallbackLeftKeyValuesReservation, "join probe key cache rollback retry"); err != nil {
		return err
	}
	if it.strategy == JoinStrategyNestedLoop {
		cacheBytes, sizeErr := tableJoinProbeKeyCacheBytes(len(it.leftKeys))
		if sizeErr != nil {
			return fmt.Errorf("Table.Join left row %d: %w", it.leftIndex-1, sizeErr)
		}
		reservation := newRetainedByteReservation(ctx)
		if reserveErr := reservation.Reserve(cacheBytes); reserveErr != nil {
			return fmt.Errorf("Table.Join left row %d composite key cache: %w", it.leftIndex-1, reserveErr)
		}
		if err := ctx.HostContext().Err(); err != nil {
			if releaseErr := reservation.Release(); releaseErr != nil {
				it.fallbackLeftKeyValuesReservation = reservation
				return errors.Join(err, fmt.Errorf("join probe key cache rollback: %w", releaseErr))
			}
			return err
		}
		it.fallbackLeftKeyValues = make([]Value, len(it.leftKeys))
		it.fallbackLeftKeyValueReady = make([]bool, len(it.leftKeys))
		it.fallbackLeftKeyValuesReservation = reservation
		it.candidatesHashable = false
		it.candidates = nil
		it.leftKeyPending = false
		return nil
	}
	key, canHash, visitedKeyValues, visitedKeyReady, err := tableRowKeyWithCallbackCompletionAndValues(it.currentLeft, it.leftKeys, ctx, true)
	if err != nil {
		return fmt.Errorf("Table.Join left row %d: %w", it.leftIndex-1, err)
	}
	// Key extraction may force a lazy field that cancels this consumer while
	// still returning a value. Publish the candidate slice only on a live turn.
	if err := ctx.HostContext().Err(); err != nil {
		return err
	}
	if canHash {
		it.candidatesHashable = true
		it.candidates = it.buckets[key]
		// Right Semi Join only emits build rows that matched at least one
		// probe row. When every row in this hash bucket is already marked,
		// another probe with the same key cannot change the result. In the
		// uninstrumented path we can skip the redundant semantic comparisons.
		// Keep the measured path intact so CandidatePairs remains meaningful.
		if it.kind == JoinKindRightSemi && it.stats == nil &&
			rightSemiBucketAlreadyMatched(it.candidates, it.rightMatched) {
			it.candidateIndex = len(it.candidates)
		}
	} else {
		// A composite probe key can only match rows in the composite fallback
		// index. If the build side has no such rows, there is no candidate to
		// compare and retaining a per-probe key cache would be pure overhead.
		if len(it.fallbackRows) == 0 {
			it.candidatesHashable = false
			it.candidates = nil
			it.leftKeyPending = false
			return nil
		}
		cacheBytes, sizeErr := tableJoinProbeKeyCacheBytes(len(it.leftKeys))
		if sizeErr != nil {
			return fmt.Errorf("Table.Join left row %d: %w", it.leftIndex-1, sizeErr)
		}
		reservation := newRetainedByteReservation(ctx)
		if reserveErr := reservation.Reserve(cacheBytes); reserveErr != nil {
			return fmt.Errorf("Table.Join left row %d composite key cache: %w", it.leftIndex-1, reserveErr)
		}
		// Allocate cache slots only. Later key fields must remain lazy until
		// candidate comparison reaches them, preserving left-to-right
		// short-circuit evaluation and error timing.
		if err := ctx.HostContext().Err(); err != nil {
			if releaseErr := reservation.Release(); releaseErr != nil {
				it.fallbackLeftKeyValuesReservation = reservation
				return errors.Join(err, fmt.Errorf("join probe key cache rollback: %w", releaseErr))
			}
			return err
		}
		it.fallbackLeftKeyValues = make([]Value, len(it.leftKeys))
		it.fallbackLeftKeyValueReady = make([]bool, len(it.leftKeys))
		// Hash probing may already have forced a prefix of lazy fields before
		// discovering the first non-hashable value. Retain those exact results
		// so fallback comparison never Forces a consumed one-shot thunk again.
		copy(it.fallbackLeftKeyValues, visitedKeyValues)
		copy(it.fallbackLeftKeyValueReady, visitedKeyReady)
		it.fallbackLeftKeyValuesReservation = reservation
		it.candidatesHashable = false
		// A composite probe key can only match build rows with the same
		// composite key shape, which are retained in this fallback index.
		it.candidates = it.fallbackRows
	}
	it.leftKeyPending = false
	return nil
}

// rightSemiBucketAlreadyMatched reports whether a non-empty hash bucket has
// already contributed every build row to a Right Semi Join result.
func rightSemiBucketAlreadyMatched(candidates []int, matched []bool) bool {
	if len(candidates) == 0 {
		return false
	}
	for _, index := range candidates {
		if index < 0 || index >= len(matched) || !matched[index] {
			return false
		}
	}
	return true
}

func (it *streamJoinIterator) releaseProbeIndexState() error {
	it.buckets = nil
	it.fallbackRows = nil
	it.candidates = nil
	it.leftKeys = nil
	it.rightKeys = nil
	it.currentLeft = Value{}
	it.haveLeft = false
	it.leftKeyPending = false
	it.matched = false
	if it.kind == JoinKindRightAnti || it.kind == JoinKindRightSemi {
		it.leftColumns = nil
	}
	it.resetPendingEquality()
	cacheErr := it.clearFallbackLeftKeyValues()
	indexErr := releaseJoinReservation(&it.indexReservation, "join probe index release")
	return errors.Join(cacheErr, indexErr)
}

func (it *streamJoinIterator) loadLeft(ctx *EvaluationContext) (bool, error) {
	if it.leftDone {
		// EOF is durable, but a failed child Close still belongs to this
		// iterator. Retry pending cleanup before advancing into a right-side tail.
		if it.left != nil {
			it.leftCloseAttemptedFromNext = true
			// This Next call is a new cleanup boundary. Clear deferrals left by
			// the previous Next-triggered EOF Close so the retained child can
			// advance its own cleanup instead of replaying the same no-op Close.
			clearTableIteratorCloseAttemptedFromNext(it.left)
			attemptErr := closeTableIteratorOnceAttempt(&it.left, &it.closeErr)
			if attemptErr != nil {
				if it.left == nil {
					// A detached child has completed cleanup even when Close
					// returned a diagnostic. Do not retain it as pending work.
					it.leftCloseComplete = true
					it.pendingChildErr = nil
				} else {
					it.pendingChildErr = attemptErr
				}
				return false, joinCleanupOnlyError{err: fmt.Errorf("join probe iterator close: %w", attemptErr)}
			}
			it.pendingChildErr = nil
			if it.left == nil {
				// closeTableIteratorOnceAttempt detaches a child whose cleanup
				// completed, even when Close returned a stable diagnostic. Record
				// that boundary here as well as in the preflight path so the next
				// Next demand replays the diagnostic before publishing right-tail
				// rows when EOF was discovered during this same call.
				it.leftCloseComplete = true
			}
		}
		// The EOF preflight in next has already surfaced any completed
		// child Close diagnostic. Reaching this branch means no probe cleanup
		// remains to report, so the caller may proceed to the right-side tail.
		return false, nil
	}
	// Release the previous probe's cache before advancing the source. If the
	// refund fails, the source cursor remains untouched and this call is safe
	// to retry.
	if err := it.clearFallbackLeftKeyValues(); err != nil {
		return false, err
	}
	// A probe row is temporary input for ordinary joins. Keep its
	// validating reservation attached until every candidate has been
	// processed; the next probe or Close then releases it deterministically.
	if it.leftRowOwned {
		if err := releaseOwnedTableIteratorRow(it.left); err != nil {
			return false, fmt.Errorf("Table.Join left row release: %w", err)
		}
		it.leftRowOwned = false
	}
	ownedProbe := it.kind != JoinKindLeftSemi && it.kind != JoinKindLeftAnti
	var row Value
	var ok bool
	var err error
	if ownedProbe {
		row, ok, err = invokeTableIteratorNextOwned(it.left, ctx)
	} else {
		row, ok, err = invokeTableIteratorNext(it.left, ctx)
	}
	if err != nil {
		// A validating child can observe source EOF and fail while closing its
		// own source. Treat that as durable probe EOF: retain the wrapper and
		// retry its pending Close on the next Join demand instead of entering
		// the generic terminal-error path, which would close it a second time
		// during this same Next call.
		var cleanupOnlyErr joinCleanupOnlyError
		// A validating probe can finish EOF cleanup with a stable Close
		// diagnostic after relinquishing all resources. Its Next result is
		// then an ordinary error rather than joinCleanupOnlyError, but the
		// recursive Next-close provenance and absence of a terminal read cause
		// still identify a durable EOF cleanup outcome. Preserve that outcome
		// for Group and other consumers instead of promoting it to a read error.
		fillUpCompletedEOF := false
		if validator, ok := it.left.(*validatingTableIterator); ok {
			if fillUp, ok := validator.inner.(*fillUpTableIterator); ok &&
				fillUp.terminalErr != nil && fillUp.closeErr != nil {
				// FillUp owns a completed EOF Close result before the Join
				// validator necessarily publishes its Next-close marker. Its
				// durable terminal/close pair is sufficient provenance here.
				it.completedFillUpCloseReported = true
				fillUpCompletedEOF = true
			}
		}
		completedEOFSignal := fillUpCompletedEOF ||
			(hasTableIteratorCloseAttempted(it.left) &&
				tableIteratorStableTerminalError(it.left) == nil)
		if errors.As(err, &cleanupOnlyErr) || completedEOFSignal {
			it.leftCloseAttemptedFromNext = true
			it.leftDone = true
			it.pendingChildErr = err
			pending, stateErr := tableIteratorCleanupPendingSafely(it.left)
			if stateErr != nil {
				return false, joinCleanupOnlyError{err: errors.Join(fmt.Errorf("join probe iterator close: %w", err), stateErr)}
			}
			if !pending {
				// The probe validator completed its Close and retained only a
				// stable diagnostic. Detach that child, but keep Join open: the
				// build snapshot and match bitmap are still required to emit
				// unmatched right-side rows for FullOuter and RightAnti. The
				// child is about to be detached, so copy its completed diagnostic
				// into Join's durable Close history before losing that owner.
				// The completed FillUp source-Close diagnostic is already
				// crossing this Next boundary. Keep unrelated Join Close history,
				// but do not cache this same completed event for explicit Close.
				if !it.completedFillUpCloseReported {
					it.closeErr = appendTableIteratorCloseError(it.closeErr, err)
				}
				it.left = nil
				it.leftCloseComplete = true
				it.pendingChildErr = nil
				return false, joinCleanupOnlyError{err: fmt.Errorf("join probe iterator close: %w", err)}
			}
			return false, joinCleanupOnlyError{err: fmt.Errorf("join probe iterator close: %w", err)}
		}
		return false, err
	}
	if !ok {
		// EOF is durable: if the source cancels in the same call, retry must
		// continue with the right-side tail rather than polling the left source
		// again or publishing unmatched build rows in the canceled turn.
		it.leftDone = true
		// The lookup indexes are no longer needed; retain only the right-match
		// bitmap required by right-tail join kinds.
		if err := it.releaseProbeIndexState(); err != nil {
			return false, err
		}
		// Probe EOF is durable. Release the exhausted source immediately,
		// even when a right-side tail remains to be emitted. A retry after
		// cancellation resumes from leftDone and never needs this iterator.
		// Keep the probe iterator attached until Close confirms that its
		// cleanup ownership is gone. A failed EOF Close is cleanup-only: a
		// retryable child stays owned, while a completed cleanup diagnostic is
		// cached in closeErr and replayed without invoking the child again.
		if it.left != nil {
			it.leftCloseAttemptedFromNext = true
			attemptErr := closeTableIteratorOnceAttempt(&it.left, &it.closeErr)
			if it.left == nil {
				// A Close diagnostic can accompany completed cleanup. The shared
				// close helper detaches that child and caches its diagnostic; record
				// the completed boundary before returning it so the next demand
				// replays the diagnostic instead of publishing the right tail early.
				it.leftCloseComplete = true
			}
			if attemptErr != nil {
				if it.left == nil {
					// Close completed and detached the probe despite returning
					// its stable diagnostic. Do not mark that completed cleanup
					// as pending: the caller must finalize Join-owned build and
					// index reservations before replaying the diagnostic.
					it.leftCloseComplete = true
					it.pendingChildErr = nil
				} else {
					it.pendingChildErr = attemptErr
				}
				return false, joinCleanupOnlyError{err: fmt.Errorf("join probe iterator close: %w", attemptErr)}
			}
			if it.closeErr != nil {
				// The probe child is detached, but the Join can still owe
				// unmatched build-side rows. Surface the completed child
				// diagnostic without closing the Join or discarding its tail.
				return false, joinCleanupOnlyError{err: fmt.Errorf("join probe iterator close: %w", it.closeErr)}
			}
		}
		if err := ctx.HostContext().Err(); err != nil {
			return false, err
		}
		return false, nil
	}
	it.currentLeft = row
	it.fallbackLeftKeyReplayFields = nil
	_, supportsOwnedRow := it.left.(ownedTableIterator)
	it.leftRowOwned = ownedProbe && ok && supportsOwnedRow
	it.resetPendingEquality()
	it.leftIndex++
	it.candidateIndex = 0
	it.matched = false
	it.haveLeft = true
	it.leftKeyPending = true
	if it.stats != nil {
		it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{ProbeRows: 1})
	}
	// Retain the fetched probe row before checking cancellation. A retry can
	// resume key preparation without advancing the upstream iterator again.
	if err := ctx.HostContext().Err(); err != nil {
		return false, err
	}
	if err := it.prepareLeftKey(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// commitRightTailRow releases the build-side Value as soon as its tail
// position is irrevocably consumed. Output paths copy the Value (or construct
// an independent joined record) before calling this helper, so returned rows
// remain valid after the snapshot slot is cleared.
func (it *streamJoinIterator) commitRightTailRow(index int) {
	if it.rightRows != nil && index >= 0 && index < len(it.rightRows.rows) {
		it.rightRows.rows[index] = Value{}
	}
	if index >= 0 && index < len(it.rightMatched) {
		it.rightMatched[index] = false
	}
	it.rightTailIndex = index + 1
	if it.rightRows != nil && it.rightTailIndex >= len(it.rightRows.rows) {
		// All build rows have either escaped as output Values or been skipped.
		// The snapshot and match bitmap are no longer needed, even if the
		// consumer does not make another Next call to observe final EOF.
		it.rightRows.rows = nil
		it.materializedRight = nil
		if err := releaseJoinReservation(&it.materializedRightReservation, "join build snapshot tail release"); err != nil {
			it.resourceCleanupErr = errors.Join(it.resourceCleanupErr, err)
		}
		it.rightMatched = nil
		it.rightRows = nil
		if err := releaseJoinReservation(&it.matchTrackingReservation, "join match tracking tail release"); err != nil {
			it.resourceCleanupErr = errors.Join(it.resourceCleanupErr, err)
		}
		// The final tail row is the last consumer of every build/probe index
		// structure. Normally probe EOF has already released this state, but
		// make the tail's terminal ownership boundary self-contained as well:
		// no index reservation may outlive the snapshot it indexes.
		if err := it.releaseProbeIndexState(); err != nil {
			it.resourceCleanupErr = errors.Join(it.resourceCleanupErr, err)
		}
	}
}

func (it *streamJoinIterator) outputRightColumnCount() int {
	if it.rightRows == nil {
		return 0
	}
	count := len(it.rightRows.columns)
	if len(it.omitRightColumns) == 0 {
		return count
	}
	for _, column := range it.rightRows.columns {
		if _, omitted := it.omitRightColumns[column.Name]; omitted {
			count--
		}
	}
	return count
}

func (it *streamJoinIterator) outputFieldCount() int {
	return len(it.leftColumns) + it.outputRightColumnCount()
}

// transferRetainedReservations rebinds every live Join-owned allocation
// when an already-built streaming Join is resumed by a different evaluation
// context. initialize handles the build snapshot while the index is being
// constructed; after publication it returns early, so the steady-state
// iterator must explicitly move its retained owners on each new context.
func (it *streamJoinIterator) transferRetainedReservations(context *EvaluationContext) error {
	// A Join can retain allocations from different contexts after interrupted
	// cleanup or earlier partial lifecycle transitions. Submit the complete
	// token set as one transaction: per-owner transfers can otherwise leave a
	// mixed-owner Join when a later group fails destination admission.
	reservations := []*retainedByteReservation{
		it.materializedRightReservation,
		it.indexReservation,
		it.matchTrackingReservation,
		it.fallbackLeftKeyValuesReservation,
		it.outputReservation,
	}
	if it.pendingEquality != nil {
		reservations = append(reservations, it.pendingEquality.pendingReservation)
	}
	return transferRetainedReservations(reservations, context)
}

func (it *streamJoinIterator) tableIteratorHasPendingOutput() bool {
	if it == nil || it.closed || it.closeErr != nil && it.leftCloseComplete {
		// A completed probe Close diagnostic is replayed before any build-side
		// tail. It is a stable cleanup result, not a pending output checkpoint
		// that Materialize may skip over by issuing another Next demand.
		return false
	}
	return it.leftDone && it.trackRight && it.rightRows != nil &&
		it.rightTailIndex < len(it.rightRows.rows)
}

func (it *streamJoinIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	return it.next(ctx, false)
}

func (it *streamJoinIterator) nextOwned(ctx *EvaluationContext) (Value, bool, error) {
	return it.next(ctx, true)
}

func (it *streamJoinIterator) next(ctx *EvaluationContext, owned bool) (value Value, ok bool, resultErr error) {
	// Public output reservations are detached at publication; any returned
	// output token here is legacy diagnostic state and is not normally set.
	if it.publishedOutputReservation != nil {
		return Value{}, false, fmt.Errorf("previous owned Join output reservation was not released")
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if stats := it.stats; it.stats != nil {
		nodeID := it.nodeID
		started := time.Now()
		defer func() { stats.addOperatorElapsedAtNode("Join", nodeID, time.Since(started)) }()
	}
	// Closed diagnostics take precedence over caller cancellation.
	// Closed Next only replays the last Close attempt; explicit Close owns
	// retries for any child or resource cleanup that remains pending.
	if it.closed {
		// Once a permanent Next failure has been published, its aggregate is an
		// immutable result snapshot. Explicit Close may refresh cleanup history,
		// but it must not retroactively change what repeated Next replays.
		if it.terminalResultErr != nil {
			return Value{}, false, it.terminalResultErr
		}
		// A terminal operation error and completed cleanup diagnostics are
		// separate durable channels. Rebuild their public aggregate from those
		// channels on every closed Next: closedResultErr may have been populated
		// earlier by Close before the terminal operation cause was attached.
		// Replaying that earlier Close-only snapshot would silently drop the
		// probe/build Close failure (or the operation cause) on later Next calls.
		if it.terminalErr != nil {
			err := aggregateTableIteratorClosedResult(
				it.terminalErr, it.closeErr, it.pendingChildErr, it.closeCleanupErr,
			)
			err = cacheTableIteratorResult(&it.closedResultErr, err)
			return Value{}, false, err
		}
		err, _ := tableIteratorClosedNextResult(
			ctx, true, nil, it.closeErr, it.pendingChildErr, it.closeCleanupErr,
			&it.closedResultErr,
		)
		return Value{}, false, err
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	// EOF is durable. Complete the probe-side Close boundary before
	// publishing any right-tail rows, and keep a completed Close diagnostic
	// observable on every subsequent Next without invoking the child again.
	if it.leftDone && it.left != nil && !it.leftCloseComplete {
		// This preflight is a probe Close initiated by Next just like the
		// loadLeft EOF path. Retain that provenance after detaching the child:
		// a completed diagnostic remains replayable from an explicit Close.
		it.leftCloseAttemptedFromNext = true
		// This is also the first cleanup boundary for callers that enter with
		// leftDone already set. Clear stale Next-triggered deferrals so a
		// retained child can advance its own cleanup instead of replaying it.
		clearTableIteratorCloseAttemptedFromNext(it.left)
		attemptErr := closeTableIteratorOnceAttempt(&it.left, &it.closeErr)
		if attemptErr != nil {
			if it.left == nil {
				// The child relinquished its cleanup ownership but returned a
				// stable diagnostic. This preflight runs before next installs its
				// terminal-error defer, so finalize Join-owned reservations here.
				it.leftCloseComplete = true
				it.pendingChildErr = nil
				_ = it.Close()
				aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, it.closeCleanupErr)
				if aggregate != nil {
					it.closedResultErr = cacheTableIteratorResult(&it.closedResultErr, joinCleanupOnlyError{err: aggregate})
					// This is a completed cleanup-only result, not a pending Close attempt.
					// Direct streamJoinIterator callers retain completed Close
					// history at the explicit Close boundary. Parent validators
					// suppress the duplicate only after publishing this Next result.
					return Value{}, false, it.closedResultErr
				}
				return Value{}, false, nil
			}
			it.pendingChildErr = attemptErr
			return Value{}, false, joinCleanupOnlyError{err: fmt.Errorf("join probe iterator close: %w", attemptErr)}
		}
		it.pendingChildErr = nil
		if it.left == nil {
			it.leftCloseComplete = true
		} else if pending, stateErr := tableIteratorCleanupPendingSafely(it.left); stateErr != nil {
			return Value{}, false, joinCleanupOnlyError{err: errors.Join(
				fmt.Errorf("join probe iterator cleanup state: %w", stateErr),
				it.closeErr,
			)}
		} else if !pending {
			it.leftCloseComplete = true
		}
		if it.closeErr != nil {
			// The probe Close diagnostic is complete. Finalize Join-owned build
			// and index reservations before publishing the stable EOF result.
			_ = it.Close()
			aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, it.closeCleanupErr)
			if aggregate != nil {
				it.closedResultErr = joinCleanupOnlyError{err: aggregate}
				// This is a completed cleanup-only result, not a pending Close attempt.
				// Direct streamJoinIterator callers retain completed Close
				// history at the explicit Close boundary. Parent validators
				// suppress the duplicate only after publishing this Next result.
				return Value{}, false, it.closedResultErr
			}
			return Value{}, false, nil
		}
	}
	if it.leftDone && it.left == nil && it.leftCloseComplete && it.closeErr != nil {
		// A completed probe Close diagnostic is historical, not retryable.
		// The previous attempt may have detached the child but returned before
		// Join-owned reservations were finalized; close them before replay.
		_ = it.Close()
		aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, it.closeCleanupErr)
		if aggregate != nil {
			it.closedResultErr = joinCleanupOnlyError{err: aggregate}
			// Preserve the direct Join Close history. A public validating
			// wrapper that returns this cleanup-only result marks its own
			// one-shot suppression boundary in finish; the Join itself must
			// not consume the diagnostic on behalf of every caller.
			return Value{}, false, it.closedResultErr
		}
		return Value{}, false, nil
	}

	if it.initialized && !it.leftDone && it.hasPendingProbeWork() {
		// Move Join state only when resuming an in-flight probe checkpoint.
		// A clean boundary between emitted rows does not transfer the build
		// snapshot/index merely because the caller chose a new context: those
		// long-lived Join allocations keep their original owner until a real
		// retry handoff or final cleanup. This also keeps a parent Distinct
		// handoff scoped to its own index while preserving pending Join work.
		if err := it.transferRetainedReservations(ctx); err != nil {
			return Value{}, false, fmt.Errorf("Table.Join retained reservation transfer: %w", err)
		}
	}
	// Every terminal failure closes the probe source and drops retained build
	// state. The public validating iterator also caches the terminal error.
	cleanupOnlyResult := false
	defer func() {
		if resultErr == nil {
			return
		}
		if cleanupOnlyResult {
			// loadLeft can encounter a retryable probe Close failure while
			// the Join still has a right-side tail to emit. Surface that
			// attempt-local diagnostic without caching it as a completed Join
			// Close result; the next demand or explicit Close owns the retry.
			if !it.closed {
				return
			}
			// EOF already closed the iterator. Preserve its cleanup diagnostics
			// without promoting them into an execution terminal error or
			// retrying Close a second time in the same call.
			it.terminalErr = nil
			aggregate := aggregateTableIteratorClosedResult(nil, it.closeErr, it.pendingChildErr, it.closeCleanupErr)
			// Close cached the ordinary diagnostic before this deferred EOF
			// branch ran. Replace that cache with the typed cleanup-only result
			// so downstream streaming operators can distinguish EOF from a
			// terminal read failure while preserving stable replay identity.
			if aggregate != nil {
				it.closedResultErr = joinCleanupOnlyError{err: aggregate}
				resultErr = it.closedResultErr
				// Keep the completed probe Close diagnostic in Join's durable
				// Close history. The public validating wrapper owns suppression
				// when it has already published this same cleanup-only result;
				// a directly constructed streamJoinIterator must still expose
				// its completed diagnostic from an explicit Close.
			} else {
				resultErr = nil
			}
			return
		}
		// EOF probe cleanup failures are cleanup-only. Preserve the first
		// failed attempt for the caller; the next Next or explicit Close owns
		// the retry. Retrying here would hide a transient failure when the
		// second Close succeeds in the same call.
		// A probe EOF Close failure is attempt-local while the child still
		// reports pending cleanup. Do not let the generic terminal-error path
		// call Close again in this same Next and hide a transient first failure.
		// The explicit ownership marker is authoritative even if the error was
		// wrapped/aggregated by an intermediate iterator layer.
		if it.leftDone && it.pendingChildErr != nil {
			return
		}
		var cleanupErr joinCleanupOnlyError
		if errors.As(resultErr, &cleanupErr) {
			// A cleanup-only error is retryable only while the probe child
			// still owns unfinished cleanup. If EOF detached the child and
			// recorded leftCloseComplete, the diagnostic is completed and
			// terminal: close the Join now so build snapshots and index
			// reservations are released, then replay the stable diagnostic
			// from the closed iterator. Keeping the cleanup-only wrapper in
			// resultErr must not accidentally turn a completed child Close
			// into an indefinitely open Join.
			completedProbeClose := it.leftDone && it.left == nil &&
				it.leftCloseComplete && it.pendingChildErr == nil
			if !completedProbeClose {
				return
			}
		}
		// Context-scoped failures are retryable throughout the join, not just
		// while building the right-side index. Probe-key evaluation and
		// candidate comparison retain their cursors until the operation commits.
		// Keep the iterator alive so callers can retry with a fresh context.
		if isTransientEvaluationError(resultErr) {
			return
		}
		primaryErr := resultErr
		cleanupOnly := it.resourceCleanupErr != nil && resultErr == it.resourceCleanupErr
		if cleanupOnly {
			_ = it.Close()
			it.terminalErr = nil
			return
		}
		_ = it.Close()
		// Keep the stable terminal channel limited to the probe/read failure.
		// A completed probe Close diagnostic has its own durable closeErr
		// channel; folding it into terminalErr makes validating parents treat
		// the cleanup cause as part of the already-reported read failure and
		// subtract it from later explicit Close results.
		it.terminalErr = primaryErr
		aggregate := aggregateTableIteratorClosedResult(it.terminalErr, it.closeErr, it.pendingChildErr, it.closeCleanupErr)
		// The source factory's permanent initialization error can cross both
		// the materialization and Join Close boundaries. Collapse only a tree
		// whose leaves all identify that same cause; independent cleanup
		// failures remain a joined terminal result.
		aggregate = tableIteratorSingleUnderlyingError(aggregate)
		resultErr = cacheTableIteratorResult(&it.closedResultErr, aggregate)
		// Close may have cached the pre-normalized joined form during its own
		// boundary. Replace that snapshot with the normalized result returned
		// by this Next so repeated reads replay the original factory error.
		it.closedResultErr = resultErr
		if it.initErr != nil {
			// A permanent build initialization failure has its own stable
			// operation aggregate (including build-source cleanup). Probe Close
			// is an independent outer cleanup diagnostic: it is returned with
			// this first failure, but must not be appended to the cached build
			// terminal result on later Next calls.
			it.terminalResultErr = it.terminalErr
		} else {
			// Probe/read failures replay their completed Close diagnostics as
			// part of the stable terminal result.
			it.terminalResultErr = resultErr
		}
		// Next is about to publish this terminal result to its caller. Mark
		// the boundary only after Close has completed so the Close performed
		// above can still collect all cleanup diagnostics for that result.
		it.terminalErrReportedToClose = true
	}()
	if it.resourceCleanupErr != nil {
		return Value{}, false, it.resourceCleanupErr
	}
	if err := it.initialize(ctx); err != nil {
		return Value{}, false, err
	}
	for {
		if it.haveLeft {
			if err := it.prepareLeftKey(ctx); err != nil {
				return Value{}, false, err
			}
			for it.nextCandidate() {
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				ri := it.candidateRowIndex()
				right := it.rightRows.rows[ri]
				// Exact scalar-key buckets are collision-free: the type-tagged
				// encoded probe key is byte-for-byte equal to every build key in
				// this bucket. Re-reading lazy fields and invoking semantic
				// equality here would repeat work already completed during index
				// construction and probe-key extraction. Composite keys remain
				// on the semantic fallback path.
				equal := it.candidatesHashable
				if !it.candidatesHashable {
					var matchErr error
					equal, matchErr = it.compareFallbackCandidate(right, ctx)
					if matchErr != nil {
						return Value{}, false, fmt.Errorf("Table.Join left row %d right row %d: %w", it.leftIndex-1, ri, matchErr)
					}
				}
				// Key comparison can force lazy fields. Do not advance the candidate
				// cursor or publish match state if that work canceled this consumer.
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				if !equal {
					it.candidateIndex++
					it.resetPendingEquality()
					if it.stats != nil {
						it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{CandidatePairs: 1})
					}
					continue
				}
				// Construct the output before committing the candidate cursor. If
				// construction completes but the caller is canceled before publication,
				// retain the row and retry this same candidate on the next live turn.
				if it.kind != JoinKindLeftAnti && it.kind != JoinKindRightAnti && it.kind != JoinKindLeftSemi && it.kind != JoinKindRightSemi {
					if rowErr := it.reserveOutput(ctx, it.outputFieldCount()); rowErr != nil {
						return Value{}, false, rowErr
					}
					if !it.hasPendingOutput {
						row, rowErr := joinRecordWithCancellationDeferral(it.currentLeft, right, it.omitRightColumns, ctx)
						if rowErr != nil {
							return Value{}, false, rowErr
						}
						it.pendingOutput = row
						it.hasPendingOutput = true
					}
					// Keep a completed output row pending until the cancellation
					// checkpoint passes; a healthy retry can publish it unchanged.
					if err := ctx.HostContext().Err(); err != nil {
						return Value{}, false, err
					}
					row := it.pendingOutput
					it.pendingOutput = Value{}
					it.hasPendingOutput = false
					it.candidateIndex++
					it.resetPendingEquality()
					it.commitOutputReservation(owned)
					it.matched = true
					if it.trackRight {
						it.rightMatched[ri] = true
					}
					if it.stats != nil {
						it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{CandidatePairs: 1, Matches: 1})
					}
					if it.stats != nil {
						it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOut: 1, RowsOutObserved: true})
					}
					return row, true, nil
				}
				it.candidateIndex++
				it.resetPendingEquality()
				it.matched = true
				if it.trackRight {
					it.rightMatched[ri] = true
				}
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{CandidatePairs: 1, Matches: 1})
				}
				// Left Semi Join is an existence test: after the first match,
				// remaining rows in this key bucket cannot change the output.
				// Right Semi Join must continue scanning to mark every matching
				// build row for its later right-side emission.
				if it.kind == JoinKindLeftSemi {
					it.candidateIndex = len(it.candidates)
					if it.stats != nil {
						it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{ShortCircuitProbeRows: 1})
					}
				}
			}
			// Mark candidate telemetry observed only after this probe row's
			// candidate scan has completed. A cancellation during key extraction
			// or comparison must not turn a partial zero into a measured zero.
			if it.stats != nil {
				it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{CandidatePairsObserved: true})
				if it.kind == JoinKindLeftSemi {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{ShortCircuitProbeRowsObserved: true})
				}
			}
			left, matched := it.currentLeft, it.matched
			if matched && it.kind == JoinKindLeftSemi {
				it.haveLeft = false
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOut: 1, RowsOutObserved: true})
				}
				return left, true, nil
			}
			if !matched && it.kind == JoinKindLeftAnti {
				it.haveLeft = false
				it.commitOutputReservation(owned)
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{UnmatchedLeft: 1, RowsOut: 1, RowsOutObserved: true})
				}
				return left, true, nil
			}
			if !matched && (it.kind == JoinKindLeftOuter || it.kind == JoinKindFullOuter) {
				if err := it.reserveOutput(ctx, it.outputFieldCount()); err != nil {
					return Value{}, false, err
				}
				if !it.hasPendingOutput {
					row, err := joinRecordWithNullRightWithCancellationDeferral(left, it.rightRows.columns, it.omitRightColumns, ctx)
					if err != nil {
						return Value{}, false, err
					}
					it.pendingOutput = row
					it.hasPendingOutput = true
				}
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				row := it.pendingOutput
				it.pendingOutput = Value{}
				it.hasPendingOutput = false
				it.haveLeft = false
				it.commitOutputReservation(owned)
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{UnmatchedLeft: 1})
				}
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOut: 1, RowsOutObserved: true})
				}
				return row, true, nil
			}
			it.haveLeft = false
			if !matched && it.stats != nil {
				it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{UnmatchedLeft: 1})
			}
		}
		ok, err := it.loadLeft(ctx)
		if err != nil {
			// A completed EOF child Close is terminal for this Join. Unlike a
			// genuinely pending child cleanup, no later retry can change the
			// diagnostic; close Join-owned build/index reservations now. This
			// path is inside the terminal defer, so mark it as cleanup-only to
			// preserve the diagnostic without treating it as a source read error.
			var cleanupOnlyErr joinCleanupOnlyError
			if errors.As(err, &cleanupOnlyErr) && it.leftDone &&
				it.left == nil && it.leftCloseComplete && it.pendingChildErr == nil {
				// The validating probe may have completed its own Close and
				// detached itself before returning this cleanup-only diagnostic.
				// In that case Join's closeErr is still empty, so Close alone
				// would lose the only durable copy when cleanupOnlyResult's defer
				// rebuilds the closed diagnostic snapshot. Promote the completed
				// child diagnostic into Join's stable Close history first.
				it.closeErr = appendTableIteratorCloseError(it.closeErr, err)
				_ = it.Close()
				cleanupOnlyResult = true
			}
			return Value{}, false, err
		}
		if ok {
			continue
		}
		if !it.trackRight {
			// EOF is a completed zero-or-more output observation for this Join
			// stage, including the zero-row case.
			if it.stats != nil {
				it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOutObserved: true})
			}
			// Even joins without a right-side tail must close the probe source
			// when EOF is observed. Close is idempotent, and its error is
			// replayed by subsequent Next calls.
			if closeErr := it.Close(); closeErr != nil {
				cleanupOnlyResult = true
				return Value{}, false, closeErr
			}
			return Value{}, false, nil
		}
		for it.rightRows != nil && it.rightTailIndex < len(it.rightRows.rows) {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			i := it.rightTailIndex
			if it.kind == JoinKindRightSemi {
				if !it.rightMatched[i] {
					it.commitRightTailRow(i)
					if it.stats != nil {
						it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{UnmatchedRight: 1})
					}
					continue
				}
				// The emitted row is backed by the retained build snapshot. Give
				// the caller an independent output charge before advancing the tail;
				// Close may then release the snapshot without refunding this row.
				if err := it.reserveOutput(ctx, len(it.rightRows.columns)); err != nil {
					return Value{}, false, err
				}
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				row := it.rightRows.rows[i]
				it.commitRightTailRow(i)
				it.commitOutputReservation(owned)
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOut: 1, RowsOutObserved: true})
				}
				return row, true, nil
			}
			if it.rightMatched[i] {
				it.commitRightTailRow(i)
				continue
			}
			if it.kind == JoinKindRightAnti {
				if err := it.reserveOutput(ctx, len(it.rightRows.columns)); err != nil {
					return Value{}, false, err
				}
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, false, err
				}
				row := it.rightRows.rows[i]
				it.commitRightTailRow(i)
				it.commitOutputReservation(owned)
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{UnmatchedRight: 1})
				}
				if it.stats != nil {
					it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOut: 1, RowsOutObserved: true})
				}
				return row, true, nil
			}
			if err := it.reserveOutput(ctx, it.outputFieldCount()); err != nil {
				return Value{}, false, err
			}
			if !it.hasPendingOutput {
				row, err := joinRecordWithNullLeftWithCancellationDeferral(it.leftColumns, it.rightRows.rows[i], it.omitRightColumns, ctx)
				if err != nil {
					return Value{}, false, err
				}
				it.pendingOutput = row
				it.hasPendingOutput = true
			}
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			row := it.pendingOutput
			it.pendingOutput = Value{}
			it.hasPendingOutput = false
			it.commitRightTailRow(i)
			it.commitOutputReservation(owned)
			if it.stats != nil {
				it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{UnmatchedRight: 1})
			}
			if it.stats != nil {
				it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOut: 1, RowsOutObserved: true})
			}
			return row, true, nil
		}
		// Exhaustion is terminal for this iterator. Release the probe cursor
		// and retained build/index state now, and surface a close failure.
		if it.stats != nil {
			it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{RowsOutObserved: true})
		}
		if closeErr := it.Close(); closeErr != nil {
			cleanupOnlyResult = true
			return Value{}, false, closeErr
		}
		return Value{}, false, nil
	}
}

// chargeJoinOutputRecord reserves the owned Record/field-vector allocation
// before a streaming join constructs an emitted row.
func chargeJoinOutputRecord(context *EvaluationContext, fieldCount int) error {
	if context == nil {
		return ErrEvaluationByteLimit
	}
	if fieldCount < 0 || int64(fieldCount) > (int64(^uint64(0)>>1)-24)/24 {
		return fmt.Errorf("Table.Join output row size overflow")
	}
	return context.consumeBytes(24 + int64(fieldCount)*24)
}

func (it *streamJoinIterator) reserveOutput(ctx *EvaluationContext, fieldCount int) error {
	if it.outputReservation == nil {
		it.outputReservation = newRetainedByteReservation(ctx)
	}
	if err := it.outputReservation.Transfer(ctx); err != nil {
		return err
	}
	if it.outputReservation.Bytes() > 0 {
		return nil
	}
	if ctx == nil {
		return ErrEvaluationByteLimit
	}
	if fieldCount < 0 || int64(fieldCount) > (int64(^uint64(0)>>1)-24)/24 {
		return fmt.Errorf("Table.Join output row size overflow")
	}
	bytes := int64(24) + int64(fieldCount)*24
	if err := it.outputReservation.Reserve(bytes); err != nil {
		return err
	}
	return nil
}

// commitOutputReservation transfers the successful output charge to the
// iterator's current-row owner. Owned child reads keep the published-row
// handoff; public reads retain the token locally until the next Next or Close.
func (it *streamJoinIterator) commitOutputReservation(owned bool) {
	if it.outputReservation == nil {
		return
	}
	if owned {
		it.publishedOutputReservation = it.outputReservation
	} else {
		// A public Next caller owns the emitted row after publication. Detach
		// the charge so later EOF/Close cleanup cannot refund caller memory.
		it.outputReservation.Detach()
	}
	it.outputReservation = nil
}

// releasePublishedRowReservation returns the Join output charge when a parent
// consumes the emitted row as temporary input rather than publishing it to a
// caller. The token remains attached until this explicit ownership handoff.
func (it *streamJoinIterator) releasePublishedRowReservation() error {
	return releaseJoinReservation(&it.publishedOutputReservation, "join published output reservation release")
}

// releaseOutputReservation refunds a provisional charge for an output row
// that was never emitted (for example after Close).
func (it *streamJoinIterator) releaseOutputReservation() error {
	return releaseJoinReservation(&it.outputReservation, "join pending output reservation release")
}

type joinCleanupOnlyError struct {
	err error
}

func (e joinCleanupOnlyError) Error() string { return e.err.Error() }
func (e joinCleanupOnlyError) Unwrap() error { return e.err }

func joinRecordWithCancellationDeferral(left, right Value, omitRightColumns map[string]struct{}, ctx *EvaluationContext) (Value, error) {
	if ctx != nil {
		restore := ctx.deferPostCancellationForCallback()
		defer restore()
	}
	return joinRecord(left, right, omitRightColumns, ctx)
}
func joinRecordWithNullRightWithCancellationDeferral(left Value, columns []TableColumn, omitRightColumns map[string]struct{}, ctx *EvaluationContext) (Value, error) {
	if ctx != nil {
		restore := ctx.deferPostCancellationForCallback()
		defer restore()
	}
	return joinRecordWithNullRight(left, columns, omitRightColumns, ctx)
}
func joinRecordWithNullLeftWithCancellationDeferral(columns []TableColumn, right Value, omitRightColumns map[string]struct{}, ctx *EvaluationContext) (Value, error) {
	if ctx != nil {
		restore := ctx.deferPostCancellationForCallback()
		defer restore()
	}
	return joinRecordWithNullLeft(columns, right, omitRightColumns, ctx)
}
func tableRowKeyWithCancellationDeferral(row Value, keys []string, ctx *EvaluationContext) (string, bool, error) {
	if ctx != nil {
		restore := ctx.deferPostCancellationForCallback()
		defer restore()
	}
	return tableRowKey(row, keys, ctx)
}

// tableRowKeyWithCallbackCompletion commits each successfully evaluated lazy
// build-key field before the Join observes host cancellation. The snapshot is
// retained across a canceled index build, so retries must reuse completed
// field thunks rather than invoking user callbacks again.
func tableRowKeyWithCallbackCompletion(row Value, keys []string, ctx *EvaluationContext) (string, bool, error) {
	key, canHash, _, _, err := tableRowKeyWithCallbackCompletionAndValues(row, keys, ctx, false)
	return key, canHash, err
}

// tableRowKeyWithCallbackCompletionAndValues also returns the lazy key fields
// visited before the first non-hashable value. The caller may publish those
// values into a retained fallback cache after reserving its storage, avoiding
// a second Force of already-completed one-shot field thunks.
func tableRowKeyWithCallbackCompletionAndValues(row Value, keys []string, ctx *EvaluationContext, captureVisited bool) (string, bool, []Value, []bool, error) {
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if row.kind != KindRecord || row.lazyFields == nil {
		key, canHash, err := tableRowKey(row, keys, ctx)
		return key, canHash, nil, nil, err
	}
	var visitedValues []Value
	var visitedReady []bool
	if captureVisited {
		visitedValues = make([]Value, len(keys))
		visitedReady = make([]bool, len(keys))
	}
	var builder strings.Builder
	builder.Grow(tableKeyBuilderInitialCapacity(len(keys)))
	for keyIndex, name := range keys {
		var value Value
		found := false
		for _, field := range row.lazyFields {
			if field.Name != name {
				continue
			}
			if field.Thunk == nil {
				return "", false, nil, nil, ErrInvalidThunk
			}
			resolved, err := field.Thunk.ForceWithCallbackCompletion(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					if completed, ok := field.Thunk.CompletedValue(); ok {
						resolved = completed
						err = nil
					}
				}
				if err != nil {
					return "", false, nil, nil, err
				}
			}
			value = resolved
			found = true
			break
		}
		if !found {
			return "", false, nil, nil, fmt.Errorf("join key %q missing from row", name)
		}
		if captureVisited {
			visitedValues[keyIndex] = value
			visitedReady[keyIndex] = true
		}
		ok, err := writeTableValueKey(&builder, value)
		if err != nil {
			return "", false, nil, nil, err
		}
		if !ok {
			return "", false, visitedValues, visitedReady, nil
		}
	}
	return builder.String(), true, visitedValues, visitedReady, nil
}

// joinFieldsWithCallbackCompletion lets a lazy field publish its own
// successful thunk result when that callback cancels the host context. The
// enclosing join still checks cancellation before publishing the assembled row.
func joinFieldsWithCallbackCompletion(value Value, ctx *EvaluationContext) ([]RecordField, error) {
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if value.kind == KindRecord && value.lazyFields != nil {
		fields := make([]RecordField, 0, len(value.lazyFields))
		for _, field := range value.lazyFields {
			if field.Thunk == nil {
				return nil, ErrInvalidThunk
			}
			resolved, err := field.Thunk.ForceWithCallbackCompletion(ctx)
			if err != nil {
				// A callback can finish and publish its value concurrently with
				// cancellation becoming observable to the caller. Prefer the
				// thunk's committed value when the failure is context-scoped;
				// the Join will retain the assembled row before its own explicit
				// cancellation checkpoint. Incomplete thunks remain retryable.
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					if completed, ok := field.Thunk.CompletedValue(); ok {
						resolved = completed
						err = nil
					}
				}
				if err != nil {
					return nil, err
				}
			}
			fields = append(fields, RecordField{Name: field.Name, Value: resolved})
		}
		return fields, nil
	}
	// The other side may already be materialized. If a lazy callback on
	// the first side canceled the host context, copy those completed fields
	// inside the enclosing join completion boundary instead of aborting row
	// construction before the pending output can be retained.
	return joinRemainingFieldsWithContext(value, ctx)
}

func joinLazyRecordFields(value Value, context *EvaluationContext) ([]LazyRecordField, error) {
	if value.kind != KindRecord {
		return nil, fmt.Errorf("join output expected record, got kind %d", value.kind)
	}
	if value.lazyFields != nil {
		fields := append([]LazyRecordField(nil), value.lazyFields...)
		for _, field := range fields {
			if field.Thunk == nil {
				return nil, ErrInvalidThunk
			}
		}
		return fields, nil
	}
	fields, ok := value.Fields()
	if !ok {
		var err error
		fields, err = value.FieldsWithContext(context)
		if err != nil {
			return nil, err
		}
	}
	lazyFields := make([]LazyRecordField, len(fields))
	for index, field := range fields {
		fieldValue := field.Value
		lazyFields[index] = LazyRecordField{
			Name: field.Name,
			Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return fieldValue, nil
			}),
		}
	}
	return lazyFields, nil
}

func joinNullLazyField(name string) LazyRecordField {
	return LazyRecordField{
		Name: name,
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NullValue(), nil
		}),
	}
}

func joinRecord(left, right Value, omitRightColumns map[string]struct{}, ctx *EvaluationContext) (Value, error) {
	// Preserve source thunks in the joined row. Join has already evaluated its
	// key dependencies; eagerly forcing every remaining field here defeats
	// downstream Filter/Project laziness and executes payload callbacks for
	// rows that may never be observed.
	if left.lazyFields != nil || right.lazyFields != nil {
		leftFields, err := joinLazyRecordFields(left, ctx)
		if err != nil {
			return Value{}, err
		}
		rightFields, err := joinLazyRecordFields(right, ctx)
		if err != nil {
			return Value{}, err
		}
		fields := make([]LazyRecordField, 0, len(leftFields)+len(rightFields))
		fields = append(fields, leftFields...)
		for _, field := range rightFields {
			if _, omitted := omitRightColumns[field.Name]; omitted {
				continue
			}
			fields = append(fields, field)
		}
		return lazyRecordValue(fields), nil
	}

	lf, err := joinFieldsWithCallbackCompletion(left, ctx)
	if err != nil {
		return Value{}, err
	}
	rf, err := joinFieldsWithCallbackCompletion(right, ctx)
	if err != nil {
		return Value{}, err
	}
	fields := make([]RecordField, 0, len(lf)+len(rf))
	fields = append(fields, lf...)
	if len(omitRightColumns) == 0 {
		fields = append(fields, rf...)
		return RecordValue(fields...)
	}
	for _, field := range rf {
		if _, omitted := omitRightColumns[field.Name]; omitted {
			continue
		}
		fields = append(fields, field)
	}
	return RecordValue(fields...)
}

// joinRemainingFieldsWithContext completes a record already started inside a
// completion-boundary deferral. If the first side's lazy fields canceled the
// caller, a materialized remaining side can still be copied; forcing new lazy
// work remains forbidden until a healthy retry.
func joinRemainingFieldsWithContext(value Value, ctx *EvaluationContext) ([]RecordField, error) {
	// Materialized records need no evaluation budget or lazy callback. Copy
	// their immutable fields even after a sibling callback canceled the host
	// context; the enclosing Join performs the cancellation checkpoint before
	// publishing the completed output. Lazy records still go through the
	// context-aware path and cannot start new work after cancellation.
	if fields, ok := value.Fields(); ok {
		return fields, nil
	}
	return value.FieldsWithContext(ctx)
}
func joinRecordWithNullRight(left Value, columns []TableColumn, omitRightColumns map[string]struct{}, ctx *EvaluationContext) (Value, error) {
	if left.lazyFields != nil {
		fields, err := joinLazyRecordFields(left, ctx)
		if err != nil {
			return Value{}, err
		}
		fields = append([]LazyRecordField(nil), fields...)
		for _, column := range columns {
			if _, omitted := omitRightColumns[column.Name]; omitted {
				continue
			}
			fields = append(fields, joinNullLazyField(column.Name))
		}
		return lazyRecordValue(fields), nil
	}
	fields, err := joinFieldsWithCallbackCompletion(left, ctx)
	if err != nil {
		return Value{}, err
	}
	fields = append([]RecordField(nil), fields...)
	for _, column := range columns {
		if _, omitted := omitRightColumns[column.Name]; omitted {
			continue
		}
		fields = append(fields, RecordField{Name: column.Name, Value: NullValue()})
	}
	return RecordValue(fields...)
}
func joinRecordWithNullLeft(columns []TableColumn, right Value, omitRightColumns map[string]struct{}, ctx *EvaluationContext) (Value, error) {
	if right.lazyFields != nil {
		rightFields, err := joinLazyRecordFields(right, ctx)
		if err != nil {
			return Value{}, err
		}
		if len(omitRightColumns) == 0 {
			fields := make([]LazyRecordField, 0, len(columns)+len(rightFields))
			for _, column := range columns {
				fields = append(fields, joinNullLazyField(column.Name))
			}
			fields = append(fields, rightFields...)
			return lazyRecordValue(fields), nil
		}
		rightByName := make(map[string]LazyRecordField, len(rightFields))
		for _, field := range rightFields {
			rightByName[field.Name] = field
		}
		fields := make([]LazyRecordField, 0, len(columns)+len(rightFields))
		for _, column := range columns {
			if _, coalesced := omitRightColumns[column.Name]; coalesced {
				field, found := rightByName[column.Name]
				if !found {
					return Value{}, fmt.Errorf("join right row is missing coalesced column %q", column.Name)
				}
				fields = append(fields, field)
				continue
			}
			fields = append(fields, joinNullLazyField(column.Name))
		}
		for _, field := range rightFields {
			if _, omitted := omitRightColumns[field.Name]; omitted {
				continue
			}
			fields = append(fields, field)
		}
		return lazyRecordValue(fields), nil
	}
	rf, err := joinFieldsWithCallbackCompletion(right, ctx)
	if err != nil {
		return Value{}, err
	}
	if len(omitRightColumns) == 0 {
		fields := make([]RecordField, 0, len(columns)+len(rf))
		for _, column := range columns {
			fields = append(fields, RecordField{Name: column.Name, Value: NullValue()})
		}
		fields = append(fields, rf...)
		return RecordValue(fields...)
	}
	rightFields := make(map[string]Value, len(rf))
	for _, field := range rf {
		rightFields[field.Name] = field.Value
	}
	fields := make([]RecordField, 0, len(columns)+len(rf))
	for _, column := range columns {
		if _, coalesced := omitRightColumns[column.Name]; coalesced {
			fields = append(fields, RecordField{Name: column.Name, Value: rightFields[column.Name]})
			continue
		}
		fields = append(fields, RecordField{Name: column.Name, Value: NullValue()})
	}
	for _, field := range rf {
		if _, omitted := omitRightColumns[field.Name]; omitted {
			continue
		}
		fields = append(fields, field)
	}
	return RecordValue(fields...)
}

// A probe EOF Close failure is an attempt-local cleanup error. Report it as
// retryable to validating parents so they do not terminalize the Join and call
// Close a second time while propagating the same Next result.
func (it *streamJoinIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && it.leftDone && it.pendingChildErr != nil
}

// Close releases the probe iterator. It is idempotent so callers may close
// after exhaustion, cancellation, or an earlier error without double-closing
// the underlying source.
func (it *streamJoinIterator) tableIteratorCleanupPending() bool {
	return it.left != nil ||
		it.leftRowOwned ||
		it.materializedRightReservation != nil ||
		it.fallbackLeftKeyValuesReservation != nil ||
		it.outputReservation != nil ||
		it.publishedOutputReservation != nil ||
		it.returnedOutputReservation != nil ||
		it.indexReservation != nil ||
		it.matchTrackingReservation != nil ||
		(it.pendingEquality != nil && it.pendingEquality.hasPendingCleanup())
}

func (it *streamJoinIterator) Close() error {
	// A prior Next/Close may have cached a completed probe-Close diagnostic.
	// Explicit Close is a fresh cleanup boundary: rebuild its result from the
	// current ownership channels so a completed, already-published diagnostic
	// is not replayed after the child has detached. Permanent Next failures
	// remain immutable in terminalResultErr and are replayed independently.
	it.closedResultErr = nil
	// The right-tail cursor is a committed-output checkpoint, not disposable
	// build state. Preserve it across every Close attempt, including cleanup
	// failures surfaced by the next demand after the final row was published.
	committedRightTailIndex := it.rightTailIndex
	// Snapshot only retryable child-attempt state before Close mutates
	// nested wrappers. The child's completed channel is independent history
	// and must survive a sibling reservation-refund retry.
	priorLeftPendingAttemptDiagnostic := tableIteratorPendingCloseAttemptDiagnostic(it.left)
	// Preserve completed child history across retries even if a nested owner
	// detaches its internal source and clears the live diagnostic path while
	// repairing a sibling reservation. This snapshot is kept separate from
	// the attempt-only channel so it cannot be retired with a retry handoff.
	priorLeftCompletedDiagnostic := tableIteratorCompletedCloseDiagnostic(it.left)
	leftCompletedDiagnostic := priorLeftCompletedDiagnostic
	var priorEqualityCompletedDiagnostic error
	if it.pendingEquality != nil {
		priorEqualityCompletedDiagnostic = appendTableIteratorCloseError(
			it.pendingEquality.cleanupErr, it.pendingEquality.terminalErr,
		)
	}
	if !it.closed {
		it.closed = true
		// Drop retained data references immediately, but keep reservation
		// owners reachable until every refund has succeeded.
		it.right = nil
		it.leftKeys = nil
		it.rightKeys = nil
		it.leftColumns = nil
		it.omitRightColumns = nil
		it.rightRows = nil
		it.materializedRight = nil
		it.buckets = nil
		it.fallbackRows = nil
		it.rightMatched = nil
		it.candidates = nil
		it.currentLeft = Value{}
		it.fallbackLeftKeyReplayFields = nil
		it.pendingOutput = Value{}
		it.hasPendingOutput = false
		it.leftKeyPending = false
		it.haveLeft = false
		it.leftDone = false
		it.matched = false
		it.trackRight = false
		it.stats = nil
		it.nodeID = ""
		// Keep committed tail cursors stable across cleanup retries. In particular,
		// a final right-tail row may already have been published before a retained
		// reservation refund fails; Close must not rewind that committed position.
		it.candidateIndex = 0
	}
	// The current probe row is an owned child output. Return its published
	// reservation before closing/detaching the child; otherwise a successful
	// child Close could discard the only handle needed to refund that row.
	// On refund failure keep both the ownership flag and child attached so a
	// later Close can retry the exact same handoff.
	var leftRowReleaseErr error
	if it.leftRowOwned {
		leftRowReleaseErr = releaseOwnedTableIteratorRow(it.left)
		if leftRowReleaseErr == nil {
			it.leftRowOwned = false
		}
	}
	// Child cleanup is independent of returning the currently published
	// row reservation. Attempt it even when that refund fails so leaf Close
	// diagnostics and unrelated child resources are not skipped. Use a
	// temporary ownership slot: if Close detaches the child while the row
	// refund is still pending, retain the original child handle so the row
	// release can be retried against its validator on the next Close.
	if it.left != nil && !it.leftCloseComplete {
		child := it.left
		it.pendingChildErr = closeTableIteratorOnceAttempt(&child, &it.closeErr)
		// A nested validator can finish its source Close while retaining an
		// independent published-row refund token. In that state the validator
		// remains attached, but its completed-diagnostic channel is already
		// durable. Snapshot that channel at the Join ownership boundary before
		// a later refund retry can detach the validator and clear its internals.
		// The helper deliberately excludes pending-attempt/probe diagnostics.
		completedChildDiagnostic := tableIteratorCompletedCloseDiagnostic(it.left)
		// A child can complete one independent cleanup obligation (and
		// publish its permanent Close diagnostic) while retaining a sibling
		// reservation refund. Keep that newly completed history even though
		// the child remains attached. The post-Close channel can also contain
		// this attempt's retryable failure, so subtract only the attempt
		// snapshot below rather than replacing the channel with its pre-call
		// value; doing the latter loses permanent diagnostics first observed
		// during a partially successful Close.
		// Do not subtract the full pending handoff from completed history.
		// That aggregate can contain a permanent child Close diagnostic which
		// completed independently of the retryable reservation refund. Only
		// the attempt-only snapshot below is eligible for retirement.
		// The first pending attempt may already have been copied into Join's
		// own durable cache while the child was still attached. Retire that
		// exact handoff before recording the completing retry's diagnostics.
		it.closeErr = removeTableIteratorRetryAttemptCause(it.closeErr, priorLeftPendingAttemptDiagnostic)
		// Retire only the retryable attempt snapshot. The full handoff can
		// also contain a permanent completed child Close diagnostic; removing
		// that aggregate would erase stable history when a sibling refund is
		// repaired on this retry.
		it.closeErr = removeTableIteratorCleanupStateProbeError(it.closeErr)
		// The child can still be pending after Close returns an error or its
		// cleanup-state probe panics. Its completed-diagnostic view may include
		// a cached copy of that in-flight attempt through a nested wrapper.
		// Snapshot only diagnostics outside the child's current retry channel;
		// the failed Close and synthetic probe belong to this attempt and must
		// disappear if the next Close completes ownership.
		completedChildDiagnostic = removeTableIteratorRetryAttemptCause(
			completedChildDiagnostic,
			tableIteratorPendingCloseAttemptDiagnostic(it.left),
		)
		completedChildDiagnostic = removeTableIteratorCleanupStateProbeError(completedChildDiagnostic)
		// Filter only the post-call view: the pre-call snapshot is already
		// known completed history and must not be removed even if a nested
		// wrapper's attempt snapshot overlaps its cached permanent diagnostic.
		completedChildDiagnostic = appendTableIteratorCloseError(
			completedChildDiagnostic,
			priorLeftCompletedDiagnostic,
		)
		leftCompletedDiagnostic = completedChildDiagnostic
		it.closeErr = appendTableIteratorCloseError(it.closeErr, completedChildDiagnostic)
		if child == nil {
			it.leftCloseComplete = true
		}
		if leftRowReleaseErr == nil || child != nil {
			it.left = child
		}
	}
	// A successfully closed child may remain attached only while its owned
	// probe-row refund still needs the original validator handle. Detach it
	// once that refund succeeds, without invoking child Close a second time.
	if it.leftCloseComplete && !it.leftRowOwned {
		it.left = nil
	}

	// A failed nested equality cleanup remains owned by the Join and is retried
	// on every Close call. Do not clear the equality checkpoint until all
	// nested table cursors have relinquished ownership.
	var equalityAttemptErr error
	if it.pendingEquality != nil {
		equalityCleanupErr := it.pendingEquality.Close()
		if !it.pendingEquality.hasPendingCleanup() {
			// Equality.Close returns only this attempt's retryable failures.
			// Completed nested leaf Close diagnostics live separately in
			// cleanupErr; preserve them before resetting the equality owner.
			it.closeErr = appendTableIteratorCloseError(
				it.closeErr, it.pendingEquality.cleanupErr,
			)
			it.resetPendingEquality()
			it.closeErr = appendTableIteratorCloseError(it.closeErr, equalityCleanupErr)
		} else {
			equalityAttemptErr = equalityCleanupErr
		}
	}

	// Cleanup failures are attempt-local. Keep them separate from the
	// permanent upstream Close error so a successful refund retry clears only
	// the cleanup failure, never the source error.
	it.closeCleanupErr = nil
	it.resourceCleanupErr = nil
	cleanupErr := joinTableIteratorCloseErrors(
		leftRowReleaseErr,
		releaseJoinReservation(&it.materializedRightReservation, "join build snapshot reservation release"),
		equalityAttemptErr,
		it.clearFallbackLeftKeyValues(),
		it.releaseOutputReservation(),
		releaseJoinReservation(&it.publishedOutputReservation, "join published output reservation release"),
		releaseJoinReservation(&it.returnedOutputReservation, "join returned output reservation release"),
		releaseJoinReservation(&it.indexReservation, "join hash index reservation release"),
		releaseJoinReservation(&it.matchTrackingReservation, "join match tracking reservation release"),
	)
	if cleanupErr != nil {
		cleanupErr = fmt.Errorf("%w: Join retained resource cleanup: %w", ErrTableRetainedResourceCleanup, cleanupErr)
	}
	it.closeCleanupErr = cleanupErr
	closeTerminalErr := it.terminalErr
	if it.terminalErrReportedToClose {
		closeTerminalErr = nil
		// Next published the terminal aggregate only after its automatic Close
		// completed, and that aggregate included the complete closeErr snapshot.
		// closeErr therefore contains no unfinished owner: retryable child and
		// reservation failures live in pendingChildErr/closeCleanupErr. Retire
		// the completed channel as a whole instead of trying to subtract the
		// terminal aggregate (which is a superset of closeErr and cannot match
		// any individual joined cause reliably).
		// The terminal aggregate may include completed left-child Close
		// history as well as the terminal read error. Preserve independently
		// completed child diagnostics unless the entire Join closeErr was
		// already included in the Next result. A pure probe Close failure can
		// itself be the terminal result (for example FillUp EOF): replaying the
		// same closeErr from this later explicit Close would report one completed
		// cleanup event twice. Subtract only that fully published snapshot.
		publishedCleanupResult := it.terminalResultErr
		if publishedCleanupResult == nil {
			publishedCleanupResult = it.closedResultErr
		}
		if it.terminalErr == nil && it.closeErr != nil &&
			sameTableIteratorCloseCauses(publishedCleanupResult, it.closeErr) {
			it.closeErr = nil
		}
		// Keep any remaining completed history already reconciled into Join.closeErr
		// by earlier Close attempts. The probe child may have been detached after
		// its own Close completed, in which case a fresh completed-history snapshot
		// is nil even though Join still owns an independent durable leaf error.
		if it.terminalErr == nil && sameTableIteratorCloseCauses(publishedCleanupResult, leftCompletedDiagnostic) {
			leftCompletedDiagnostic = nil
		}
		it.closeErr = appendTableIteratorCloseError(it.closeErr, leftCompletedDiagnostic)
		it.closeErr = appendTableIteratorCloseError(
			it.closeErr, priorEqualityCompletedDiagnostic,
		)
		// A child handoff may retain the already-reported terminal cause
		// inside joinCleanupOnlyError. That wrapper is an explicit cleanup
		// classification boundary, so filter its payload rather than keeping
		// the whole wrapper as an apparently independent pending failure.
		it.pendingChildErr = removeTableIteratorCloseCauseFromCleanupOnly(it.pendingChildErr, it.terminalErr)
	}
	// FillUp may complete its probe-source Close during Next and publish
	// that exact cleanup diagnostic through the outer Join result. In this
	// special EOF path terminalErrReportedToClose is intentionally false,
	// but the completed-fill-up marker still proves closeErr was already
	// reported. Retire only an exact match; preserve any independent Join or
	// child cleanup history that was not part of the published result.
	if it.completedFillUpCloseReported && it.closeErr != nil &&
		sameTableIteratorCloseCauses(it.closedResultErr, it.closeErr) {
		it.closeErr = nil
	}
	aggregate := aggregateTableIteratorClosedResult(closeTerminalErr, it.closeErr, it.pendingChildErr, it.closeCleanupErr)
	// The aggregate helper may normalize/flatten nested cleanup diagnostics.
	// Preserve the public retryable-cleanup classification whenever this Join
	// still owns a retained reservation, even if an earlier child diagnostic
	// became the aggregate's leading error during a partial Close retry.
	if aggregate != nil && it.tableIteratorCleanupPending() && !errors.Is(aggregate, ErrTableRetainedResourceCleanup) {
		aggregate = fmt.Errorf("%w: Join retained resource cleanup: %w", ErrTableRetainedResourceCleanup, aggregate)
	}
	// Cleanup may discard the build snapshot, but it must never rewind an
	// already-published right-tail row.
	it.rightTailIndex = committedRightTailIndex
	return cacheTableIteratorResult(&it.closedResultErr, aggregate)
}

// nextCandidate reports whether the current left row has another right-side
// candidate. Hashed joins traverse the bucket; semantic fallback scans the
// already-buffered right rows by index without allocating candidate storage.
func (it *streamJoinIterator) nextCandidate() bool {
	// Left semi join is an existence test for each probe row. Once one
	// candidate matches, scanning the remainder cannot change the output.
	if it.kind == JoinKindLeftSemi && it.matched {
		return false
	}
	if it.strategy == JoinStrategyNestedLoop {
		return it.rightRows != nil && it.candidateIndex < len(it.rightRows.rows)
	}
	return it.candidateIndex < len(it.candidates)
}

// hasPendingProbeWork reports whether the current probe row still has
// committed or provisional work that a retry must resume. haveLeft alone is
// not sufficient: after the last candidate matched, the completed probe row
// remains cached until the next Next call advances the source.
func (it *streamJoinIterator) hasPendingProbeWork() bool {
	return it.leftKeyPending ||
		it.hasPendingOutput ||
		it.pendingEquality != nil ||
		(it.haveLeft && it.nextCandidate()) ||
		it.outputReservation != nil ||
		it.publishedOutputReservation != nil ||
		it.returnedOutputReservation != nil
}

func (it *streamJoinIterator) candidateRowIndex() int {
	if it.strategy == JoinStrategyNestedLoop {
		return it.candidateIndex
	}
	return it.candidates[it.candidateIndex]
}

// nullableJoinColumns adjusts declared types for columns that may be null
// because an outer/anti join synthesizes the missing side of a result row.
func nullableJoinColumns(columns []TableColumn) []TableColumn {
	result := cloneTableColumns(columns)
	for i := range result {
		column := &result[i]
		// Outer joins materialize every output field, synthesizing null for
		// rows whose source side is absent. The output field is therefore
		// Required even when the input-side field was Optional.
		column.Optional = false
		if column.Type != nil {
			if column.Type.Kind != semantic.TypeNullable {
				inner := cloneType(*column.Type)
				wrapped := semantic.Type{Kind: semantic.TypeNullable, Item: &inner}
				column.Type = &wrapped
			}
			// Structural metadata is authoritative when present. This also
			// repairs stale legacy names on already-nullable columns.
			column.TypeName = column.Type.String()
			continue
		}
		// Legacy schemas may intentionally carry only TypeName. Preserve that
		// representation instead of synthesizing structural metadata during a
		// nullable projection; callers that supplied Type keep structural types.
		// The suffix operation is idempotent.
		if column.TypeName != "" && !strings.HasSuffix(column.TypeName, "?") {
			column.TypeName += "?"
		}
	}
	return result
}
