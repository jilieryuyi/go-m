package runtime

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"sync"
	"time"
	"unsafe"

	"github.com/jilieryuyi/go-m/semantic"
)

// distinctFallbackEntryBytes accounts for one retained Value slot plus a
// conservative allowance for slice capacity growth and allocator rounding.
// The referenced row payload is already owned by the upstream value graph and
// is deliberately not charged again here.
const distinctFallbackEntryBytes = int64(unsafe.Sizeof(Value{}))*2 + 64

var errTableDistinctComparerRetry = errors.New("Table.Distinct comparer callback is retryable")

var ErrTableMaterializationLimit = errors.New("table materialization limit exceeded")
var ErrTableRetainedResourceCleanup = errors.New("table retained resource cleanup failed")

// TableRowIterator yields one record at a time. Each iterator is a single-consumer
// object: callers must not invoke Next concurrently, or race Next against Close.
// Implementations must remain safe to close after exhaustion, cancellation, or
// an earlier error. A caller that needs parallel traversal must create a distinct
// iterator from the owning Table for each worker.
type TableRowIterator interface {
	Next(context *EvaluationContext) (Value, bool, error)
	Close() error
}

// TableIteratorFactory creates an independent iterator for each table
// traversal. A factory must not share mutable cursor state between calls. The
// factory itself must be safe for concurrent invocation if its Table is traversed
// concurrently; returned iterators remain single-consumer objects.
type TableIteratorFactory func() (TableRowIterator, error)

type sliceTableIterator struct {
	rows  []Value
	index int
}

func (it *sliceTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context != nil {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		// An empty materialized table has no final row to trigger the normal
		// release path. EOF is nevertheless a completed ownership boundary:
		// drop the iterator's slice reference before reporting exhaustion.
		it.rows = nil
		it.index = 0
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	if it.index >= len(it.rows) {
		// The final row has been copied into the return value. The iterator
		// no longer needs to retain the source slice while the caller works
		// with that row (the owning materialized Table keeps its own slice).
		it.rows = nil
		it.index = 0
	}
	return row, true, nil
}
func (it *sliceTableIterator) Close() error {
	// Drop the iterator's references to materialized rows as soon as its
	// consumer finishes. The backing table owns its own slice header.
	it.rows = nil
	it.index = 0
	return nil
}

// Materialized row slices are the complete retained state of this leaf
// iterator. Expose its release state so validating/parent wrappers can detach
// it after Close instead of conservatively retrying a stateless Close forever.
func (it *sliceTableIterator) tableIteratorCleanupPending() bool {
	return it.rows != nil
}

// Materialized tables bypass row normalization in Table.Iterate based on
// their nil iteratorFactory. A slice iterator returned by a lazy factory is
// still an arbitrary source and must pass through schema/type validation.

// invokeTableIteratorCallback converts panics from lazy table callbacks into
// ordinary evaluation errors. Iterator wrappers can then run their existing
// terminal-error and upstream Close paths instead of leaking retained state.
func invokeTableIteratorCallback(function, argument Value, context *EvaluationContext, operation string) (result Value, resultErr error) {
	result, _, resultErr = invokeTableIteratorCallbackWithEntry(function, argument, context, operation)
	return result, resultErr
}

// invokeTableIteratorCallbackWithEntry also reports whether the callback
// crossed budget admission. Statistics must only count actual evaluations,
// while a rejected argument tuple never entered the user callback.
func invokeTableIteratorCallbackWithEntry(function, argument Value, context *EvaluationContext, operation string) (Value, bool, error) {
	return invokeTableIteratorCallbackWithEntryBudget(function, argument, context, operation, false)
}

// invokeTableIteratorCallbackWithEntryPrecharged consumes a callback tuple
// whose budget was admitted before the upstream iterator advanced. This keeps
// a rejected predicate argument from retaining source schema/row charges.
func invokeTableIteratorCallbackWithEntryPrecharged(function, argument Value, context *EvaluationContext, operation string) (Value, bool, error) {
	return invokeTableIteratorCallbackWithEntryBudget(function, argument, context, operation, true)
}

// invokeTableIteratorCallbackWithEntryScoped gives callers an explicitly
// temporary callback-argument budget. Unlike the retained-budget helpers,
// this helper refunds its tuple on every exit, including callback errors and
// panics. Stateful lazy iterators must use the owner-backed helper instead.
func invokeTableIteratorCallbackWithEntryScoped(function, argument Value, context *EvaluationContext, operation string) (result Value, entered bool, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(int64(unsafe.Sizeof(Value{}))); err != nil {
		return Value{}, false, fmt.Errorf("%s arguments: %w", operation, err)
	}
	defer func() {
		if err := reservation.Release(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s arguments: scoped callback tuple release: %w", operation, err))
		}
	}()
	return invokeTableIteratorCallbackWithEntryPrecharged(function, argument, context, operation)
}

 
// invokeTableIteratorCallbackWithEntryOwned retains the admitted argument
// charge for the lifetime of a stateful lazy filter iterator. The owner refunds
// it on Close while preserving callback-budget accounting across publication,
// retries, and later Next calls that use a different context.
func invokeTableIteratorCallbackWithEntryOwned(function, argument Value, context *EvaluationContext, operation string, reservations *[]*retainedByteReservation) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(int64(unsafe.Sizeof(Value{}))); err != nil {
		return Value{}, false, fmt.Errorf("%s arguments: %w", operation, err)
	}
	result, entered, invokeErr := invokeTableIteratorCallbackWithEntryPrecharged(function, argument, context, operation)
	if !entered {
		if releaseErr := reservation.Release(); releaseErr != nil {
			invokeErr = errors.Join(invokeErr, fmt.Errorf("%s arguments: release rejected callback tuple: %w", operation, releaseErr))
		}
		return result, entered, invokeErr
	}
	if reservations == nil {
		releaseErr := reservation.Release()
		if releaseErr != nil {
			invokeErr = errors.Join(invokeErr, fmt.Errorf("%s arguments: release unowned callback tuple: %w", operation, releaseErr))
		}
		return result, entered, invokeErr
	}
	*reservations = append(*reservations, reservation)
	return result, entered, invokeErr
}

// releaseTableIteratorCallbackReservations releases every callback tuple
// owned by a fused iterator. Failed tokens remain attached so a later Close
// can retry without losing the originating EvaluationContext.
func transferTableIteratorCallbackReservations(reservations []*retainedByteReservation, context *EvaluationContext) error {
	// Callback tuples can be retained from different invocation contexts.
	// Transfer the complete set atomically so a later admission failure does
	// not leave only a prefix of the callback arguments rebound.
	return transferRetainedReservations(reservations, context)
}

// transferTableIteratorRetainedReservations moves every live reservation
// in an iterator subtree to the context resuming that subtree. A parent may
// retain a child row across cancellation and therefore never call the child's
// Next on retry; transferring only inside child.Next misses those owners.
// Tokens are grouped by their current owner so each same-owner set is moved
// atomically, including Join state and parent-held published child rows.
func transferTableIteratorRetainedReservations(iterator TableRowIterator, context *EvaluationContext) error {
	if iterator == nil || context == nil {
		return nil
	}
	var tokens []*retainedByteReservation
	add := func(token *retainedByteReservation) {
		if token != nil {
			tokens = append(tokens, token)
		}
	}
	addAll := func(items []*retainedByteReservation) {
		for _, token := range items {
			add(token)
		}
	}
	var visit func(TableRowIterator)
	var visitEquality func(*valueEqualityState)
	visitEquality = func(state *valueEqualityState) {
		if state == nil { return }
		add(state.pendingReservation)
		// A structural equality frame can own live nested table cursors.
		// Those cursors may themselves retain validator, callback, and
		// operator reservations while the parent retries the comparison.
		// Include both branches in the same atomic handoff as the equality
		// stack token; otherwise a partial migration can strand child charges.
		for index := range state.pending {
			pair := &state.pending[index]
			visit(pair.leftTableIterator)
			visit(pair.rightTableIterator)
		}
	}
	visit = func(current TableRowIterator) {
		switch it := current.(type) {
		case *validatingTableIterator:
			// A resumed cursor may be used with a different EvaluationContext.
			// Its schema index is iterator-owned state just like nested schema
			// indexes, so transfer every validator's token with the retained
			// subtree. Parent-owned published rows remain attached to the child
			// until the parent consumes them, so their reservations move too;
			// public Next rows have already detached their reservations.
			// LocalGroup's public output validator owns a schema cache
			// tied to the context that first opened that cache. Group moves
			// only its retained checkpoint; moving this outer cache would
			// incorrectly charge a later consumer for an earlier schema lookup.
			_, isLocalGroupRoot := it.inner.(*localGroupStreamingIterator)
			// Move the schema cache with an active checkpoint unless a
			// previous destination rejected the atomic handoff. In that case
			// keep the cache with its original owner while the row token retries
			// independently. LocalGroup's public root remains a separate
			// long-lived cache owner.
			// A normalized pending row already owns the schema lookup
			// result it needs for publication. Keep the reusable schema cache
			// charged to the context that built it; only the pending row's
			// retained allocation follows the cross-context publication retry.
			// Ordinary cursor handoffs (with no normalized pending row) still
			// move the schema token, and a rejected atomic handoff keeps the
			// existing retry behavior.
			if !isLocalGroupRoot && !it.schemaReservationTransferRejected &&
				!(it.hasPendingRow && it.pendingRowNormalized) {
				add(it.indexReservation)
			}
			add(it.pendingRowReservation)
			add(it.publishedRowReservation)
			add(it.returnedRowReservation)
			visit(it.inner)
		case *deferredTableIterator:
			// Iterate opens this wrapper lazily. Once opened, it may be the
			// only path to a Join subtree whose reservations are still retained
			// while an outer operator retries a parent-held row.
			visit(it.inner)
		case *filterTableIterator:
			add(it.pendingCallbackArgumentReservation)
			addAll(it.callbackArgumentReservations)
			visit(it.inner)
		case *fusedFilterTableIterator:
			addAll(it.callbackArgumentReservations)
			add(it.pendingCallbackArgumentReservation)
			visit(it.inner)
		case *projectFilterTableIterator:
			if it.workingSet != nil { add(it.workingSet.reservation) }
			addAll(it.callbackArgumentReservations)
			visit(it.inner)
		case *filterProjectTableIterator:
			if it.workingSet != nil { add(it.workingSet.reservation) }
			addAll(it.callbackArgumentReservations)
			visit(it.inner)
		case *transformTableIterator:
			if it.workingSet != nil { add(it.workingSet.reservation) }
			visit(it.inner)
		case *transformColumnsTableIterator:
			// TransformColumns may retain both a temporary row working set
			// and a completed output record while a parent operator holds the
			// child checkpoint across cancellation. Move both owners with the
			// rest of the iterator subtree before the parent resumes.
			if it.workingSet != nil { add(it.workingSet.reservation) }
			add(it.pendingResultReservation)
			visit(it.inner)
		case *expandListColumnIterator:
			// ExpandList can retain its source row owner across cancellation.
			// Its child validator (and any nested retained checkpoint) must
			// follow the public cursor when a parent resumes this subtree.
			visit(it.inner)
			visit(it.pendingRowOwner)
		case *expandTableColumnIterator:
			// ExpandTable owns two independent cursor branches and may retain
			// rows from either branch while assembling an output record.
			// Traverse both live children and their explicit row owners so
			// nested validator indexes and row reservations move together.
			visit(it.outer)
			visit(it.nested)
			visit(it.pendingSourceOwner)
			visit(it.pendingOuterOwner)
			visit(it.pendingNestedOwner)
		case *groupLazyIterator:
			// Lazy Group can be interrupted while it owns either the source
			// schema/row snapshot or its materialized snapshot. Its source
			// iterator may itself retain callback and row reservations.
			add(it.sourceReservation)
			add(it.materializedReservation)
			visit(it.sourceIterator)
			visit(it.inner)
		case *localGroupStreamingIterator:
			// Local Group keeps active rows and a lookahead candidate in one
			// token. Transfer that checkpoint before the parent resumes so a
			// parent-held child row cannot strand the Group charge in its old
			// EvaluationContext.
			add(it.retainedReservation)
			visitEquality(it.candidateEquality)
			visit(it.inner)
		case *filterThenProjectDistinctTableIterator:
			// The fused Filter callback tuples and Distinct comparer tuples
			// are both retained iterator state and follow the resumed context.
			addAll(it.callbackArgumentReservations)
			add(it.distinct.resourceReservation)
			addAll(it.distinct.callbackArgumentReservations)
			visitEquality(it.distinct.pendingEquality)
			visit(it.inner)
		case *filterProjectDistinctTableIterator:
			// Keep the fused Filter callback tuples with the same checkpoint
			// as the nested Distinct index and comparer state.
			addAll(it.callbackArgumentReservations)
			add(it.distinct.resourceReservation)
			addAll(it.distinct.callbackArgumentReservations)
			visitEquality(it.distinct.pendingEquality)
			visit(it.inner)
		case *projectDistinctTableIterator:
			add(it.distinct.resourceReservation)
			visitEquality(it.distinct.pendingEquality)
			addAll(it.distinct.callbackArgumentReservations)
			visit(it.inner)
		case *distinctTableIterator:
			add(it.resourceReservation)
			visitEquality(it.pendingEquality)
			addAll(it.callbackArgumentReservations)
			visit(it.inner)
		case *streamJoinIterator:
			// A parent-driven subtree handoff also transfers completed Join
			// allocations that remain owned until Close. The Join's own Next
			// keeps its narrower in-flight-probe transfer policy, but an outer
			// operator may move the whole retained subtree to a new consumer
			// context. Leaving build/index reservations behind after leftDone
			// strands their cleanup charges in the previous context.
			add(it.materializedRightReservation)
			add(it.indexReservation)
			add(it.matchTrackingReservation)
			add(it.fallbackLeftKeyValuesReservation)
			add(it.outputReservation)
			add(it.publishedOutputReservation)
			add(it.returnedOutputReservation)
			visitEquality(it.pendingEquality)
			visit(it.left)
		}
	}
	visit(iterator)

	if err := transferRetainedReservations(tokens, context); err != nil {
		return err
	}
	return nil
}

// releaseTableIteratorCallbackReservations releases every callback tuple
// owned by a fused iterator. Failed tokens remain attached so a later Close
// can retry without losing the originating EvaluationContext.
func releaseTableIteratorCallbackReservations(reservations *[]*retainedByteReservation) error {
	if reservations == nil || len(*reservations) == 0 {
		return nil
	}
	var releaseErr error
	original := *reservations
	remaining := original[:0]
	for _, reservation := range original {
		if reservation == nil {
			continue
		}
		if err := reservation.Release(); err != nil {
			releaseErr = errors.Join(releaseErr, err)
			remaining = append(remaining, reservation)
		}
	}
	// Clear released tokens from the backing array as well as shortening the
	// slice; otherwise the iterator would keep their token objects reachable.
	clear(original[len(remaining):])
	*reservations = remaining
	return releaseErr
}

func invokeTableIteratorCallbackWithEntryBudget(function, argument Value, context *EvaluationContext, operation string, precharged bool) (result Value, entered bool, resultErr error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = Value{}
			resultErr = errors.Join(resultErr, fmt.Errorf("%s panicked: %v", operation, recovered))
		}
	}()
	// Table predicates and generators are stateful decision points: publish a
	// successful callback result before the owner observes cancellation so the
	// caller can commit the decision instead of replaying the callback on retry.
	if context != nil {
		restore := context.deferPostCancellationForCallback()
		defer restore()
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	arguments := [1]Value{argument}
	if !precharged {
		if err := reserveCallbackArgumentBytes(context, 1, operation); err != nil {
			return Value{}, false, err
		}
	}
	entered = true
	result, resultErr = invokeHostFunction(function, arguments[:], context)
	return result, entered, resultErr
}

// tableIteratorCleanupState distinguishes a historical Close diagnostic from
// cleanup that is still pending. Implementations must report every resource
// they still own, including nested children and local reservations/working
// sets. A wrapper must remain pending while any transitive owner is pending;
// this lets an outer wrapper detach it only after the complete cleanup chain
// has finished.
type tableIteratorCleanupState interface {
	tableIteratorCleanupPending() bool
}

// containsEquivalentIteratorCloseError compares the underlying leaf causes,
// not the outer contextual wrappers. A retry commonly creates a fresh wrapper
// around the same sentinel, for which errors.Is(wrapperA, wrapperB) is false.
func containsEquivalentIteratorCloseError(current, candidate error) bool {
	if current == nil || candidate == nil {
		return false
	}
	if errors.Is(current, candidate) || errors.Is(candidate, current) {
		return true
	}
	if many, ok := current.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if containsEquivalentIteratorCloseError(child, candidate) {
				return true
			}
		}
		return false
	}
	if one, ok := current.(interface{ Unwrap() error }); ok {
		return containsEquivalentIteratorCloseError(one.Unwrap(), candidate)
	}
	if many, ok := candidate.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if containsEquivalentIteratorCloseError(current, child) {
				return true
			}
		}
		return false
	}
	if one, ok := candidate.(interface{ Unwrap() error }); ok {
		return containsEquivalentIteratorCloseError(current, one.Unwrap())
	}
	return false
}

// tableIteratorCloseCauseSet collects the leaf causes of a cleanup diagnostic,
// flattening joins and single-cause wrappers. Comparing cause sets instead of
// error identity lets a retry distinguish "same causes as the cached attempt"
// from "a cause was resolved or added".
func tableIteratorCloseCauseSet(err error) []error {
	if err == nil {
		return nil
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok && isTableIteratorJoinedError(err) {
		var causes []error
		for _, child := range many.Unwrap() {
			causes = append(causes, tableIteratorCloseCauseSet(child)...)
		}
		return causes
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		if inner := one.Unwrap(); inner != nil {
			return tableIteratorCloseCauseSet(inner)
		}
	}
	return []error{err}
}

// sameTableIteratorCloseCauses reports whether two cleanup diagnostics cover the
// same set of leaf causes.
func sameTableIteratorCloseCauses(left, right error) bool {
	leftCauses, rightCauses := tableIteratorCloseCauseSet(left), tableIteratorCloseCauseSet(right)
	if len(leftCauses) != len(rightCauses) {
		return false
	}
	// Match causes one-to-one. A single right-side cause must not satisfy
	// multiple left-side entries, otherwise repeated causes can hide a
	// genuinely different cleanup result.
	matchedRight := make([]bool, len(rightCauses))
	for _, leftCause := range leftCauses {
		matched := false
		for index, rightCause := range rightCauses {
			if matchedRight[index] {
				continue
			}
			// Cause sets already unwrap ordinary single-cause context wrappers.
			// Using errors.Is here is unsafe: a custom multi-error wrapper is
			// intentionally kept as one diagnostic cause, but errors.Is(wrapper,
			// terminal) would make the whole wrapper look removable.
			if leftCause == rightCause || leftCause.Error() == rightCause.Error() {
				matchedRight[index] = true
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// removeTableIteratorCloseCause removes a terminal cause from a cleanup
// aggregate without discarding independent failures. Only genuine errors.Join
// aggregates are split; contextual wrappers remain intact unless the wrapper
// represents the excluded cause by itself.
// tableIteratorHasIndependentCloseCause reports whether result contains
// any diagnostic cause other than excluded. Unlike removeTableIteratorCloseCause,
// this predicate may descend through contextual wrappers: it is used only to
// decide whether a recovered reservation history is accompanied by a genuinely
// independent completed diagnostic, not to rewrite or discard the diagnostic.
func tableIteratorHasIndependentCloseCause(result, excluded error) bool {
	if result == nil {
		return false
	}
	if excluded != nil && sameTableIteratorCloseCauses(result, excluded) {
		return false
	}
	if joined, ok := result.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if tableIteratorHasIndependentCloseCause(cause, excluded) {
				return true
			}
		}
		return false
	}
	if wrapped, ok := result.(interface{ Unwrap() error }); ok {
		return tableIteratorHasIndependentCloseCause(wrapped.Unwrap(), excluded)
	}
	return true
}

func removeTableIteratorCloseCause(result, excluded error) error {
	if result == nil || excluded == nil {
		return result
	}
	// Remove an exact recovered diagnostic before applying the conservative
	// rule for contextual multi-errors below. A contextual multi-error must
	// remain intact when it contains additional causes, but when the complete
	// value is the diagnostic explicitly marked as recovered by its child,
	// retaining it would incorrectly poison the parent's successful cleanup.
	if sameTableIteratorCloseCauses(result, excluded) {
		return nil
	}
	// A custom multi-error may carry an operation-specific message in
	// addition to its child causes. Never split it: even if one child equals
	// excluded, the wrapper is itself the cleanup diagnostic to retain.
	// A terminal diagnostic may be a joined Next+Close aggregate while a
	// wrapper's pendingChildErr retains only the original Next cause. In that
	// case the pending diagnostic is still wholly contained in the terminal
	// aggregate and must not leak into CloseError. Match against individual
	// causes only when the excluded value is a genuine errors.Join aggregate;
	// never split contextual multi-errors on the result side.
	if isTableIteratorJoinedError(excluded) {
		for _, cause := range excluded.(interface{ Unwrap() []error }).Unwrap() {
			if sameTableIteratorCloseCauses(result, cause) {
				return nil
			}
		}
	}
	if !isTableIteratorJoinedError(result) {
		return result
	}
	var filtered error
	for _, child := range result.(interface{ Unwrap() []error }).Unwrap() {
		filtered = appendTableIteratorCloseError(filtered, removeTableIteratorCloseCause(child, excluded))
	}
	return filtered
}

// tableIteratorJoinedErrorType identifies the concrete value returned by
// errors.Join. Only a genuine join is safe to flatten: contextual wrappers
// built with fmt.Errorf("%w: 閳? %w", 閳? also expose Unwrap() []error, but their
// message records which cleanup step failed and must survive aggregation.
var tableIteratorJoinedErrorType = reflect.TypeOf(errors.Join(io.EOF, io.EOF))

func isTableIteratorJoinedError(err error) bool {
	return err != nil && reflect.TypeOf(err) == tableIteratorJoinedErrorType
}

// joinTableIteratorCloseErrors aggregates cleanup causes while returning a
// sole surviving cause unchanged. Collapsing single-cause results lets callers
// compare repeated Close/Next results by identity.
func joinTableIteratorCloseErrors(errs ...error) error {
	kept := make([]error, 0, len(errs))
	for _, err := range errs {
		if err != nil {
			kept = append(kept, err)
		}
	}
	switch len(kept) {
	case 0:
		return nil
	case 1:
		return kept[0]
	}
	return errors.Join(kept...)
}

// appendTableIteratorCloseError preserves independent cleanup causes while
// deduplicating a cause even when one attempt adds contextual wrapping. Joined
// errors are processed component-by-component so a new independent cause is
// never discarded just because another component was already observed.
func appendTableIteratorCloseError(current, next error) error {
	if next == nil {
		return current
	}
	if current == nil {
		if !isTableIteratorJoinedError(next) {
			return next
		}
		// A genuine join can itself repeat a cause that an earlier component
		// already wraps. Normalize it so retries stay stable while every
		// surviving component keeps its own contextual message.
		var normalized error
		for _, child := range next.(interface{ Unwrap() []error }).Unwrap() {
			normalized = appendTableIteratorCloseError(normalized, child)
		}
		return normalized
	}
	if isTableIteratorJoinedError(next) {
		for _, child := range next.(interface{ Unwrap() []error }).Unwrap() {
			current = appendTableIteratorCloseError(current, child)
		}
		return current
	}
	if containsEquivalentIteratorCloseError(current, next) {
		return current
	}
	return joinTableIteratorCloseErrors(current, next)
}

var errTableIteratorCleanupStateProbePanicked = errors.New("table iterator cleanup-state query panicked")

// tableIteratorCleanupPendingSafely contains panics from optional cleanup-state
// implementations. A panic is treated conservatively as pending: detaching an
// iterator whose cleanup status cannot be established could leak its resources.
func tableIteratorCleanupPendingSafely(iterator TableRowIterator) (pending bool, err error) {
	// A detached owner has no remaining cleanup work. Treat nil as complete
	// before applying the conservative rule for live iterators that do not
	// expose an explicit cleanup-state probe.
	if iterator == nil {
		return false, nil
	}
	cleanup, ok := iterator.(tableIteratorCleanupState)
	if !ok || cleanup == nil {
		// Absent an explicit completed-cleanup signal, the owner must be
		// retained so a later Close can retry it.
		return true, nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			pending = true
			err = fmt.Errorf("%w: %v", errTableIteratorCleanupStateProbePanicked, recovered)
		}
	}()
	return cleanup.tableIteratorCleanupPending(), nil
}

// retryTableIteratorEOFCleanup advances distinct Close boundaries until an
// iterator reports that it no longer owns cleanup state. EOF is durable, so
// attempt-local failures may be superseded by a later successful retry; a
// completed Close diagnostic or an unobservable/panicking cleanup state is
// still returned to the caller.
func retryTableIteratorEOFCleanup(iterator TableRowIterator, initialErr error) error {
	const maxEOFCleanupRetries = 64
	initiallyPending, initialStateErr := tableIteratorCleanupPendingSafely(iterator)
	if initialStateErr != nil {
		return errors.Join(initialErr, fmt.Errorf("table iterator EOF cleanup state before retry: %w", initialStateErr))
	}
	var initialCleanupOnly joinCleanupOnlyError
	initialWasCleanupOnly := errors.As(initialErr, &initialCleanupOnly)
	// This helper is called only after an EOF cleanup boundary has been
	// published to an owner that can advance cleanup. Consume stale
	// Next-triggered deferrals throughout the owned chain before issuing the
	// explicit retry; otherwise fused/semantic wrappers can spend this retry
	// merely clearing skipChildCloseOnce without reaching their child.
	clearTableIteratorCloseAttemptedFromNext(iterator)
	var retryErr error
	for attempt := 0; attempt < maxEOFCleanupRetries; attempt++ {
		retryErr = invokeTableIteratorClose(iterator)
		pending, stateErr := tableIteratorCleanupPendingSafely(iterator)
		if stateErr != nil {
			return errors.Join(
				initialErr,
				fmt.Errorf("table iterator EOF cleanup state: %w", stateErr),
				retryErr,
			)
		}
		if !pending {
			// A cleanup-only Next result is an attempt-local cleanup outcome,
			// even when its payload is a wrapped retained-resource sentinel
			// rather than the internal synthetic marker type. Once a fresh
			// Close boundary settles ownership, do not replay that old result.
			if initialWasCleanupOnly {
				if retryErr != nil && !isOnlyTableIteratorDeferredCleanupError(retryErr) {
					return fmt.Errorf("table iterator EOF cleanup retry: %w", retryErr)
				}
				return nil
			}
			// A pure synthetic handoff is not a durable failure. If this owner
			// boundary has now detached the deferred child, the handoff has
			// completed even when the initial recursive probe could not see the
			// wrapper's retained ownership.
			if isOnlyTableIteratorDeferredCleanupError(initialErr) {
				// The original marker is attempt-local once ownership settles,
				// but a concrete failure from this final Close is still a
				// completed cleanup diagnostic and must remain observable.
				if retryErr != nil && !isOnlyTableIteratorDeferredCleanupError(retryErr) {
					return fmt.Errorf("table iterator EOF cleanup retry: %w", retryErr)
				}
				return nil
			}
			// An initial concrete Close failure is attempt-local when the child
			// explicitly remained pending and a later retry settles ownership.
			// Do not replay that recovered failure (or a synthetic deferred
			// marker) as a terminal EOF diagnostic. A concrete failure on the
			// final attempt remains reportable even if the child detached.
			if initiallyPending {
				if retryErr == nil || isOnlyTableIteratorDeferredCleanupError(retryErr) {
					return nil
				}
				return fmt.Errorf("table iterator EOF cleanup retry: %w", retryErr)
			}
			if retryErr != nil {
				if sameTableIteratorCloseCauses(initialErr, retryErr) {
					return initialErr
				}
				return appendTableIteratorCloseError(initialErr, fmt.Errorf("table iterator EOF cleanup retry: %w", retryErr))
			}
			return initialErr
		}
		if attempt == maxEOFCleanupRetries-1 {
			return errors.Join(
				initialErr,
				fmt.Errorf("table iterator EOF cleanup remains pending after %d retries", maxEOFCleanupRetries),
				retryErr,
			)
		}
	}
	return errors.Join(initialErr, retryErr)
}

// retainTableIteratorAfterCloseFailure reports whether a child that just failed
// Close must stay owned for a later retry. A panic is a one-shot diagnostic,
// not proof that cleanup completed: consult the optional cleanup-state signal
// just as for an ordinary error. Without that signal, retain ownership
// conservatively so a later Close can finish cleanup.
func retainTableIteratorAfterCloseFailure(iterator TableRowIterator, closeErr error) (bool, error) {
	// A panic aborts the Close callback and is explicitly a one-shot
	// diagnostic. Never call back into the same iterator to ask whether
	// cleanup is pending: that optional probe may itself execute user code.
	if isTableIteratorClosePanic(closeErr) {
		return false, nil
	}
	// A nested cleanup-state probe may already have panicked while a child
	// wrapper was deciding whether to retain its own source. Treat that result
	// as conservatively pending all the way up the ownership chain; probing
	// again from each parent would re-enter the same user implementation and
	// duplicate side effects/panics during one Close attempt.
	if errors.Is(closeErr, errTableIteratorCleanupStateProbePanicked) {
		return true, nil
	}
	return tableIteratorCleanupPendingSafely(iterator)
}

// closeTableIteratorOnce makes child cleanup retryable while caching the
// diagnostic a failed attempt produced. A child that still reports pending
// cleanup stays owned so a later Close can retry it; a child that reports
// cleanup complete despite failing is detached, keeping its diagnostic.
// tableIteratorDeferredCleanupError marks a synthetic pending-only
// diagnostic. It means Close returned nil while the child still advertised
// ownership; unlike a concrete Close error, it must wait for a later explicit
// cleanup boundary rather than being drained recursively during EOF unwind.
type tableIteratorDeferredCleanupError struct{}

func (tableIteratorDeferredCleanupError) Error() string {
	return fmt.Sprintf("%v: child cleanup remains pending", ErrTableRetainedResourceCleanup)
}
func (tableIteratorDeferredCleanupError) Unwrap() error {
	return ErrTableRetainedResourceCleanup
}

func isTableIteratorDeferredCleanupError(err error) bool {
	var deferred tableIteratorDeferredCleanupError
	return errors.As(err, &deferred)
}

func isOnlyTableIteratorDeferredCleanupError(err error) bool {
	if err == nil {
		return false
	}
	// Closed Next results are wrapped in joinCleanupOnlyError. Inspect the
	// cleanup payload rather than comparing the outer classification wrapper:
	// that wrapper intentionally preserves its own diagnostic identity.
	var cleanupOnly joinCleanupOnlyError
	if errors.As(err, &cleanupOnly) && cleanupOnly.err != nil {
		err = cleanupOnly.err
	}
	return onlyTableIteratorDeferredCleanupCause(err)
}

// onlyTableIteratorDeferredCleanupCause distinguishes the synthetic handoff
// type from ordinary errors that happen to wrap ErrTableRetainedResourceCleanup.
// errors.Is is too broad here: tableIteratorDeferredCleanupError itself unwraps
// to that sentinel, so comparing with errors.Is would also accept a real
// reservation/refund failure with the same public classification. Preserve
// duplicate markers in joins, but require every branch to terminate in the
// actual synthetic marker type.
func onlyTableIteratorDeferredCleanupCause(err error) bool {
	if err == nil {
		return false
	}
	switch err.(type) {
	case tableIteratorDeferredCleanupError, *tableIteratorDeferredCleanupError:
		return true
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		children := many.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !onlyTableIteratorDeferredCleanupCause(child) {
				return false
			}
		}
		return true
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		return onlyTableIteratorDeferredCleanupCause(one.Unwrap())
	}
	return false
}
func closeTableIteratorOnce(inner *TableRowIterator, closed *bool, closeErr *error) error {
	*closed = true
	return joinTableIteratorCloseErrors(*closeErr, closeTableIteratorOnceAttempt(inner, closeErr))
}

// closeTableIteratorOnceAttempt closes the owned child and caches diagnostics
// whose cleanup has completed. A retryable child failure stays attached and is
// returned only for the current attempt, so a later successful retry can clear
// the transient diagnostic. A completed failure/panic is detached and cached.
func closeTableIteratorOnceAttempt(inner *TableRowIterator, closeErr *error) (attemptErr error) {
	if inner == nil || *inner == nil {
		return nil
	}
	child := *inner
	err := invokeTableIteratorClose(child)
	if err == nil {
		// Close may deliberately defer one child boundary (for example, after
		// Next has already attempted EOF cleanup). A nil Close result is not
		// sufficient evidence that ownership can be detached: the optional
		// cleanup-state contract is authoritative when it is available.
		pending, stateErr := retainTableIteratorAfterCloseFailure(child, nil)
		if pending || stateErr != nil {
			diagnostic := tableIteratorDeferredCleanupError{}
			return errors.Join(diagnostic, stateErr)
		}
		*inner = nil
		// A child can complete successfully on a retry while still exposing
		// a recovered diagnostic for direct callers. Remove that history from
		// any parent diagnostic cached by an earlier cleanup attempt.
		if recovered, ok := child.(interface{ tableIteratorRecoveredReservationCloseDiagnostic() error }); ok {
			if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
				*closeErr = removeTableIteratorCloseCause(*closeErr, diagnostic)
			}
		}
		return nil
	}
	pending, stateErr := retainTableIteratorAfterCloseFailure(child, err)
	if pending {
		return joinTableIteratorCloseErrors(err, stateErr)
	}
	*inner = nil
	completedErr := joinTableIteratorCloseErrors(err, stateErr)
	*closeErr = appendTableIteratorCloseError(*closeErr, completedErr)
	// Apply recovered-child filtering in the shared close primitive, not
	// only in the nested-stats wrapper. Join and several other owners close
	// children through this path directly. A child may keep its recovered
	// diagnostic for direct callers, but once it is detached that historical
	// attempt must not become a permanent parent Close diagnostic.
	if recovered, ok := child.(interface{ tableIteratorRecoveredReservationCloseDiagnostic() error }); ok {
		if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
			*closeErr = removeTableIteratorCloseCause(*closeErr, diagnostic)
		}
	}
	return nil
}

// closeTableIteratorOnceAttemptWithNestedStats preserves the child's cleanup-only
// diagnostic before the parent drops its final reference to a completed child.
// Wrapper Close results may also contain the child's terminal Next error; the
// nested snapshot keeps CloseError independent from that terminal diagnostic.
func closeTableIteratorOnceAttemptWithNestedStats(inner *TableRowIterator, closeErr *error) error {
	if inner == nil || *inner == nil {
		return nil
	}
	child := *inner
	attemptErr := closeTableIteratorOnceAttempt(inner, closeErr)
	// Nested CloseError snapshots are permanent diagnostics. Do not promote
	// a child's attempt-local cleanup failure while the child remains attached
	// for retry: its cached Close result may still contain that transient
	// failure even after the underlying reservation has been refunded.
	// Once the child is detached, its cleanup attempt is complete and any
	// nested diagnostic can safely be retained by the parent.
	if *inner == nil {
		// LocalGroup deliberately keeps a recovered reservation-refund
		// diagnostic visible to direct Close callers. Once its owner is
		// detached, that diagnostic must not poison a parent pipeline whose
		// complete cleanup retry succeeded.
		if recovered, ok := child.(interface{ tableIteratorRecoveredReservationCloseDiagnostic() error }); ok {
			if diagnostic := recovered.tableIteratorRecoveredReservationCloseDiagnostic(); diagnostic != nil {
				*closeErr = removeTableIteratorCloseCause(*closeErr, diagnostic)
				attemptErr = removeTableIteratorCloseCause(attemptErr, diagnostic)
			}
		}
		// A wrapper's Close result can replay its terminal Next error together
		// with the independent cleanup failure. The parent has already
		// snapshotted the child's stable terminal cause at its finish boundary;
		// never cache that read cause as part of the parent's CloseError.
		*closeErr = removeTableIteratorCloseCause(
			*closeErr,
			tableIteratorStableTerminalError(child),
		)
		if nestedErr := tableIteratorNestedStatsCloseError(child); nestedErr != nil {
			*closeErr = appendTableIteratorCloseError(*closeErr, nestedErr)
		}
		// Completed child diagnostics are durable Close history, not an
		// attempt failure. The shared primitive has already cached them in
		// closeErr; returning them again duplicates the same cause in wrappers
		// that combine closeErr with this attempt result (for example Window).
	}
	return attemptErr
}

// cacheTableIteratorResult returns the previously published aggregate when a
// repeated call observes the same diagnostic, preserving error identity for
// callers that compare repeated Close/Next results. A changed outcome replaces
// the cache; nil clears it after a retryable cleanup completes.
func cacheTableIteratorResult(cached *error, next error) error {
	if next == nil {
		*cached = nil
		return nil
	}
	if *cached != nil && (*cached).Error() == next.Error() && sameTableIteratorCloseCauses(*cached, next) {
		return *cached
	}
	*cached = next
	return next
}

// tableIteratorClosedNext prioritizes a cached terminal/cleanup diagnostic over
// cancellation. A cleanly closed iterator still observes cancellation from the
// caller's context before reporting EOF.
func tableIteratorClosedNext(context *EvaluationContext, closed bool, failures ...error) error {
	if !closed {
		return nil
	}
	if result := joinTableIteratorCloseErrors(failures...); result != nil {
		return result
	}
	if context != nil {
		return context.HostContext().Err()
	}
	return nil
}

// aggregateTableIteratorClosedResult combines the permanent terminal and
// cached completed-cleanup diagnostics with attempt-local pending cleanup
// failures while deduplicating equivalent causes across retries.
func aggregateTableIteratorClosedResult(terminalErr, closeErr, pendingErr, localErr error) error {
	result := tableIteratorClosedError(terminalErr, closeErr)
	result = appendTableIteratorCloseError(result, pendingErr)
	result = appendTableIteratorCloseError(result, localErr)
	return result
}

// tableIteratorClosedNextResult reports a closed iterator's stable result.
// Cached terminal/cleanup diagnostics take precedence over cancellation; a
// cleanly closed iterator observes the caller canceling its context.
func tableIteratorClosedNextResult(context *EvaluationContext, closed bool, terminalErr, closeErr, pendingErr, localErr error, cached *error) (error, bool) {
	if !closed {
		return nil, false
	}
	// A Close attempt publishes the diagnostic snapshot for that attempt.
	// Recompute only when no snapshot exists: cleanup owners may have changed
	// since the last Close, but closed Next is diagnostic replay, not a new
	// cleanup attempt. Explicit Close refreshes or clears this cache.
	if cached != nil && *cached != nil {
		return *cached, true
	}
	result := aggregateTableIteratorClosedResult(terminalErr, closeErr, pendingErr, localErr)
	if result != nil {
		return cacheTableIteratorResult(cached, result), true
	}
	if context != nil {
		return context.HostContext().Err(), true
	}
	return nil, true
}

// tableIteratorClosedError preserves an operation's terminal error while also
// surfacing an explicit Close failure when the caller closes before exhaustion.
// Equivalent causes already present in the terminal aggregate are deduplicated
// so nested propagation keeps the first stable result.
func tableIteratorClosedError(terminalErr, closeErr error) error {
	if terminalErr == nil {
		return closeErr
	}
	if closeErr == nil {
		return terminalErr
	}
	return appendTableIteratorCloseError(terminalErr, closeErr)
}

// tableIteratorHasPendingOutput forwards a child's committed output tail
// through the validating boundary. Blocking consumers such as Materialize must
// not interpret a cleanup-only EOF diagnostic as permission to Close a child
// that still has rows to publish.
func tableIteratorHasPendingOutput(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	tail, ok := iterator.(interface{ tableIteratorHasPendingOutput() bool })
	return ok && tail.tableIteratorHasPendingOutput()
}

func (it *validatingTableIterator) tableIteratorHasPendingOutput() bool {
	if it == nil || it.closed || it.inner == nil {
		return false
	}
	return tableIteratorHasPendingOutput(it.inner)
}

type validatingTableIterator struct {
	inner            TableRowIterator
	columns          []TableColumn
	columnIndexes    map[string]int
	indexReservation *retainedByteReservation
	indexReleaseErr  error
	normalizeRows    bool
	index            int
	closed           bool
	closeAttemptedFromNext bool
	closeErr         error
	terminalErr      error
	pendingChildErr  error
	closedResultErr  error
	closedResultIgnoresContext bool
	// skipChildCloseOnce defers cleanup when the child already attempted
	// Close while terminalizing its own Next error. The parent retains child
	// ownership and retries it on a later demand.
	skipChildCloseOnce bool

	// Keep a source row when a downstream validation/budget step fails
	// transiently. The inner iterator has already advanced, so dropping this
	// value would silently skip a row when the caller retries.
	pendingRow    Value
	hasPendingRow bool
	// pendingRowNormalized keeps a successfully normalized row across a
	// transient publication-budget failure. Re-normalizing it would repeat
	// nested validation work and could consume the next caller's budget twice.
	pendingRowNormalized bool
	// Keep ownership of the normalized allocation until publication commits.
	// A retry may use a different EvaluationContext, so its retained charge
	// must move with the pending row rather than remain detached in the first
	// caller's context.
	pendingRowReservation *retainedByteReservation
	publishedRowReservation *retainedByteReservation
	// returnedRowReservation tracks the most recently published public row.
	// The row is borrowed until the next advance or Close, so its charge can
	// move with a cross-context handoff and be refunded at that boundary.
	returnedRowReservation *retainedByteReservation
	pendingRowReleaseErr  error
	// A rejected cross-context handoff leaves the reusable schema cache with
	// its original owner. The normalized row can still move independently on
	// a later successful retry.
	schemaReservationTransferRejected bool
}

// tableIteratorHasRetryableNextError asks an iterator owner whether its most
// recent Next error left its state open for a caller retry.
// tableIteratorNextErrorIsRetryable propagates retry ownership through
// validating wrappers. Without this, an outer validator may terminalize an
// inner MatchingRows callback error even though the inner iterator retained
// its pending key-selector state for a retry.
func (it *validatingTableIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed && (it.hasPendingRow || it.pendingRowNormalized || it.pendingRowReservation != nil || it.publishedRowReservation != nil || it.returnedRowReservation != nil || tableIteratorHasRetryableNextError(it.inner))
}


func (it *validatingTableIterator) deferChildCloseAfterAttempt(err error) {
	// Once this wrapper has retained a pending child-close diagnostic, a later
	// failed retry must not arm skipChildCloseOnce again. The parent is already
	// issuing a distinct Close retry; re-arming the skip marker on every
	// propagated cleanup-only error causes nested validators to skip forever.
	if it.pendingChildErr != nil || it.inner == nil {
		return
	}
	attempted, _ := tableIteratorCloseAttemptState(it.inner)
	// Only positive Close-attempt provenance can defer this wrapper's
	// child Close. Unknown or negative provenance plus pending cleanup state
	// is a handoff, not proof that Close ran; finish publishes that state and
	// leaves the first explicit owner Close free to reach the child.
	if !attempted {
		return
	}
	pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
	if !pending && stateErr == nil {
		return
	}
	// EOF can arrive after the child already attempted Close and retained
	// resources. Preserve that attempt boundary just like a terminal Next
	// failure: this validator must not issue a second child Close while
	// unwinding the same EOF. The cleanup-state probe in finish publishes the
	// cleanup-only diagnostic without detaching the still-owned child.
	it.skipChildCloseOnce = true
	// The cleanup-state probe usually reports only a boolean. Preserve the
	// original Next diagnostic when cleanup is pending so this wrapper's Close
	// cannot appear successful and be detached by its parent before the child
	// receives its next, separate Close retry. A clean EOF has no operation
	// error to retain; finish reports the pending cleanup state separately.
	it.pendingChildErr = stateErr
	if it.pendingChildErr == nil {
		if err != nil {
			it.pendingChildErr = err
		} else if pending {
			// A clean EOF has no operation error to retain, but a child that
			// still owns resources must remain visible as a cleanup failure.
			it.pendingChildErr = tableIteratorDeferredCleanupError{}
		}
	}
}

func (it *validatingTableIterator) finish(err error) error {
	// Cleanup-only errors describe an unfinished Close attempt, not a
	// terminal source-read failure. Persisting one in terminalErr makes every
	// later Close replay the first transient diagnostic even after the child
	// has completed cleanup, preventing an EOF retry from reaching clean EOF.
	var cleanupOnlyErr joinCleanupOnlyError
	cleanupOnly := errors.As(err, &cleanupOnlyErr)
	if !cleanupOnly {
		// The child may have already combined its terminal read failure with
		// an independent Close failure. Snapshot the innermost stable read
		// cause before this validator closes/detaches the child; otherwise
		// stats later mistake the joined aggregate for the terminal cause and
		// strip the real cleanup error from CloseError.
		it.terminalErr = tableIteratorStableTerminalError(it.inner)
		if it.terminalErr == nil {
			it.terminalErr = err
		}
	}
	// A child may explicitly report retained cleanup state without exposing
	// Close-attempt provenance. That state is itself evidence that an earlier
	// cleanup boundary has already run: preserve ownership for the caller's
	// next explicit Close instead of issuing another Close during this EOF
	// unwind. Children without the optional state contract still receive their
	// ordinary first Close below.
	if err == nil && it.inner != nil && !hasTableIteratorCloseAttempted(it.inner) {
		_, closeAttemptKnown := tableIteratorCloseAttemptState(it.inner)
		if _, hasCleanupState := it.inner.(tableIteratorCleanupState); hasCleanupState && !closeAttemptKnown {
			pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
			if pending || stateErr != nil {
				diagnostic := error(tableIteratorDeferredCleanupError{})
				if stateErr != nil {
					diagnostic = errors.Join(diagnostic, stateErr)
				}
				it.pendingChildErr = appendTableIteratorCloseError(it.pendingChildErr, diagnostic)
				// A nested validator can itself be the retained cleanup owner.
				// In that case the marker belongs to its leaf handoff, and this
				// parent is the next distinct owner boundary. Drain the nested
				// validator here rather than returning early: the cleanupOnly
				// branch below is not reached when this finish was entered with
				// clean source EOF (err == nil).
				if nested, ok := it.inner.(*validatingTableIterator); ok &&
					nested.pendingChildErr != nil && isOnlyTableIteratorDeferredCleanupError(nested.pendingChildErr) {
					nested.skipChildCloseOnce = false
					nested.closeAttemptedFromNext = false
					if cleanupErr := retryTableIteratorEOFCleanup(nested, diagnostic); cleanupErr != nil {
						return joinCleanupOnlyError{err: cleanupErr}
					}
					if pending, nestedStateErr := tableIteratorCleanupPendingSafely(nested); nestedStateErr != nil || pending {
						return joinCleanupOnlyError{err: errors.Join(diagnostic, nestedStateErr)}
					}
					it.inner = nil
					it.pendingChildErr = nil
					it.skipChildCloseOnce = false
					return nil
				}
				// Unknown legacy provenance is enough to publish the
				// cleanup boundary to ancestors, but it is not proof that this
				// validator's child Close was actually attempted. Keep the
				// caller-visible marker while allowing the first explicit Close
				// to reach the retained child instead of consuming a phantom skip.
				// This is a published handoff, not evidence that child Close ran.
				// Keep closeAttemptedFromNext false so an owning parent reaches
				// the retained child on its first explicit cleanup boundary.
				return joinCleanupOnlyError{err: it.pendingChildErr}
			}
		}
	}
	// A nested validating iterator may already have attempted its child's
	// Close and retained it for retry. For cleanup-only EOF, this validator is
	// itself an explicit owner boundary: drain its complete child chain before
	// publishing EOF. Merely calling Close once can consume another nested
	// Next-close deferral and leave the synthetic "child cleanup remains
	// pending" marker stranded at the public iterator boundary.
	it.deferChildCloseAfterAttempt(err)
	if cleanupOnly {
		// A nested validating child has already performed its own EOF Close
		// attempt. Advance that child's retry boundary directly before this
		// parent publishes EOF; retrying the parent would consume the parent's
		// skip marker first and strand the leaf behind two validator layers.
		if nested, nestedValidator := it.inner.(*validatingTableIterator); nestedValidator {
			// A nested validator is a separate cleanup owner. Advance that
			// owner whenever it still retains cleanup state, regardless of
			// whether its diagnostic is a typed synthetic marker or a wrapped
			// cleanup-only error published by a closed descendant.
			pending, stateErr := tableIteratorCleanupPendingSafely(nested)
			if pending || stateErr != nil || nested.pendingChildErr != nil {
				if cleanupErr := retryTableIteratorEOFCleanup(nested, err); cleanupErr != nil {
					return joinCleanupOnlyError{err: cleanupErr}
				}
				if pending, stateErr = tableIteratorCleanupPendingSafely(nested); stateErr != nil || pending {
					return joinCleanupOnlyError{err: errors.Join(err, stateErr)}
				}
				it.inner = nil
				it.pendingChildErr = nil
				it.skipChildCloseOnce = false
				return nil
			}
		}
		// A synthetic deferred marker is an intentional ownership handoff,
		// not an instruction for this Next/finish stack to retry immediately.
		// Preserve it for the caller's explicit Close boundary. Only a
		// concrete cleanup failure is eligible for bounded EOF draining here.
		// Preserve a synthetic handoff when a descendant has already
		// crossed its Close boundary during this Next call. Retrying it here
		// would consume the caller's distinct cleanup boundary and can turn a
		// still-pending EOF into an incorrectly clean EOF.
		if isOnlyTableIteratorDeferredCleanupError(err) && hasTableIteratorCloseAttempted(it.inner) {
			// A nested validating owner is a distinct cleanup boundary. Its
			// deferred EOF marker must be advanced here so the leaf receives
			// the bounded retry sequence before this parent publishes EOF.
			if _, nestedValidator := it.inner.(*validatingTableIterator); !nestedValidator {
				return err
			}
		}
		if cleanupErr := retryTableIteratorEOFCleanup(it, err); cleanupErr != nil {
			return joinCleanupOnlyError{err: cleanupErr}
		}
		return nil
	}
